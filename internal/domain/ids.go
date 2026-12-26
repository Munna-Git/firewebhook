// Package domain holds FireWebhook's core types and rules. It depends on
// nothing but the standard library: no Gin, no SQL, no HTTP.
package domain

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"time"
)

// ID prefixes. The prefix tells a human (and a log search) what an ID is.
const (
	PrefixUser     = "usr"
	PrefixProject  = "prj"
	PrefixAPIKey   = "key"
	PrefixEndpoint = "ep"
	PrefixSecret   = "sec"
	PrefixEvent    = "evt"
	PrefixDelivery = "dlv"
	PrefixAttempt  = "att"
	PrefixAudit    = "aud"
)

// Crockford's base32 alphabet: no I, L, O or U, so IDs are hard to misread.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID returns "<prefix>_<ULID>", for example "evt_01HZX3K9Q2W8N4V7B6M5T1R0YD".
// The ULID part sorts by creation time, which is what makes keyset
// pagination ("ORDER BY id DESC") return newest-first.
//
// IDs are strictly increasing within one process, even when several are
// created in the same millisecond (the ULID spec's "monotonic" mode): inside a
// millisecond the random part is incremented instead of re-rolled. Across
// processes the order within a single millisecond is arbitrary, which is fine
// for pagination because the ID order is still a consistent total order.
func NewID(prefix string) string {
	return newID(prefix, time.Now())
}

var (
	idMu     sync.Mutex
	idLastMS uint64
	idRand   [10]byte
)

func newID(prefix string, now time.Time) string {
	ms := uint64(now.UnixMilli()) //nolint:gosec // time is positive

	idMu.Lock()
	if ms > idLastMS {
		idLastMS = ms
		fillRandom(idRand[:])
	} else {
		// Same millisecond, or the clock stepped backwards: keep counting up
		// from the last ID so order is never violated.
		if increment(idRand[:]) {
			idLastMS++ // 2^80 IDs in one millisecond: carry into the timestamp
			fillRandom(idRand[:])
		}
	}
	var b [16]byte
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], idLastMS)
	copy(b[:6], ts[2:])
	copy(b[6:], idRand[:])
	idMu.Unlock()

	// Encode the 128 bits as 26 base32 characters, least significant first.
	hi := binary.BigEndian.Uint64(b[:8])
	lo := binary.BigEndian.Uint64(b[8:])
	var out [26]byte
	for i := 25; i >= 0; i-- {
		out[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return prefix + "_" + string(out[:])
}

func fillRandom(b []byte) {
	if _, err := rand.Read(b); err != nil {
		panic("domain: crypto/rand unavailable: " + err.Error())
	}
}

// increment adds one to a big-endian number and reports whether it overflowed.
func increment(b []byte) (overflow bool) {
	for i := len(b) - 1; i >= 0; i-- {
		b[i]++
		if b[i] != 0 {
			return false
		}
	}
	return true
}
