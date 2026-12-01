//go:build windows

package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

type jobLock struct {
	release func()
}

func sanitizeLockName(jobID string) string {
	var b strings.Builder
	for _, r := range jobID {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "job"
	}
	return b.String()
}

func acquireJobLock(lockDir, jobID string) (*jobLock, error) {
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	lockPath := filepath.Join(lockDir, sanitizeLockName(jobID)+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %q: %w", lockPath, err)
	}

	h := windows.Handle(f.Fd())
	var ov windows.Overlapped
	err = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ov)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrJobAlreadyRunning
		}
		return nil, fmt.Errorf("lock job %q: %w", jobID, err)
	}

	return &jobLock{
		release: func() {
			var uov windows.Overlapped
			_ = windows.UnlockFileEx(h, 0, 1, 0, &uov)
			_ = f.Close()
		},
	}, nil
}
