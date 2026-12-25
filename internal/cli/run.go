package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
)

const (
	internalDetachStage1Cmd  = "__detach-stage1"
	internalDetachWrapperCmd = "__detach-wrapper"

	logsDirPerm = 0o700
	logFilePerm = 0o600
)

type detachHandshake struct {
	OK         bool         `json:"ok"`
	ExitCode   int          `json:"exit_code,omitempty"`
	Error      string       `json:"error,omitempty"`
	LeaseID    string       `json:"lease_id,omitempty"`
	WrapperPID int          `json:"wrapper_pid,omitempty"`
	ChildPID   int          `json:"child_pid,omitempty"`
	LogPath    string       `json:"log_path,omitempty"`
	Awake      bool         `json:"awake,omitempty"`
	Reason     *core.Reason `json:"reason,omitempty"`
}

func parseRunArgs(args []string, m *cliCatalog) (detached bool, policy core.LeasePolicy, showHelp bool, cmdArgs []string, errMsg string) {
	dashDashIdx := -1
	for i, a := range args {
		if a == "--" {
			dashDashIdx = i
			break
		}
	}

	pre := args
	if dashDashIdx >= 0 {
		pre = args[:dashDashIdx]
		cmdArgs = args[dashDashIdx+1:]
	}

	for i := 0; i < len(pre); i++ {
		arg := pre[i]
		switch {
		case arg == "-h" || arg == "--help":
			return false, core.LeasePolicy{}, true, nil, ""
		case arg == "--detach":
			detached = true
		case arg == "--on" || strings.HasPrefix(arg, "--on="):
			var raw string
			if arg == "--on" {
				if i+1 >= len(pre) {
					return false, core.LeasePolicy{}, false, nil, m.ErrRunMissingOn
				}
				i++
				raw = pre[i]
			} else {
				raw = strings.TrimPrefix(arg, "--on=")
			}
			val := core.OnPolicy(raw)
			if !val.Valid() {
				return false, core.LeasePolicy{}, false, nil, fmt.Sprintf(m.ErrRunInvalidOnFmt, raw)
			}
			policy.On = &val
		case arg == "--display-sleep" || strings.HasPrefix(arg, "--display-sleep="):
			var raw string
			if arg == "--display-sleep" {
				if i+1 >= len(pre) {
					return false, core.LeasePolicy{}, false, nil, fmt.Sprintf(m.ErrRunInvalidDisplaySleep, core.DisplaySleepMin, core.DisplaySleepMax)
				}
				i++
				raw = pre[i]
			} else {
				raw = strings.TrimPrefix(arg, "--display-sleep=")
			}
			mins, err := strconv.Atoi(raw)
			if err != nil || !core.ValidateDisplaySleep(mins) {
				return false, core.LeasePolicy{}, false, nil, fmt.Sprintf(m.ErrRunInvalidDisplaySleep, core.DisplaySleepMin, core.DisplaySleepMax)
			}
			policy.DisplaySleep = &mins
		case arg == "--lock-on-lid-close" || strings.HasPrefix(arg, "--lock-on-lid-close="):
			var raw string
			if arg == "--lock-on-lid-close" {
				if i+1 >= len(pre) {
					return false, core.LeasePolicy{}, false, nil, m.ErrRunInvalidLock
				}
				i++
				raw = pre[i]
			} else {
				raw = strings.TrimPrefix(arg, "--lock-on-lid-close=")
			}
			switch raw {
			case "on":
				v := true
				policy.LockOnLidClose = &v
			case "off":
				v := false
				policy.LockOnLidClose = &v
			default:
				return false, core.LeasePolicy{}, false, nil, m.ErrRunInvalidLock
			}
		case arg == "--for" || strings.HasPrefix(arg, "--for="):
			return false, core.LeasePolicy{}, false, nil, m.ErrRunNoFor
		case arg == "--min-battery" || strings.HasPrefix(arg, "--min-battery="):
			return false, core.LeasePolicy{}, false, nil, m.ErrRunNoMinBattery
		case arg == "--thermal-guardrail" || strings.HasPrefix(arg, "--thermal-guardrail="):
			return false, core.LeasePolicy{}, false, nil, m.ErrRunNoThermalGuardrail
		case arg == "--duration" || strings.HasPrefix(arg, "--duration="):
			return false, core.LeasePolicy{}, false, nil, m.ErrRunNoDuration
		case arg == "--on-battery" || strings.HasPrefix(arg, "--on-battery=") || arg == "--allow-battery" || strings.HasPrefix(arg, "--allow-battery="):
			return false, core.LeasePolicy{}, false, nil, m.ErrRunNoOnBatteryAlias
		case strings.HasPrefix(arg, "-"):
			return false, core.LeasePolicy{}, false, nil, fmt.Sprintf(m.ErrRunUnsupportedArgFmt, arg)
		default:
			return false, core.LeasePolicy{}, false, nil, m.ErrRunMissingDashDash
		}
	}

	if dashDashIdx < 0 || len(cmdArgs) == 0 {
		return false, core.LeasePolicy{}, false, nil, m.ErrRunMissingCmd
	}
	return detached, policy, false, cmdArgs, ""
}

func formatCommandSummary(cmdArgs []string) string {
	parts := make([]string, len(cmdArgs))
	for i, a := range cmdArgs {
		if strings.ContainsAny(a, " \t\n\"'") {
			parts[i] = fmt.Sprintf("%q", a)
		} else {
			parts[i] = a
		}
	}
	return strings.Join(parts, " ")
}

func (a *App) cmdRun(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	detached, policy, showHelp, cmdArgs, errMsg := parseRunArgs(args, m)
	if showHelp {
		txt, _ := CommandHelpFor(lang, "run")
		_, _ = io.WriteString(a.Stdout, txt)
		return ExitOK
	}
	if errMsg != "" {
		_, _ = fmt.Fprintln(a.Stderr, errMsg)
		return ExitInvalidArg
	}

	if detached {
		return a.runDetached(ctx, policy, cmdArgs)
	}
	return a.runForeground(ctx, policy, cmdArgs)
}

func (a *App) runForeground(ctx context.Context, policy core.LeasePolicy, cmdArgs []string) int {
	m := currentCatalog()
	client := ipc.NewClient(a.socketPath())
	cmdSummary := formatCommandSummary(cmdArgs)

	var policyPtr *core.LeasePolicy
	if policy.HasOverrides() {
		cp := policy.Clone()
		policyPtr = &cp
	}

	lease, err := client.OpenLease(ctx, ipc.AcquireLeaseRequest{
		PID:      os.Getpid(),
		Command:  cmdSummary,
		Detached: false,
		Policy:   policyPtr,
	})
	if err != nil {
		return a.handleClientError(m.ErrRunAcquireLeasePrefix, err)
	}
	defer lease.Close()

	a.warnIfGuardrailPaused(lease.Result)

	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdin = a.Stdin
	cmd.Stdout = a.Stdout
	cmd.Stderr = a.Stderr

	if err := cmd.Start(); err != nil {
		// Release lease before exiting with code 1 (spec section 3.3.4).
		_ = lease.Close()
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunStartCmdFmt, cmdArgs[0], err)
		return ExitRuntime
	}

	childPID := cmd.Process.Pid
	_ = lease.Update(&childPID, nil)

	// Trap SIGINT and SIGTERM and forward to child.
	// IMPORTANT (spec section 3.3.4): Do NOT trap or ignore SIGHUP in foreground mode,
	// so SSH logout / terminal close terminates this CLI, closes UDS (EOF), and releases lease.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	doneCh := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-doneCh:
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	close(doneCh)
	signal.Stop(sigCh)
	_ = lease.Close()

	return waitErrToExitCode(waitErr)
}

func (a *App) runDetached(ctx context.Context, policy core.LeasePolicy, cmdArgs []string) int {
	m := currentCatalog()
	client := ipc.NewClient(a.socketPath())
	if _, err := client.Ping(ctx); err != nil {
		return a.handleClientError(m.ErrRunConnectDaemonPrefix, err)
	}

	exe, err := a.executablePath()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunLocateExeFmt, err)
		return ExitRuntime
	}

	logDir, err := a.resolveLogDir()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunResolveLogDirFmt, err)
		return ExitRuntime
	}

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunCreatePipeFmt, err)
		return ExitRuntime
	}
	defer pipeR.Close()

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		_ = pipeW.Close()
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunOpenDevNullFmt, os.DevNull, err)
		return ExitRuntime
	}
	defer devNull.Close()

	// Stage 1 of double-fork + setsid:
	// Spawn self with Setsid=true; stage 1 immediately spawns stage 2 (wrapper) and exits,
	// so stage 2 is detached from the controlling terminal and cannot reacquire one.
	stage1Args := []string{
		internalDetachStage1Cmd,
		"--socket", a.socketPath(),
		"--log-dir", logDir,
	}
	if policy.On != nil {
		stage1Args = append(stage1Args, "--on", string(*policy.On))
	}
	if policy.DisplaySleep != nil {
		stage1Args = append(stage1Args, "--display-sleep", strconv.Itoa(*policy.DisplaySleep))
	}
	if policy.LockOnLidClose != nil {
		val := "off"
		if *policy.LockOnLidClose {
			val = "on"
		}
		stage1Args = append(stage1Args, "--lock-on-lid-close", val)
	}
	stage1Args = append(stage1Args, "--")
	stage1Args = append(stage1Args, cmdArgs...)

	stage1 := exec.Command(exe, stage1Args...)
	stage1.Stdin = devNull
	stage1.Stdout = devNull
	stage1.Stderr = devNull
	stage1.ExtraFiles = []*os.File{pipeW} // fd 3 in child
	stage1.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := stage1.Start(); err != nil {
		_ = pipeW.Close()
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunStartStage1Fmt, err)
		return ExitRuntime
	}
	// Close parent's write end so pipeR observes EOF if stage1/stage2 die early.
	_ = pipeW.Close()

	// Reap stage 1 (exits immediately after spawning stage 2).
	_ = stage1.Wait()

	// Read startup handshake JSON from stage 2.
	data, err := io.ReadAll(pipeR)
	if err != nil || len(data) == 0 {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunNoHandshakeFmt, err)
		return ExitRuntime
	}

	var hs detachHandshake
	if err := json.Unmarshal(data, &hs); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrRunParseHandshakeFmt, err)
		return ExitRuntime
	}

	if !hs.OK {
		if hs.Error != "" {
			_, _ = fmt.Fprintln(a.Stderr, hs.Error)
		} else {
			_, _ = fmt.Fprintln(a.Stderr, m.ErrRunDetachFailedGeneric)
		}
		if hs.ExitCode != 0 {
			return hs.ExitCode
		}
		return ExitRuntime
	}

	a.warnIfGuardrailPaused(core.LeaseAcquireResult{
		LeaseID: hs.LeaseID,
		Awake:   hs.Awake,
		Reason:  hs.Reason,
	})

	_, _ = io.WriteString(a.Stdout, m.MsgDetachStartedHeader)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachLeaseIDFmt, hs.LeaseID)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachWrapperPIDFmt, hs.WrapperPID)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachChildPIDFmt, hs.ChildPID)
	if overrides := FormatLeasePolicyOverrides(policy); overrides != "" {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachOverridesFmt, overrides)
	}
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachLogPathFmt, hs.LogPath)
	_, _ = io.WriteString(a.Stdout, m.MsgDetachViewLeases)
	_, _ = io.WriteString(a.Stdout, m.MsgDetachViewStatus)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachViewLogFmt, hs.LogPath)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgDetachStopTaskFmt, hs.LeaseID)
	return ExitOK
}

// cmdDetachStage1 is the intermediate session leader of the double-fork + setsid sequence.
// It spawns the non-session-leader wrapper and exits immediately.
func (a *App) cmdDetachStage1(args []string) int {
	m := currentCatalog()
	signal.Ignore(syscall.SIGHUP)
	pipeW := os.NewFile(3, "handshake")
	if pipeW == nil {
		return ExitRuntime
	}
	defer pipeW.Close()

	exe, err := a.executablePath()
	if err != nil {
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachLocateExeFmt, err)})
		return ExitRuntime
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachOpenDevNullFmt, err)})
		return ExitRuntime
	}
	defer devNull.Close()

	wrapperArgs := append([]string{internalDetachWrapperCmd}, args...)
	wrapper := exec.Command(exe, wrapperArgs...)
	wrapper.Stdin = devNull
	wrapper.Stdout = devNull
	wrapper.Stderr = devNull
	wrapper.ExtraFiles = []*os.File{pipeW} // inherited as fd 3

	if err := wrapper.Start(); err != nil {
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachStartWrapperFmt, err)})
		return ExitRuntime
	}
	// Release without waiting: stage 1 exits immediately so wrapper is reparented to PID 1.
	_ = wrapper.Process.Release()
	return ExitOK
}

// cmdDetachWrapper runs detached from any controlling terminal, ignores SIGHUP,
// holds the UDS lease, manages the unprivileged child process, and streams output to the log file.
func (a *App) cmdDetachWrapper(ctx context.Context, args []string) int {
	m := currentCatalog()
	signal.Ignore(syscall.SIGHUP)
	// Ensure the handshake pipe fd (3) is never inherited by the spawned child command.
	syscall.CloseOnExec(3)

	pipeW := os.NewFile(3, "handshake")
	if pipeW == nil {
		return ExitRuntime
	}
	handshakeClosed := false
	finishHandshake := func(hs detachHandshake) {
		if !handshakeClosed {
			writeHandshake(pipeW, hs)
			_ = pipeW.Close()
			handshakeClosed = true
		}
	}

	socketPath, logDir, policy, cmdArgs, err := parseInternalDetachArgs(args)
	if err != nil {
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitInvalidArg, Error: err.Error()})
		return ExitInvalidArg
	}

	client := ipc.NewClient(socketPath)
	cmdSummary := formatCommandSummary(cmdArgs)

	var policyPtr *core.LeasePolicy
	if policy.HasOverrides() {
		cp := policy.Clone()
		policyPtr = &cp
	}

	lease, err := client.OpenLease(ctx, ipc.AcquireLeaseRequest{
		PID:      os.Getpid(),
		Command:  cmdSummary,
		Detached: true,
		Policy:   policyPtr,
	})
	if err != nil {
		code := ExitRuntime
		msg := fmt.Sprintf(m.ErrDetachAcquireLeaseFmt, err)
		var remErr *ipc.RemoteError
		if ipc.IsDaemonUnavailable(err) {
			code = ExitEnvOrPerm
			msg = fmt.Sprintf(m.ErrDetachDaemonUnavailFmt, socketPath)
		} else if errors.As(err, &remErr) {
			switch remErr.Code {
			case ipc.ErrCodeInvalidArg:
				code = ExitInvalidArg
				msg = fmt.Sprintf(m.ErrDetachInvalidArgFmt, remErr.Message)
			case ipc.ErrCodeUnauthorized:
				code = ExitEnvOrPerm
				msg = m.ErrUnauthorized
			}
		}
		finishHandshake(detachHandshake{OK: false, ExitCode: code, Error: msg})
		return code
	}
	defer lease.Close()

	// Prepare log directory (0700) and log file (0600).
	if err := os.MkdirAll(logDir, logsDirPerm); err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachCreateLogDirFmt, logDir, err)})
		return ExitRuntime
	}
	_ = os.Chmod(logDir, logsDirPerm)

	logPath := filepath.Join(logDir, fmt.Sprintf("run-%s.log", lease.Result.LeaseID))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, logFilePerm)
	if err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachCreateLogFileFmt, logPath, err)})
		return ExitRuntime
	}
	_ = logFile.Chmod(logFilePerm)
	defer logFile.Close()

	// Use a pipe so line 1 of logFile is deterministically the metadata header with child_pid.
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachCreateLogPipeFmt, err)})
		return ExitRuntime
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf(m.ErrDetachOpenDevNullFmt, err)})
		return ExitRuntime
	}

	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdin = devNull
	cmd.Stdout = outW
	cmd.Stderr = outW

	startedAt := time.Now().UTC()
	if err := cmd.Start(); err != nil {
		_ = devNull.Close()
		_ = outR.Close()
		_ = outW.Close()
		_ = logFile.Close()
		_ = os.Remove(logPath)
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: strings.TrimSpace(fmt.Sprintf(m.ErrRunStartCmdFmt, cmdArgs[0], err))})
		return ExitRuntime
	}
	_ = devNull.Close()
	_ = outW.Close()

	wrapperPID := os.Getpid()
	childPID := cmd.Process.Pid

	// Write line 1 metadata header (spec section 3.3.4).
	policyMeta := ""
	if overrides := FormatLeasePolicyOverrides(policy); overrides != "" {
		policyMeta = fmt.Sprintf(" policy=%q", overrides)
	}
	header := fmt.Sprintf("lease_id=%s wrapper_pid=%d child_pid=%d started_at=%s%s command=%s\n",
		lease.Result.LeaseID, wrapperPID, childPID, startedAt.Format(time.RFC3339), policyMeta, cmdSummary)
	_, _ = io.WriteString(logFile, header)

	// Drain child stdout/stderr into logFile.
	copyDone := make(chan struct{})
	go func() {
		defer close(copyDone)
		_, _ = io.Copy(logFile, outR)
		_ = outR.Close()
	}()

	// Report child_pid and log_path to daemon via update_lease.
	_ = lease.Update(&childPID, &logPath)

	// Notify foreground CLI that background task is up and running.
	finishHandshake(detachHandshake{
		OK:         true,
		LeaseID:    lease.Result.LeaseID,
		WrapperPID: wrapperPID,
		ChildPID:   childPID,
		LogPath:    logPath,
		Awake:      lease.Result.Awake,
		Reason:     lease.Result.Reason,
	})

	// Forward SIGTERM/SIGINT (e.g. `kill <wrapper_pid>`) to child process.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	doneCh := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-doneCh:
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	close(doneCh)
	signal.Stop(sigCh)
	<-copyDone
	_ = logFile.Sync()
	_ = lease.Close()

	return waitErrToExitCode(waitErr)
}

func parseInternalDetachArgs(args []string) (socketPath, logDir string, policy core.LeasePolicy, cmdArgs []string, err error) {
	i := 0
	for i < len(args) {
		switch args[i] {
		case "--socket":
			if i+1 >= len(args) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing --socket value")
			}
			socketPath = args[i+1]
			i += 2
		case "--log-dir":
			if i+1 >= len(args) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing --log-dir value")
			}
			logDir = args[i+1]
			i += 2
		case "--on":
			if i+1 >= len(args) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing --on value")
			}
			v := core.OnPolicy(args[i+1])
			if !v.Valid() {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("invalid --on value %q", args[i+1])
			}
			policy.On = &v
			i += 2
		case "--display-sleep":
			if i+1 >= len(args) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing --display-sleep value")
			}
			mins, convErr := strconv.Atoi(args[i+1])
			if convErr != nil || !core.ValidateDisplaySleep(mins) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("invalid --display-sleep value %q", args[i+1])
			}
			policy.DisplaySleep = &mins
			i += 2
		case "--lock-on-lid-close":
			if i+1 >= len(args) {
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing --lock-on-lid-close value")
			}
			switch args[i+1] {
			case "on":
				v := true
				policy.LockOnLidClose = &v
			case "off":
				v := false
				policy.LockOnLidClose = &v
			default:
				return "", "", core.LeasePolicy{}, nil, fmt.Errorf("invalid --lock-on-lid-close value %q", args[i+1])
			}
			i += 2
		case "--":
			cmdArgs = args[i+1:]
			i = len(args)
		default:
			return "", "", core.LeasePolicy{}, nil, fmt.Errorf("unexpected internal detach arg %q", args[i])
		}
	}
	if len(cmdArgs) == 0 {
		return "", "", core.LeasePolicy{}, nil, fmt.Errorf("missing command for detach wrapper")
	}
	if socketPath == "" {
		socketPath = ipc.DefaultSocketPath
	}
	return socketPath, logDir, policy, cmdArgs, nil
}

func writeHandshake(w io.Writer, hs detachHandshake) {
	b, _ := json.Marshal(hs)
	_, _ = w.Write(b)
}

func (a *App) resolveLogDir() (string, error) {
	if a.LogDir != "" {
		return a.LogDir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, store.StateDirName, "logs"), nil
}

func (a *App) executablePath() (string, error) {
	if a.Executable != "" {
		return a.Executable, nil
	}
	return os.Executable()
}

func (a *App) warnIfGuardrailPaused(res core.LeaseAcquireResult) {
	if res.Awake || res.Reason == nil {
		return
	}
	m := currentCatalog()
	switch *res.Reason {
	case core.ReasonThermal:
		_, _ = fmt.Fprintln(a.Stderr, m.WarnLeaseThermalLocked)
	case core.ReasonOnBattery:
		_, _ = fmt.Fprintln(a.Stderr, m.WarnLeaseOnBattery)
	case core.ReasonLowBattery:
		_, _ = fmt.Fprintln(a.Stderr, m.WarnLeaseLowBattery)
	}
}

func waitErrToExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ws.ExitStatus()
		}
		return exitErr.ExitCode()
	}
	return ExitRuntime
}
