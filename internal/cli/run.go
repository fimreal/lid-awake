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

func parseRunArgs(args []string) (detached bool, policy core.LeasePolicy, showHelp bool, cmdArgs []string, errMsg string) {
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
					return false, core.LeasePolicy{}, false, nil, "参数错误：--on 缺少参数值（可选值：ac | battery）。"
				}
				i++
				raw = pre[i]
			} else {
				raw = strings.TrimPrefix(arg, "--on=")
			}
			val := core.OnPolicy(raw)
			if !val.Valid() {
				return false, core.LeasePolicy{}, false, nil, fmt.Sprintf("参数错误：--on 仅支持 ac 或 battery，收到 %q。", raw)
			}
			policy.On = &val
		case arg == "--display-sleep" || strings.HasPrefix(arg, "--display-sleep="):
			var raw string
			if arg == "--display-sleep" {
				if i+1 >= len(pre) {
					return false, core.LeasePolicy{}, false, nil, fmt.Sprintf("参数错误：display-sleep 必须为 %d..%d 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake run --display-sleep 0 -- <cmd>", core.DisplaySleepMin, core.DisplaySleepMax)
				}
				i++
				raw = pre[i]
			} else {
				raw = strings.TrimPrefix(arg, "--display-sleep=")
			}
			mins, err := strconv.Atoi(raw)
			if err != nil || !core.ValidateDisplaySleep(mins) {
				return false, core.LeasePolicy{}, false, nil, fmt.Sprintf("参数错误：display-sleep 必须为 %d..%d 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake run --display-sleep 0 -- <cmd>", core.DisplaySleepMin, core.DisplaySleepMax)
			}
			policy.DisplaySleep = &mins
		case arg == "--lock-on-lid-close" || strings.HasPrefix(arg, "--lock-on-lid-close="):
			var raw string
			if arg == "--lock-on-lid-close" {
				if i+1 >= len(pre) {
					return false, core.LeasePolicy{}, false, nil, "参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake run --lock-on-lid-close off -- <cmd>"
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
				return false, core.LeasePolicy{}, false, nil, "参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake run --lock-on-lid-close off -- <cmd>"
			}
		case arg == "--for" || strings.HasPrefix(arg, "--for="):
			return false, core.LeasePolicy{}, false, nil, "参数错误：run 不支持 --for 参数。定时保活请使用：lid-awake enable --for <duration>"
		case arg == "--min-battery" || strings.HasPrefix(arg, "--min-battery="):
			return false, core.LeasePolicy{}, false, nil, "参数错误：run 不支持 --min-battery（低电量护栏全局生效）。请使用：lid-awake config set min-battery <pct>"
		case arg == "--duration" || strings.HasPrefix(arg, "--duration="):
			return false, core.LeasePolicy{}, false, nil, "参数错误：不支持 --duration；定时保活请使用：lid-awake enable --for <duration>"
		case arg == "--on-battery" || strings.HasPrefix(arg, "--on-battery=") || arg == "--allow-battery" || strings.HasPrefix(arg, "--allow-battery="):
			return false, core.LeasePolicy{}, false, nil, "参数错误：不支持该参数，请使用 --on battery。"
		case strings.HasPrefix(arg, "-"):
			return false, core.LeasePolicy{}, false, nil, fmt.Sprintf("参数错误：run 不支持参数 %q。运行 lid-awake run --help 查看用法。", arg)
		default:
			return false, core.LeasePolicy{}, false, nil, "参数错误：run 必须使用 -- 分隔待执行命令，例如：lid-awake run -- <cmd> [args...]"
		}
	}

	if dashDashIdx < 0 || len(cmdArgs) == 0 {
		return false, core.LeasePolicy{}, false, nil, "参数错误：缺少待执行命令。用法：lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]"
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
	detached, policy, showHelp, cmdArgs, errMsg := parseRunArgs(args)
	if showHelp {
		_, _ = io.WriteString(a.Stdout, runHelp)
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
		return a.handleClientError("申请保活租约失败", err)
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
		_, _ = fmt.Fprintf(a.Stderr, "启动命令失败（%s）：%v\n", cmdArgs[0], err)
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
	client := ipc.NewClient(a.socketPath())
	if _, err := client.Ping(ctx); err != nil {
		return a.handleClientError("连接后台服务失败", err)
	}

	exe, err := a.executablePath()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "无法定位 lid-awake 可执行文件：%v\n", err)
		return ExitRuntime
	}

	logDir, err := a.resolveLogDir()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "无法解析日志目录：%v\n", err)
		return ExitRuntime
	}

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "创建启动通信管道失败：%v\n", err)
		return ExitRuntime
	}
	defer pipeR.Close()

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		_ = pipeW.Close()
		_, _ = fmt.Fprintf(a.Stderr, "打开 %s 失败：%v\n", os.DevNull, err)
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
		_, _ = fmt.Fprintf(a.Stderr, "启动后台脱离进程失败：%v\n", err)
		return ExitRuntime
	}
	// Close parent's write end so pipeR observes EOF if stage1/stage2 die early.
	_ = pipeW.Close()

	// Reap stage 1 (exits immediately after spawning stage 2).
	_ = stage1.Wait()

	// Read startup handshake JSON from stage 2.
	data, err := io.ReadAll(pipeR)
	if err != nil || len(data) == 0 {
		_, _ = fmt.Fprintf(a.Stderr, "后台任务启动失败：未收到启动确认（%v）\n", err)
		return ExitRuntime
	}

	var hs detachHandshake
	if err := json.Unmarshal(data, &hs); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "后台任务启动确认解析失败：%v\n", err)
		return ExitRuntime
	}

	if !hs.OK {
		if hs.Error != "" {
			_, _ = fmt.Fprintln(a.Stderr, hs.Error)
		} else {
			_, _ = fmt.Fprintln(a.Stderr, "后台任务启动失败")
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

	_, _ = fmt.Fprintf(a.Stdout, "已在后台启动保活任务\n")
	_, _ = fmt.Fprintf(a.Stdout, "  lease_id:    %s\n", hs.LeaseID)
	_, _ = fmt.Fprintf(a.Stdout, "  wrapper PID: %d\n", hs.WrapperPID)
	_, _ = fmt.Fprintf(a.Stdout, "  子进程 PID:  %d\n", hs.ChildPID)
	if overrides := FormatLeasePolicyOverrides(policy); overrides != "" {
		_, _ = fmt.Fprintf(a.Stdout, "  策略覆盖:    %s\n", overrides)
	}
	_, _ = fmt.Fprintf(a.Stdout, "  日志路径:    %s\n", hs.LogPath)
	_, _ = fmt.Fprintf(a.Stdout, "  查看租约:    lid-awake lease list\n")
	_, _ = fmt.Fprintf(a.Stdout, "  查看状态:    lid-awake status\n")
	_, _ = fmt.Fprintf(a.Stdout, "  查看日志:    tail -f %s\n", hs.LogPath)
	_, _ = fmt.Fprintf(a.Stdout, "  停止任务:    lid-awake lease stop %s\n", hs.LeaseID)
	return ExitOK
}

// cmdDetachStage1 is the intermediate session leader of the double-fork + setsid sequence.
// It spawns the non-session-leader wrapper and exits immediately.
func (a *App) cmdDetachStage1(args []string) int {
	signal.Ignore(syscall.SIGHUP)
	pipeW := os.NewFile(3, "handshake")
	if pipeW == nil {
		return ExitRuntime
	}
	defer pipeW.Close()

	exe, err := a.executablePath()
	if err != nil {
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("定位可执行文件失败：%v", err)})
		return ExitRuntime
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("打开 /dev/null 失败：%v", err)})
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
		writeHandshake(pipeW, detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("启动后台 wrapper 失败：%v", err)})
		return ExitRuntime
	}
	// Release without waiting: stage 1 exits immediately so wrapper is reparented to PID 1.
	_ = wrapper.Process.Release()
	return ExitOK
}

// cmdDetachWrapper runs detached from any controlling terminal, ignores SIGHUP,
// holds the UDS lease, manages the unprivileged child process, and streams output to the log file.
func (a *App) cmdDetachWrapper(ctx context.Context, args []string) int {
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
		msg := fmt.Sprintf("申请保活租约失败：%v", err)
		var remErr *ipc.RemoteError
		if ipc.IsDaemonUnavailable(err) {
			code = ExitEnvOrPerm
			msg = fmt.Sprintf("后台服务未运行（无法连接 %s）。请先运行：sudo lid-awake install", socketPath)
		} else if errors.As(err, &remErr) {
			switch remErr.Code {
			case ipc.ErrCodeInvalidArg:
				code = ExitInvalidArg
				msg = fmt.Sprintf("参数错误：%s", remErr.Message)
			case ipc.ErrCodeUnauthorized:
				code = ExitEnvOrPerm
				msg = "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。"
			}
		}
		finishHandshake(detachHandshake{OK: false, ExitCode: code, Error: msg})
		return code
	}
	defer lease.Close()

	// Prepare log directory (0700) and log file (0600).
	if err := os.MkdirAll(logDir, logsDirPerm); err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("创建日志目录 %s 失败：%v", logDir, err)})
		return ExitRuntime
	}
	_ = os.Chmod(logDir, logsDirPerm)

	logPath := filepath.Join(logDir, fmt.Sprintf("run-%s.log", lease.Result.LeaseID))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, logFilePerm)
	if err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("创建日志文件 %s 失败：%v", logPath, err)})
		return ExitRuntime
	}
	_ = logFile.Chmod(logFilePerm)
	defer logFile.Close()

	// Use a pipe so line 1 of logFile is deterministically the metadata header with child_pid.
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("创建日志管道失败：%v", err)})
		return ExitRuntime
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = lease.Close()
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("打开 /dev/null 失败：%v", err)})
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
		finishHandshake(detachHandshake{OK: false, ExitCode: ExitRuntime, Error: fmt.Sprintf("启动命令失败（%s）：%v", cmdArgs[0], err)})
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
	switch *res.Reason {
	case core.ReasonThermal:
		_, _ = fmt.Fprintln(a.Stderr, "警告：已登记保活租约，但当前已触发温度护栏并锁定关闭（thermal），暂未阻止睡眠；请待设备降温后运行 lid-awake enable 解除。")
	case core.ReasonOnBattery:
		_, _ = fmt.Fprintln(a.Stderr, "警告：已登记保活租约，但当前电池供电且策略为「仅接电源」（on-battery），暂未阻止睡眠；接通电源后自动生效。")
	case core.ReasonLowBattery:
		_, _ = fmt.Fprintln(a.Stderr, "警告：已登记保活租约，但当前电量低于阈值（low-battery），暂未阻止睡眠；充回恢复阈值后自动生效。")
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
