package menubar

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
)

func TestValidateStartupIdentityRejectsRootMismatchAndHeadless(t *testing.T) {
	cases := []struct {
		name           string
		id             SessionIdentity
		wantErr        error
		wantActive     bool
		wantExitCode   int
	}{
		{
			name: "no WindowServer rejected",
			id: SessionIdentity{
				ProcessUID:      501,
				ProcessEUID:     501,
				HasWindowServer: false,
			},
			wantErr:      ErrNoGUISession,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "SSH without console rejected",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       501,
				SessionOnConsole: false,
				InSSHSession:     true,
			},
			wantErr:      ErrNoGUISession,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "root EUID rejected even on valid console",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      0,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       501,
				SessionOnConsole: true,
			},
			wantErr:      ErrRootNotAllowed,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "root UID and EUID rejected",
			id: SessionIdentity{
				ProcessUID:       0,
				ProcessEUID:      0,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       0,
				SessionOnConsole: true,
			},
			wantErr:      ErrRootNotAllowed,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "process UID mismatches console session user",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       502,
				SessionOnConsole: true,
			},
			wantErr:      ErrSessionUserMismatch,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "unknown session UID rejected",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  false,
				SessionOnConsole: true,
			},
			wantErr:      ErrSessionUserMismatch,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "root console session UID rejected",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       0,
				SessionOnConsole: true,
			},
			wantErr:      ErrSessionUserMismatch,
			wantExitCode: ExitEnvUnsupported,
		},
		{
			name: "valid non-root user on inactive console starts paused with zero IPC",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       501,
				SessionOnConsole: false,
			},
			wantErr:      nil,
			wantActive:   false,
			wantExitCode: 0,
		},
		{
			name: "valid non-root user on active console",
			id: SessionIdentity{
				ProcessUID:       501,
				ProcessEUID:      501,
				HasWindowServer:  true,
				SessionUIDKnown:  true,
				SessionUID:       501,
				SessionOnConsole: true,
			},
			wantErr:      nil,
			wantActive:   true,
			wantExitCode: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			active, err := ValidateStartupIdentity(tc.id)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateStartupIdentity err = %v, want %v", err, tc.wantErr)
			}
			if active != tc.wantActive {
				t.Fatalf("ValidateStartupIdentity active = %v, want %v", active, tc.wantActive)
			}

			client := &mockMenuClient{}
			var stderr bytes.Buffer
			checker := IdentityChecker{
				Inspect: func(context.Context) (SessionIdentity, error) { return tc.id, nil },
			}
			preflightActive, exitCode := PreflightGUIEnvironment(
				context.Background(),
				checker,
				&stderr,
				cli.LanguageSimplifiedChinese,
			)
			if exitCode != tc.wantExitCode {
				t.Fatalf("PreflightGUIEnvironment exitCode = %d, want %d", exitCode, tc.wantExitCode)
			}
			if tc.wantExitCode != 0 {
				if stderr.Len() == 0 {
					t.Fatalf("expected localized error on stderr for %s", tc.name)
				}
				if client.statusCalls.Load() != 0 {
					t.Fatalf("rejected startup must make 0 IPC calls, got %d", client.statusCalls.Load())
				}
				return
			}

			// Verify StartWithSessionActive(ctx, false) also performs 0 IPC calls while session is inactive.
			if !preflightActive {
				clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))
				ctrl := NewController(ControllerConfig{
					Client:        client,
					Clock:         clk,
					PollInterval:  3 * time.Second,
					InitialActive: true, // intentionally true before observer re-check flips to false
				})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				ctrl.StartWithSessionActive(ctx, preflightActive)
				defer ctrl.Stop()

				clk.Advance(10 * time.Second)
				time.Sleep(30 * time.Millisecond)
				if got := client.statusCalls.Load(); got != 0 {
					t.Fatalf("inactive console after observer registration must issue 0 IPC calls, got %d", got)
				}
			}
		})
	}
}

func TestStartupErrorMessagesAllLanguages(t *testing.T) {
	errs := []error{ErrNoGUISession, ErrRootNotAllowed, ErrSessionUserMismatch}
	for _, lang := range cli.SupportedLanguages {
		for _, err := range errs {
			msg := StartupErrorMessage(err, lang)
			if msg == "" {
				t.Fatalf("empty startup error message for lang=%s err=%v", lang, err)
			}
		}
	}
}
