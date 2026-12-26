package domain

import "time"

// QueueStats is a snapshot of the delivery queue, for monitoring.
type QueueStats struct {
	Pending  int64 // waiting for their first or next attempt, due or not
	Due      int64 // pending and due now: work the workers should be doing
	InFlight int64 // claimed by a worker
	// OldestDueAge is how long the oldest due delivery has been waiting past
	// its due time. Near zero means workers keep up; growing means they do not
	// (or none are running).
	OldestDueAge time.Duration
}
