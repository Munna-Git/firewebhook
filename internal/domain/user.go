package domain

import "time"

// User is a dashboard account.
type User struct {
	ID           string
	Email        string // always lowercase
	PasswordHash string
	CreatedAt    time.Time
}
