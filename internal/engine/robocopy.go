package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"novasync/internal/store"
)

var (
	robocopyFilesRe = regexp.MustCompile(`(?im)^\s*(?:Files|Archivos)\s*:\s*(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)`)
	robocopyBytesRe = regexp.MustCompile(`(?im)^\s*Bytes\s*:\s*(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)`)
)

// RobocopyAdapter implements unidirectional Local/UNC sync via Windows robocopy.exe.
type RobocopyAdapter struct {
	BinaryPath string
}

// NewRobocopyAdapter creates a RobocopyAdapter using the given robocopy.exe path.
func NewRobocopyAdapter(binaryPath string) *RobocopyAdapter {
	return &RobocopyAdapter{BinaryPath: binaryPath}
}

// Name returns EngineRobocopy.
func (a *RobocopyAdapter) Name() store.EngineType {
	return store.EngineRobocopy
}

// TestConnection verifies that a local or mounted UNC directory is reachable.
func (a *RobocopyAdapter) TestConnection(_ context.Context, ep EndpointSpec) error {
	if !isLocalFilesystemEndpoint(ep) {
		return fmt.Errorf("%w: robocopy only supports local or mounted UNC/NFS endpoints, got %q", ErrUnsupportedEngineConfig, ep.Connection.Type)
	}
	p := joinLocalPath(ep.Connection.BasePath, ep.SubPath)
	info, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("path %q unreachable: %w", p, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path %q is not a directory", p)
	}
	return nil
}

// Run executes a unidirectional robocopy /E or /MIR operation with locale-safe safety brakes.
func (a *RobocopyAdapter) Run(ctx context.Context, req SyncRequest) (SyncResult, error) {
	if req.Job.Mode == store.ModeBidirectional {
		return SyncResult{}, fmt.Errorf("%w: robocopy does not support bidirectional sync", ErrUnsupportedEngineConfig)
	}

	srcEP, dstEP := req.Side1, req.Side2
	if req.Job.Mode == store.ModeUnidirectional2To1 {
		srcEP, dstEP = req.Side2, req.Side1
	}

	if !isLocalFilesystemEndpoint(srcEP) || !isLocalFilesystemEndpoint(dstEP) {
		return SyncResult{}, fmt.Errorf("%w: robocopy requires local/mounted endpoints on both sides", ErrUnsupportedEngineConfig)
	}

	srcPath := joinLocalPath(srcEP.Connection.BasePath, srcEP.SubPath)
	dstPath := joinLocalPath(dstEP.Connection.BasePath, dstEP.SubPath)

	srcInfo, err := os.Stat(srcPath)
	if err != nil || !srcInfo.IsDir() {
		return SyncResult{ExitCode: 3}, fmt.Errorf("%w: source %q unreachable (%v)", ErrPreFlightFailed, srcPath, err)
	}

	if dstInfo, err := os.Stat(dstPath); err == nil {
		if !dstInfo.IsDir() {
			return SyncResult{ExitCode: 3}, fmt.Errorf("%w: destination %q is not a directory", ErrPreFlightFailed, dstPath)
		}
	} else {
		root := strings.TrimSpace(dstEP.Connection.BasePath)
		if root == "" {
			root = filepath.Dir(dstPath)
		}
		rootInfo, rootErr := os.Stat(root)
		if rootErr != nil || !rootInfo.IsDir() {
			return SyncResult{ExitCode: 3}, fmt.Errorf("%w: destination root %q unreachable (%v)", ErrPreFlightFailed, root, rootErr)
		}
	}

	filters, err := req.Job.ParseFilters()
	if err != nil {
		return SyncResult{}, err
	}

	if req.Job.PropagateDeletes && req.Job.MaxDeletePct > 0 && !req.DryRun && !req.BypassMaxDelete {
		dstCount, toDelete, checkErr := computeRobocopyDeletes(srcPath, dstPath, filters)
		if checkErr != nil {
			return SyncResult{}, fmt.Errorf("pre-check robocopy deletes: %w", checkErr)
		}
		if dstCount > 0 {
			limit := (dstCount * int64(req.Job.MaxDeletePct)) / 100
			if toDelete > limit {
				msg := fmt.Sprintf("planned %d deletions out of %d destination files exceeds max_delete_pct=%d%% (limit %d)",
					toDelete, dstCount, req.Job.MaxDeletePct, limit)
				return SyncResult{ExitCode: 3, ErrorSummary: msg}, fmt.Errorf("%w: %s", ErrSafetyBrake, msg)
			}
		}
	}

	modeFlag := "/E"
	if req.Job.PropagateDeletes {
		modeFlag = "/MIR"
	}

	args := []string{srcPath, dstPath, modeFlag, "/R:2", "/W:2", "/NP", "/BYTES", "/NDL"}
	if req.DryRun {
		args = append(args, "/L")
	}
	if len(filters.Exclude) > 0 {
		args = append(args, "/XF")
		for _, exc := range filters.Exclude {
			if strings.TrimSpace(exc) != "" {
				args = append(args, exc)
			}
		}
	}

	cmd := exec.CommandContext(ctx, a.BinaryPath, args...)
	hideWindow(cmd)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			return SyncResult{ExitCode: 1, ErrorSummary: runErr.Error()}, fmt.Errorf("execute robocopy: %w", runErr)
		}
	}

	output := outBuf.String()
	copied, extras, bytesCopied, errCount := ParseRobocopySummary(output)

	res := SyncResult{
		FilesTransferred: copied,
		BytesTransferred: bytesCopied,
		Errors:           errCount,
		ExitCode:         exitCode,
	}
	if req.Job.PropagateDeletes {
		res.FilesDeleted = extras
	}

	if req.OnEvent != nil {
		action := "summary"
		if req.DryRun {
			action = "dry_run_summary"
		}
		req.OnEvent(ProgressEvent{
			Time:   time.Now().UTC(),
			Level:  "info",
			Action: action,
			Detail: fmt.Sprintf("robocopy exit=%d copied=%d deleted=%d bytes=%d errors=%d", exitCode, res.FilesTransferred, res.FilesDeleted, res.BytesTransferred, res.Errors),
		})
	}

	if exitCode >= 8 {
		res.ErrorSummary = fmt.Sprintf("robocopy failed with exit code %d", exitCode)
		return res, fmt.Errorf("%s", res.ErrorSummary)
	}
	return res, nil
}

// ParseRobocopySummary extracts copied, extra/deleted, bytes, and error counts from English or Spanish robocopy output.
func ParseRobocopySummary(output string) (copied int64, extras int64, bytesCopied int64, errs int64) {
	if m := robocopyFilesRe.FindStringSubmatch(output); len(m) == 7 {
		copied, _ = strconv.ParseInt(m[2], 10, 64)
		errs, _ = strconv.ParseInt(m[5], 10, 64)
		extras, _ = strconv.ParseInt(m[6], 10, 64)
	}
	if m := robocopyBytesRe.FindStringSubmatch(output); len(m) == 7 {
		bytesCopied, _ = strconv.ParseInt(m[2], 10, 64)
	}
	return copied, extras, bytesCopied, errs
}

func computeRobocopyDeletes(srcPath, dstPath string, filters store.Filters) (dstCount int64, toDelete int64, err error) {
	if _, statErr := os.Stat(dstPath); errors.Is(statErr, os.ErrNotExist) {
		return 0, 0, nil
	}

	srcFiles := make(map[string]struct{})
	err = filepath.WalkDir(srcPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(srcPath, p)
		if relErr != nil {
			return relErr
		}
		if isExcludedByFilter(rel, d.Name(), filters) {
			return nil
		}
		srcFiles[strings.ToLower(rel)] = struct{}{}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	err = filepath.WalkDir(dstPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(dstPath, p)
		if relErr != nil {
			return relErr
		}
		if isExcludedByFilter(rel, d.Name(), filters) {
			return nil
		}
		dstCount++
		if _, ok := srcFiles[strings.ToLower(rel)]; !ok {
			toDelete++
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return dstCount, toDelete, nil
}

func isExcludedByFilter(rel, baseName string, filters store.Filters) bool {
	for _, pat := range filters.Exclude {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if matched, _ := filepath.Match(pat, baseName); matched {
			return true
		}
		if matched, _ := filepath.Match(pat, filepath.ToSlash(rel)); matched {
			return true
		}
	}
	return false
}
