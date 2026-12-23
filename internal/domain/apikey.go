package domain

import "time"

// APIKey authenticates a backend as one project. Only the SHA-256 Hash of the
// key is stored; the key itself exists only in the creation response.
type APIKey struct {
	ID         string
	ProjectID  string
	Name       string
	Prefix     string // first characters of the key, safe to display
	Hash       []byte
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}
