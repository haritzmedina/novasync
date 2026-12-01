package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	defaultRclonePath   = `D:\Installers\rclone.exe`
	defaultRobocopyPath = `C:\Windows\System32\Robocopy.exe`
)

// DefaultDBPath returns the SQLite database path under %LOCALAPPDATA%\NovaSync\novasync.db,
// or the NOVASYNC_DB environment override when set.
func DefaultDBPath() string {
	if env := strings.TrimSpace(os.Getenv("NOVASYNC_DB")); env != "" {
		return env
	}
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			base = cfgDir
		} else {
			base = "."
		}
	}
	return filepath.Join(base, "NovaSync", "novasync.db")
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
