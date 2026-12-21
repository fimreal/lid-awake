package sys

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"
)

type fakeProcState struct {
	uid    uint32
	stat   string
	exists bool
}

type fakeTermEnv struct {
	mu          sync.Mutex
	procs       map[int]*fakeProcState
	signals     []sigEvent
	signalErr   map[int]error
	exitOnTerm  map[int]bool
	exitOnKill  map[int]bool
}

type sigEvent struct {
	pid int
	sig syscall.Signal
}

func (f *fakeTermEnv) Run(_ context.Context, _ string, _ []string) (int, error) { return 0, nil }

func (f *fakeTermEnv) Output(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "ps" || len(args) < 4 {
		return nil, errors.New("unexpected command")
	}
	pid, err := strconv.Atoi(args[len(args)-1])
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok || !p.exists {
		return nil, syscall.ESRCH
	}
	return []byte(strconv.FormatUint(uint64(p.uid), 10) + " " + p.stat + "\n"), nil
}

func (f *fakeTermEnv) Signal(pid int, sig syscall.Signal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signals = append(f.signals, sigEvent{pid: pid, sig: sig})
	if err := f.signalErr[pid]; err != nil {
		return err
	}
	p, ok := f.procs[pid]
	if !ok || !p.exists {
		return syscall.ESRCH
	}
	if sig == syscall.SIGTERM && f.exitOnTerm[pid] {
		p.exists = false
	}
	if sig == syscall.SIGKILL && f.exitOnKill[pid] {
		p.exists = false
	}
	return nil
}

func TestParsePSUIDStatFixtures(t *testing.T) {
	runData, err := os.ReadFile(filepath.Join("testdata", "ps_uid_stat_running.txt"))
	if err != nil {
		t.Fatalf("read running fixture: %v", err)
	}
	uid, alive, err := ParsePSUIDStat(string(runData))
	if err != nil || !alive || uid != 501 {
		t.Fatalf("running fixture = (%d, %v, %v), want (501, true, nil)", uid, alive, err)
	}

	zomData, err := os.ReadFile(filepath.Join("testdata", "ps_uid_stat_zombie.txt"))
	if err != nil {
		t.Fatalf("read zombie fixture: %v", err)
	}
	uid, alive, err = ParsePSUIDStat(string(zomData))
	if err != nil || alive || uid != 501 {
		t.Fatalf("zombie fixture = (%d, %v, %v), want (501, false, nil)", uid, alive, err)
	}

	// Empty output -> process not running (alive=false, err=nil).
	uid, alive, err = ParsePSUIDStat("   \n")
	if err != nil || alive || uid != 0 {
		t.Fatalf("empty ps = (%d, %v, %v), want (0, false, nil)", uid, alive, err)
	}

	// Malformed output -> error.
	if _, _, err := ParsePSUIDStat("bad_line"); err == nil {
		t.Fatalf("expected error for malformed ps output")
	}
}

func TestOSLeaseTerminatorScenarios(t *testing.T) {
	t.Run("sigterm_graceful_exit", func(t *testing.T) {
		child := 2002
		env := &fakeTermEnv{
			procs: map[int]*fakeProcState{
				2001: {uid: 501, stat: "S", exists: true},
				2002: {uid: 501, stat: "S", exists: true},
			},
			exitOnTerm: map[int]bool{2001: true},
		}
		// Simulate wrapper forwarding SIGTERM to child when wrapper exits.
		origTerm := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		go func() {
			time.Sleep(15 * time.Millisecond)
			env.mu.Lock()
			env.procs[2002].exists = false
			env.mu.Unlock()
		}()

		sig, exited, err := origTerm.TerminateLeaseProcess(context.Background(), 2001, &child, 501, 200*time.Millisecond)
		if err != nil || sig != "SIGTERM" || !exited {
			t.Fatalf("got (%q, %v, %v), want (SIGTERM, true, nil)", sig, exited, err)
		}
		if len(env.signals) != 1 || env.signals[0] != (sigEvent{pid: 2001, sig: syscall.SIGTERM}) {
			t.Fatalf("unexpected signals: %+v", env.signals)
		}
	})

	t.Run("sigkill_escalation_after_grace", func(t *testing.T) {
		child := 3002
		env := &fakeTermEnv{
			procs: map[int]*fakeProcState{
				3001: {uid: 501, stat: "S", exists: true},
				3002: {uid: 501, stat: "S", exists: true},
			},
			exitOnTerm: map[int]bool{}, // ignores SIGTERM
			exitOnKill: map[int]bool{3001: true, 3002: true},
		}
		term := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		sig, exited, err := term.TerminateLeaseProcess(context.Background(), 3001, &child, 501, 25*time.Millisecond)
		if err != nil || sig != "SIGKILL" || !exited {
			t.Fatalf("got (%q, %v, %v), want (SIGKILL, true, nil)", sig, exited, err)
		}
		if len(env.signals) != 3 ||
			env.signals[0] != (sigEvent{pid: 3001, sig: syscall.SIGTERM}) ||
			env.signals[1] != (sigEvent{pid: 3001, sig: syscall.SIGKILL}) ||
			env.signals[2] != (sigEvent{pid: 3002, sig: syscall.SIGKILL}) {
			t.Fatalf("unexpected signals: %+v", env.signals)
		}
	})

	t.Run("already_exited_esrch_idempotent", func(t *testing.T) {
		child := 4002
		env := &fakeTermEnv{procs: map[int]*fakeProcState{}}
		term := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		sig, exited, err := term.TerminateLeaseProcess(context.Background(), 4001, &child, 501, 50*time.Millisecond)
		if err != nil || sig != "" || !exited {
			t.Fatalf("got (%q, %v, %v), want (\"\", true, nil)", sig, exited, err)
		}
		if len(env.signals) != 0 {
			t.Fatalf("expected 0 signals for exited processes, got %+v", env.signals)
		}
	})

	t.Run("wrapper_gone_fallback_to_child", func(t *testing.T) {
		child := 5002
		env := &fakeTermEnv{
			procs: map[int]*fakeProcState{
				5002: {uid: 501, stat: "S", exists: true},
			},
			exitOnTerm: map[int]bool{5002: true},
		}
		term := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		sig, exited, err := term.TerminateLeaseProcess(context.Background(), 5001, &child, 501, 50*time.Millisecond)
		if err != nil || sig != "SIGTERM" || !exited {
			t.Fatalf("got (%q, %v, %v), want (SIGTERM, true, nil)", sig, exited, err)
		}
		if len(env.signals) != 1 || env.signals[0] != (sigEvent{pid: 5002, sig: syscall.SIGTERM}) {
			t.Fatalf("expected SIGTERM to child 5002, got %+v", env.signals)
		}
	})

	t.Run("uid_mismatch_prevents_pid_reuse_kill", func(t *testing.T) {
		child := 6002
		env := &fakeTermEnv{
			procs: map[int]*fakeProcState{
				6001: {uid: 502, stat: "S", exists: true}, // PID reused by another user!
				6002: {uid: 0, stat: "S", exists: true},   // PID reused by root!
			},
		}
		term := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		sig, exited, err := term.TerminateLeaseProcess(context.Background(), 6001, &child, 501, 50*time.Millisecond)
		if err != nil || sig != "" || !exited {
			t.Fatalf("got (%q, %v, %v), want (\"\", true, nil)", sig, exited, err)
		}
		if len(env.signals) != 0 {
			t.Fatalf("anti-PID-reuse violated: sent signals to mismatched UID process: %+v", env.signals)
		}
	})

	t.Run("signal_eperm_returns_error", func(t *testing.T) {
		env := &fakeTermEnv{
			procs: map[int]*fakeProcState{
				7001: {uid: 501, stat: "S", exists: true},
			},
			signalErr: map[int]error{7001: syscall.EPERM},
		}
		term := NewOSLeaseTerminatorWithOptions(env, env, 5*time.Millisecond)
		_, _, err := term.TerminateLeaseProcess(context.Background(), 7001, nil, 501, 50*time.Millisecond)
		if !errors.Is(err, syscall.EPERM) {
			t.Fatalf("expected EPERM error, got %v", err)
		}
	})
}
