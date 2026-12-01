package engine

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"novasync/internal/store"
)

// Obscurer obscures plaintext passwords in the format expected by rclone config env vars.
type Obscurer func(ctx context.Context, plain string) (string, error)

// NewRcloneObscurer returns an Obscurer backed by `rclone obscure -` via stdin.
func NewRcloneObscurer(binaryPath string) Obscurer {
	return func(ctx context.Context, plain string) (string, error) {
		if plain == "" {
			return "", nil
		}
		cmd := exec.CommandContext(ctx, binaryPath, "obscure", "-")
		hideWindow(cmd)
		cmd.Stdin = strings.NewReader(plain)
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("rclone obscure failed: %w (%s)", err, strings.TrimSpace(errBuf.String()))
		}
		return strings.TrimSpace(out.String()), nil
	}
}

func isLocalFilesystemEndpoint(ep EndpointSpec) bool {
	if ep.Connection.Type == store.ConnLocal {
		return true
	}
	return ep.Connection.Type == store.ConnNFS && strings.ToLower(strings.TrimSpace(ep.Extra.NFSMode)) != "sftp"
}

// BuildRemoteSpec translates an EndpointSpec into an rclone target string and process env vars.
// No plaintext config file is ever written to disk.
func BuildRemoteSpec(ctx context.Context, remoteName string, ep EndpointSpec, obscure Obscurer) (string, []string, error) {
	r := sanitizeRemoteName(remoteName)
	if r == "" {
		return "", nil, fmt.Errorf("remote name must not be empty")
	}

	if isLocalFilesystemEndpoint(ep) {
		p := joinLocalPath(ep.Connection.BasePath, ep.SubPath)
		return p, nil, nil
	}

	prefix := "RCLONE_CONFIG_" + r + "_"
	var env []string
	addEnv := func(key, val string) {
		if val != "" {
			env = append(env, prefix+key+"="+val)
		}
	}
	obscureOrErr := func(plain string) (string, error) {
		if plain == "" {
			return "", nil
		}
		if obscure == nil {
			return "", fmt.Errorf("obscurer function is required for %s password", ep.Connection.Type)
		}
		return obscure(ctx, plain)
	}

	switch ep.Connection.Type {
	case store.ConnSMB:
		addEnv("TYPE", "smb")
		addEnv("HOST", ep.Connection.Host)
		if ep.Connection.Port > 0 {
			addEnv("PORT", strconv.Itoa(ep.Connection.Port))
		}
		addEnv("USER", ep.Connection.Username)
		if ep.Secret.Password != "" {
			obs, err := obscureOrErr(ep.Secret.Password)
			if err != nil {
				return "", nil, err
			}
			addEnv("PASS", obs)
		}
		addEnv("DOMAIN", ep.Extra.Domain)
		return r + ":" + joinSlashPath(false, ep.Connection.BasePath, ep.SubPath), env, nil

	case store.ConnSFTP, store.ConnNFS:
		addEnv("TYPE", "sftp")
		addEnv("HOST", ep.Connection.Host)
		if ep.Connection.Port > 0 {
			addEnv("PORT", strconv.Itoa(ep.Connection.Port))
		}
		addEnv("USER", ep.Connection.Username)
		if ep.Secret.Password != "" {
			obs, err := obscureOrErr(ep.Secret.Password)
			if err != nil {
				return "", nil, err
			}
			addEnv("PASS", obs)
		}
		addEnv("KEY_PEM", ep.Secret.SSHKeyPEM)
		addEnv("KEY_FILE", ep.Secret.SSHKeyFile)
		if ep.Secret.SSHKeyPass != "" {
			obs, err := obscureOrErr(ep.Secret.SSHKeyPass)
			if err != nil {
				return "", nil, err
			}
			addEnv("KEY_FILE_PASS", obs)
		}
		baseTrim := strings.TrimSpace(ep.Connection.BasePath)
		subTrim := strings.TrimSpace(ep.SubPath)
		preserveLeading := strings.HasPrefix(baseTrim, "/") || (baseTrim == "" && strings.HasPrefix(subTrim, "/"))
		return r + ":" + joinSlashPath(preserveLeading, ep.Connection.BasePath, ep.SubPath), env, nil

	case store.ConnFTP:
		addEnv("TYPE", "ftp")
		addEnv("HOST", ep.Connection.Host)
		if ep.Connection.Port > 0 {
			addEnv("PORT", strconv.Itoa(ep.Connection.Port))
		}
		addEnv("USER", ep.Connection.Username)
		if ep.Secret.Password != "" {
			obs, err := obscureOrErr(ep.Secret.Password)
			if err != nil {
				return "", nil, err
			}
			addEnv("PASS", obs)
		}
		switch strings.ToLower(strings.TrimSpace(ep.Extra.TLSMode)) {
		case "explicit":
			addEnv("EXPLICIT_TLS", "true")
		case "implicit":
			addEnv("TLS", "true")
		}
		return r + ":" + joinSlashPath(false, ep.Connection.BasePath, ep.SubPath), env, nil

	case store.ConnS3:
		addEnv("TYPE", "s3")
		provider := strings.TrimSpace(ep.Extra.Provider)
		if provider == "" {
			provider = "Other"
		}
		addEnv("PROVIDER", provider)
		addEnv("ACCESS_KEY_ID", ep.Secret.S3AccessKeyID)
		// rclone S3 expects SECRET_ACCESS_KEY un-obscured.
		addEnv("SECRET_ACCESS_KEY", ep.Secret.S3SecretKey)
		addEnv("REGION", ep.Extra.Region)
		addEnv("ENDPOINT", ep.Extra.Endpoint)
		addEnv("ENV_AUTH", "false")
		return r + ":" + joinSlashPath(false, ep.Extra.Bucket, ep.Connection.BasePath, ep.SubPath), env, nil

	default:
		return "", nil, fmt.Errorf("unsupported connection type %q", ep.Connection.Type)
	}
}

func sanitizeRemoteName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(name)) {
		switch {
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
		case r == '-':
			b.WriteByte('_')
		}
	}
	return b.String()
}

func joinLocalPath(base, sub string) string {
	base = strings.TrimSpace(base)
	sub = strings.TrimSpace(sub)
	switch {
	case base == "" && sub == "":
		return "."
	case base == "":
		return filepath.Clean(sub)
	case sub == "":
		return filepath.Clean(base)
	default:
		return filepath.Join(base, filepath.FromSlash(sub))
	}
}

func joinSlashPath(preserveLeadingSlash bool, parts ...string) string {
	var cleaned []string
	for _, p := range parts {
		p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
		p = strings.Trim(p, "/")
		if p != "" {
			cleaned = append(cleaned, p)
		}
	}
	joined := path.Join(cleaned...)
	if preserveLeadingSlash {
		if joined == "" {
			return "/"
		}
		return "/" + joined
	}
	return joined
}
