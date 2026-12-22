package main

import (
	"crypto/rand"
	"time"
)

// Crockford base32 (no I,L,O,U) — ULID alphabet.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// eventIDAt returns "evt_" + a 26-char ULID (48-bit ms timestamp + 80-bit randomness).
// Lexicographically sortable by time, so it doubles as the API cursor (INTERFACES §1).
func eventIDAt(t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	_, _ = rand.Read(b[6:])

	// encode 16 bytes (128 bits) as 26 base32 chars
	out := make([]byte, 26)
	// first char uses top 3 bits (timestamp is 48 bits -> 10 chars), standard ULID bit layout
	out[0] = crockford[(b[0]&0xE0)>>5]
	out[1] = crockford[b[0]&0x1F]
	out[2] = crockford[(b[1]&0xF8)>>3]
	out[3] = crockford[((b[1]&0x07)<<2)|((b[2]&0xC0)>>6)]
	out[4] = crockford[(b[2]&0x3E)>>1]
	out[5] = crockford[((b[2]&0x01)<<4)|((b[3]&0xF0)>>4)]
	out[6] = crockford[((b[3]&0x0F)<<1)|((b[4]&0x80)>>7)]
	out[7] = crockford[(b[4]&0x7C)>>2]
	out[8] = crockford[((b[4]&0x03)<<3)|((b[5]&0xE0)>>5)]
	out[9] = crockford[b[5]&0x1F]
	out[10] = crockford[(b[6]&0xF8)>>3]
	out[11] = crockford[((b[6]&0x07)<<2)|((b[7]&0xC0)>>6)]
	out[12] = crockford[(b[7]&0x3E)>>1]
	out[13] = crockford[((b[7]&0x01)<<4)|((b[8]&0xF0)>>4)]
	out[14] = crockford[((b[8]&0x0F)<<1)|((b[9]&0x80)>>7)]
	out[15] = crockford[(b[9]&0x7C)>>2]
	out[16] = crockford[((b[9]&0x03)<<3)|((b[10]&0xE0)>>5)]
	out[17] = crockford[b[10]&0x1F]
	out[18] = crockford[(b[11]&0xF8)>>3]
	out[19] = crockford[((b[11]&0x07)<<2)|((b[12]&0xC0)>>6)]
	out[20] = crockford[(b[12]&0x3E)>>1]
	out[21] = crockford[((b[12]&0x01)<<4)|((b[13]&0xF0)>>4)]
	out[22] = crockford[((b[13]&0x0F)<<1)|((b[14]&0x80)>>7)]
	out[23] = crockford[(b[14]&0x7C)>>2]
	out[24] = crockford[((b[14]&0x03)<<3)|((b[15]&0xE0)>>5)]
	out[25] = crockford[b[15]&0x1F]
	return "evt_" + string(out)
}
