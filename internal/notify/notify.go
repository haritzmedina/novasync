package notify

// Notification describes a desktop alert emitted after a sync error or conflict.
type Notification struct {
	Title string
	Body  string
	JobID string
	Level string // "error" | "warning"
}

// Notifier delivers user-facing notifications.
type Notifier interface {
	Notify(n Notification) error
}
