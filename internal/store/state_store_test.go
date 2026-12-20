package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

func TestFileStateStoreAtomicSaveAndOwnership(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(home, StateDirName, StateFileName)

	type chownCall struct {
		path string
		uid  int
		gid  int
	}
	var chowns []chownCall

	fixedNow := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	st := NewFileStateStore(
		statePath,
		501,
		20,
		WithChownFunc(func(path string, uid, gid int) error {
			chowns = append(chowns, chownCall{path: path, uid: uid, gid: gid})
			return nil
		}),
		WithNowFunc(func() time.Time { return fixedNow }),
	)

	// Missing file loads safe default.
	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("Load missing file error: %v", err)
	}
	if loaded.Enabled || loaded.On != core.OnAC || loaded.MinBattery != 20 {
		t.Fatalf("unexpected default state: %+v", loaded)
	}

	// Save state.
	exp := fixedNow.Add(2 * time.Hour)
	want := core.PersistedState{
		SchemaVersion: core.SchemaVersion,
		Enabled:       true,
		On:            core.OnBattery,
		MinBattery:    25,
		ExpiresAt:     &exp,
		UpdatedAt:     fixedNow,
	}
	if err := st.Save(want); err != nil {
		t.Fatalf("Save error: %v", err)
	}

	// Verify directory 0700 and file 0600 permissions.
	dirInfo, err := os.Stat(filepath.Dir(statePath))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("state dir perm = %o, want 0700", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("state file perm = %o, want 0600", fileInfo.Mode().Perm())
	}

	// Verify ownership applied to both directory and temp file (before rename).
	if len(chowns) < 2 {
		t.Fatalf("expected chown on dir and file, got %+v", chowns)
	}
	for _, c := range chowns {
		if c.uid != 501 || c.gid != 20 {
			t.Fatalf("unexpected chown uid:gid %d:%d on %s", c.uid, c.gid, c.path)
		}
	}

	// Verify no leftover temp files.
	entries, err := os.ReadDir(filepath.Dir(statePath))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != StateFileName {
		t.Fatalf("expected only %s in state dir, got %v", StateFileName, entries)
	}

	// Verify round-trip load.
	got, err := st.Load()
	if err != nil {
		t.Fatalf("Load after Save error: %v", err)
	}
	if !got.Enabled || got.On != core.OnBattery || got.MinBattery != 25 || got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", got, want)
	}
}

func TestFileStateStoreCorruptBackupAndFallback(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, StateDirName)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(stateDir, StateFileName)
	if err := os.WriteFile(statePath, []byte("{corrupt json"), 0o600); err != nil {
		t.Fatal(err)
	}

	fixedNow := time.Date(2026, 12, 19, 13, 14, 15, 0, time.UTC)
	st := NewFileStateStore(statePath, -1, -1, WithNowFunc(func() time.Time { return fixedNow }))

	loaded, err := st.Load()
	if !errors.Is(err, core.ErrCorruptState) {
		t.Fatalf("expected ErrCorruptState, got %v", err)
	}
	if loaded.Enabled || loaded.On != core.OnAC || loaded.MinBattery != 20 {
		t.Fatalf("expected safe default on corrupt state, got %+v", loaded)
	}

	// Verify backup file created and original moved.
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("corrupt state.json should have been renamed away")
	}
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	foundBackup := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "state.json.corrupt.") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Fatalf("expected state.json.corrupt.* backup file, entries=%v", entries)
	}
}

func TestFileStateStoreFileVaultUnavailableAndRecovery(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "locked-home")
	statePath := filepath.Join(home, StateDirName, StateFileName)

	st := NewFileStateStore(statePath, -1, -1)

	// Home directory does not exist yet (FileVault pre-login).
	if _, err := st.Load(); !errors.Is(err, core.ErrHomeUnavailable) {
		t.Fatalf("expected ErrHomeUnavailable when home missing, got %v", err)
	}

	// Unlock home directory and write persisted state.
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	want := core.DefaultState(time.Now().UTC())
	want.Enabled = true
	if err := st.Save(want); err != nil {
		t.Fatalf("Save after unlock failed: %v", err)
	}

	got, err := st.Load()
	if err != nil {
		t.Fatalf("Load after unlock failed: %v", err)
	}
	if !got.Enabled {
		t.Fatalf("expected loaded enabled=true after unlock")
	}
}

func TestBootstrapConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "db", "daemon.json")

	want := core.BootstrapConfig{
		SchemaVersion: core.SchemaVersion,
		StatePath:     "/Users/alice/.lid-awake/state.json",
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     "/Users/alice",
		OwnerUser:     "alice",
	}
	if err := SaveBootstrap(path, want); err != nil {
		t.Fatalf("SaveBootstrap: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("bootstrap perm = %o, want 0600", info.Mode().Perm())
	}

	got, err := LoadBootstrap(path)
	if err != nil {
		t.Fatalf("LoadBootstrap: %v", err)
	}
	if got != want {
		t.Fatalf("bootstrap mismatch: got %+v, want %+v", got, want)
	}

	if err := RemoveBootstrap(path); err != nil {
		t.Fatalf("RemoveBootstrap: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected bootstrap file removed")
	}
}
