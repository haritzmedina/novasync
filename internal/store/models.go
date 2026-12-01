package store

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"
)

// ConnectionType identifies the protocol/backend of a configured endpoint.
type ConnectionType string

const (
	ConnLocal ConnectionType = "local"
	ConnSMB   ConnectionType = "smb"
	ConnSFTP  ConnectionType = "sftp"
	ConnFTP   ConnectionType = "ftp"
	ConnS3    ConnectionType = "s3"
	ConnNFS   ConnectionType = "nfs"
)

// Valid reports whether t is a supported connection type.
func (t ConnectionType) Valid() bool {
	switch t {
	case ConnLocal, ConnSMB, ConnSFTP, ConnFTP, ConnS3, ConnNFS:
		return true
	default:
		return false
	}
}

// EngineType identifies the sync backend used by a job.
type EngineType string

const (
	EngineRclone   EngineType = "rclone"
	EngineRobocopy EngineType = "robocopy"
)

// Valid reports whether e is a supported engine type.
func (e EngineType) Valid() bool {
	return e == EngineRclone || e == EngineRobocopy
}

// SyncMode defines directionality of a sync job.
type SyncMode string

const (
	ModeBidirectional     SyncMode = "bidirectional"
	ModeUnidirectional1To2 SyncMode = "unidirectional_1to2"
	ModeUnidirectional2To1 SyncMode = "unidirectional_2to1"
)

// Valid reports whether m is a supported sync mode.
func (m SyncMode) Valid() bool {
	switch m {
	case ModeBidirectional, ModeUnidirectional1To2, ModeUnidirectional2To1:
		return true
	default:
		return false
	}
}

// ConflictPolicy defines how concurrent edits are handled in bidirectional jobs.
type ConflictPolicy string

const (
	PolicyNewer  ConflictPolicy = "newer"
	PolicySide1  ConflictPolicy = "side1"
	PolicySide2  ConflictPolicy = "side2"
	PolicyManual ConflictPolicy = "manual"
)

// Valid reports whether p is a supported conflict policy.
func (p ConflictPolicy) Valid() bool {
	switch p {
	case PolicyNewer, PolicySide1, PolicySide2, PolicyManual:
		return true
	default:
		return false
	}
}

// RunTrigger describes how a sync run was started.
type RunTrigger string

const (
	TriggerManual    RunTrigger = "manual"
	TriggerScheduled RunTrigger = "scheduled"
	TriggerDryRun    RunTrigger = "dry_run"
)

// Valid reports whether tr is a valid run trigger.
func (tr RunTrigger) Valid() bool {
	return tr == TriggerManual || tr == TriggerScheduled || tr == TriggerDryRun
}

// RunStatus describes the lifecycle status of a sync run.
type RunStatus string

const (
	StatusRunning          RunStatus = "running"
	StatusSuccess          RunStatus = "success"
	StatusPartialConflicts RunStatus = "partial_conflicts"
	StatusFailed           RunStatus = "failed"
)

// Valid reports whether s is a valid run status.
func (s RunStatus) Valid() bool {
	switch s {
	case StatusRunning, StatusSuccess, StatusPartialConflicts, StatusFailed:
		return true
	default:
		return false
	}
}

// ConflictStatus tracks resolution state for a manual conflict record.
type ConflictStatus string

const (
	ConflictPending             ConflictStatus = "pending"
	ConflictResolvedSide1       ConflictStatus = "resolved_side1"
	ConflictResolvedSide2       ConflictStatus = "resolved_side2"
	ConflictResolvedBoth        ConflictStatus = "resolved_both"
	ConflictResolvedForceDelete ConflictStatus = "resolved_force_delete"
	ConflictDismissed           ConflictStatus = "dismissed"
)

// Valid reports whether cs is a valid conflict status.
func (cs ConflictStatus) Valid() bool {
	switch cs {
	case ConflictPending,
		ConflictResolvedSide1,
		ConflictResolvedSide2,
		ConflictResolvedBoth,
		ConflictResolvedForceDelete,
		ConflictDismissed:
		return true
	default:
		return false
	}
}

// ConflictKind distinguishes file-level bisync conflicts from safety-brake blocks.
type ConflictKind string

const (
	ConflictKindFile      ConflictKind = "file_conflict"
	ConflictKindMaxDelete ConflictKind = "max_delete_blocked"
)

// Valid reports whether ck is a supported conflict kind.
func (ck ConflictKind) Valid() bool {
	return ck == ConflictKindFile || ck == ConflictKindMaxDelete
}

// Connection stores endpoint coordinates and a DPAPI-encrypted secret blob.
type Connection struct {
	ID          string
	Name        string
	Type        ConnectionType
	Host        string
	Port        int
	Username    string
	SecretDPAPI []byte
	BasePath    string
	ExtraJSON   string
	CreatedAt   string
	UpdatedAt   string
}

// ConnectionSecret holds sensitive credentials encrypted via DPAPI in Connection.SecretDPAPI.
type ConnectionSecret struct {
	Password      string `json:"password,omitempty"`
	SSHKeyPEM     string `json:"ssh_key_pem,omitempty"`
	SSHKeyFile    string `json:"ssh_key_file,omitempty"`
	SSHKeyPass    string `json:"ssh_key_pass,omitempty"`
	S3AccessKeyID string `json:"s3_access_key_id,omitempty"`
	S3SecretKey   string `json:"s3_secret_key,omitempty"`
}

// ConnectionExtra holds non-secret protocol-specific options serialized in Connection.ExtraJSON.
type ConnectionExtra struct {
	Domain   string `json:"domain,omitempty"`   // SMB domain
	TLSMode  string `json:"tls_mode,omitempty"` // FTP: none | explicit | implicit
	Provider string `json:"provider,omitempty"` // S3 provider (AWS, Minio, Other...)
	Region   string `json:"region,omitempty"`   // S3 region
	Endpoint string `json:"endpoint,omitempty"` // S3 custom endpoint
	Bucket   string `json:"bucket,omitempty"`   // S3 bucket
	NFSMode  string `json:"nfs_mode,omitempty"` // NFS: mount | sftp
}

// ParseExtra decodes Connection.ExtraJSON, treating empty text as an empty struct.
func (c Connection) ParseExtra() (ConnectionExtra, error) {
	var extra ConnectionExtra
	if c.ExtraJSON == "" || c.ExtraJSON == "{}" {
		return extra, nil
	}
	if err := json.Unmarshal([]byte(c.ExtraJSON), &extra); err != nil {
		return extra, fmt.Errorf("parse extra_json: %w", err)
	}
	return extra, nil
}

// Filters holds include/exclude glob patterns for a sync job.
type Filters struct {
	Include    []string `json:"include,omitempty"`
	Exclude    []string `json:"exclude,omitempty"`
	IgnoreCase bool     `json:"ignore_case,omitempty"`
}

// Job represents a configured sync relationship between two connection endpoints.
type Job struct {
	ID                     string
	Name                   string
	Side1ConnID            string
	Side1Path              string
	Side2ConnID            string
	Side2Path              string
	Engine                 EngineType
	Mode                   SyncMode
	PropagateDeletes       bool
	ConflictPolicy         ConflictPolicy
	MaxDeletePct           int
	FiltersJSON            string
	ScheduleCronOrInterval string
	Enabled                bool
	BisyncInitialized      bool
	NotifyOnError          bool
	CreatedAt              string
	UpdatedAt              string
}

// ParseFilters decodes Job.FiltersJSON, treating empty text as no filters.
func (j Job) ParseFilters() (Filters, error) {
	var f Filters
	if j.FiltersJSON == "" || j.FiltersJSON == "{}" {
		return f, nil
	}
	if err := json.Unmarshal([]byte(j.FiltersJSON), &f); err != nil {
		return f, fmt.Errorf("parse filters_json: %w", err)
	}
	return f, nil
}

// Run records one execution of a Job.
type Run struct {
	ID               string
	JobID            string
	Trigger          RunTrigger
	Status           RunStatus
	StartedAt        string
	FinishedAt       string
	FilesTransferred int64
	FilesDeleted     int64
	BytesTransferred int64
	ConflictCount    int64
	ErrorSummary     string
	Acknowledged     bool
}

// RunEvent stores a structured log line emitted during a Run.
type RunEvent struct {
	ID      int64
	RunID   string
	TS      string
	Level   string
	Action  string
	RelPath string
	Detail  string
}

// Conflict records an unresolved or resolved file conflict or safety-brake block.
type Conflict struct {
	ID         string
	JobID      string
	RunID      string
	Kind       ConflictKind
	RelPath    string
	Detail     string
	Side1Path  string
	Side1Size  int64
	Side1Mtime string
	Side2Path  string
	Side2Size  int64
	Side2Mtime string
	Status     ConflictStatus
	ResolvedAt string
}

// NewID generates a random UUIDv4 identifier.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("id-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// NowUTC returns the current UTC timestamp formatted as RFC3339Nano.
func NowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
