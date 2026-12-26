//go:build darwin && cgo

package main

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework CoreGraphics
#include <stdlib.h>
#include <stdint.h>
#include "appkit_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/menubar"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

func init() {
	// AppKit requires NSApplication/NSStatusBar to run on OS thread 0.
	runtime.LockOSThread()
}

var (
	ctrlMu           sync.RWMutex
	appCtrl          *menubar.Controller
	appCtx           context.Context
	appEnvChecker    menubar.GUIEnvironmentChecker
	postObserverExit int
)

func inspectDarwinSession(context.Context) (menubar.SessionIdentity, error) {
	var hasWS, hasUID, onConsole, inSSH C.int
	var sessionUID C.uint32_t
	C.menubar_inspect_gui_session(&hasWS, &hasUID, &sessionUID, &onConsole, &inSSH)
	return menubar.SessionIdentity{
		ProcessUID:       uint32(os.Getuid()),
		ProcessEUID:      uint32(os.Geteuid()),
		HasWindowServer:  hasWS != 0,
		SessionUIDKnown:  hasUID != 0,
		SessionUID:       uint32(sessionUID),
		SessionOnConsole: onConsole != 0,
		InSSHSession:     inSSH != 0,
	}, nil
}

//export goMenuBarDidRegisterObservers
func goMenuBarDidRegisterObservers() C.int {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctx := appCtx
	checker := appEnvChecker
	ctrlMu.RUnlock()

	if ctrl == nil || checker == nil {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Re-verify non-root identity, session user match, and current console active state
	// AFTER NSWorkspace session observers are registered, BEFORE starting any IPC polling.
	active, exitCode := menubar.PreflightGUIEnvironment(ctx, checker, os.Stderr, cli.CurrentLanguage())
	if exitCode != 0 {
		ctrlMu.Lock()
		postObserverExit = exitCode
		ctrlMu.Unlock()
		return 0
	}
	ctrl.StartWithSessionActive(ctx, active)
	return 1
}

//export goMenuBarLatestViewModelJSON
func goMenuBarLatestViewModelJSON() *C.char {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctrlMu.RUnlock()
	if ctrl == nil {
		return nil
	}
	b, err := json.Marshal(ctrl.ViewModel())
	if err != nil {
		return nil
	}
	return C.CString(string(b))
}

//export goMenuBarOnMenuOpen
func goMenuBarOnMenuOpen() {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctrlMu.RUnlock()
	if ctrl != nil {
		ctrl.OnMenuOpen()
	}
}

//export goMenuBarOnAction
func goMenuBarOnAction(actionType *C.char, arg *C.char) {
	act := C.GoString(actionType)
	val := C.GoString(arg)

	ctrlMu.RLock()
	ctrl := appCtrl
	ctx := appCtx
	ctrlMu.RUnlock()
	if ctrl == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	switch act {
	case "enable_ac":
		ctrl.Enable(ctx, core.OnAC, "")
	case "enable_battery":
		ctrl.Enable(ctx, core.OnBattery, "")
	case "enable_timed":
		ctrl.Enable(ctx, core.OnAC, val)
	case "disable":
		ctrl.Disable(ctx)
	case "stop_lease":
		ctrl.StopLease(ctx, val)
	case "refresh":
		ctrl.RequestImmediateRefresh("manual-refresh")
	}
}

//export goMenuBarOnSystemWake
func goMenuBarOnSystemWake() {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctrlMu.RUnlock()
	if ctrl != nil {
		ctrl.OnSystemWake()
	}
}

//export goMenuBarOnSessionResignActive
func goMenuBarOnSessionResignActive() {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctrlMu.RUnlock()
	if ctrl != nil {
		ctrl.OnSessionResignActive()
	}
}

//export goMenuBarOnSessionBecomeActive
func goMenuBarOnSessionBecomeActive() {
	ctrlMu.RLock()
	ctrl := appCtrl
	ctrlMu.RUnlock()
	if ctrl != nil {
		ctrl.OnSessionBecomeActive()
	}
}

func scheduleAppKitRender(_ menubar.ViewModel) {
	C.menubar_schedule_render()
}

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
		fmt.Printf("lid-awake-menubar %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		os.Exit(0)
	}

	checker := menubar.IdentityChecker{Inspect: inspectDarwinSession}
	lang := cli.CurrentLanguage()
	// Preflight #1: reject headless, root (UID/EUID 0), or mismatched session UID BEFORE AppKit init or any IPC.
	sessionActive, exitCode := menubar.PreflightGUIEnvironment(
		context.Background(),
		checker,
		os.Stderr,
		lang,
	)
	if exitCode != 0 {
		os.Exit(exitCode)
	}

	sock := os.Getenv("LID_AWAKE_SOCKET")
	if sock == "" {
		sock = ipc.DefaultSocketPath
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := menubar.NewUDSClient(sock, menubar.DefaultCallTimeout)
	ctrl := menubar.NewController(menubar.ControllerConfig{
		Client:        client,
		PollInterval:  menubar.DefaultPollInterval,
		CallTimeout:   menubar.DefaultCallTimeout,
		InitialActive: sessionActive,
		LangFn:        cli.CurrentLanguage,
		OnUpdate:      scheduleAppKitRender,
	})

	ctrlMu.Lock()
	appCtrl = ctrl
	appCtx = ctx
	appEnvChecker = checker
	postObserverExit = 0
	ctrlMu.Unlock()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
		C.menubar_terminate_app()
	}()

	initialJSON, _ := json.Marshal(ctrl.ViewModel())
	initCS := C.CString(string(initialJSON))
	// menubar_run_app registers NSWorkspace observers first, then invokes goMenuBarDidRegisterObservers()
	// to re-check active session & start ctrl polling before entering [NSApp run].
	C.menubar_run_app(initCS)
	C.free(unsafe.Pointer(initCS))

	cancel()
	ctrl.Stop()

	ctrlMu.RLock()
	code := postObserverExit
	ctrlMu.RUnlock()
	if code != 0 {
		os.Exit(code)
	}
}
