package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"novasync/frontend"
	"novasync/internal/app"
	"novasync/internal/config"
	"novasync/internal/engine"
	"novasync/internal/notify"
	"novasync/internal/scheduler"
	"novasync/internal/store"
)

func main() {
	if len(os.Args) > 1 {
		if code, handled := tryRunHeadless(os.Args[1:]); handled {
			os.Exit(code)
		}
	}

	dbPath := config.DefaultDBPath()
	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "NovaSync store init failed: %v\n", err)
		os.Exit(1)
	}

	rcPath, rcErr := config.ResolveRclonePath("")
	if rcErr != nil {
		rcPath = ""
	}
	rbPath, rbErr := config.ResolveRobocopyPath("")
	if rbErr != nil {
		rbPath = ""
	}
	runnerPath, _ := config.ResolveRunnerPath("")

	var rcAdapter *engine.RcloneAdapter
	if rcPath != "" {
		rcAdapter = engine.NewRcloneAdapter(rcPath)
	}
	var rbAdapter *engine.RobocopyAdapter
	if rbPath != "" {
		rbAdapter = engine.NewRobocopyAdapter(rbPath)
	}

	runner := engine.NewRunner(st, rcAdapter, rbAdapter)
	runner.Notifier = notify.NewWindowsNotifier()
	sched := scheduler.NewManager(runnerPath, dbPath)
	svc := app.NewService(st, runner, sched, dbPath, rcPath, rbPath)

	err = wails.Run(&options.App{
		Title:     "NovaSync",
		Width:     1360,
		Height:    840,
		MinWidth:  960,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: frontend.Assets,
		},
		BackgroundColour: &options.RGBA{R: 11, G: 15, B: 25, A: 1},
		OnStartup:        svc.Startup,
		OnShutdown:       svc.Shutdown,
		Bind: []any{
			svc,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "NovaSync launch failed: %v\n", err)
		os.Exit(1)
	}
}

// tryRunHeadless handles `novasync.exe [--db path] [--rclone path] run --job <id|name> [--dry-run] [--trigger scheduled]`
// inside the GUI-subsystem binary so Windows Task Scheduler never flashes a console window.
func tryRunHeadless(args []string) (int, bool) {
	globalFS := flag.NewFlagSet("novasync-headless", flag.ContinueOnError)
	globalFS.SetOutput(io.Discard)
	dbFlag := globalFS.String("db", "", "")
	rcloneFlag := globalFS.String("rclone", "", "")
	if err := globalFS.Parse(args); err != nil {
		return 0, false
	}
	rest := globalFS.Args()
	if len(rest) == 0 || rest[0] != "run" {
		return 0, false
	}

	runFS := flag.NewFlagSet("run", flag.ContinueOnError)
	runFS.SetOutput(io.Discard)
	jobRef := runFS.String("job", "", "")
	dryRun := runFS.Bool("dry-run", false, "")
	trigger := runFS.String("trigger", "scheduled", "")
	if err := runFS.Parse(rest[1:]); err != nil {
		return 2, true
	}
	if strings.TrimSpace(*jobRef) == "" && runFS.NArg() > 0 {
		*jobRef = runFS.Arg(0)
	}
	if strings.TrimSpace(*jobRef) == "" {
		return 2, true
	}

	dbPath := *dbFlag
	if dbPath == "" {
		dbPath = config.DefaultDBPath()
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return 1, true
	}
	defer st.Close()

	rcPath, err := config.ResolveRclonePath(*rcloneFlag)
	if err != nil {
		return 1, true
	}
	var robo *engine.RobocopyAdapter
	if rbPath, rbErr := config.ResolveRobocopyPath(""); rbErr == nil {
		robo = engine.NewRobocopyAdapter(rbPath)
	}

	runner := engine.NewRunner(st, engine.NewRcloneAdapter(rcPath), robo)
	runner.Notifier = notify.NewWindowsNotifier()

	run, runErr := runner.RunJob(context.Background(), *jobRef, store.RunTrigger(*trigger), *dryRun, nil)
	if runErr != nil {
		if errors.Is(runErr, engine.ErrSafetyBrake) || errors.Is(runErr, engine.ErrPreFlightFailed) {
			return 3, true
		}
		return 1, true
	}
	if run.Status == store.StatusPartialConflicts {
		return 4, true
	}
	return 0, true
}
