package conflicts

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"novasync/internal/store"
)

// DetectedConflict represents a .conflict1 / .conflict2 pair found on disk.
type DetectedConflict struct {
	RelPath    string
	Side1Path  string
	Side1Size  int64
	Side1Mtime string
	Side2Path  string
	Side2Size  int64
	Side2Mtime string
}

// ParseConflictRelPath extracts the canonical relative path and conflict side (1 or 2)
// from an rclone bisync conflict filename (supporting both "a.txt.conflict1" and "a.conflict1.txt").
func ParseConflictRelPath(relSlash string) (canonical string, side int, ok bool) {
	relSlash = strings.TrimLeft(filepath.ToSlash(relSlash), "/")
	for _, s := range []struct {
		suffix string
		num    int
	}{
		{".conflict1", 1},
		{".conflict2", 2},
	} {
		if strings.HasSuffix(relSlash, s.suffix) {
			return strings.TrimSuffix(relSlash, s.suffix), s.num, true
		}
		dir := filepath.ToSlash(filepath.Dir(relSlash))
		base := filepath.Base(relSlash)
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		if strings.HasSuffix(stem, s.suffix) {
			cleanBase := strings.TrimSuffix(stem, s.suffix) + ext
			if dir == "." || dir == "" {
				return cleanBase, s.num, true
			}
			return dir + "/" + cleanBase, s.num, true
		}
	}
	return "", 0, false
}

// DetectLocalConflicts scans local/mounted Side 1 and Side 2 roots for rclone bisync conflict files.
func DetectLocalConflicts(side1Root, side2Root string) ([]DetectedConflict, error) {
	type entry struct {
		side1Path  string
		side1Size  int64
		side1Mtime string
		side2Path  string
		side2Size  int64
		side2Mtime string
	}

	byCanonical := make(map[string]*entry)

	scanRoot := func(root string, preferSide int) error {
		if strings.TrimSpace(root) == "" {
			return nil
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return nil
		}
		return filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			canonical, sideNum, ok := ParseConflictRelPath(relSlash)
			if !ok {
				return nil
			}
			fi, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			rec, exists := byCanonical[canonical]
			if !exists {
				rec = &entry{}
				byCanonical[canonical] = rec
			}
			mtime := fi.ModTime().UTC().Format(time.RFC3339)
			switch sideNum {
			case 1:
				if rec.side1Path == "" || preferSide == 1 {
					rec.side1Path = p
					rec.side1Size = fi.Size()
					rec.side1Mtime = mtime
				}
			case 2:
				if rec.side2Path == "" || preferSide == 2 {
					rec.side2Path = p
					rec.side2Size = fi.Size()
					rec.side2Mtime = mtime
				}
			}
			return nil
		})
	}

	if err := scanRoot(side1Root, 1); err != nil {
		return nil, err
	}
	if side2Root != "" && filepath.Clean(side2Root) != filepath.Clean(side1Root) {
		if err := scanRoot(side2Root, 2); err != nil {
			return nil, err
		}
	}

	var out []DetectedConflict
	for rel, rec := range byCanonical {
		out = append(out, DetectedConflict{
			RelPath:    rel,
			Side1Path:  rec.side1Path,
			Side1Size:  rec.side1Size,
			Side1Mtime: rec.side1Mtime,
			Side2Path:  rec.side2Path,
			Side2Size:  rec.side2Size,
			Side2Mtime: rec.side2Mtime,
		})
	}
	return out, nil
}

// IndexConflicts scans local roots and inserts newly discovered conflicts into SQLite.
func IndexConflicts(st *store.Store, job store.Job, runID, side1Root, side2Root string) (int, error) {
	detected, err := DetectLocalConflicts(side1Root, side2Root)
	if err != nil {
		return 0, err
	}
	if len(detected) == 0 {
		return 0, nil
	}

	existing, err := st.ListConflicts(job.ID, store.ConflictPending)
	if err != nil {
		return 0, err
	}
	pendingSet := make(map[string]struct{}, len(existing))
	for _, c := range existing {
		pendingSet[c.RelPath] = struct{}{}
	}

	inserted := 0
	for _, d := range detected {
		if _, dup := pendingSet[d.RelPath]; dup {
			continue
		}
		if _, err := st.CreateConflict(store.Conflict{
			JobID:      job.ID,
			RunID:      runID,
			RelPath:    d.RelPath,
			Side1Path:  d.Side1Path,
			Side1Size:  d.Side1Size,
			Side1Mtime: d.Side1Mtime,
			Side2Path:  d.Side2Path,
			Side2Size:  d.Side2Size,
			Side2Mtime: d.Side2Mtime,
			Status:     store.ConflictPending,
		}); err != nil {
			return inserted, err
		}
		pendingSet[d.RelPath] = struct{}{}
		inserted++
	}
	return inserted, nil
}

// ResolveConflict resolves a pending conflict on disk (Keep Side A, Keep Side B, or Keep Both)
// and updates the conflict status in SQLite.
func ResolveConflict(st *store.Store, conflictID string, action store.ConflictStatus, side1Root, side2Root string) error {
	c, err := st.GetConflict(conflictID)
	if err != nil {
		return err
	}
	if c.Status != store.ConflictPending {
		return fmt.Errorf("conflict %q is already resolved (%s)", conflictID, c.Status)
	}

	s1File := firstExisting(c.Side1Path, conflictPathCandidates(side1Root, side2Root, c.RelPath, 1)...)
	s2File := firstExisting(c.Side2Path, conflictPathCandidates(side2Root, side1Root, c.RelPath, 2)...)

	roots := uniqueNonEmptyRoots(side1Root, side2Root)
	relOS := filepath.FromSlash(c.RelPath)

	switch action {
	case store.ConflictResolvedSide1:
		if s1File == "" {
			return fmt.Errorf("side 1 conflict file for %q not found on disk", c.RelPath)
		}
		for _, root := range roots {
			if err := copyFileAtomic(s1File, filepath.Join(root, relOS)); err != nil {
				return fmt.Errorf("promote side 1 to %q: %w", root, err)
			}
		}

	case store.ConflictResolvedSide2:
		if s2File == "" {
			return fmt.Errorf("side 2 conflict file for %q not found on disk", c.RelPath)
		}
		for _, root := range roots {
			if err := copyFileAtomic(s2File, filepath.Join(root, relOS)); err != nil {
				return fmt.Errorf("promote side 2 to %q: %w", root, err)
			}
		}

	case store.ConflictResolvedBoth:
		stamp := time.Now().UTC().Format("20060102-150405")
		ext := filepath.Ext(relOS)
		base := strings.TrimSuffix(relOS, ext)
		if s1File != "" {
			dstRel := base + "_sideA_" + stamp + ext
			for _, root := range roots {
				if err := copyFileAtomic(s1File, filepath.Join(root, dstRel)); err != nil {
					return fmt.Errorf("keep side 1 as %q: %w", dstRel, err)
				}
			}
		}
		if s2File != "" {
			dstRel := base + "_sideB_" + stamp + ext
			for _, root := range roots {
				if err := copyFileAtomic(s2File, filepath.Join(root, dstRel)); err != nil {
					return fmt.Errorf("keep side 2 as %q: %w", dstRel, err)
				}
			}
		}

	default:
		return fmt.Errorf("unsupported conflict resolution action %q", action)
	}

	// Clean up .conflict1 / .conflict2 files across both roots.
	for _, p := range conflictPathCandidates(side1Root, side2Root, c.RelPath, 1) {
		_ = os.Remove(p)
	}
	for _, p := range conflictPathCandidates(side2Root, side1Root, c.RelPath, 2) {
		_ = os.Remove(p)
	}
	if s1File != "" {
		_ = os.Remove(s1File)
	}
	if s2File != "" {
		_ = os.Remove(s2File)
	}

	return st.ResolveConflict(conflictID, action)
}

// OpenContainingFolder opens Windows Explorer highlighting the target file or folder.
func OpenContainingFolder(filePath string) error {
	p := strings.TrimSpace(filePath)
	if p == "" {
		return fmt.Errorf("path is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	if runtime.GOOS != "windows" {
		return fmt.Errorf("open folder is only supported on Windows")
	}
	if _, err := os.Stat(abs); err == nil {
		return exec.Command("explorer.exe", "/select,"+abs).Start()
	}
	return exec.Command("explorer.exe", filepath.Dir(abs)).Start()
}

func conflictPathCandidates(primaryRoot, secondaryRoot, relSlash string, sideNum int) []string {
	relOS := filepath.FromSlash(relSlash)
	suffix := fmt.Sprintf(".conflict%d", sideNum)
	ext := filepath.Ext(relOS)
	stem := strings.TrimSuffix(relOS, ext)

	var out []string
	for _, root := range uniqueNonEmptyRoots(primaryRoot, secondaryRoot) {
		out = append(out,
			filepath.Join(root, relOS+suffix),
			filepath.Join(root, stem+suffix+ext),
		)
	}
	return out
}

func uniqueNonEmptyRoots(a, b string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, r := range []string{a, b} {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		clean := filepath.Clean(r)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func firstExisting(primary string, candidates ...string) string {
	all := append([]string{primary}, candidates...)
	for _, p := range all {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

func copyFileAtomic(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".novasync-resolve-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(tmpName, info.ModTime(), info.ModTime())
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
