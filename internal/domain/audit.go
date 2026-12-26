package domain

import "time"

// AuditEntry records an important administrative action.
type AuditEntry struct {
	ID        string
	ProjectID string
	Actor     string // "user:<id>" or "api_key:<id>"
	Action    string // for example "endpoint.secret_read"
	Target    string // the affected resource ID
	CreatedAt time.Time
}
