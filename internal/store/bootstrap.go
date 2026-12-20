package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

const (
	DefaultBootstrapPath = "/var/db/lid-awake/daemon.json"
	BootstrapDirPerm     = 0o700
	BootstrapFilePerm    = 0o600
)

// LoadBootstrap reads the root-private daemon bootstrap configuration.
func LoadBootstrap(path string) (core.BootstrapConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return core.BootstrapConfig{}, err
	}
	var cfg core.BootstrapConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return core.BootstrapConfig{}, fmt.Errorf("parse bootstrap config: %w", err)
	}
	if cfg.StatePath == "" {
		return core.BootstrapConfig{}, fmt.Errorf("invalid bootstrap config: empty state_path")
	}
	return cfg, nil
}

// SaveBootstrap atomically writes the root-private daemon bootstrap configuration (spec section 5.2).
func SaveBootstrap(path string, cfg core.BootstrapConfig) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, BootstrapDirPerm); err != nil {
		return fmt.Errorf("create bootstrap dir: %w", err)
	}
	if err := os.Chmod(dir, BootstrapDirPerm); err != nil {
		return fmt.Errorf("chmod bootstrap dir: %w", err)
	}

	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = core.SchemaVersion
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal bootstrap config: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "daemon.json.tmp.*")
	if err != nil {
		return fmt.Errorf("create temp bootstrap file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write bootstrap config: %w", err)
	}
	if err := tmp.Chmod(BootstrapFilePerm); err != nil {
		return fmt.Errorf("chmod bootstrap config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync bootstrap config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close bootstrap config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename bootstrap config: %w", err)
	}
	cleanup = false

	// Best-effort parent directory fsync.
	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

// RemoveBootstrap deletes the bootstrap file and its parent directory if empty.
func RemoveBootstrap(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	_ = os.Remove(dir) // only removes if empty
	return nil
}

// BootstrapDisplayOverrideStore implements core.DisplayOverrideStore backed by daemon.json (spec section 4.5.3 & 5.1).
type BootstrapDisplayOverrideStore struct {
	mu   sync.Mutex
	path string
}

// NewBootstrapDisplayOverrideStore constructs a DisplayOverrideStore backed by path (typically /var/db/lid-awake/daemon.json).
func NewBootstrapDisplayOverrideStore(path string) *BootstrapDisplayOverrideStore {
	if path == "" {
		path = DefaultBootstrapPath
	}
	return &BootstrapDisplayOverrideStore{path: path}
}

func (s *BootstrapDisplayOverrideStore) LoadDisplayOverride() (bool, *core.DisplaySleepProfile, *core.DisplaySleepProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := LoadBootstrap(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil, nil, nil
		}
		return false, nil, nil, err
	}

	var orig *core.DisplaySleepProfile
	if cfg.OriginalDisplaySleep != nil {
		p := cfg.OriginalDisplaySleep.Profile()
		orig = &p
	}
	var pre *core.DisplaySleepProfile
	if cfg.PreOverrideDisplaySleep != nil {
		p := *cfg.PreOverrideDisplaySleep
		pre = &p
	}
	return cfg.DisplaySleepOverrideActive, orig, pre, nil
}

func (s *BootstrapDisplayOverrideStore) SaveDisplayOverride(active bool, preOverride *core.DisplaySleepProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := LoadBootstrap(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Running in uninstalled/dev mode without daemon.json; skip disk persistence.
			return nil
		}
		return err
	}
	cfg.DisplaySleepOverrideActive = active
	if preOverride != nil {
		p := *preOverride
		cfg.PreOverrideDisplaySleep = &p
	} else {
		cfg.PreOverrideDisplaySleep = nil
	}
	return SaveBootstrap(s.path, cfg)
}
