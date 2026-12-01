//go:build !windows

package engine

import "sync"

type jobLock struct {
	release func()
}

var (
	inProcLocksMu sync.Mutex
	inProcLocks   = make(map[string]struct{})
)

func acquireJobLock(_ string, jobID string) (*jobLock, error) {
	inProcLocksMu.Lock()
	if _, busy := inProcLocks[jobID]; busy {
		inProcLocksMu.Unlock()
		return nil, ErrJobAlreadyRunning
	}
	inProcLocks[jobID] = struct{}{}
	inProcLocksMu.Unlock()

	return &jobLock{
		release: func() {
			inProcLocksMu.Lock()
			delete(inProcLocks, jobID)
			inProcLocksMu.Unlock()
		},
	}, nil
}
