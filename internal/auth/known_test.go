// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package auth

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestAKnownMarkIsForItsOwnAccountAndTime(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	const maxAge = 180 * 24 * time.Hour
	const hash = "$argon2id$v=19$m=65536,t=3,p=1$c2FsdA$a2V5"
	mark := NewKnownMark(secret, "Agent", hash, t0)

	nonce, ok := KnownMark(secret, "agent", hash, mark, t0.Add(time.Hour), maxAge)
	if !ok || nonce == "" {
		t.Fatal("a fresh mark for the account was refused (names compare without case)")
	}
	if again, _ := KnownMark(secret, "AGENT", hash, mark, t0, maxAge); again != nonce {
		t.Error("the same mark gave another nonce")
	}
	if other := NewKnownMark(secret, "agent", hash, t0); other == mark {
		t.Error("two marks came out the same")
	}

	refused := map[string]struct {
		secret   []byte
		username string
		hash     string
		mark     string
		at       time.Time
	}{
		"another account":    {secret, "somebody", hash, mark, t0},
		"another secret":     {[]byte("fedcba9876543210fedcba9876543210"), "agent", hash, mark, t0},
		"too old":            {secret, "agent", hash, mark, t0.Add(maxAge + time.Second)},
		"made in the future": {secret, "agent", hash, NewKnownMark(secret, "agent", hash, t0.Add(time.Hour)), t0},
		"not a mark":         {secret, "agent", hash, "not-a-mark", t0},
		"a new password":     {secret, "agent", "$argon2id$v=19$m=65536,t=3,p=1$c2FsdA$b3RoZXI", mark, t0},
		"empty":              {secret, "agent", hash, "", t0},
	}
	raw, _ := base64.RawURLEncoding.DecodeString(mark)
	raw[0] ^= 1
	refused["changed nonce"] = struct {
		secret   []byte
		username string
		hash     string
		mark     string
		at       time.Time
	}{secret, "agent", hash, base64.RawURLEncoding.EncodeToString(raw), t0}

	for name, c := range refused {
		if _, ok := KnownMark(c.secret, c.username, c.hash, c.mark, c.at, maxAge); ok {
			t.Errorf("%s: the mark was accepted", name)
		}
	}
}
