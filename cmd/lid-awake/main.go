package main

import (
	"context"
	"os"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
)

func main() {
	app := cli.NewApp()
	os.Exit(app.Run(context.Background(), os.Args[1:]))
}
