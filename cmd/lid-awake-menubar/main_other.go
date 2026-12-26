//go:build !darwin || !cgo

package main

import (
	"context"
	"fmt"
	"os"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/menubar"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

type unsupportedEnvChecker struct{}

func (unsupportedEnvChecker) CheckGUIEnvironment(context.Context) (bool, error) {
	return false, menubar.ErrNoGUISession
}

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
		fmt.Printf("lid-awake-menubar %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		os.Exit(0)
	}
	_, exitCode := menubar.PreflightGUIEnvironment(
		context.Background(),
		unsupportedEnvChecker{},
		os.Stderr,
		cli.CurrentLanguage(),
	)
	os.Exit(exitCode)
}
