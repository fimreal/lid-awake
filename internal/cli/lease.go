package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

func (a *App) cmdLease(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = io.WriteString(a.Stdout, localizedHelp(CurrentLanguage(), "lease", leaseHelp))
		return ExitOK
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "list":
		return a.cmdLeaseList(ctx, rest)
	case "stop":
		return a.cmdLeaseStop(ctx, rest)
	default:
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：未知 lease 子命令 %q（仅支持 list / stop）。运行 lid-awake lease --help 查看用法。\n", sub)
		return ExitInvalidArg
	}
}

func (a *App) cmdLeaseList(ctx context.Context, args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			_, _ = io.WriteString(a.Stdout, localizedHelp(CurrentLanguage(), "lease", leaseHelp))
			return ExitOK
		case "--json":
			asJSON = true
		default:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：lease list 不支持参数 %q。\n", arg)
			return ExitInvalidArg
		}
	}

	client := ipc.NewClient(a.socketPath())
	res, err := client.LeaseList(ctx)
	if err != nil {
		return a.handleClientError("查询活跃租约失败", err)
	}

	if asJSON {
		out, mErr := FormatLeaseListJSON(res)
		if mErr != nil {
			_, _ = fmt.Fprintf(a.Stderr, "序列化租约 JSON 失败：%v\n", mErr)
			return ExitRuntime
		}
		_, _ = io.WriteString(a.Stdout, out)
		return ExitOK
	}

	_, _ = io.WriteString(a.Stdout, FormatLeaseListText(res))
	return ExitOK
}

func (a *App) cmdLeaseStop(ctx context.Context, args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, localizedHelp(CurrentLanguage(), "lease", leaseHelp))
			return ExitOK
		}
	}

	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		_, _ = fmt.Fprintln(a.Stderr, "参数错误：用法为 lid-awake lease stop <lease_id>。")
		return ExitInvalidArg
	}
	leaseID := args[0]
	if strings.HasPrefix(leaseID, "-") {
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：lease stop 不支持参数 %q。用法：lid-awake lease stop <lease_id>\n", leaseID)
		return ExitInvalidArg
	}

	client := ipc.NewClient(a.socketPath())
	res, err := client.LeaseStop(ctx, leaseID)
	if err != nil {
		if ipc.IsDaemonUnavailable(err) {
			a.printDaemonUnavailable()
			return ExitEnvOrPerm
		}
		var remErr *ipc.RemoteError
		if errors.As(err, &remErr) {
			switch remErr.Code {
			case ipc.ErrCodeInvalidArg:
				_, _ = fmt.Fprintf(a.Stderr, "参数错误：%s\n", remErr.Message)
				return ExitInvalidArg
			case ipc.ErrCodeNotFound:
				_, _ = fmt.Fprintf(a.Stderr, "未找到活跃租约 %s（可能已结束）。运行 lid-awake lease list 查看当前活跃租约。\n", leaseID)
				return ExitRuntime
			case ipc.ErrCodeForbidden:
				_, _ = fmt.Fprintf(a.Stderr, "权限不足：租约 %s 不属于当前用户。如需强制停止，请使用管理员权限运行：sudo lid-awake lease stop %s\n", leaseID, leaseID)
				return ExitEnvOrPerm
			case ipc.ErrCodeUnauthorized:
				_, _ = fmt.Fprintln(a.Stderr, "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。")
				return ExitEnvOrPerm
			}
		}
		_, _ = fmt.Fprintf(a.Stderr, "停止保活租约失败：%v\n", err)
		return ExitRuntime
	}

	if res.Signal != nil && *res.Signal != "" {
		if res.ProcessExited {
			_, _ = fmt.Fprintf(a.Stdout, "已停止保活租约 %s（已向进程 %d 发送 %s，进程已退出）。\n", res.LeaseID, res.PID, *res.Signal)
		} else {
			_, _ = fmt.Fprintf(a.Stdout, "已停止保活租约 %s（已向进程 %d 发送 %s，进程仍在退出中）。\n", res.LeaseID, res.PID, *res.Signal)
		}
	} else {
		_, _ = fmt.Fprintf(a.Stdout, "已停止保活租约 %s（目标进程 %d 已退出，租约已释放）。\n", res.LeaseID, res.PID)
	}

	if res.Awake {
		_, _ = fmt.Fprintln(a.Stdout, "当前仍有生效的持久策略或其他活跃租约，合盖仍保持不睡眠。")
	} else {
		_, _ = fmt.Fprintln(a.Stdout, "当前无其他生效策略或租约，已恢复默认合盖睡眠。")
	}
	return ExitOK
}
