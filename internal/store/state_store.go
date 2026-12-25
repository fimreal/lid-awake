package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

const (
	StateDirName  = ".lid-awake"
	StateFileName = "state.json"
	StateDirPerm  = 0o700
	StateFilePerm = 0o600
)

// ChownFunc abstracts os.Chown for unit testing without root privileges.
type ChownFunc func(name string, uid, gid int) error

// FileStateStore persists PersistedState to ~/.lid-awake/state.json (spec section 5).
type FileStateStore struct {
	statePath string
	homeDir   string
	ownerUID  int
	ownerGID  int
	chownFn   ChownFunc
	nowFn     func() time.Time
}

// FileStateStoreOption customizes FileStateStore (primarily for testing).
type FileStateStoreOption func(*FileStateStore)

// WithChownFunc injects a custom chown function.
func WithChownFunc(fn ChownFunc) FileStateStoreOption {
	return func(s *FileStateStore) {
		s.chownFn = fn
	}
}

// WithNowFunc injects a custom clock function for backup timestamps.
func WithNowFunc(fn func() time.Time) FileStateStoreOption {
	return func(s *FileStateStore) {
		s.nowFn = fn
	}
}

// WithHomeDir overrides the home directory checked for availability (FileVault).
func WithHomeDir(homeDir string) FileStateStoreOption {
	return func(s *FileStateStore) {
		s.homeDir = homeDir
	}
}

// NewFileStateStore creates a FileStateStore targeting statePath owned by ownerUID:ownerGID.
// Passing negative ownerUID or ownerGID disables chown.
func NewFileStateStore(statePath string, ownerUID, ownerGID int, opts ...FileStateStoreOption) *FileStateStore {
	stateDir := filepath.Dir(statePath)
	homeDir := filepath.Dir(stateDir)
	s := &FileStateStore{
		statePath: statePath,
		homeDir:   homeDir,
		ownerUID:  ownerUID,
		ownerGID:  ownerGID,
		chownFn:   os.Chown,
		nowFn:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Path returns the configured state.json path.
func (s *FileStateStore) Path() string {
	return s.statePath
}

// checkHomeAvailable verifies the user's home directory exists and is readable
// (detecting FileVault pre-login unavailability).
func (s *FileStateStore) checkHomeAvailable() error {
	if s.homeDir == "" {
		return core.ErrHomeUnavailable
	}
	info, err := os.Stat(s.homeDir)
	if err != nil {
		return fmt.Errorf("%w: %v", core.ErrHomeUnavailable, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: not a directory", core.ErrHomeUnavailable)
	}
	f, err := os.Open(s.homeDir)
	if err != nil {
		return fmt.Errorf("%w: %v", core.ErrHomeUnavailable, err)
	}
	_ = f.Close()
	return nil
}

// persistedStateRaw uses pointer fields for newly added keys so Load distinguishes
// omitted legacy keys (backfilled with spec defaults) from explicit 0/false values (spec section 5.3).
type persistedStateRaw struct {
	SchemaVersion    int                        `json:"schema_version"`
	Enabled          bool                       `json:"enabled"`
	On               core.OnPolicy              `json:"on"`
	MinBattery       int                        `json:"min_battery"`
	DisplaySleep     *int                       `json:"display_sleep"`
	LockOnLidClose   *bool                      `json:"lock_on_lid_close"`
	ThermalGuardrail *core.ThermalGuardrailMode `json:"thermal_guardrail"`
	ExpiresAt        *time.Time                 `json:"expires_at"`
	UpdatedAt        time.Time                  `json:"updated_at"`
}

// Load reads and validates state.json (spec section 5.1 & 5.3).
func (s *FileStateStore) Load() (core.PersistedState, error) {
	now := s.nowFn().UTC()
	if err := s.checkHomeAvailable(); err != nil {
		return core.DefaultState(now), err
	}

	data, err := os.ReadFile(s.statePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return core.DefaultState(now), nil
		}
		if errors.Is(err, fs.ErrPermission) {
			return core.DefaultState(now), fmt.Errorf("%w: %v", core.ErrHomeUnavailable, err)
		}
		return core.DefaultState(now), fmt.Errorf("read state file: %w", err)
	}

	st, ok := parsePersistedState(data)
	if !ok {
		return s.quarantineCorruptState(now)
	}

	return st, nil
}

// ReadState reads and validates state.json without modifying or quarantining the file.
func ReadState(statePath string) (core.PersistedState, error) {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return core.PersistedState{}, err
	}
	st, ok := parsePersistedState(data)
	if !ok {
		return core.PersistedState{}, core.ErrCorruptState
	}
	return st, nil
}

func parsePersistedState(data []byte) (core.PersistedState, bool) {
	var raw persistedStateRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return core.PersistedState{}, false
	}

	displaySleep := core.DefaultDisplaySleep
	if raw.DisplaySleep != nil {
		displaySleep = *raw.DisplaySleep
	}
	lockOnLidClose := core.DefaultLockOnLidClose
	if raw.LockOnLidClose != nil {
		lockOnLidClose = *raw.LockOnLidClose
	}
	thermalGuardrail := core.DefaultThermalGuardrail
	if raw.ThermalGuardrail != nil {
		thermalGuardrail = *raw.ThermalGuardrail
	}

	st := core.PersistedState{
		SchemaVersion:    raw.SchemaVersion,
		Enabled:          raw.Enabled,
		On:               raw.On,
		MinBattery:       raw.MinBattery,
		DisplaySleep:     displaySleep,
		LockOnLidClose:   lockOnLidClose,
		ThermalGuardrail: thermalGuardrail,
		ExpiresAt:        raw.ExpiresAt,
		UpdatedAt:        raw.UpdatedAt,
	}
	if !validatePersistedState(st) {
		return core.PersistedState{}, false
	}
	return st, true
}

func (s *FileStateStore) quarantineCorruptState(now time.Time) (core.PersistedState, error) {
	backupPath := fmt.Sprintf("%s.corrupt.%s", s.statePath, now.Format("20060102T150405Z"))
	_ = os.Rename(s.statePath, backupPath)
	return core.DefaultState(now), fmt.Errorf("%w (backed up to %s)", core.ErrCorruptState, backupPath)
}

func validatePersistedState(st core.PersistedState) bool {
	if st.SchemaVersion != core.SchemaVersion {
		return false
	}
	if !st.On.Valid() {
		return false
	}
	if !core.ValidateMinBattery(st.MinBattery) {
		return false
	}
	if !core.ValidateDisplaySleep(st.DisplaySleep) {
		return false
	}
	if !st.ThermalGuardrail.Valid() {
		return false
	}
	return true
}

// Save atomically writes state.json following the spec section 5.2 protocol:
// create temp in same dir -> write JSON -> chmod 0600 & chown -> fsync -> close -> rename -> fsync dir.
func (s *FileStateStore) Save(state core.PersistedState) error {
	if err := s.checkHomeAvailable(); err != nil {
		return err
	}

	stateDir := filepath.Dir(s.statePath)
	if err := os.MkdirAll(stateDir, StateDirPerm); err != nil {
		return fmt.Errorf("create state dir %s: %w", stateDir, err)
	}
	if err := os.Chmod(stateDir, StateDirPerm); err != nil {
		return fmt.Errorf("chmod state dir %s: %w", stateDir, err)
	}
	if err := s.applyOwnership(stateDir); err != nil {
		return fmt.Errorf("chown state dir %s: %w", stateDir, err)
	}

	if state.SchemaVersion == 0 {
		state.SchemaVersion = core.SchemaVersion
	}
	if state.ThermalGuardrail == "" {
		state.ThermalGuardrail = core.DefaultThermalGuardrail
	}
	payload, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(stateDir, "state.json.tmp.*")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(payload); err != nil {
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Chmod(StateFilePerm); err != nil {
		return fmt.Errorf("chmod temp state file: %w", err)
	}
	if err := s.applyOwnership(tmpPath); err != nil {
		return fmt.Errorf("chown temp state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("fsync temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}

	if err := os.Rename(tmpPath, s.statePath); err != nil {
		return fmt.Errorf("atomic rename state file: %w", err)
	}
	cleanup = false

	// Best-effort parent directory fsync.
	if dirFile, err := os.Open(stateDir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}

	return nil
}

func (s *FileStateStore) applyOwnership(path string) error {
	if s.ownerUID < 0 || s.ownerGID < 0 || s.chownFn == nil {
		return nil
	}
	return s.chownFn(path, s.ownerUID, s.ownerGID)
}
