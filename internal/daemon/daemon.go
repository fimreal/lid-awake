package daemon

import (
	"context"
	"log"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
	"git.epurs.com/multica_agents/lid-awake/internal/ipc"
)

const DefaultReconcileInterval = 30 * time.Second

// Options configures the daemon runtime.
type Options struct {
	SocketPath        string
	ReconcileInterval time.Duration
	Logger            *log.Logger
	PowerWatcher      core.PowerEventWatcher
	ServerOpts        []ipc.ServerOption
}

// Daemon runs the background reconciliation loop, power event listener,
// expiration timer, and JSON-over-UDS server.
type Daemon struct {
	engine  *core.Engine
	clock   core.Clock
	server  *ipc.Server
	watcher core.PowerEventWatcher
	opts    Options

	expiryUpdateCh chan *time.Time
}

// New constructs a Daemon around an Engine.
func New(engine *core.Engine, clock core.Clock, opts Options) *Daemon {
	if opts.SocketPath == "" {
		opts.SocketPath = ipc.DefaultSocketPath
	}
	if opts.ReconcileInterval <= 0 {
		opts.ReconcileInterval = DefaultReconcileInterval
	}
	d := &Daemon{
		engine:         engine,
		clock:          clock,
		watcher:        opts.PowerWatcher,
		opts:           opts,
		expiryUpdateCh: make(chan *time.Time, 1),
	}
	d.server = ipc.NewServer(opts.SocketPath, engine, opts.Logger, opts.ServerOpts...)
	engine.SetOnExpiresChange(func(exp *time.Time) {
		select {
		case d.expiryUpdateCh <- exp:
		default:
			// Drain stale update and push latest.
			select {
			case <-d.expiryUpdateCh:
			default:
			}
			select {
			case d.expiryUpdateCh <- exp:
			default:
			}
		}
	})
	return d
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
		_ = d.server.Close()
	}()

	// 3. Start power event watcher (IOKit on macOS).
	var powerCh <-chan struct{}
	if d.watcher != nil {
		powerCh = d.watcher.Watch(ctx)
	}

	// 4. Periodic reconcile ticker (drift healing + FileVault recovery).
	ticker := time.NewTicker(d.opts.ReconcileInterval)
	defer ticker.Stop()

	// 5. Dynamic expiration timer.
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

	for {
		select {
		case <-ctx.Done():
			return nil

		case exp := <-d.expiryUpdateCh:
			armExpiry(exp)

		case <-expiryCh:
			expiryCh = nil
			if _, err := d.engine.Reconcile(ctx); err != nil && d.opts.Logger != nil {
				d.opts.Logger.Printf("expiry reconcile warning: %v", err)
			}
			armExpiry(d.engine.NextExpiry())

		case _, ok := <-powerCh:
			if !ok {
				powerCh = nil
				continue
			}
			if _, err := d.engine.Reconcile(ctx); err != nil && d.opts.Logger != nil {
				d.opts.Logger.Printf("power event reconcile warning: %v", err)
			}

		case <-ticker.C:
			if _, err := d.engine.Reconcile(ctx); err != nil && d.opts.Logger != nil {
				d.opts.Logger.Printf("periodic reconcile warning: %v", err)
			}
		}
	}
}
