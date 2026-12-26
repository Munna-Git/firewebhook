package domain

import "time"

// RetryPolicy decides how long to wait before the next attempt.
type RetryPolicy struct {
	// Schedule[i] is the base delay after the (i+1)-th failed attempt. After the
	// last entry, the last delay repeats.
	Schedule []time.Duration
	// Jitter spreads each delay by +/- this fraction (0.2 = plus or minus 20%),
	// so a burst of failures does not retry in lockstep.
	Jitter float64
	// MaxDelay caps every delay, including one requested by Retry-After.
	MaxDelay time.Duration
}

// DefaultRetryPolicy is 5s, 30s, 2m, 10m, 1h, 6h, 24h with 20% jitter. With
// the default of 8 attempts per delivery, that is the whole schedule.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		Schedule: []time.Duration{
			5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute,
			time.Hour, 6 * time.Hour, 24 * time.Hour,
		},
		Jitter:   0.2,
		MaxDelay: 24 * time.Hour,
	}
}

// Delay returns how long to wait after failedAttempts failed attempts
// (1 means the first attempt just failed). retryAfter is what the receiver
// asked for (zero if nothing); the result is the larger of that and the
// jittered schedule delay, capped at MaxDelay. rnd must be in [0, 1) and is
// passed in so the function stays pure and testable.
func (p RetryPolicy) Delay(failedAttempts int, retryAfter time.Duration, rnd float64) time.Duration {
	if len(p.Schedule) == 0 {
		return retryAfter
	}
	i := failedAttempts - 1
	if i < 0 {
		i = 0
	}
	if i >= len(p.Schedule) {
		i = len(p.Schedule) - 1
	}

	if rnd < 0 {
		rnd = 0
	}
	if rnd > 1 {
		rnd = 1
	}
	factor := 1 - p.Jitter + 2*p.Jitter*rnd
	d := time.Duration(float64(p.Schedule[i]) * factor)

	if retryAfter > d {
		d = retryAfter
	}
	if p.MaxDelay > 0 && d > p.MaxDelay {
		d = p.MaxDelay
	}
	return d
}
