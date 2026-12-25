package daemon

import (
	"context"
	"log"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

const (
	DefaultReconcileInterval = 30 * time.Second
	DefaultLidPollInterval   = 1500 * time.Millisecond
)

// Options configures the daemon runtime.
type Options struct {
	SocketPath        string
	ReconcileInterval time.Duration
	LidPollInterval   time.Duration
	Logger            *log.Logger
	PowerWatcher      core.PowerEventWatcher
	LidWatcher        core.LidEventWatcher
	ThermalWatcher    core.ThermalEventWatcher
	ServerOpts        []ipc.ServerOption
}

// Daemon runs the background reconciliation loop, power, lid & thermal event listeners,
// expiration & lid-debounce timers, and JSON-over-UDS server.
type Daemon struct {
	engine         *core.Engine
	clock          core.Clock
	server         *ipc.Server
	watcher        core.PowerEventWatcher
	lidWatcher     core.LidEventWatcher
	thermalWatcher core.ThermalEventWatcher
	opts           Options

	expiryUpdateCh   chan *time.Time
	debounceUpdateCh chan *time.Time
	lidPollUpdateCh  chan bool
}

// New constructs a Daemon around an Engine.
func New(engine *core.Engine, clock core.Clock, opts Options) *Daemon {
	if opts.SocketPath == "" {
		opts.SocketPath = ipc.DefaultSocketPath
	}
	if opts.ReconcileInterval <= 0 {
		opts.ReconcileInterval = DefaultReconcileInterval
	}
	if opts.LidPollInterval <= 0 {
		opts.LidPollInterval = DefaultLidPollInterval
	}
	d := &Daemon{
		engine:           engine,
		clock:            clock,
		watcher:          opts.PowerWatcher,
		lidWatcher:       opts.LidWatcher,
		thermalWatcher:   opts.ThermalWatcher,
		opts:             opts,
		expiryUpdateCh:   make(chan *time.Time, 1),
		debounceUpdateCh: make(chan *time.Time, 1),
		lidPollUpdateCh:  make(chan bool, 1),
	}
	d.server = ipc.NewServer(opts.SocketPath, engine, opts.Logger, opts.ServerOpts...)

	engine.SetOnExpiresChange(func(exp *time.Time) {
		pushLatestTime(d.expiryUpdateCh, exp)
	})
	engine.SetOnLidDebounceChange(func(deadline *time.Time) {
		pushLatestTime(d.debounceUpdateCh, deadline)
	})
	engine.SetOnLidPollChange(func(active bool) {
		select {
		case d.lidPollUpdateCh <- active:
		default:
			select {
			case <-d.lidPollUpdateCh:
			default:
			}
			select {
			case d.lidPollUpdateCh <- active:
			default:
			}
		}
	})
	return d
}

func pushLatestTime(ch chan *time.Time, val *time.Time) {
	select {
	case ch <- val:
	default:
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- val:
		default:
		}
	}
}

// Run starts the daemon and blocks until ctx is cancelled.
func (d *Daemon) Run(ctx context.Context) error {
	// 1. Initial state load & reconcile (FileVault pre-login degrades safely).
	if _, err := d.engine.Init(ctx); err != nil && d.opts.Logger != nil {
		d.opts.Logger.Printf("initial reconcile warning: %v", err)
	}

	// 2. Start UDS IPC server.
	if err := d.server.Start(ctx); err != nil {
		return err
	}
	defer func() {
		// Suspend daemon system writes and wait for in-flight operations BEFORE closing
		// active UDS connections, so shutdown/uninstall never re-writes pmset.
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = d.engine.SuspendSystemWrites(shutCtx)
		cancel()
		_ = d.server.Close()
		d.engine.Close()
	}()

	// 3. Start power, lid, and thermal event watchers.
	var powerCh <-chan struct{}
	if d.watcher != nil {
		powerCh = d.watcher.Watch(ctx)
	}
	var lidCh <-chan struct{}
	if d.lidWatcher != nil {
		lidCh = d.lidWatcher.Watch(ctx)
	}
	var thermalCh <-chan struct{}
	if d.thermalWatcher != nil {
		thermalCh = d.thermalWatcher.Watch(ctx)
	}

	// 4. Periodic reconcile ticker (drift healing + FileVault recovery + external display hotplug).
	ticker := time.NewTicker(d.opts.ReconcileInterval)
	defer ticker.Stop()

	// 5. Fallback 1.5s lid polling ticker (only active when want_awake && (display_sleep>0 || lock_on_lid_close)).
	var (
		lidPollTicker *time.Ticker
		lidPollCh     <-chan time.Time
	)
	setLidPoll := func(active bool) {
		if active {
			if lidPollTicker == nil {
				lidPollTicker = time.NewTicker(d.opts.LidPollInterval)
				lidPollCh = lidPollTicker.C
			}
		} else if lidPollTicker != nil {
			lidPollTicker.Stop()
			lidPollTicker = nil
			lidPollCh = nil
		}
	}
	defer func() {
		if lidPollTicker != nil {
			lidPollTicker.Stop()
		}
	}()
	setLidPoll(d.engine.NeedsLidPoll())

	// 6. Dynamic expiration timer.
	var expiryCh <-chan time.Time
	armExpiry := func(exp *time.Time) {
		if exp == nil {
			expiryCh = nil
			return
		}
		wait := exp.Sub(d.clock.Now().UTC())
		if wait <= 0 {
			wait = time.Millisecond
		}
		expiryCh = d.clock.After(wait)
	}
	armExpiry(d.engine.NextExpiry())

	// 7. Dynamic lid-close debounce timer (1.5s settling window, spec section 4.5.2).
	// Each deadline is consumed at most once: if probe returns unknown at expiry,
	// we do NOT re-arm a 1ms retry loop and instead let 1.5s lidPoll / lidWatcher retry.
	var (
		debounceCh        <-chan time.Time
		armedDebounce     *time.Time
		consumedDebounce  *time.Time
	)
	armDebounce := func(deadline *time.Time) {
		if deadline == nil {
			debounceCh = nil
			armedDebounce = nil
			return
		}
		dl := deadline.UTC()
		if consumedDebounce != nil && consumedDebounce.Equal(dl) {
			debounceCh = nil
			armedDebounce = nil
			return
		}
		if armedDebounce != nil && armedDebounce.Equal(dl) && debounceCh != nil {
			return
		}
		wait := dl.Sub(d.clock.Now().UTC())
		if wait <= 0 {
			wait = time.Millisecond
		}
		armedDebounce = &dl
		debounceCh = d.clock.After(wait)
	}
	armDebounce(d.engine.NextLidDebounce())

	reconcileAndSyncTimers := func(source string) {
		if _, err := d.engine.Reconcile(ctx); err != nil && d.opts.Logger != nil {
			d.opts.Logger.Printf("%s reconcile warning: %v", source, err)
		}
		armExpiry(d.engine.NextExpiry())
		armDebounce(d.engine.NextLidDebounce())
		setLidPoll(d.engine.NeedsLidPoll())
	}

	for {
		select {
		case <-ctx.Done():
			return nil

		case exp := <-d.expiryUpdateCh:
			armExpiry(exp)

		case deadline := <-d.debounceUpdateCh:
			armDebounce(deadline)

		case active := <-d.lidPollUpdateCh:
			setLidPoll(active)

		case <-expiryCh:
			expiryCh = nil
			reconcileAndSyncTimers("expiry")

		case <-debounceCh:
			if armedDebounce != nil {
				dl := *armedDebounce
				consumedDebounce = &dl
			}
			debounceCh = nil
			armedDebounce = nil
			reconcileAndSyncTimers("lid debounce")

		case _, ok := <-powerCh:
			if !ok {
				powerCh = nil
				continue
			}
			reconcileAndSyncTimers("power event")

		case _, ok := <-lidCh:
			if !ok {
				lidCh = nil
				continue
			}
			reconcileAndSyncTimers("lid event")

		case _, ok := <-thermalCh:
			if !ok {
				thermalCh = nil
				continue
			}
			reconcileAndSyncTimers("thermal event")

		case <-lidPollCh:
			reconcileAndSyncTimers("lid poll")

		case <-ticker.C:
			reconcileAndSyncTimers("periodic")
		}
	}
}
