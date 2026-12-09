// Package notify tells the admin, outside Warden, what happened to the
// servers: Discord, ntfy, Gotify or a signed JSON webhook. Messages are built
// from the journal's events and their text is rendered here (French or
// English), since it leaves Warden.
package notify

import "time"

// Event is a journal event about to be notified.
type Event struct {
	ID         int64
	At         time.Time
	ServerID   string
	ServerName string
	Kind       string
	Details    map[string]any
}

// Message is what a destination receives.
type Message struct {
	Category string
	Title    string
	Body     string
	URL      string // the server's page; "" without a public URL
	Severity string // critical | warning | info
	Event    Event
}

// CategoryOf maps a journal event to the category a destination ticks
// (config.NotifyCategories). Events outside every category are never sent.
func CategoryOf(kind string, details map[string]any) (string, bool) {
	switch kind {
	case "crash", "gave_up", "image_failed", "backup_failed", "backup_done", "restore_failed",
		"version_failed", "log_pattern", "lag", "log_error", "task_failed":
		return kind, true
	case "crash_report":
		return "log_error", true
	case "autostart":
		return "started", true
	case "stopped_ingame":
		return "stopped", true
	case "task_done":
		if details["action"] == "restart" {
			return "started", true
		}
	}
	return "", false
}

func severityOf(category string) string {
	switch category {
	case "crash", "gave_up", "image_failed":
		return "critical"
	case "backup_failed", "restore_failed", "version_failed", "log_pattern", "lag", "log_error", "task_failed":
		return "warning"
	}
	return "info"
}
