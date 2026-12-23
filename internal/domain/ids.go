// Package domain holds FireWebhook's core types and rules. It depends on
// nothing but the standard library: no Gin, no SQL, no HTTP.
package domain

import (
	"crypto/rand"
	"encoding/binary"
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
func NewID(prefix string) string {
	return newID(prefix, time.Now())
}

func newID(prefix string, now time.Time) string {
	var b [16]byte

	// 48-bit millisecond timestamp, big-endian, then 80 random bits.
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(now.UnixMilli())) //nolint:gosec // time is positive
	copy(b[:6], ts[2:])
	if _, err := rand.Read(b[6:]); err != nil {
		panic("domain: crypto/rand unavailable: " + err.Error())
	}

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
