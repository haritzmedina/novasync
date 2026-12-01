package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"novasync/internal/conflicts"
	"novasync/internal/crypto"
	"novasync/internal/engine"
	"novasync/internal/scheduler"
	"novasync/internal/store"
	"novasync/internal/version"
)

// Service exposes NovaSync backend operations to the Wails v2 WebView2 frontend.
type Service struct {
	ctx          context.Context
	Store        *store.Store
	Runner       *engine.Runner
	Scheduler    *scheduler.Manager
	DBPath       string
	RclonePath   string
	RobocopyPath string

	mu            sync.Mutex
	activeRuns    map[string]bool
	taskCache     map[string]scheduler.TaskStatus
	taskCacheAt   time.Time
	rcloneVer     string
	rcloneVerOnce sync.Once
	wg            sync.WaitGroup
}

// NewService constructs a Service wired with store, runner, and scheduler.
func NewService(st *store.Store, runner *engine.Runner, sched *scheduler.Manager, dbPath, rclonePath, robocopyPath string) *Service {
	return &Service{
		Store:        st,
		Runner:       runner,
		Scheduler:    sched,
		DBPath:       dbPath,
		RclonePath:   rclonePath,
		RobocopyPath: robocopyPath,
		activeRuns:   make(map[string]bool),
	}
}

// Startup is invoked by Wails when the desktop window initializes.
func (s *Service) Startup(ctx context.Context) {
	s.ctx = ctx
}

// Shutdown waits for active in-process runs and closes SQLite cleanly.
func (s *Service) Shutdown(_ context.Context) {
	s.wg.Wait()
	if s.Store != nil {
		_ = s.Store.Close()
	}
}

func (s *Service) emit(event string, data any) {
	if s.ctx != nil {
		wailsruntime.EventsEmit(s.ctx, event, data)
	}
}

func (s *Service) bgCtx() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

// GetDataVersion returns a fast SQLite fingerprint so the frontend can detect background runs.
func (s *Service) GetDataVersion() (string, error) {
	return s.Store.DataVersion()
}

func (s *Service) invalidateTaskCache() {
	s.mu.Lock()
	s.taskCache = nil
	s.taskCacheAt = time.Time{}
	s.mu.Unlock()
}

func (s *Service) getTaskStatuses() map[string]scheduler.TaskStatus {
	if s.Scheduler == nil {
		return nil
	}
	s.mu.Lock()
	if s.taskCache != nil && time.Since(s.taskCacheAt) < 30*time.Second {
		snap := s.taskCache
		s.mu.Unlock()
		return snap
	}
	s.mu.Unlock()

	fresh, err := s.Scheduler.ListAll(s.bgCtx())
	if err != nil {
		return nil
	}
	s.mu.Lock()
	s.taskCache = fresh
	s.taskCacheAt = time.Now()
	s.mu.Unlock()
	return fresh
}

// HealthCheckDTO summarizes startup environment verification for the user.
type HealthCheckDTO struct {
	OK             bool     `json:"ok"`
	RcloneReady    bool     `json:"rcloneReady"`
	DBReady        bool     `json:"dbReady"`
	DPAPIReady     bool     `json:"dpapiReady"`
	SchedulerReady bool     `json:"schedulerReady"`
	Issues         []string `json:"issues"`
}

// AppInfoDTO exposes local environment and binary status to the Settings view.
type AppInfoDTO struct {
	Version      string         `json:"version"`
	DBPath       string         `json:"dbPath"`
	RclonePath   string         `json:"rclonePath"`
	RcloneVer    string         `json:"rcloneVersion"`
	RobocopyPath string         `json:"robocopyPath"`
	CLIPath      string         `json:"cliPath"`
	Health       HealthCheckDTO `json:"health"`
}

func (s *Service) runHealthCheck() HealthCheckDTO {
	h := HealthCheckDTO{
		RcloneReady:    strings.TrimSpace(s.RclonePath) != "",
		DBReady:        s.Store != nil,
		SchedulerReady: s.Scheduler != nil && strings.TrimSpace(s.Scheduler.CLIPath) != "",
		Issues:         []string{},
	}
	if blob, err := crypto.Encrypt([]byte("ok")); err == nil {
		if plain, dErr := crypto.Decrypt(blob); dErr == nil && string(plain) == "ok" {
			h.DPAPIReady = true
		}
	}
	if !h.RcloneReady {
		h.Issues = append(h.Issues, "No se encontró el motor de sincronización (rclone). Reinstala NovaSync.")
	}
	if !h.DBReady {
		h.Issues = append(h.Issues, "No se pudo abrir la base de datos local.")
	}
	if !h.DPAPIReady {
		h.Issues = append(h.Issues, "El cifrado de credenciales de Windows no respondió correctamente.")
	}
	if !h.SchedulerReady {
		h.Issues = append(h.Issues, "No se encontró el ejecutable para tareas programadas.")
	}
	h.OK = len(h.Issues) == 0
	return h
}

func (s *Service) GetAppInfo() AppInfoDTO {
	s.rcloneVerOnce.Do(func() {
		if s.RclonePath == "" {
			return
		}
		cmd := exec.Command(s.RclonePath, "version", "--check=false")
		hideWindow(cmd)
		if out, err := cmd.Output(); err == nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) > 0 {
				s.rcloneVer = strings.TrimSpace(lines[0])
			}
		}
	})
	cliPath := ""
	if s.Scheduler != nil {
		cliPath = s.Scheduler.CLIPath
	}
	return AppInfoDTO{
		Version:      version.Version,
		DBPath:       s.DBPath,
		RclonePath:   s.RclonePath,
		RcloneVer:    s.rcloneVer,
		RobocopyPath: s.RobocopyPath,
		CLIPath:      cliPath,
		Health:       s.runHealthCheck(),
	}
}

// ConnectionDTO is the secret-free view of a Connection for the GUI.
type ConnectionDTO struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Type        store.ConnectionType  `json:"type"`
	Host        string                `json:"host"`
	Port        int                   `json:"port"`
	Username    string                `json:"username"`
	BasePath    string                `json:"basePath"`
	Extra       store.ConnectionExtra `json:"extra"`
	HasSecret   bool                  `json:"hasSecret"`
	HasSSHKey   bool                  `json:"hasSshKey"`
	S3AccessKey string                `json:"s3AccessKey"`
	SSHKeyFile  string                `json:"sshKeyFile"`
	CreatedAt   string                `json:"createdAt"`
	UpdatedAt   string                `json:"updatedAt"`
}

// SaveConnectionRequest carries connection fields and optional plaintext secrets from the UI modal.
type SaveConnectionRequest struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Type          store.ConnectionType  `json:"type"`
	Host          string                `json:"host"`
	Port          int                   `json:"port"`
	Username      string                `json:"username"`
	BasePath      string                `json:"basePath"`
	Extra         store.ConnectionExtra `json:"extra"`
	Password      string                `json:"password"`
	SSHKeyPEM     string                `json:"sshKeyPem"`
	SSHKeyFile    string                `json:"sshKeyFile"`
	SSHKeyPass    string                `json:"sshKeyPass"`
	S3AccessKeyID string                `json:"s3AccessKeyId"`
	S3SecretKey   string                `json:"s3SecretKey"`
	ClearSecret   bool                  `json:"clearSecret"`
}

func toConnectionDTO(c store.Connection) ConnectionDTO {
	extra, _ := c.ParseExtra()
	dto := ConnectionDTO{
		ID:        c.ID,
		Name:      c.Name,
		Type:      c.Type,
		Host:      c.Host,
		Port:      c.Port,
		Username:  c.Username,
		BasePath:  c.BasePath,
		Extra:     extra,
		HasSecret: len(c.SecretDPAPI) > 0,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
	if len(c.SecretDPAPI) > 0 {
		if sec, err := crypto.DecryptJSON[store.ConnectionSecret](c.SecretDPAPI); err == nil {
			dto.S3AccessKey = sec.S3AccessKeyID
			dto.SSHKeyFile = sec.SSHKeyFile
			dto.HasSSHKey = sec.SSHKeyPEM != "" || sec.SSHKeyFile != ""
		}
	}
	return dto
}

func (s *Service) ListConnections() ([]ConnectionDTO, error) {
	conns, err := s.Store.ListConnections()
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionDTO, 0, len(conns))
	for _, c := range conns {
		out = append(out, toConnectionDTO(c))
	}
	return out, nil
}

func (s *Service) buildEncryptedSecret(existingBlob []byte, req SaveConnectionRequest) ([]byte, store.ConnectionSecret, error) {
	if req.ClearSecret {
		return nil, store.ConnectionSecret{}, nil
	}
	var sec store.ConnectionSecret
	if len(existingBlob) > 0 {
		if prev, err := crypto.DecryptJSON[store.ConnectionSecret](existingBlob); err == nil {
			sec = prev
		}
	}
	if req.Password != "" {
		sec.Password = req.Password
	}
	if req.SSHKeyPEM != "" {
		sec.SSHKeyPEM = req.SSHKeyPEM
	}
	if req.SSHKeyFile != "" {
		sec.SSHKeyFile = req.SSHKeyFile
	}
	if req.SSHKeyPass != "" {
		sec.SSHKeyPass = req.SSHKeyPass
	}
	if req.S3AccessKeyID != "" {
		sec.S3AccessKeyID = req.S3AccessKeyID
	}
	if req.S3SecretKey != "" {
		sec.S3SecretKey = req.S3SecretKey
	}
	if sec == (store.ConnectionSecret{}) {
		return nil, sec, nil
	}
	blob, err := crypto.EncryptJSON(sec)
	if err != nil {
		return nil, sec, err
	}
	return blob, sec, nil
}

func (s *Service) SaveConnection(req SaveConnectionRequest) (ConnectionDTO, error) {
	extraBytes, err := json.Marshal(req.Extra)
	if err != nil {
		return ConnectionDTO{}, err
	}

	var existingBlob []byte
	var prevConn *store.Connection
	if req.ID != "" {
		prev, err := s.Store.GetConnection(req.ID)
		if err != nil {
			return ConnectionDTO{}, err
		}
		existingBlob = prev.SecretDPAPI
		prevConn = &prev
	}

	secretBlob, _, err := s.buildEncryptedSecret(existingBlob, req)
	if err != nil {
		return ConnectionDTO{}, fmt.Errorf("encrypt secret: %w", err)
	}

	conn := store.Connection{
		ID:          req.ID,
		Name:        req.Name,
		Type:        req.Type,
		Host:        req.Host,
		Port:        req.Port,
		Username:    req.Username,
		SecretDPAPI: secretBlob,
		BasePath:    req.BasePath,
		ExtraJSON:   string(extraBytes),
	}

	var saved store.Connection
	if req.ID == "" {
		saved, err = s.Store.CreateConnection(conn)
	} else {
		saved, err = s.Store.UpdateConnection(conn)
	}
	if err != nil {
		return ConnectionDTO{}, err
	}
	if prevConn != nil {
		endpointChanged := prevConn.Type != saved.Type ||
			prevConn.Host != saved.Host ||
			prevConn.Port != saved.Port ||
			prevConn.BasePath != saved.BasePath ||
			prevConn.ExtraJSON != saved.ExtraJSON
		if endpointChanged {
			if jobs, jErr := s.Store.ListJobs(); jErr == nil {
				for _, j := range jobs {
					if j.Side1ConnID == saved.ID || j.Side2ConnID == saved.ID {
						_ = s.Store.SetBisyncInitialized(j.ID, false)
					}
				}
			}
		}
	}
	return toConnectionDTO(saved), nil
}

func (s *Service) DeleteConnection(id string) error {
	return s.Store.DeleteConnection(id)
}

func (s *Service) TestConnection(id string) error {
	return s.Runner.TestConnection(s.bgCtx(), id)
}

func (s *Service) TestConnectionDraft(req SaveConnectionRequest) error {
	var existingBlob []byte
	if req.ID != "" {
		if prev, err := s.Store.GetConnection(req.ID); err == nil {
			existingBlob = prev.SecretDPAPI
		}
	}
	_, sec, err := s.buildEncryptedSecret(existingBlob, req)
	if err != nil {
		return err
	}
	ep := engine.EndpointSpec{
		Connection: store.Connection{
			Name:     req.Name,
			Type:     req.Type,
			Host:     req.Host,
			Port:     req.Port,
			Username: req.Username,
			BasePath: req.BasePath,
		},
		Secret: sec,
		Extra:  req.Extra,
	}
	return s.Runner.Rclone.TestConnection(s.bgCtx(), ep)
}

// BrowseConnection lists subdirectories under a saved connection at relPath.
func (s *Service) BrowseConnection(connID, relPath string) ([]engine.DirEntry, error) {
	if s.Runner == nil || s.Runner.Rclone == nil {
		return nil, fmt.Errorf("rclone adapter is not configured")
	}
	conn, err := s.Store.GetConnection(connID)
	if err != nil {
		return nil, err
	}
	secret, err := crypto.DecryptJSON[store.ConnectionSecret](conn.SecretDPAPI)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret for %q: %w", conn.Name, err)
	}
	extra, err := conn.ParseExtra()
	if err != nil {
		return nil, err
	}
	ep := engine.EndpointSpec{
		Connection: conn,
		Secret:     secret,
		Extra:      extra,
	}
	return s.Runner.Rclone.ListDirs(s.bgCtx(), ep, relPath)
}

// BrowseConnectionDraft lists subdirectories from an unsaved connection draft in the UI modal.
func (s *Service) BrowseConnectionDraft(req SaveConnectionRequest, relPath string) ([]engine.DirEntry, error) {
	if s.Runner == nil || s.Runner.Rclone == nil {
		return nil, fmt.Errorf("rclone adapter is not configured")
	}
	var existingBlob []byte
	if req.ID != "" {
		if prev, err := s.Store.GetConnection(req.ID); err == nil {
			existingBlob = prev.SecretDPAPI
		}
	}
	_, sec, err := s.buildEncryptedSecret(existingBlob, req)
	if err != nil {
		return nil, err
	}
	ep := engine.EndpointSpec{
		Connection: store.Connection{
			Name:     req.Name,
			Type:     req.Type,
			Host:     req.Host,
			Port:     req.Port,
			Username: req.Username,
			BasePath: "",
		},
		Secret: sec,
		Extra:  req.Extra,
	}
	return s.Runner.Rclone.ListDirs(s.bgCtx(), ep, relPath)
}

// JobDTO combines a stored Job with connection names, last run, conflicts, and Task Scheduler status.
type JobDTO struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Side1ConnID      string               `json:"side1ConnId"`
	Side1ConnName    string               `json:"side1ConnName"`
	Side1ConnType    store.ConnectionType `json:"side1ConnType"`
	Side1Path        string               `json:"side1Path"`
	Side2ConnID      string               `json:"side2ConnId"`
	Side2ConnName    string               `json:"side2ConnName"`
	Side2ConnType    store.ConnectionType `json:"side2ConnType"`
	Side2Path        string               `json:"side2Path"`
	Engine           store.EngineType     `json:"engine"`
	Mode             store.SyncMode       `json:"mode"`
	PropagateDeletes bool                 `json:"propagateDeletes"`
	ConflictPolicy   store.ConflictPolicy `json:"conflictPolicy"`
	MaxDeletePct     int                  `json:"maxDeletePct"`
	Filters          store.Filters        `json:"filters"`
	Schedule         string                `json:"schedule"`
	ScheduleLabel    string                `json:"scheduleLabel"`
	Triggers         []scheduler.Trigger   `json:"triggers"`
	Enabled          bool                  `json:"enabled"`
	NotifyOnError    bool                  `json:"notifyOnError"`
	BisyncInit       bool                 `json:"bisyncInitialized"`
	Running          bool                 `json:"running"`
	PendingConflicts int                  `json:"pendingConflicts"`
	LastRun          *RunDTO              `json:"lastRun,omitempty"`
	TaskStatus       scheduler.TaskStatus `json:"taskStatus"`
	CreatedAt        string               `json:"createdAt"`
	UpdatedAt        string               `json:"updatedAt"`
}

// SaveJobRequest carries job fields from the UI modal.
type SaveJobRequest struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Side1ConnID      string               `json:"side1ConnId"`
	Side1Path        string               `json:"side1Path"`
	Side2ConnID      string               `json:"side2ConnId"`
	Side2Path        string               `json:"side2Path"`
	Engine           store.EngineType     `json:"engine"`
	Mode             store.SyncMode       `json:"mode"`
	PropagateDeletes bool                 `json:"propagateDeletes"`
	ConflictPolicy   store.ConflictPolicy `json:"conflictPolicy"`
	MaxDeletePct     int                  `json:"maxDeletePct"`
	Filters          store.Filters        `json:"filters"`
	Schedule         string                `json:"schedule"`
	Triggers         []scheduler.Trigger   `json:"triggers"`
	Enabled          bool                  `json:"enabled"`
	NotifyOnError    bool                  `json:"notifyOnError"`
}

func (s *Service) ListJobs() ([]JobDTO, error) {
	jobs, err := s.Store.ListJobs()
	if err != nil {
		return nil, err
	}
	conns, err := s.Store.ListConnections()
	if err != nil {
		return nil, err
	}
	connMap := make(map[string]store.Connection, len(conns))
	for _, c := range conns {
		connMap[c.ID] = c
	}

	conflicts, _ := s.Store.ListConflicts("", store.ConflictPending)
	conflictCounts := make(map[string]int)
	for _, c := range conflicts {
		conflictCounts[c.JobID]++
	}

	taskStatuses := s.getTaskStatuses()

	s.mu.Lock()
	runningSnap := make(map[string]bool, len(s.activeRuns))
	for k, v := range s.activeRuns {
		runningSnap[k] = v
	}
	s.mu.Unlock()

	out := make([]JobDTO, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, s.enrichJob(j, connMap, conflictCounts, taskStatuses, runningSnap))
	}
	return out, nil
}

func (s *Service) enrichJob(
	j store.Job,
	connMap map[string]store.Connection,
	conflictCounts map[string]int,
	taskStatuses map[string]scheduler.TaskStatus,
	runningSnap map[string]bool,
) JobDTO {
	filters, _ := j.ParseFilters()
	sched, _ := scheduler.ParseSchedule(j.ScheduleCronOrInterval)
	triggers := sched.Triggers
	if triggers == nil {
		triggers = []scheduler.Trigger{}
	}
	c1 := connMap[j.Side1ConnID]
	c2 := connMap[j.Side2ConnID]

	dto := JobDTO{
		ID:               j.ID,
		Name:             j.Name,
		Side1ConnID:      j.Side1ConnID,
		Side1ConnName:    c1.Name,
		Side1ConnType:    c1.Type,
		Side1Path:        j.Side1Path,
		Side2ConnID:      j.Side2ConnID,
		Side2ConnName:    c2.Name,
		Side2ConnType:    c2.Type,
		Side2Path:        j.Side2Path,
		Engine:           j.Engine,
		Mode:             j.Mode,
		PropagateDeletes: j.PropagateDeletes,
		ConflictPolicy:   j.ConflictPolicy,
		MaxDeletePct:     j.MaxDeletePct,
		Filters:          filters,
		Schedule:         j.ScheduleCronOrInterval,
		ScheduleLabel:    sched.HumanLabel(),
		Triggers:         triggers,
		Enabled:          j.Enabled,
		NotifyOnError:    j.NotifyOnError,
		BisyncInit:       j.BisyncInitialized,
		Running:          runningSnap[j.ID],
		PendingConflicts: conflictCounts[j.ID],
		CreatedAt:        j.CreatedAt,
		UpdatedAt:        j.UpdatedAt,
	}
	if taskStatuses != nil {
		if ts, ok := taskStatuses[j.ID]; ok {
			dto.TaskStatus = ts
		}
	}
	if runs, err := s.Store.ListRuns(j.ID, 1); err == nil && len(runs) > 0 {
		rd := toRunDTO(runs[0], j.Name)
		dto.LastRun = &rd
	}
	return dto
}

func (s *Service) SaveJob(req SaveJobRequest) (JobDTO, error) {
	var sched scheduler.Schedule
	var err error
	if req.Triggers != nil {
		sched = scheduler.Schedule{Triggers: req.Triggers}
		err = sched.Validate()
	} else {
		sched, err = scheduler.ParseSchedule(req.Schedule)
	}
	if err != nil {
		return JobDTO{}, err
	}
	filtersBytes, err := json.Marshal(req.Filters)
	if err != nil {
		return JobDTO{}, err
	}

	bisyncInit := false
	if req.ID != "" {
		prev, err := s.Store.GetJob(req.ID)
		if err != nil {
			return JobDTO{}, err
		}
		sameTopology := prev.Side1ConnID == req.Side1ConnID &&
			prev.Side1Path == req.Side1Path &&
			prev.Side2ConnID == req.Side2ConnID &&
			prev.Side2Path == req.Side2Path &&
			prev.Mode == req.Mode &&
			prev.PropagateDeletes == req.PropagateDeletes
		if sameTopology {
			bisyncInit = prev.BisyncInitialized
		}
	}

	job := store.Job{
		ID:                     req.ID,
		Name:                   req.Name,
		Side1ConnID:            req.Side1ConnID,
		Side1Path:              req.Side1Path,
		Side2ConnID:            req.Side2ConnID,
		Side2Path:              req.Side2Path,
		Engine:                 req.Engine,
		Mode:                   req.Mode,
		PropagateDeletes:       req.PropagateDeletes,
		ConflictPolicy:         req.ConflictPolicy,
		MaxDeletePct:           req.MaxDeletePct,
		FiltersJSON:            string(filtersBytes),
		ScheduleCronOrInterval: sched.String(),
		Enabled:                req.Enabled,
		NotifyOnError:          req.NotifyOnError,
		BisyncInitialized:      bisyncInit,
	}

	var saved store.Job
	if req.ID == "" {
		saved, err = s.Store.CreateJob(job)
	} else {
		saved, err = s.Store.UpdateJob(job)
	}
	if err != nil {
		return JobDTO{}, err
	}

	if s.Scheduler != nil {
		if err := s.Scheduler.SyncJob(s.bgCtx(), saved); err != nil {
			return JobDTO{}, fmt.Errorf("job saved but Windows Task Scheduler sync failed: %w", err)
		}
		s.invalidateTaskCache()
	}

	jobs, err := s.ListJobs()
	if err != nil {
		return JobDTO{}, err
	}
	for _, j := range jobs {
		if j.ID == saved.ID {
			return j, nil
		}
	}
	return JobDTO{}, store.ErrNotFound
}

func (s *Service) ToggleJobEnabled(id string, enabled bool) (JobDTO, error) {
	j, err := s.Store.GetJob(id)
	if err != nil {
		return JobDTO{}, err
	}
	j.Enabled = enabled
	saved, err := s.Store.UpdateJob(j)
	if err != nil {
		return JobDTO{}, err
	}
	if s.Scheduler != nil {
		if err := s.Scheduler.SyncJob(s.bgCtx(), saved); err != nil {
			return JobDTO{}, fmt.Errorf("toggle saved but Task Scheduler sync failed: %w", err)
		}
		s.invalidateTaskCache()
	}
	jobs, err := s.ListJobs()
	if err != nil {
		return JobDTO{}, err
	}
	for _, item := range jobs {
		if item.ID == saved.ID {
			return item, nil
		}
	}
	return JobDTO{}, store.ErrNotFound
}

func (s *Service) DeleteJob(id string) error {
	if s.Scheduler != nil {
		if err := s.Scheduler.DeleteJob(s.bgCtx(), id); err != nil {
			return fmt.Errorf("remove scheduled task: %w", err)
		}
		s.invalidateTaskCache()
	}
	return s.Store.DeleteJob(id)
}

// SyncEventPayload is emitted via Wails events during live execution.
type SyncEventPayload struct {
	JobID   string `json:"jobId"`
	JobName string `json:"jobName"`
	Level   string `json:"level"`
	Action  string `json:"action"`
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	Detail  string `json:"detail"`
	Time    string `json:"time"`
}

// SyncFinishedPayload is emitted via Wails events when a job finishes.
type SyncFinishedPayload struct {
	JobID string `json:"jobId"`
	Run   RunDTO `json:"run"`
	Error string `json:"error,omitempty"`
}

func (s *Service) IsJobRunning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeRuns[id]
}

// RunJob triggers an asynchronous sync or dry-run and streams events to the frontend.
func (s *Service) RunJob(id string, dryRun bool) (string, error) {
	job, err := s.Store.GetJob(id)
	if err != nil {
		return "", err
	}
	return s.startAsyncRun(job, engine.RunOptions{
		Trigger: store.TriggerManual,
		DryRun:  dryRun,
	}, nil)
}

func (s *Service) startAsyncRun(job store.Job, opts engine.RunOptions, onSuccess func()) (string, error) {
	s.mu.Lock()
	if s.activeRuns[job.ID] {
		s.mu.Unlock()
		return "", fmt.Errorf("job %q is already running", job.Name)
	}
	s.activeRuns[job.ID] = true
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.activeRuns, job.ID)
			s.mu.Unlock()
		}()

		run, runErr := s.Runner.RunJobWithOptions(s.bgCtx(), job.ID, opts, func(ev engine.ProgressEvent) {
			s.emit("sync:event", SyncEventPayload{
				JobID:   job.ID,
				JobName: job.Name,
				Level:   ev.Level,
				Action:  ev.Action,
				RelPath: ev.RelPath,
				Size:    ev.Size,
				Detail:  ev.Detail,
				Time:    ev.Time.UTC().Format("15:04:05"),
			})
		})

		if runErr == nil && onSuccess != nil {
			onSuccess()
		}
		s.invalidateTaskCache()

		errStr := ""
		if runErr != nil {
			errStr = runErr.Error()
		}
		s.emit("sync:finished", SyncFinishedPayload{
			JobID: job.ID,
			Run:   toRunDTO(run, job.Name),
			Error: errStr,
		})
	}()

	return job.ID, nil
}

// RunDTO represents a sync execution record for the History and Dashboard views.
type RunDTO struct {
	ID               string           `json:"id"`
	JobID            string           `json:"jobId"`
	JobName          string           `json:"jobName"`
	Trigger          store.RunTrigger `json:"trigger"`
	Status           store.RunStatus  `json:"status"`
	StartedAt        string           `json:"startedAt"`
	FinishedAt       string           `json:"finishedAt"`
	FilesTransferred int64            `json:"filesTransferred"`
	FilesDeleted     int64            `json:"filesDeleted"`
	BytesTransferred int64            `json:"bytesTransferred"`
	ConflictCount    int64            `json:"conflictCount"`
	ErrorSummary     string           `json:"errorSummary"`
	Acknowledged     bool             `json:"acknowledged"`
}

func toRunDTO(r store.Run, jobName string) RunDTO {
	return RunDTO{
		ID:               r.ID,
		JobID:            r.JobID,
		JobName:          jobName,
		Trigger:          r.Trigger,
		Status:           r.Status,
		StartedAt:        r.StartedAt,
		FinishedAt:       r.FinishedAt,
		FilesTransferred: r.FilesTransferred,
		FilesDeleted:     r.FilesDeleted,
		BytesTransferred: r.BytesTransferred,
		ConflictCount:    r.ConflictCount,
		ErrorSummary:     r.ErrorSummary,
		Acknowledged:     r.Acknowledged,
	}
}

func (s *Service) ListRuns(jobID string, limit int) ([]RunDTO, error) {
	runs, err := s.Store.ListRuns(jobID, limit)
	if err != nil {
		return nil, err
	}
	jobs, _ := s.Store.ListJobs()
	nameMap := make(map[string]string, len(jobs))
	for _, j := range jobs {
		nameMap[j.ID] = j.Name
	}
	out := make([]RunDTO, 0, len(runs))
	for _, r := range runs {
		out = append(out, toRunDTO(r, nameMap[r.JobID]))
	}
	return out, nil
}

type RunEventDTO struct {
	ID      int64  `json:"id"`
	RunID   string `json:"runId"`
	TS      string `json:"ts"`
	Level   string `json:"level"`
	Action  string `json:"action"`
	RelPath string `json:"relPath"`
	Detail  string `json:"detail"`
}

func (s *Service) ListRunEvents(runID string, limit int) ([]RunEventDTO, error) {
	evs, err := s.Store.ListRunEvents(runID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]RunEventDTO, 0, len(evs))
	for _, e := range evs {
		out = append(out, RunEventDTO{
			ID:      e.ID,
			RunID:   e.RunID,
			TS:      e.TS,
			Level:   e.Level,
			Action:  e.Action,
			RelPath: e.RelPath,
			Detail:  e.Detail,
		})
	}
	return out, nil
}

// ConflictDTO exposes a manual conflict item or safety-brake block with metadata.
type ConflictDTO struct {
	ID         string               `json:"id"`
	JobID      string               `json:"jobId"`
	JobName    string               `json:"jobName"`
	RunID      string               `json:"runId"`
	Kind       store.ConflictKind   `json:"kind"`
	RelPath    string               `json:"relPath"`
	Detail     string               `json:"detail"`
	Side1Path  string               `json:"side1Path"`
	Side1Size  int64                `json:"side1Size"`
	Side1Mtime string               `json:"side1Mtime"`
	Side2Path  string               `json:"side2Path"`
	Side2Size  int64                `json:"side2Size"`
	Side2Mtime string               `json:"side2Mtime"`
	Status     store.ConflictStatus `json:"status"`
	ResolvedAt string               `json:"resolvedAt"`
}

func (s *Service) ListConflicts(jobID string) ([]ConflictDTO, error) {
	items, err := s.Store.ListConflicts(jobID, store.ConflictPending)
	if err != nil {
		return nil, err
	}
	jobs, _ := s.Store.ListJobs()
	nameMap := make(map[string]string, len(jobs))
	for _, j := range jobs {
		nameMap[j.ID] = j.Name
	}
	out := make([]ConflictDTO, 0, len(items))
	for _, c := range items {
		kind := c.Kind
		if kind == "" {
			kind = store.ConflictKindFile
		}
		out = append(out, ConflictDTO{
			ID:         c.ID,
			JobID:      c.JobID,
			JobName:    nameMap[c.JobID],
			RunID:      c.RunID,
			Kind:       kind,
			RelPath:    c.RelPath,
			Detail:     c.Detail,
			Side1Path:  c.Side1Path,
			Side1Size:  c.Side1Size,
			Side1Mtime: c.Side1Mtime,
			Side2Path:  c.Side2Path,
			Side2Size:  c.Side2Size,
			Side2Mtime: c.Side2Mtime,
			Status:     c.Status,
			ResolvedAt: c.ResolvedAt,
		})
	}
	return out, nil
}

// ResolveMaxDeleteConflict either dismisses a --max-delete alert or triggers a one-off manual
// sync run bypassing the --max-delete safety brake (never permitted for scheduled runs).
func (s *Service) ResolveMaxDeleteConflict(conflictID string, forceDelete bool) error {
	c, err := s.Store.GetConflict(conflictID)
	if err != nil {
		return err
	}
	if c.Kind != store.ConflictKindMaxDelete {
		return fmt.Errorf("conflict %q is not a max_delete_blocked alert", conflictID)
	}
	if c.Status != store.ConflictPending {
		return fmt.Errorf("conflict %q is already resolved (%s)", conflictID, c.Status)
	}
	if !forceDelete {
		if err := s.Store.ResolveConflict(conflictID, store.ConflictDismissed); err != nil {
			return err
		}
		return s.Store.AcknowledgeJobErrors(c.JobID)
	}

	job, err := s.Store.GetJob(c.JobID)
	if err != nil {
		return err
	}
	_, err = s.startAsyncRun(job, engine.RunOptions{
		Trigger:         store.TriggerManual,
		DryRun:          false,
		BypassMaxDelete: true,
	}, func() {
		_ = s.Store.ResolveConflict(conflictID, store.ConflictResolvedForceDelete)
		_ = s.Store.AcknowledgeJobErrors(c.JobID)
	})
	return err
}

func (s *Service) ResolveConflict(conflictID, action string) error {
	c, err := s.Store.GetConflict(conflictID)
	if err != nil {
		return err
	}
	job, err := s.Store.GetJob(c.JobID)
	if err != nil {
		return err
	}
	c1, err := s.Store.GetConnection(job.Side1ConnID)
	if err != nil {
		return err
	}
	c2, err := s.Store.GetConnection(job.Side2ConnID)
	if err != nil {
		return err
	}

	s1Root := joinRoot(c1.BasePath, job.Side1Path)
	s2Root := joinRoot(c2.BasePath, job.Side2Path)

	if err := conflicts.ResolveConflict(s.Store, conflictID, store.ConflictStatus(action), s1Root, s2Root); err != nil {
		return err
	}
	return s.Store.AcknowledgeJobErrors(c.JobID)
}

func (s *Service) AcknowledgeRunError(runID string) error {
	return s.Store.AcknowledgeRun(runID)
}

func (s *Service) AcknowledgeAllErrors() error {
	return s.Store.AcknowledgeAllErrors()
}

func joinRoot(base, sub string) string {
	base = strings.TrimSpace(base)
	sub = strings.TrimSpace(sub)
	if sub == "" {
		return base
	}
	if base == "" {
		return sub
	}
	return filepath.Join(base, filepath.FromSlash(sub))
}

func (s *Service) OpenConflictFolder(filePath string) error {
	return conflicts.OpenContainingFolder(filePath)
}

// DashboardDTO summarizes global system state for the Overview screen.
type DashboardDTO struct {
	ConnectionCount  int      `json:"connectionCount"`
	JobCount         int      `json:"jobCount"`
	ScheduledCount   int      `json:"scheduledCount"`
	FailedJobsCount  int      `json:"failedJobsCount"`
	PendingConflicts int      `json:"pendingConflicts"`
	RecentRuns       []RunDTO `json:"recentRuns"`
	RecentErrors     []RunDTO `json:"recentErrors"`
}

func (s *Service) GetDashboard() (DashboardDTO, error) {
	conns, err := s.Store.ListConnections()
	if err != nil {
		return DashboardDTO{}, err
	}
	jobs, err := s.ListJobs()
	if err != nil {
		return DashboardDTO{}, err
	}
	scheduled := 0
	pending := 0
	failedJobs := 0
	recentErrors := make([]RunDTO, 0)
	for _, j := range jobs {
		if j.Enabled && len(j.Triggers) > 0 {
			scheduled++
		}
		pending += j.PendingConflicts
		if j.LastRun != nil && j.LastRun.Status == store.StatusFailed && !j.LastRun.Acknowledged {
			failedJobs++
			recentErrors = append(recentErrors, *j.LastRun)
		}
	}
	recentRuns, err := s.ListRuns("", 8)
	if err != nil {
		return DashboardDTO{}, err
	}
	return DashboardDTO{
		ConnectionCount:  len(conns),
		JobCount:         len(jobs),
		ScheduledCount:   scheduled,
		FailedJobsCount:  failedJobs,
		PendingConflicts: pending,
		RecentRuns:       recentRuns,
		RecentErrors:     recentErrors,
	}, nil
}

func (s *Service) PickDirectory(title string) (string, error) {
	if s.ctx == nil {
		return "", fmt.Errorf("dialog unavailable outside desktop runtime")
	}
	return wailsruntime.OpenDirectoryDialog(s.ctx, wailsruntime.OpenDialogOptions{
		Title: title,
	})
}

func (s *Service) PickFile(title string) (string, error) {
	if s.ctx == nil {
		return "", fmt.Errorf("dialog unavailable outside desktop runtime")
	}
	return wailsruntime.OpenFileDialog(s.ctx, wailsruntime.OpenDialogOptions{
		Title: title,
	})
}

// ExportConfig returns a secret-free JSON snapshot of connections and jobs.
func (s *Service) ExportConfig() (string, error) {
	conns, err := s.ListConnections()
	if err != nil {
		return "", err
	}
	jobs, err := s.Store.ListJobs()
	if err != nil {
		return "", err
	}
	payload := struct {
		Version     string          `json:"version"`
		Connections []ConnectionDTO `json:"connections"`
		Jobs        []store.Job     `json:"jobs"`
	}{
		Version:     version.Version,
		Connections: conns,
		Jobs:        jobs,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
