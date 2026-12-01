package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"novasync/internal/config"
	"novasync/internal/crypto"
	"novasync/internal/engine"
	"novasync/internal/notify"
	"novasync/internal/scheduler"
	"novasync/internal/store"
	"novasync/internal/version"
)

const (
	exitOK               = 0
	exitFailed           = 1
	exitUsage            = 2
	exitSafetyBrake      = 3
	exitPartialConflicts = 4
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type cliEnv struct {
	dbPath     string
	rclonePath string
	stdin      io.Reader
	stdout     io.Writer
	stderr     io.Writer
}

func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	globalFS := flag.NewFlagSet("novasync-cli", flag.ContinueOnError)
	globalFS.SetOutput(stderr)
	dbFlag := globalFS.String("db", "", "Path to SQLite database (default %LOCALAPPDATA%\\NovaSync\\novasync.db)")
	rcloneFlag := globalFS.String("rclone", "", "Path to rclone executable")

	if err := globalFS.Parse(args); err != nil {
		return exitUsage
	}
	rest := globalFS.Args()
	if len(rest) == 0 {
		printUsage(stderr)
		return exitUsage
	}

	env := cliEnv{
		dbPath:     *dbFlag,
		rclonePath: *rcloneFlag,
		stdin:      stdin,
		stdout:     stdout,
		stderr:     stderr,
	}
	if env.dbPath == "" {
		env.dbPath = config.DefaultDBPath()
	}

	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "version":
		fmt.Fprintf(stdout, "novasync-cli %s\n", version.Version)
		return exitOK
	case "conn":
		return env.handleConn(subArgs)
	case "job":
		return env.handleJob(subArgs)
	case "run":
		return env.handleRun(subArgs)
	case "history":
		return env.handleHistory(subArgs)
	case "schedule":
		return env.handleSchedule(subArgs)
	case "help", "-h", "--help":
		printUsage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", sub)
		printUsage(stderr)
		return exitUsage
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: novasync-cli [--db path] [--rclone path] <command> [args]

Commands:
  version                              Print CLI version
  conn add|list|delete|test            Manage storage connections
  job add|list|delete                  Manage sync jobs
  run --job <id|name> [--dry-run]      Execute a sync job
  history --job <id|name>              Show recent run history
  schedule sync|delete|status|delete-all  Manage Windows Task Scheduler tasks`)
}

func (e cliEnv) openStore() (*store.Store, error) {
	return store.Open(e.dbPath)
}

func (e cliEnv) newRunner(st *store.Store) (*engine.Runner, error) {
	rcPath, err := config.ResolveRclonePath(e.rclonePath)
	if err != nil {
		return nil, err
	}
	var robo *engine.RobocopyAdapter
	if rbPath, rbErr := config.ResolveRobocopyPath(""); rbErr == nil {
		robo = engine.NewRobocopyAdapter(rbPath)
	}
	runner := engine.NewRunner(st, engine.NewRcloneAdapter(rcPath), robo)
	runner.Notifier = notify.NewWindowsNotifier()
	return runner, nil
}

func (e cliEnv) handleConn(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, "usage: novasync-cli conn <add|list|delete|test> [flags]")
		return exitUsage
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("conn add", flag.ContinueOnError)
		fs.SetOutput(e.stderr)
		name := fs.String("name", "", "Unique connection name")
		connType := fs.String("type", "local", "Connection type: local|smb|sftp|ftp|s3|nfs")
		host := fs.String("host", "", "Remote host")
		port := fs.Int("port", 0, "Remote port")
		user := fs.String("user", "", "Username")
		basePath := fs.String("base-path", "", "Local path, share, or remote base path")
		passwordStdin := fs.Bool("password-stdin", false, "Read password/secret key from stdin")
		s3AccessKey := fs.String("s3-access-key", "", "S3 access key ID")
		sshKeyFile := fs.String("ssh-key-file", "", "Path to SSH private key file")
		domain := fs.String("domain", "", "SMB domain")
		tlsMode := fs.String("tls-mode", "", "FTP TLS mode: none|explicit|implicit")
		provider := fs.String("provider", "", "S3 provider")
		region := fs.String("region", "", "S3 region")
		endpoint := fs.String("endpoint", "", "S3 custom endpoint")
		bucket := fs.String("bucket", "", "S3 bucket")
		nfsMode := fs.String("nfs-mode", "mount", "NFS mode: mount|sftp")

		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage
		}
		if strings.TrimSpace(*name) == "" {
			fmt.Fprintln(e.stderr, "--name is required")
			return exitUsage
		}

		var secretStr string
		if *passwordStdin {
			b, err := io.ReadAll(bufio.NewReader(e.stdin))
			if err != nil {
				fmt.Fprintf(e.stderr, "read stdin secret: %v\n", err)
				return exitFailed
			}
			secretStr = strings.TrimRight(string(b), "\r\n")
		}

		secret := store.ConnectionSecret{
			SSHKeyFile:    *sshKeyFile,
			S3AccessKeyID: *s3AccessKey,
		}
		if store.ConnectionType(*connType) == store.ConnS3 {
			secret.S3SecretKey = secretStr
		} else {
			secret.Password = secretStr
		}

		var secretBlob []byte
		if secret != (store.ConnectionSecret{}) {
			var err error
			secretBlob, err = crypto.EncryptJSON(secret)
			if err != nil {
				fmt.Fprintf(e.stderr, "encrypt secret with DPAPI: %v\n", err)
				return exitFailed
			}
		}

		extraBytes, _ := json.Marshal(store.ConnectionExtra{
			Domain:   *domain,
			TLSMode:  *tlsMode,
			Provider: *provider,
			Region:   *region,
			Endpoint: *endpoint,
			Bucket:   *bucket,
			NFSMode:  *nfsMode,
		})

		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		c, err := st.CreateConnection(store.Connection{
			Name:        *name,
			Type:        store.ConnectionType(*connType),
			Host:        *host,
			Port:        *port,
			Username:    *user,
			SecretDPAPI: secretBlob,
			BasePath:    *basePath,
			ExtraJSON:   string(extraBytes),
		})
		if err != nil {
			fmt.Fprintf(e.stderr, "create connection: %v\n", err)
			return exitFailed
		}
		fmt.Fprintf(e.stdout, "created connection %s (%s, type=%s)\n", c.Name, c.ID, c.Type)
		return exitOK

	case "list":
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		conns, err := st.ListConnections()
		if err != nil {
			fmt.Fprintf(e.stderr, "list connections: %v\n", err)
			return exitFailed
		}
		tw := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tTYPE\tHOST\tBASE_PATH")
		for _, c := range conns {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.ID, c.Name, c.Type, c.Host, c.BasePath)
		}
		_ = tw.Flush()
		return exitOK

	case "delete":
		if len(args) < 2 {
			fmt.Fprintln(e.stderr, "usage: novasync-cli conn delete <id-or-name>")
			return exitUsage
		}
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		c, err := st.ResolveConnection(args[1])
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve connection: %v\n", err)
			return exitFailed
		}
		if err := st.DeleteConnection(c.ID); err != nil {
			fmt.Fprintf(e.stderr, "delete connection: %v\n", err)
			return exitFailed
		}
		fmt.Fprintf(e.stdout, "deleted connection %s (%s)\n", c.Name, c.ID)
		return exitOK

	case "test":
		if len(args) < 2 {
			fmt.Fprintln(e.stderr, "usage: novasync-cli conn test <id-or-name>")
			return exitUsage
		}
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		runner, err := e.newRunner(st)
		if err != nil {
			fmt.Fprintf(e.stderr, "init runner: %v\n", err)
			return exitFailed
		}
		if err := runner.TestConnection(context.Background(), args[1]); err != nil {
			fmt.Fprintf(e.stderr, "connection test failed: %v\n", err)
			return exitFailed
		}
		fmt.Fprintf(e.stdout, "connection %q OK\n", args[1])
		return exitOK

	default:
		fmt.Fprintf(e.stderr, "unknown conn subcommand %q\n", args[0])
		return exitUsage
	}
}

func (e cliEnv) handleJob(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, "usage: novasync-cli job <add|list|delete> [flags]")
		return exitUsage
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("job add", flag.ContinueOnError)
		fs.SetOutput(e.stderr)
		name := fs.String("name", "", "Unique job name")
		side1 := fs.String("side1", "", "Side 1 connection ID or name")
		side1Path := fs.String("side1-path", "", "Side 1 relative sub-path")
		side2 := fs.String("side2", "", "Side 2 connection ID or name")
		side2Path := fs.String("side2-path", "", "Side 2 relative sub-path")
		eng := fs.String("engine", "rclone", "Engine: rclone|robocopy")
		mode := fs.String("mode", "unidirectional_1to2", "Mode: bidirectional|unidirectional_1to2|unidirectional_2to1")
		propDeletes := fs.Bool("propagate-deletes", true, "Propagate deletions to destination")
		policy := fs.String("conflict-policy", "manual", "Conflict policy: newer|side1|side2|manual")
		maxDeletePct := fs.Int("max-delete-pct", 75, "Safety brake max delete percentage (0-100)")
		schedule := fs.String("schedule", "", "Schedule cron or interval")
		ignoreCase := fs.Bool("ignore-case", false, "Case-insensitive filter matching")
		notifyErr := fs.Bool("notify-on-error", true, "Show Windows notification on sync errors or conflicts")
		disabled := fs.Bool("disabled", false, "Create job disabled")
		var includes, excludes stringSliceFlag
		fs.Var(&includes, "include", "Include filter pattern (repeatable)")
		fs.Var(&excludes, "exclude", "Exclude filter pattern (repeatable)")

		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage
		}
		if strings.TrimSpace(*name) == "" || strings.TrimSpace(*side1) == "" || strings.TrimSpace(*side2) == "" {
			fmt.Fprintln(e.stderr, "--name, --side1, and --side2 are required")
			return exitUsage
		}

		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		c1, err := st.ResolveConnection(*side1)
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve side1 %q: %v\n", *side1, err)
			return exitFailed
		}
		c2, err := st.ResolveConnection(*side2)
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve side2 %q: %v\n", *side2, err)
			return exitFailed
		}

		filtersBytes, _ := json.Marshal(store.Filters{
			Include:    includes,
			Exclude:    excludes,
			IgnoreCase: *ignoreCase,
		})

		job, err := st.CreateJob(store.Job{
			Name:                   *name,
			Side1ConnID:            c1.ID,
			Side1Path:              *side1Path,
			Side2ConnID:            c2.ID,
			Side2Path:              *side2Path,
			Engine:                 store.EngineType(*eng),
			Mode:                   store.SyncMode(*mode),
			PropagateDeletes:       *propDeletes,
			ConflictPolicy:         store.ConflictPolicy(*policy),
			MaxDeletePct:           *maxDeletePct,
			FiltersJSON:            string(filtersBytes),
			ScheduleCronOrInterval: *schedule,
			Enabled:                !*disabled,
			NotifyOnError:          *notifyErr,
		})
		if err != nil {
			fmt.Fprintf(e.stderr, "create job: %v\n", err)
			return exitFailed
		}
		fmt.Fprintf(e.stdout, "created job %s (%s, engine=%s, mode=%s)\n", job.Name, job.ID, job.Engine, job.Mode)
		return exitOK

	case "list":
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		jobs, err := st.ListJobs()
		if err != nil {
			fmt.Fprintf(e.stderr, "list jobs: %v\n", err)
			return exitFailed
		}
		tw := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tENGINE\tMODE\tDELETES\tMAX_DEL%\tENABLED")
		for _, j := range jobs {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%d\t%v\n",
				j.ID, j.Name, j.Engine, j.Mode, j.PropagateDeletes, j.MaxDeletePct, j.Enabled)
		}
		_ = tw.Flush()
		return exitOK

	case "delete":
		if len(args) < 2 {
			fmt.Fprintln(e.stderr, "usage: novasync-cli job delete <id-or-name>")
			return exitUsage
		}
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		j, err := st.ResolveJob(args[1])
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve job: %v\n", err)
			return exitFailed
		}
		if err := st.DeleteJob(j.ID); err != nil {
			fmt.Fprintf(e.stderr, "delete job: %v\n", err)
			return exitFailed
		}
		_ = scheduler.NewManager("", e.dbPath).DeleteJob(context.Background(), j.ID)
		fmt.Fprintf(e.stdout, "deleted job %s (%s)\n", j.Name, j.ID)
		return exitOK

	default:
		fmt.Fprintf(e.stderr, "unknown job subcommand %q\n", args[0])
		return exitUsage
	}
}

func (e cliEnv) handleRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	jobRef := fs.String("job", "", "Job ID or name")
	dryRun := fs.Bool("dry-run", false, "Preview changes without modifying destination")
	trigger := fs.String("trigger", "manual", "Run trigger: manual|scheduled")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if strings.TrimSpace(*jobRef) == "" && fs.NArg() > 0 {
		*jobRef = fs.Arg(0)
	}
	if strings.TrimSpace(*jobRef) == "" {
		fmt.Fprintln(e.stderr, "--job is required")
		return exitUsage
	}

	st, err := e.openStore()
	if err != nil {
		fmt.Fprintf(e.stderr, "open store: %v\n", err)
		return exitFailed
	}
	defer st.Close()

	runner, err := e.newRunner(st)
	if err != nil {
		fmt.Fprintf(e.stderr, "init runner: %v\n", err)
		return exitFailed
	}

	run, runErr := runner.RunJob(context.Background(), *jobRef, store.RunTrigger(*trigger), *dryRun, func(ev engine.ProgressEvent) {
		if ev.Action == "copied" || ev.Action == "deleted" || ev.Action == "skipped_copy" || ev.Action == "skipped_delete" || ev.Action == "error" || ev.Action == "summary" || ev.Action == "dry_run_summary" {
			fmt.Fprintf(e.stdout, "[%s] %s %s (%s)\n", ev.Level, ev.Action, ev.RelPath, ev.Detail)
		}
	})

	fmt.Fprintf(e.stdout, "run=%s status=%s transferred=%d deleted=%d bytes=%d conflicts=%d\n",
		run.ID, run.Status, run.FilesTransferred, run.FilesDeleted, run.BytesTransferred, run.ConflictCount)

	if runErr != nil {
		fmt.Fprintf(e.stderr, "run error: %v\n", runErr)
		if errors.Is(runErr, engine.ErrSafetyBrake) || errors.Is(runErr, engine.ErrPreFlightFailed) {
			return exitSafetyBrake
		}
		return exitFailed
	}
	if run.Status == store.StatusPartialConflicts {
		return exitPartialConflicts
	}
	return exitOK
}

func (e cliEnv) handleHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	jobRef := fs.String("job", "", "Job ID or name")
	limit := fs.Int("limit", 20, "Maximum runs to display")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	st, err := e.openStore()
	if err != nil {
		fmt.Fprintf(e.stderr, "open store: %v\n", err)
		return exitFailed
	}
	defer st.Close()

	var jobID string
	if strings.TrimSpace(*jobRef) != "" {
		j, err := st.ResolveJob(*jobRef)
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve job: %v\n", err)
			return exitFailed
		}
		jobID = j.ID
	}

	runs, err := st.ListRuns(jobID, *limit)
	if err != nil {
		fmt.Fprintf(e.stderr, "list runs: %v\n", err)
		return exitFailed
	}

	tw := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN_ID\tTRIGGER\tSTATUS\tXFER\tDEL\tBYTES\tSTARTED_AT\tERROR")
	for _, r := range runs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
			r.ID, r.Trigger, r.Status, r.FilesTransferred, r.FilesDeleted, r.BytesTransferred, r.StartedAt, r.ErrorSummary)
	}
	_ = tw.Flush()
	return exitOK
}

func (e cliEnv) handleSchedule(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, "usage: novasync-cli schedule <sync|sync-all|delete|status|delete-all> [flags]")
		return exitUsage
	}
	switch args[0] {
	case "delete-all":
		mgr := scheduler.NewManager("", e.dbPath)
		if err := mgr.DeleteAll(context.Background()); err != nil {
			fmt.Fprintf(e.stderr, "delete-all schedules: %v\n", err)
			return exitFailed
		}
		fmt.Fprintln(e.stdout, "all NovaSync scheduled tasks removed")
		return exitOK

	case "sync-all":
		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()
		jobs, err := st.ListJobs()
		if err != nil {
			fmt.Fprintf(e.stderr, "list jobs: %v\n", err)
			return exitFailed
		}
		runnerPath, _ := config.ResolveRunnerPath("")
		mgr := scheduler.NewManager(runnerPath, e.dbPath)
		for _, j := range jobs {
			if err := mgr.SyncJob(context.Background(), j); err != nil {
				fmt.Fprintf(e.stderr, "sync schedule %s: %v\n", j.Name, err)
				return exitFailed
			}
		}
		fmt.Fprintf(e.stdout, "synced %d job schedule(s)\n", len(jobs))
		return exitOK

	case "sync", "delete", "status":
		fs := flag.NewFlagSet("schedule "+args[0], flag.ContinueOnError)
		fs.SetOutput(e.stderr)
		jobRef := fs.String("job", "", "Job ID or name")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage
		}
		if strings.TrimSpace(*jobRef) == "" && fs.NArg() > 0 {
			*jobRef = fs.Arg(0)
		}
		if strings.TrimSpace(*jobRef) == "" {
			fmt.Fprintln(e.stderr, "--job is required")
			return exitUsage
		}

		st, err := e.openStore()
		if err != nil {
			fmt.Fprintf(e.stderr, "open store: %v\n", err)
			return exitFailed
		}
		defer st.Close()

		j, err := st.ResolveJob(*jobRef)
		if err != nil {
			fmt.Fprintf(e.stderr, "resolve job: %v\n", err)
			return exitFailed
		}

		runnerPath, _ := config.ResolveRunnerPath("")
		mgr := scheduler.NewManager(runnerPath, e.dbPath)

		switch args[0] {
		case "sync":
			if err := mgr.SyncJob(context.Background(), j); err != nil {
				fmt.Fprintf(e.stderr, "sync schedule: %v\n", err)
				return exitFailed
			}
			fmt.Fprintf(e.stdout, "schedule synced for %s (%s)\n", j.Name, scheduler.TaskName(j.ID))
			return exitOK
		case "delete":
			if err := mgr.DeleteJob(context.Background(), j.ID); err != nil {
				fmt.Fprintf(e.stderr, "delete schedule: %v\n", err)
				return exitFailed
			}
			fmt.Fprintf(e.stdout, "schedule deleted for %s\n", j.Name)
			return exitOK
		case "status":
			status, err := mgr.QueryJob(context.Background(), j.ID)
			if err != nil {
				fmt.Fprintf(e.stderr, "query schedule: %v\n", err)
				return exitFailed
			}
			enc, _ := json.MarshalIndent(status, "", "  ")
			fmt.Fprintln(e.stdout, string(enc))
			return exitOK
		}
	}
	fmt.Fprintf(e.stderr, "unknown schedule subcommand %q\n", args[0])
	return exitUsage
}
