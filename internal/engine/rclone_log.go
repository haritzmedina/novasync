package engine

import (
	"bufio"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

// RcloneStats mirrors the stats object embedded in rclone --use-json-log output.
type RcloneStats struct {
	Bytes       int64   `json:"bytes"`
	Transfers   int64   `json:"transfers"`
	Deletes     int64   `json:"deletes"`
	Errors      int64   `json:"errors"`
	Checks      int64   `json:"checks"`
	ElapsedTime float64 `json:"elapsedTime"`
}

// RcloneLogEntry represents a single JSON log line emitted by rclone --use-json-log.
type RcloneLogEntry struct {
	Level  string       `json:"level"`
	Msg    string       `json:"msg"`
	Object string       `json:"object"`
	Size   int64        `json:"size"`
	Time   time.Time    `json:"time"`
	Stats  *RcloneStats `json:"stats"`
}

// RcloneLogSummary aggregates metrics and errors parsed from rclone's JSON log stream.
type RcloneLogSummary struct {
	FilesTransferred   int64
	FilesDeleted       int64
	BytesTransferred   int64
	DryRunCopies       int64
	DryRunDeletes      int64
	DryRunBytes        int64
	Errors             int64
	HasStats           bool
	MaxDeleteTriggered bool
	LastError          string
	RawNonJSON         []string
}

// ParseRcloneLogLine decodes a single rclone JSON log line into a normalized ProgressEvent.
func ParseRcloneLogLine(line string) (ProgressEvent, *RcloneStats, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return ProgressEvent{}, nil, false
	}

	var entry RcloneLogEntry
	if err := json.Unmarshal([]byte(trimmed), &entry); err != nil {
		return ProgressEvent{}, nil, false
	}

	ts := entry.Time
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	level := strings.ToLower(strings.TrimSpace(entry.Level))
	if level == "" {
		level = "info"
	}

	cleanMsg := strings.TrimSpace(stripANSI(entry.Msg))
	action := classifyRcloneMessage(level, cleanMsg, entry.Stats != nil)
	if action == "stats" || strings.Contains(strings.ToLower(cleanMsg), "bisync is in beta") {
		level = "info"
	}
	ev := ProgressEvent{
		Time:    ts,
		Level:   level,
		Action:  action,
		RelPath: entry.Object,
		Size:    entry.Size,
		Detail:  cleanMsg,
	}
	return ev, entry.Stats, true
}

func classifyRcloneMessage(level, msg string, hasStats bool) string {
	lower := strings.ToLower(msg)
	switch {
	case hasStats:
		return "stats"
	case strings.Contains(lower, "skipped copy") || strings.Contains(lower, "skipped update"):
		return "skipped_copy"
	case strings.Contains(lower, "skipped delete"):
		return "skipped_delete"
	case strings.Contains(lower, "copied"):
		return "copied"
	case strings.Contains(lower, "deleted") && !strings.Contains(lower, "not deleting"):
		return "deleted"
	case level == "error" || strings.Contains(lower, "fatal") || strings.Contains(lower, "max delete") || strings.Contains(lower, "max-delete"):
		return "error"
	default:
		return "info"
	}
}

func isMaxDeleteMessage(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "max-delete") ||
		strings.Contains(lower, "max delete") ||
		strings.Contains(lower, "too many deletes") ||
		strings.Contains(lower, "all files were changed") ||
		strings.Contains(lower, "not deleting files as io errors") ||
		strings.Contains(lower, "exceeded max delete")
}

// StreamRcloneLogs reads rclone JSON log lines from r, invokes onEvent for each parsed event,
// and returns an aggregated summary.
func StreamRcloneLogs(r io.Reader, onEvent func(ProgressEvent)) RcloneLogSummary {
	var summary RcloneLogSummary
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		ev, stats, ok := ParseRcloneLogLine(line)
		if !ok {
			if t := strings.TrimSpace(stripANSI(line)); t != "" {
				summary.RawNonJSON = append(summary.RawNonJSON, t)
				if isMaxDeleteMessage(t) {
					summary.MaxDeleteTriggered = true
				}
			}
			continue
		}

		if isMaxDeleteMessage(ev.Detail) {
			summary.MaxDeleteTriggered = true
			summary.LastError = ev.Detail
		}

		switch ev.Action {
		case "skipped_copy":
			summary.DryRunCopies++
			if ev.Size > 0 {
				summary.DryRunBytes += ev.Size
			}
		case "skipped_delete":
			summary.DryRunDeletes++
		case "error":
			summary.Errors++
			if ev.Detail != "" && !summary.MaxDeleteTriggered {
				summary.LastError = ev.Detail
			}
		}

		if stats != nil {
			summary.HasStats = true
			summary.FilesTransferred = stats.Transfers
			summary.FilesDeleted = stats.Deletes
			summary.BytesTransferred = stats.Bytes
			if stats.Errors > summary.Errors {
				summary.Errors = stats.Errors
			}
		}

		if onEvent != nil {
			onEvent(ev)
		}
	}

	return summary
}
