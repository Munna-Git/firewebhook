package domain

import "time"

// Project is the tenant boundary: every other resource belongs to exactly one.
type Project struct {
	ID          string
	OwnerUserID string
	Name        string
	Settings    ProjectSettings
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProjectSettings are the per-project delivery knobs. The JSON tags are the
// stored (jsonb) and API representation.
type ProjectSettings struct {
	MaxAttempts    int `json:"max_attempts"`
	TimeoutSeconds int `json:"timeout_seconds"`
	RetentionDays  int `json:"retention_days"`
}

// Limits for ProjectSettings. They match docs/openapi.yaml.
const (
	MinMaxAttempts    = 1
	MaxMaxAttempts    = 12
	MinTimeoutSeconds = 1
	MaxTimeoutSeconds = 30
	MinRetentionDays  = 1
	MaxRetentionDays  = 90
)

// DefaultProjectSettings returns the settings a new project starts with.
func DefaultProjectSettings() ProjectSettings {
	return ProjectSettings{MaxAttempts: 8, TimeoutSeconds: 10, RetentionDays: 30}
}

// Validate reports every out-of-range setting.
func (s ProjectSettings) Validate() []FieldError {
	var errs []FieldError
	if s.MaxAttempts < MinMaxAttempts || s.MaxAttempts > MaxMaxAttempts {
		errs = append(errs, FieldError{"settings.max_attempts", "must be between 1 and 12"})
	}
	if s.TimeoutSeconds < MinTimeoutSeconds || s.TimeoutSeconds > MaxTimeoutSeconds {
		errs = append(errs, FieldError{"settings.timeout_seconds", "must be between 1 and 30"})
	}
	if s.RetentionDays < MinRetentionDays || s.RetentionDays > MaxRetentionDays {
		errs = append(errs, FieldError{"settings.retention_days", "must be between 1 and 90"})
	}
	return errs
}
