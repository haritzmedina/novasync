package engine

import (
	"context"
	"errors"
	"time"

	"novasync/internal/store"
)

var (
	// ErrSafetyBrake is returned when a sync is aborted by the --max-delete protection threshold.
	ErrSafetyBrake = errors.New("sync aborted by --max-delete safety brake")
	// ErrPreFlightFailed is returned when source or destination reachability checks fail before sync.
	ErrPreFlightFailed = errors.New("pre-flight reachability check failed")
	// ErrBisyncNotImplemented is returned when bidirectional sync is requested before M2 implementation.
	ErrBisyncNotImplemented = errors.New("bidirectional sync (rclone bisync) is scheduled for milestone M2")
	// ErrUnsupportedEngineConfig is returned when a job configuration is incompatible with the selected engine.
	ErrUnsupportedEngineConfig = errors.New("unsupported engine configuration")
	// ErrJobAlreadyRunning is returned when another process or run holds the exclusive lock for a job.
	ErrJobAlreadyRunning = errors.New("job is already running")
)

// EndpointSpec bundles a Connection, its decrypted Secret, parsed Extra options, and job-level SubPath.
type EndpointSpec struct {
	Connection store.Connection
	Secret     store.ConnectionSecret
	Extra      store.ConnectionExtra
	SubPath    string
}

// SyncRequest describes one sync execution requested from an Engine adapter.
type SyncRequest struct {
	Job             store.Job
	Side1           EndpointSpec
	Side2           EndpointSpec
	DryRun          bool
	BypassMaxDelete bool
	BisyncWorkdir   string
	OnEvent         func(ProgressEvent)
}

// ProgressEvent represents a normalized log or progress event emitted during sync.
type ProgressEvent struct {
	Time    time.Time
	Level   string
	Action  string
	RelPath string
	Size    int64
	Detail  string
}

// SyncResult summarizes transfer counts, deletions, errors, and exit status from an Engine run.
type SyncResult struct {
	FilesTransferred int64
	FilesDeleted     int64
	BytesTransferred int64
	ConflictCount    int64
	Errors           int64
	ExitCode         int
	ErrorSummary     string
}

// DirEntry represents a single directory returned when browsing a local or remote endpoint.
type DirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Engine executes connection probes and sync runs for a configured backend.
type Engine interface {
	Name() store.EngineType
	TestConnection(ctx context.Context, ep EndpointSpec) error
	Run(ctx context.Context, req SyncRequest) (SyncResult, error)
}
