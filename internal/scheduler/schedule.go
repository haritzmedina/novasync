package scheduler

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// TriggerKind identifies one Task Scheduler trigger type.
type TriggerKind string

const (
	TriggerLogon           TriggerKind = "logon"
	TriggerBoot            TriggerKind = "boot"
	TriggerIntervalMinutes TriggerKind = "interval_minutes"
	TriggerIntervalHours   TriggerKind = "interval_hours"
	TriggerDaily           TriggerKind = "daily"
	TriggerWeekly          TriggerKind = "weekly"
)

var weekdayOrder = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

var weekdayShortES = map[string]string{
	"mon": "L",
	"tue": "M",
	"wed": "X",
	"thu": "J",
	"fri": "V",
	"sat": "S",
	"sun": "D",
}

// Trigger defines one automatic execution trigger for a job.
type Trigger struct {
	Kind         TriggerKind `json:"kind"`
	Interval     int         `json:"interval,omitempty"`
	StartTime    string      `json:"start_time,omitempty"`    // HH:MM (24h)
	DaysOfWeek   []string    `json:"days_of_week,omitempty"`  // mon,tue,wed,thu,fri,sat,sun
	DelaySeconds int         `json:"delay_seconds,omitempty"` // optional delay for logon/boot
}

// Schedule holds zero or more triggers for a job. An empty Triggers slice means manual-only.
type Schedule struct {
	Triggers []Trigger `json:"triggers"`
}

// IsManual reports whether the schedule has no automatic triggers.
func (s Schedule) IsManual() bool {
	return len(s.Triggers) == 0
}

// Validate normalizes and validates every trigger in the schedule.
func (s *Schedule) Validate() error {
	for i := range s.Triggers {
		if err := normalizeAndValidateTrigger(&s.Triggers[i]); err != nil {
			return fmt.Errorf("trigger #%d: %w", i+1, err)
		}
	}
	return nil
}

func normalizeAndValidateTrigger(t *Trigger) error {
	switch t.Kind {
	case TriggerLogon, TriggerBoot:
		if t.DelaySeconds < 0 || t.DelaySeconds > 3600 {
			return fmt.Errorf("delay_seconds must be between 0 and 3600, got %d", t.DelaySeconds)
		}
		t.Interval = 0
		t.StartTime = ""
		t.DaysOfWeek = nil
		return nil

	case TriggerIntervalMinutes:
		if t.Interval < 1 || t.Interval > 1439 {
			return fmt.Errorf("minute interval must be between 1 and 1439, got %d", t.Interval)
		}
		if strings.TrimSpace(t.StartTime) == "" {
			t.StartTime = "00:00"
		} else {
			norm, err := normalizeHHMM(t.StartTime)
			if err != nil {
				return err
			}
			t.StartTime = norm
		}
		t.DaysOfWeek = nil
		t.DelaySeconds = 0
		return nil

	case TriggerIntervalHours:
		if t.Interval < 1 || t.Interval > 24 {
			return fmt.Errorf("hour interval must be between 1 and 24, got %d", t.Interval)
		}
		if strings.TrimSpace(t.StartTime) == "" {
			t.StartTime = "00:00"
		} else {
			norm, err := normalizeHHMM(t.StartTime)
			if err != nil {
				return err
			}
			t.StartTime = norm
		}
		t.DaysOfWeek = nil
		t.DelaySeconds = 0
		return nil

	case TriggerDaily:
		if strings.TrimSpace(t.StartTime) == "" {
			t.StartTime = "03:00"
		}
		norm, err := normalizeHHMM(t.StartTime)
		if err != nil {
			return err
		}
		t.StartTime = norm
		t.Interval = 0
		t.DaysOfWeek = nil
		t.DelaySeconds = 0
		return nil

	case TriggerWeekly:
		if strings.TrimSpace(t.StartTime) == "" {
			t.StartTime = "03:00"
		}
		norm, err := normalizeHHMM(t.StartTime)
		if err != nil {
			return err
		}
		t.StartTime = norm
		days, err := normalizeDays(t.DaysOfWeek)
		if err != nil {
			return err
		}
		t.DaysOfWeek = days
		t.Interval = 0
		t.DelaySeconds = 0
		return nil

	default:
		return fmt.Errorf("unsupported trigger kind %q", t.Kind)
	}
}

func normalizeHHMM(raw string) (string, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid time %q (expected HH:MM)", raw)
	}
	hh, errH := strconv.Atoi(parts[0])
	mm, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return "", fmt.Errorf("invalid time %q (expected 00:00..23:59)", raw)
	}
	return fmt.Sprintf("%02d:%02d", hh, mm), nil
}

func normalizeDays(days []string) ([]string, error) {
	seen := make(map[string]bool)
	for _, d := range days {
		k := strings.ToLower(strings.TrimSpace(d))
		if _, ok := weekdayShortES[k]; !ok {
			return nil, fmt.Errorf("invalid weekday %q", d)
		}
		seen[k] = true
	}
	var out []string
	for _, k := range weekdayOrder {
		if seen[k] {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("weekly trigger requires at least one weekday")
	}
	return out, nil
}

// ParseSchedule parses persisted schedules (JSON multi-trigger, legacy string, or empty/manual).
func ParseSchedule(raw string) (Schedule, error) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if lower == "" || lower == "none" || lower == "manual" {
		return Schedule{}, nil
	}

	if strings.HasPrefix(trimmed, "{") {
		var sched Schedule
		if err := json.Unmarshal([]byte(trimmed), &sched); err != nil {
			return Schedule{}, fmt.Errorf("parse schedule json: %w", err)
		}
		if err := sched.Validate(); err != nil {
			return Schedule{}, err
		}
		return sched, nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var triggers []Trigger
		if err := json.Unmarshal([]byte(trimmed), &triggers); err != nil {
			return Schedule{}, fmt.Errorf("parse triggers json: %w", err)
		}
		sched := Schedule{Triggers: triggers}
		if err := sched.Validate(); err != nil {
			return Schedule{}, err
		}
		return sched, nil
	}

	// Legacy single-string format: every:Nm, every:Nh, daily:HH:MM
	if strings.HasPrefix(lower, "every:") {
		val := strings.TrimPrefix(lower, "every:")
		switch {
		case strings.HasSuffix(val, "m"):
			n, err := strconv.Atoi(strings.TrimSuffix(val, "m"))
			if err != nil {
				return Schedule{}, fmt.Errorf("invalid minute interval %q", raw)
			}
			sched := Schedule{Triggers: []Trigger{{Kind: TriggerIntervalMinutes, Interval: n, StartTime: "00:00"}}}
			return sched, sched.Validate()
		case strings.HasSuffix(val, "h"):
			n, err := strconv.Atoi(strings.TrimSuffix(val, "h"))
			if err != nil {
				return Schedule{}, fmt.Errorf("invalid hour interval %q", raw)
			}
			sched := Schedule{Triggers: []Trigger{{Kind: TriggerIntervalHours, Interval: n, StartTime: "00:00"}}}
			return sched, sched.Validate()
		default:
			return Schedule{}, fmt.Errorf("invalid interval unit in %q (expected m or h)", raw)
		}
	}

	if strings.HasPrefix(lower, "daily:") {
		hm := strings.TrimPrefix(lower, "daily:")
		sched := Schedule{Triggers: []Trigger{{Kind: TriggerDaily, StartTime: hm}}}
		return sched, sched.Validate()
	}

	return Schedule{}, fmt.Errorf("unrecognized schedule format %q", raw)
}

// String serializes the Schedule for SQLite persistence ("" for manual-only).
func (s Schedule) String() string {
	if len(s.Triggers) == 0 {
		return ""
	}
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// HumanLabel returns a user-friendly Spanish label for one Trigger.
func (t Trigger) HumanLabel() string {
	switch t.Kind {
	case TriggerLogon:
		if t.DelaySeconds > 0 {
			return fmt.Sprintf("Al iniciar sesión (+%ds)", t.DelaySeconds)
		}
		return "Al iniciar sesión"
	case TriggerBoot:
		if t.DelaySeconds > 0 {
			return fmt.Sprintf("Al iniciar el equipo (+%ds)", t.DelaySeconds)
		}
		return "Al iniciar el equipo"
	case TriggerIntervalMinutes:
		unit := "min"
		base := t.StartTime
		if base == "" {
			base = "00:00"
		}
		return fmt.Sprintf("Cada %d %s (desde %s)", t.Interval, unit, base)
	case TriggerIntervalHours:
		base := t.StartTime
		if base == "" {
			base = "00:00"
		}
		if t.Interval == 1 {
			return fmt.Sprintf("Cada hora (desde %s)", base)
		}
		return fmt.Sprintf("Cada %d h (desde %s)", t.Interval, base)
	case TriggerDaily:
		return fmt.Sprintf("Diario a las %s", t.StartTime)
	case TriggerWeekly:
		var labels []string
		for _, d := range t.DaysOfWeek {
			if s, ok := weekdayShortES[d]; ok {
				labels = append(labels, s)
			}
		}
		return fmt.Sprintf("Semanal (%s) a las %s", strings.Join(labels, ", "), t.StartTime)
	default:
		return "Desconocido"
	}
}

// HumanLabel returns a concise Spanish summary for the full schedule.
func (s Schedule) HumanLabel() string {
	if len(s.Triggers) == 0 {
		return "Solo manual"
	}
	first := s.Triggers[0].HumanLabel()
	if len(s.Triggers) == 1 {
		return first
	}
	return fmt.Sprintf("%s (+%d más)", first, len(s.Triggers)-1)
}
