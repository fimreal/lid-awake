//go:build darwin && cgo

package main

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework CoreGraphics
#include <stdlib.h>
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
	ctrlMu   sync.RWMutex
	appCtrl  *menubar.Controller
	appCtx   context.Context
)

type darwinGUIEnvChecker struct{}

func (darwinGUIEnvChecker) CheckGUIEnvironment(context.Context) (bool, error) {
	var active C.int
	if C.menubar_check_gui_session(&active) == 0 {
		return false, menubar.ErrNoGUISession
	}
	return active != 0, nil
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

func pushViewModelToAppKit(vm menubar.ViewModel) {
	b, err := json.Marshal(vm)
	if err != nil {
		return
	}
	cs := C.CString(string(b))
	defer C.free(unsafe.Pointer(cs))
	C.menubar_apply_viewmodel_json(cs)
}

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
		fmt.Printf("lid-awake-menubar %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		os.Exit(0)
	}

	lang := cli.CurrentLanguage()
	sessionActive, exitCode := menubar.PreflightGUIEnvironment(
		context.Background(),
		darwinGUIEnvChecker{},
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
		OnUpdate:      pushViewModelToAppKit,
	})

	ctrlMu.Lock()
	appCtrl = ctrl
	appCtx = ctx
	ctrlMu.Unlock()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
		C.menubar_terminate_app()
	}()

	initialJSON, _ := json.Marshal(ctrl.ViewModel())
	ctrl.Start(ctx)

	initCS := C.CString(string(initialJSON))
	C.menubar_run_app(initCS)
	C.free(unsafe.Pointer(initCS))

	cancel()
	ctrl.Stop()
}
