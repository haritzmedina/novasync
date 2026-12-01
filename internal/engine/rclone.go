package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"novasync/internal/config"
	"novasync/internal/store"
)

// RcloneAdapter implements Engine using the rclone CLI without writing plaintext config files.
type RcloneAdapter struct {
	BinaryPath string
	Obscure    Obscurer
}

// NewRcloneAdapter creates an RcloneAdapter using the specified rclone executable path.
func NewRcloneAdapter(binaryPath string) *RcloneAdapter {
	return &RcloneAdapter{
		BinaryPath: binaryPath,
		Obscure:    NewRcloneObscurer(binaryPath),
	}
}

// Name returns EngineRclone.
func (a *RcloneAdapter) Name() store.EngineType {
	return store.EngineRclone
}

func (a *RcloneAdapter) obscurer() Obscurer {
	if a.Obscure != nil {
		return a.Obscure
	}
	return NewRcloneObscurer(a.BinaryPath)
}

func baseRcloneArgs() []string {
	return []string{"--config", os.DevNull}
}

// TestConnection verifies that the target endpoint is reachable.
func (a *RcloneAdapter) TestConnection(ctx context.Context, ep EndpointSpec) error {
	spec, env, err := BuildRemoteSpec(ctx, "NS_PROBE", ep, a.obscurer())
	if err != nil {
		return err
	}
	if isLocalFilesystemEndpoint(ep) {
		info, err := os.Stat(spec)
		if err != nil {
			return fmt.Errorf("local path %q unreachable: %w", spec, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("local path %q is not a directory", spec)
		}
		return nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	args := append(baseRcloneArgs(), "lsf", "--max-depth", "1", "--dirs-only", spec)
	cmd := exec.CommandContext(probeCtx, a.BinaryPath, args...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("rclone connection probe failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ListDirs lists child directories under ep at relPath (relative to ep.Connection.BasePath).
func (a *RcloneAdapter) ListDirs(ctx context.Context, ep EndpointSpec, relPath string) ([]DirEntry, error) {
	normRel := strings.ReplaceAll(strings.TrimSpace(relPath), `\`, "/")
	targetEP := ep
	targetEP.SubPath = normRel

	if isLocalFilesystemEndpoint(targetEP) {
		fullPath := joinLocalPath(targetEP.Connection.BasePath, targetEP.SubPath)
		entries, err := os.ReadDir(fullPath)
		if err != nil {
			return nil, fmt.Errorf("read directory %q: %w", fullPath, err)
		}
		out := make([]DirEntry, 0)
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			out = append(out, DirEntry{
				Name: entry.Name(),
				Path: joinBrowseRel(normRel, entry.Name()),
			})
		}
		sortDirEntries(out)
		return out, nil
	}

	spec, env, err := BuildRemoteSpec(ctx, "NS_BROWSE", targetEP, a.obscurer())
	if err != nil {
		return nil, err
	}

	browseCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	args := append(baseRcloneArgs(), "lsjson", "--dirs-only", "--no-modtime", "--no-mimetype", spec)
	cmd := exec.CommandContext(browseCtx, a.BinaryPath, args...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("list remote directories %q: %w (%s)", spec, err, strings.TrimSpace(stderr.String()))
	}

	var items []struct {
		Name  string `json:"Name"`
		IsDir bool   `json:"IsDir"`
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return []DirEntry{}, nil
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("parse rclone lsjson output: %w", err)
	}

	out := make([]DirEntry, 0, len(items))
	for _, it := range items {
		if !it.IsDir || it.Name == "" {
			continue
		}
		out = append(out, DirEntry{
			Name: it.Name,
			Path: joinBrowseRel(normRel, it.Name),
		})
	}
	sortDirEntries(out)
	return out, nil
}

func joinBrowseRel(parent, child string) string {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return child
	}
	if parent == "/" {
		return "/" + child
	}
	return strings.TrimRight(parent, "/") + "/" + child
}

func sortDirEntries(entries []DirEntry) {
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}

func (a *RcloneAdapter) preFlightCheck(ctx context.Context, srcSpec string, srcEP EndpointSpec, dstSpec string, dstEP EndpointSpec, env []string) error {
	if isLocalFilesystemEndpoint(srcEP) {
		info, err := os.Stat(srcSpec)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: source %q unreachable (%v)", ErrPreFlightFailed, srcSpec, err)
		}
	} else {
		if err := a.probeRemotePath(ctx, srcSpec, env); err != nil {
			return fmt.Errorf("%w: source %q unreachable: %v", ErrPreFlightFailed, srcSpec, err)
		}
	}

	if isLocalFilesystemEndpoint(dstEP) {
		if info, err := os.Stat(dstSpec); err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%w: destination %q exists and is not a directory", ErrPreFlightFailed, dstSpec)
			}
			return nil
		}
		root := strings.TrimSpace(dstEP.Connection.BasePath)
		if root == "" {
			root = filepath.Dir(dstSpec)
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: destination root %q unreachable (%v)", ErrPreFlightFailed, root, err)
		}
		return nil
	}

	// For remote destinations, probe the connection root (without SubPath) so new subfolders are allowed.
	rootEP := dstEP
	rootEP.SubPath = ""
	rootSpec, rootEnv, err := BuildRemoteSpec(ctx, "NS_DST_ROOT", rootEP, a.obscurer())
	if err != nil {
		return fmt.Errorf("%w: build destination root spec: %v", ErrPreFlightFailed, err)
	}
	if err := a.probeRemotePath(ctx, rootSpec, rootEnv); err != nil {
		return fmt.Errorf("%w: destination root %q unreachable: %v", ErrPreFlightFailed, rootSpec, err)
	}
	return nil
}

func (a *RcloneAdapter) probeRemotePath(ctx context.Context, spec string, env []string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := append(baseRcloneArgs(), "lsf", "--max-depth", "1", "--dirs-only", spec)
	cmd := exec.CommandContext(probeCtx, a.BinaryPath, args...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type rcloneSizeResult struct {
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"`
}

func (a *RcloneAdapter) countDestFiles(ctx context.Context, dstSpec string, dstEP EndpointSpec, env []string) (int64, error) {
	if isLocalFilesystemEndpoint(dstEP) {
		if _, err := os.Stat(dstSpec); errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
	}

	sizeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := append(baseRcloneArgs(), "size", "--json", dstSpec)
	cmd := exec.CommandContext(sizeCtx, a.BinaryPath, args...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("rclone size failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	var res rcloneSizeResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return 0, fmt.Errorf("parse rclone size json: %w", err)
	}
	return res.Count, nil
}

// Run executes unidirectional (sync/copy) or bidirectional (bisync/two-way copy) jobs via rclone.
func (a *RcloneAdapter) Run(ctx context.Context, req SyncRequest) (SyncResult, error) {
	if req.Job.Mode == store.ModeBidirectional {
		if req.Job.PropagateDeletes {
			return a.runBisync(ctx, req)
		}
		return a.runBidirectionalCopy(ctx, req)
	}

	srcEP, dstEP := req.Side1, req.Side2
	if req.Job.Mode == store.ModeUnidirectional2To1 {
		srcEP, dstEP = req.Side2, req.Side1
	}

	srcSpec, srcEnv, err := BuildRemoteSpec(ctx, "NS_SRC", srcEP, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}
	dstSpec, dstEnv, err := BuildRemoteSpec(ctx, "NS_DST", dstEP, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}

	combinedEnv := append(srcEnv, dstEnv...)
	if err := a.preFlightCheck(ctx, srcSpec, srcEP, dstSpec, dstEP, combinedEnv); err != nil {
		return SyncResult{ExitCode: 3, ErrorSummary: err.Error()}, err
	}

	subcmd := "copy"
	if req.Job.PropagateDeletes {
		subcmd = "sync"
	}

	args := append(baseRcloneArgs(), subcmd, srcSpec, dstSpec)

	filters, err := req.Job.ParseFilters()
	if err != nil {
		return SyncResult{}, err
	}
	args = appendFilterFlags(args, filters)

	if req.Job.PropagateDeletes && req.Job.MaxDeletePct > 0 && !req.BypassMaxDelete {
		dstCount, countErr := a.countDestFiles(ctx, dstSpec, dstEP, dstEnv)
		if countErr == nil && dstCount > 0 {
			maxDeleteCount := (dstCount * int64(req.Job.MaxDeletePct)) / 100
			if !req.DryRun {
				preArgs := append([]string{}, args...)
				preRes, preErr := a.execRclone(ctx, subcmd, preArgs, combinedEnv, true, nil)
				if preErr == nil && preRes.FilesDeleted > maxDeleteCount {
					msg := fmt.Sprintf("Se bloquearon %d borrados sobre %d archivos en destino (límite %d%% = máx %d); no se borró ningún archivo",
						preRes.FilesDeleted, dstCount, req.Job.MaxDeletePct, maxDeleteCount)
					return SyncResult{ExitCode: 3, ErrorSummary: msg}, fmt.Errorf("%w: %s", ErrSafetyBrake, msg)
				}
			}
			args = append(args, "--max-delete", strconv.FormatInt(maxDeleteCount, 10))
		}
	}

	return a.execRclone(ctx, subcmd, args, combinedEnv, req.DryRun, req.OnEvent)
}

func (a *RcloneAdapter) runBidirectionalCopy(ctx context.Context, req SyncRequest) (SyncResult, error) {
	s1Spec, s1Env, err := BuildRemoteSpec(ctx, "NS_SIDE1", req.Side1, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}
	s2Spec, s2Env, err := BuildRemoteSpec(ctx, "NS_SIDE2", req.Side2, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}
	combinedEnv := append(s1Env, s2Env...)

	if err := a.preFlightCheck(ctx, s1Spec, req.Side1, s2Spec, req.Side2, combinedEnv); err != nil {
		return SyncResult{ExitCode: 3, ErrorSummary: err.Error()}, err
	}
	if err := a.preFlightCheck(ctx, s2Spec, req.Side2, s1Spec, req.Side1, combinedEnv); err != nil {
		return SyncResult{ExitCode: 3, ErrorSummary: err.Error()}, err
	}

	filters, err := req.Job.ParseFilters()
	if err != nil {
		return SyncResult{}, err
	}

	type pass struct {
		src   string
		dst   string
		flags []string
	}
	var passes []pass
	switch req.Job.ConflictPolicy {
	case store.PolicySide1:
		passes = []pass{
			{src: s1Spec, dst: s2Spec},
			{src: s2Spec, dst: s1Spec, flags: []string{"--ignore-existing"}},
		}
	case store.PolicySide2:
		passes = []pass{
			{src: s2Spec, dst: s1Spec},
			{src: s1Spec, dst: s2Spec, flags: []string{"--ignore-existing"}},
		}
	default: // PolicyNewer / PolicyManual: additive newer-wins without deletes
		passes = []pass{
			{src: s1Spec, dst: s2Spec, flags: []string{"--update"}},
			{src: s2Spec, dst: s1Spec, flags: []string{"--update"}},
		}
	}

	var total SyncResult
	for _, p := range passes {
		args := append(baseRcloneArgs(), "copy", p.src, p.dst)
		args = append(args, p.flags...)
		args = appendFilterFlags(args, filters)
		res, passErr := a.execRclone(ctx, "copy", args, combinedEnv, req.DryRun, req.OnEvent)
		total.FilesTransferred += res.FilesTransferred
		total.BytesTransferred += res.BytesTransferred
		total.Errors += res.Errors
		if passErr != nil {
			total.ExitCode = res.ExitCode
			total.ErrorSummary = res.ErrorSummary
			return total, passErr
		}
	}
	return total, nil
}

func (a *RcloneAdapter) runBisync(ctx context.Context, req SyncRequest) (SyncResult, error) {
	s1Spec, s1Env, err := BuildRemoteSpec(ctx, "NS_SIDE1", req.Side1, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}
	s2Spec, s2Env, err := BuildRemoteSpec(ctx, "NS_SIDE2", req.Side2, a.obscurer())
	if err != nil {
		return SyncResult{}, err
	}
	combinedEnv := append(s1Env, s2Env...)

	if err := a.preFlightCheck(ctx, s1Spec, req.Side1, s2Spec, req.Side2, combinedEnv); err != nil {
		return SyncResult{ExitCode: 3, ErrorSummary: err.Error()}, err
	}
	if err := a.preFlightCheck(ctx, s2Spec, req.Side2, s1Spec, req.Side1, combinedEnv); err != nil {
		return SyncResult{ExitCode: 3, ErrorSummary: err.Error()}, err
	}

	workdir := strings.TrimSpace(req.BisyncWorkdir)
	if workdir == "" {
		jobKey := req.Job.ID
		if jobKey == "" {
			jobKey = sanitizeRemoteName(req.Job.Name)
		}
		workdir = config.DefaultBisyncWorkdir(jobKey)
	}
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		return SyncResult{}, fmt.Errorf("create bisync workdir %q: %w", workdir, err)
	}

	args := append(baseRcloneArgs(), "bisync", s1Spec, s2Spec, "--workdir", workdir)

	needsResync := !req.Job.BisyncInitialized || bisyncNeedsResync(workdir, s1Spec, s2Spec)
	if needsResync {
		if !req.DryRun {
			cleanBisyncWorkdirListings(workdir)
		}
		resyncMode := "newer"
		switch req.Job.ConflictPolicy {
		case store.PolicySide1:
			resyncMode = "path1"
		case store.PolicySide2:
			resyncMode = "path2"
		}
		args = append(args, "--resync", "--resync-mode", resyncMode)
	} else {
		args = append(args, "--recover")
	}

	switch req.Job.ConflictPolicy {
	case store.PolicyNewer:
		args = append(args, "--conflict-resolve", "newer", "--conflict-loser", "delete")
	case store.PolicySide1:
		args = append(args, "--conflict-resolve", "path1", "--conflict-loser", "delete")
	case store.PolicySide2:
		args = append(args, "--conflict-resolve", "path2", "--conflict-loser", "delete")
	default: // PolicyManual
		args = append(args, "--conflict-resolve", "none", "--conflict-loser", "num", "--conflict-suffix", "conflict")
	}

	if req.BypassMaxDelete {
		args = append(args, "--force")
	} else if req.Job.MaxDeletePct > 0 {
		args = append(args, "--max-delete", strconv.Itoa(req.Job.MaxDeletePct))
	}

	filters, err := req.Job.ParseFilters()
	if err != nil {
		return SyncResult{}, err
	}
	if len(filters.Include) > 0 || len(filters.Exclude) > 0 {
		filterFile, cleanup, fErr := writeEphemeralBisyncFilters(filters)
		if fErr != nil {
			return SyncResult{}, fErr
		}
		defer cleanup()
		args = append(args, "--filters-file", filterFile)
	}
	if filters.IgnoreCase {
		args = append(args, "--ignore-case")
	}

	res, runErr := a.execRclone(ctx, "bisync", args, combinedEnv, req.DryRun, req.OnEvent)
	if runErr == nil && !req.DryRun {
		_ = writeBisyncTargetMarker(workdir, s1Spec, s2Spec)
	}
	return res, runErr
}

func (a *RcloneAdapter) execRclone(ctx context.Context, subcmd string, args []string, env []string, dryRun bool, onEvent func(ProgressEvent)) (SyncResult, error) {
	args = append(args, "--modify-window", "1s", "--use-json-log", "--verbose", "--stats", "2s", "--stats-log-level", "NOTICE")
	if dryRun {
		args = append(args, "--dry-run")
	}

	cmd := exec.CommandContext(ctx, a.BinaryPath, args...)
	hideWindow(cmd)
	cmd.Env = append(os.Environ(), env...)

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return SyncResult{}, fmt.Errorf("rclone stderr pipe: %w", err)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout

	if err := cmd.Start(); err != nil {
		return SyncResult{}, fmt.Errorf("start rclone: %w", err)
	}

	summary := StreamRcloneLogs(stderrPipe, onEvent)
	waitErr := cmd.Wait()

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	res := SyncResult{
		FilesTransferred: summary.FilesTransferred,
		FilesDeleted:     summary.FilesDeleted,
		BytesTransferred: summary.BytesTransferred,
		Errors:           summary.Errors,
		ExitCode:         exitCode,
		ErrorSummary:     summary.LastError,
	}

	if dryRun {
		if res.FilesTransferred == 0 && summary.DryRunCopies > 0 {
			res.FilesTransferred = summary.DryRunCopies
		}
		if res.FilesDeleted == 0 && summary.DryRunDeletes > 0 {
			res.FilesDeleted = summary.DryRunDeletes
		}
		if res.BytesTransferred == 0 && summary.DryRunBytes > 0 {
			res.BytesTransferred = summary.DryRunBytes
		}
	}

	if summary.MaxDeleteTriggered {
		if res.ErrorSummary == "" {
			res.ErrorSummary = "rclone aborted because deletions exceeded --max-delete limit"
		}
		return res, fmt.Errorf("%w: %s", ErrSafetyBrake, res.ErrorSummary)
	}

	if waitErr != nil {
		if res.ErrorSummary == "" && len(summary.RawNonJSON) > 0 {
			res.ErrorSummary = strings.Join(summary.RawNonJSON, "; ")
		}
		if res.ErrorSummary == "" {
			res.ErrorSummary = waitErr.Error()
		}
		return res, fmt.Errorf("rclone %s failed (exit %d): %s", subcmd, exitCode, res.ErrorSummary)
	}

	return res, nil
}

func appendFilterFlags(args []string, filters store.Filters) []string {
	for _, inc := range filters.Include {
		if strings.TrimSpace(inc) != "" {
			args = append(args, "--include", inc)
		}
	}
	for _, exc := range filters.Exclude {
		if strings.TrimSpace(exc) != "" {
			args = append(args, "--exclude", exc)
		}
	}
	if filters.IgnoreCase {
		args = append(args, "--ignore-case")
	}
	return args
}

func writeEphemeralBisyncFilters(filters store.Filters) (string, func(), error) {
	f, err := os.CreateTemp("", "novasync-filters-*.txt")
	if err != nil {
		return "", nil, fmt.Errorf("create temp filters file: %w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }

	var lines []string
	for _, exc := range filters.Exclude {
		if p := strings.TrimSpace(exc); p != "" {
			lines = append(lines, "- "+p)
		}
	}
	for _, inc := range filters.Include {
		if p := strings.TrimSpace(inc); p != "" {
			lines = append(lines, "+ "+p)
		}
	}
	if len(filters.Include) > 0 {
		lines = append(lines, "- *")
	}

	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, fmt.Errorf("write temp filters file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

const bisyncTargetMarkerFile = ".novasync-bisync-target.json"

type bisyncTargetMarker struct {
	S1 string `json:"s1"`
	S2 string `json:"s2"`
}

func bisyncListingSegment(spec string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(spec), `/\`)
	replaced := strings.NewReplacer(":", "_", "/", "_", `\`, "_").Replace(trimmed)
	return strings.TrimLeft(replaced, "_")
}

func bisyncListingBase(s1Spec, s2Spec string) string {
	return bisyncListingSegment(s1Spec) + ".." + bisyncListingSegment(s2Spec)
}

func writeBisyncTargetMarker(workdir, s1Spec, s2Spec string) error {
	raw, err := json.Marshal(bisyncTargetMarker{S1: s1Spec, S2: s2Spec})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(workdir, bisyncTargetMarkerFile), raw, 0o600)
}

func cleanBisyncWorkdirListings(workdir string) {
	entries, err := os.ReadDir(workdir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == bisyncTargetMarkerFile || strings.Contains(name, ".path1.lst") || strings.Contains(name, ".path2.lst") {
			_ = os.Remove(filepath.Join(workdir, name))
		}
	}
}

// bisyncNeedsResync returns true if no baseline listing files exist in workdir for (s1Spec, s2Spec),
// if the target paths changed since the previous baseline, or if either .path1.lst / .path2.lst
// baseline file has zero file entries (only header comments starting with '#'), preventing rclone bisync
// from aborting with missing or empty prior listings.
func bisyncNeedsResync(workdir, s1Spec, s2Spec string) bool {
	if raw, err := os.ReadFile(filepath.Join(workdir, bisyncTargetMarkerFile)); err == nil {
		var marker bisyncTargetMarker
		if json.Unmarshal(raw, &marker) == nil && (marker.S1 != s1Spec || marker.S2 != s2Spec) {
			return true
		}
	}

	base := bisyncListingBase(s1Spec, s2Spec)
	if base != ".." {
		p1 := filepath.Join(workdir, base+".path1.lst")
		p2 := filepath.Join(workdir, base+".path2.lst")
		return !lstHasEntries(p1) || !lstHasEntries(p2)
	}
	return true
}

func lstHasEntries(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return true
	}
	return false
}
