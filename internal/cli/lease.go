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
	lang := CurrentLanguage()
	m := catalogFor(lang)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		txt, _ := CommandHelpFor(lang, "lease")
		_, _ = io.WriteString(a.Stdout, txt)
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
		_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseUnknownSubcmdFmt, sub)
		return ExitInvalidArg
	}
}

func (a *App) cmdLeaseList(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			txt, _ := CommandHelpFor(lang, "lease")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		case "--json":
			asJSON = true
		default:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseListUnsupportedArg, arg)
			return ExitInvalidArg
		}
	}

	client := ipc.NewClient(a.socketPath())
	res, err := client.LeaseList(ctx)
	if err != nil {
		return a.handleClientError(m.ErrLeaseListFailedPrefix, err)
	}

	if asJSON {
		out, mErr := FormatLeaseListJSON(res)
		if mErr != nil {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseListMarshalJSONFmt, mErr)
			return ExitRuntime
		}
		_, _ = io.WriteString(a.Stdout, out)
		return ExitOK
	}

	_, _ = io.WriteString(a.Stdout, FormatLeaseListTextFor(res, lang))
	return ExitOK
}

func (a *App) cmdLeaseStop(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "lease")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
	}

	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		_, _ = fmt.Fprintln(a.Stderr, m.ErrLeaseStopUsage)
		return ExitInvalidArg
	}
	leaseID := args[0]
	if strings.HasPrefix(leaseID, "-") {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseStopUnsupportedArg, leaseID)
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
				_, _ = fmt.Fprintf(a.Stderr, m.ErrInvalidArgFmt, remErr.Message)
				return ExitInvalidArg
			case ipc.ErrCodeNotFound:
				_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseStopNotFoundFmt, leaseID)
				return ExitRuntime
			case ipc.ErrCodeForbidden:
				_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseStopForbiddenFmt, leaseID, leaseID)
				return ExitEnvOrPerm
			case ipc.ErrCodeUnauthorized:
				_, _ = fmt.Fprintln(a.Stderr, m.ErrUnauthorized)
				return ExitEnvOrPerm
			}
		}
		_, _ = fmt.Fprintf(a.Stderr, m.ErrLeaseStopFailedFmt, err)
		return ExitRuntime
	}

	if res.Signal != nil && *res.Signal != "" {
		if res.ProcessExited {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgLeaseStoppedExitedFmt, res.LeaseID, res.PID, *res.Signal)
		} else {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgLeaseStoppedExitingFmt, res.LeaseID, res.PID, *res.Signal)
		}
	} else {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgLeaseStoppedAlreadyFmt, res.LeaseID, res.PID)
	}

	if res.Awake {
		_, _ = fmt.Fprintln(a.Stdout, m.MsgLeaseStopStillAwake)
	} else {
		_, _ = fmt.Fprintln(a.Stdout, m.MsgLeaseStopRestoredSleep)
	}
	return ExitOK
}
