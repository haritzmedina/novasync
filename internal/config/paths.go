package config

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	defaultRclonePath   = `D:\Installers\rclone.exe`
	defaultRobocopyPath = `C:\Windows\System32\Robocopy.exe`
)

// DefaultDBPath returns the shared SQLite database path under %USERPROFILE%\.novasync\novasync.db
// (non-virtualized across both MSIX Store and standard Windows installs), or the NOVASYNC_DB
// environment override when set. If a legacy %LOCALAPPDATA%\NovaSync\novasync.db exists and the
// shared path does not yet exist, it is migrated automatically.
func DefaultDBPath() string {
	if env := strings.TrimSpace(os.Getenv("NOVASYNC_DB")); env != "" {
		return env
	}
	home := strings.TrimSpace(os.Getenv("USERPROFILE"))
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			home = h
		} else {
			home = "."
		}
	}
	sharedDir := filepath.Join(home, ".novasync")
	sharedDB := filepath.Join(sharedDir, "novasync.db")
	migrateLegacyDataIfNeeded(sharedDir, sharedDB)
	return sharedDB
}

func migrateLegacyDataIfNeeded(sharedDir, sharedDB string) {
	if isFile(sharedDB) {
		return
	}
	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localApp == "" {
		return
	}
	legacyDir := filepath.Join(localApp, "NovaSync")
	legacyDB := filepath.Join(legacyDir, "novasync.db")
	if !isFile(legacyDB) {
		return
	}
	if err := os.MkdirAll(sharedDir, 0o700); err != nil {
		return
	}
	for _, name := range []string{"novasync.db", "novasync.db-wal", "novasync.db-shm"} {
		src := filepath.Join(legacyDir, name)
		if isFile(src) {
			_ = copyFile(src, filepath.Join(sharedDir, name))
		}
	}
	legacyBisync := filepath.Join(legacyDir, "bisync")
	if info, err := os.Stat(legacyBisync); err == nil && info.IsDir() {
		_ = copyDir(legacyBisync, filepath.Join(sharedDir, "bisync"))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDir(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		return copyFile(path, target)
	})
}

// DefaultBisyncWorkdir returns the default rclone bisync state directory for a job.
func DefaultBisyncWorkdir(jobID string) string {
	return filepath.Join(filepath.Dir(DefaultDBPath()), "bisync", jobID)
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// ResolveRclonePath locates the rclone binary from explicit override, NOVASYNC_RCLONE,
// beside the running executable, the default local installer path, or PATH.
func ResolveRclonePath(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		if isFile(p) {
			return p, nil
		}
		return "", fmt.Errorf("rclone binary not found at override path %q", p)
	}
	if p := strings.TrimSpace(os.Getenv("NOVASYNC_RCLONE")); p != "" {
		if isFile(p) {
			return p, nil
		}
		return "", fmt.Errorf("rclone binary not found at NOVASYNC_RCLONE=%q", p)
	}
	if exeDir := executableDir(); exeDir != "" {
		bundled := filepath.Join(exeDir, "rclone.exe")
		if isFile(bundled) {
			return bundled, nil
		}
	}
	if isFile(defaultRclonePath) {
		return defaultRclonePath, nil
	}
	if p, err := exec.LookPath("rclone"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("rclone binary not found (checked %s and PATH)", defaultRclonePath)
}

// ResolveRobocopyPath locates robocopy.exe from explicit override, System32, or PATH.
func ResolveRobocopyPath(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		if isFile(p) {
			return p, nil
		}
		return "", fmt.Errorf("robocopy binary not found at override path %q", p)
	}
	if isFile(defaultRobocopyPath) {
		return defaultRobocopyPath, nil
	}
	if p, err := exec.LookPath("robocopy"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("robocopy binary not found (checked %s and PATH)", defaultRobocopyPath)
}

// ResolveCLIPath locates novasync-cli.exe from explicit override, beside the running
// executable, local bin/, or PATH.
func ResolveCLIPath(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		if isFile(p) {
			return filepath.Abs(p)
		}
		return "", fmt.Errorf("novasync-cli binary not found at override path %q", p)
	}
	if exeDir := executableDir(); exeDir != "" {
		sibling := filepath.Join(exeDir, "novasync-cli.exe")
		if isFile(sibling) {
			return filepath.Abs(sibling)
		}
	}
	localBin := filepath.Join("bin", "novasync-cli.exe")
	if isFile(localBin) {
		return filepath.Abs(localBin)
	}
	if p, err := exec.LookPath("novasync-cli"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("novasync-cli.exe not found (checked exe dir, bin\\novasync-cli.exe, and PATH)")
}

// ResolveRunnerPath locates the GUI-subsystem executable (novasync.exe) for silent
// scheduled task execution without spawning a console window, falling back to novasync-cli.
func ResolveRunnerPath(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		if isFile(p) {
			return filepath.Abs(p)
		}
		return "", fmt.Errorf("runner binary not found at override path %q", p)
	}
	if exeDir := executableDir(); exeDir != "" {
		gui := filepath.Join(exeDir, "novasync.exe")
		if isFile(gui) {
			return filepath.Abs(gui)
		}
	}
	localGUI := filepath.Join("bin", "novasync.exe")
	if isFile(localGUI) {
		return filepath.Abs(localGUI)
	}
	return ResolveCLIPath("")
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
