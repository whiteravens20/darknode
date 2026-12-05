// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"time"
)

// A known-browser mark is what a browser is given when it signs in to an
// account. Signing in to that account again from it is held back only by its
// own failures, never by the slow-down that failures from elsewhere put on the
// account, so nobody can keep a player out by failing in their name.
//
// The mark is a random nonce, the moment it was made and an HMAC of both with
// the account's name and its password hash, keyed with the server secret. It
// names no account in the clear, it is worth nothing for any other account,
// and it cannot be made up without the secret. A new password ends every mark
// given before it, so marks gathered by somebody who once knew a password are
// worth nothing once the player has recovered the account. The server keeps no
// copy: it checks the HMAC.

// knownNonce, knownTime and knownTag are the lengths of the mark's three parts.
const (
	knownNonce = 16
	knownTime  = 8
	knownTag   = sha256.Size
)

// NewKnownMark returns a mark for the account username with the password
// hash it has now, made at now.
func NewKnownMark(secret []byte, username, passwordHash string, now time.Time) string {
	b := make([]byte, knownNonce+knownTime, knownNonce+knownTime+knownTag)
	if _, err := rand.Read(b[:knownNonce]); err != nil {
		panic(err) // crypto/rand does not fail on supported systems
	}
	binary.BigEndian.PutUint64(b[knownNonce:], uint64(now.Unix()))
	return base64.RawURLEncoding.EncodeToString(append(b, knownMAC(secret, username, passwordHash, b)...))
}

// KnownMark checks a mark brought for the account username, whose password
// hash is passwordHash. It reports whether the mark is one this server made
// for that account and that password no longer ago than maxAge, and returns
// the mark's nonce, by which the browser's own failures are counted.
func KnownMark(secret []byte, username, passwordHash, mark string, now time.Time, maxAge time.Duration) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(mark)
	if err != nil || len(b) != knownNonce+knownTime+knownTag {
		return "", false
	}
	body, tag := b[:knownNonce+knownTime], b[knownNonce+knownTime:]
	if !hmac.Equal(tag, knownMAC(secret, username, passwordHash, body)) {
		return "", false
	}
	made := time.Unix(int64(binary.BigEndian.Uint64(body[knownNonce:])), 0)
	if now.Sub(made) > maxAge || made.After(now.Add(time.Minute)) {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(body[:knownNonce]), true
}

// knownMAC binds a mark's nonce and time to one account and one password,
// with a domain of its own so that no other HMAC of the server secret can
// stand in for it. The parts are kept apart by zero bytes, which neither a
// name nor an encoded hash holds, and the body has a fixed length.
func knownMAC(secret []byte, username, passwordHash string, body []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("known-browser"))
	m.Write([]byte{0})
	m.Write([]byte(strings.ToLower(username)))
	m.Write([]byte{0})
	m.Write([]byte(passwordHash))
	m.Write([]byte{0})
	m.Write(body)
	return m.Sum(nil)
}
