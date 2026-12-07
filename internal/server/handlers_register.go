// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/whiteravens20/darknode/internal/auth"
	"github.com/whiteravens20/darknode/internal/config"
	"github.com/whiteravens20/darknode/internal/store"
)

// Account name and password limits.
const (
	minUsername = 3
	maxUsername = 24
	minPassword = 8
	maxPassword = 128
)

// challengeResponse is the puzzle a browser solves before it may register.
type challengeResponse struct {
	ID   string `json:"id"`
	Bits int    `json:"bits"`
	// MinAgeMS is how long after the puzzle was handed out a solution is
	// accepted. The page waits it out; a script that does not is turned away.
	MinAgeMS int64 `json:"min_age_ms"`
}

func (s *Server) challenge(w http.ResponseWriter, r *http.Request) {
	if s.Config.Registration != config.RegistrationOpen {
		writeError(w, http.StatusForbidden, "registration_closed", s.registrationClosedMessage())
		return
	}
	key := s.limitKey(r)
	c, err := s.Puzzle.Issue(key, s.Now())
	if errors.Is(err, auth.ErrPuzzleBusy) {
		writeError(w, http.StatusTooManyRequests, "busy", "The server is busy. Try again shortly.")
		return
	}
	if err != nil {
		s.Logger.Error("issue challenge", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	writeJSON(w, http.StatusOK, challengeResponse{
		ID:       c.ID,
		Bits:     c.Bits,
		MinAgeMS: s.Puzzle.MinAge().Milliseconds(),
	})
}

type registerRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Challenge string `json:"challenge"`
	Solution  string `json:"solution"`
	Invite    string `json:"invite"`
	// Trap is a field the real form keeps empty and hidden; a filled one is a bot.
	Trap string `json:"website"`
}

// registerResponse carries the one-time recovery codes. They are shown once,
// at registration, and never again.
type registerResponse struct {
	Username      string   `json:"username"`
	RecoveryCodes []string `json:"recovery_codes"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := readJSON(w, r, &req); err != nil {
		writeBadRequest(w, err)
		return
	}
	if req.Trap != "" {
		// A bot filled the hidden field: refuse it, and say no more than that.
		writeError(w, http.StatusBadRequest, "invalid", "Registration failed.")
		return
	}

	switch s.Config.Registration {
	case config.RegistrationClosed:
		writeError(w, http.StatusForbidden, "registration_closed", s.registrationClosedMessage())
		return
	case config.RegistrationOpen:
		if msg := s.checkPuzzle(req); msg != "" {
			writeError(w, http.StatusForbidden, "pow", msg)
			return
		}
	}

	username, ok := normalizeUsername(req.Username)
	if !ok {
		writeError(w, http.StatusBadRequest, "username", "A name is 3 to 24 characters: a–z, A–Z, 0–9, _ or -.")
		return
	}
	if n := len([]rune(req.Password)); n < minPassword || n > maxPassword {
		writeError(w, http.StatusBadRequest, "password", "A password is 8 to 128 characters.")
		return
	}

	var inviteMAC []byte
	if s.Config.Registration == config.RegistrationInvite {
		// The code is checked before anything costs the server real work, and
		// before the name is looked at: without a code that works, nothing
		// here says which names are taken. Wrong codes from one network are
		// slowed down like wrong passwords.
		netKey := s.limitKey(r)
		if wait := s.inviteBackoff.Attempt(netKey, s.Now()); wait > 0 {
			writeRetryAfter(w, wait)
			return
		}
		mac, usable, err := s.usableInvite(r.Context(), req.Invite)
		if err != nil {
			s.Logger.Error("check an invite code", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
			return
		}
		if !usable {
			writeError(w, http.StatusForbidden, "invite", "This instance needs a valid invite code.")
			return
		}
		s.inviteBackoff.Reset(netKey)
		inviteMAC = mac
	}

	release, ok := s.reserveRegistration(r)
	if !ok {
		writeError(w, http.StatusTooManyRequests, "rate", "Too many accounts from here lately. Try again later.")
		return
	}
	made := false
	defer func() {
		if !made {
			release()
		}
	}()

	hash, err := s.Hasher.Hash(r.Context(), req.Password)
	if err != nil {
		s.Logger.Error("hash password", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}

	codes, macs := s.newRecoveryCodes()
	token := auth.NewSessionToken()
	now := s.Now()
	acct, err := s.Store.CreateAccount(r.Context(), store.NewAccount{
		Username:       username,
		PasswordHash:   hash,
		RecoveryMACs:   macs,
		InviteMAC:      inviteMAC,
		SessionHash:    auth.TokenHash(token),
		SessionStarted: now,
		SessionExpires: now.Add(sessionIdle),
	})
	switch {
	case errors.Is(err, store.ErrUsernameTaken):
		writeError(w, http.StatusConflict, "username_taken", "That name is taken.")
		return
	case errors.Is(err, store.ErrInviteInvalid):
		writeError(w, http.StatusForbidden, "invite", "This invite code is not valid.")
		return
	case err != nil:
		s.Logger.Error("create account", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}

	made = true
	s.setSessionCookie(w, token)
	s.setKnownMark(w, acct.Username, hash)
	s.Logger.Info("account created", "account", acct.ID)
	writeJSON(w, http.StatusOK, registerResponse{Username: acct.Username, RecoveryCodes: codes})
}

// checkPuzzle returns a message for the player, or "" when the solution was
// accepted.
func (s *Server) checkPuzzle(req registerRequest) string {
	err := s.Puzzle.Check(req.Challenge, req.Solution, s.Now())
	switch {
	case err == nil:
		return ""
	case errors.Is(err, auth.ErrSolvedTooFast):
		return "The form was sent too quickly. Please try again."
	case errors.Is(err, auth.ErrChallengeAbsent), errors.Is(err, auth.ErrChallengeOld):
		return "Your challenge expired. Please try again."
	default:
		return "The automated-client check failed. Please try again."
	}
}

func (s *Server) registrationClosedMessage() string {
	if s.Config.Registration == config.RegistrationInvite {
		return "This instance is invite-only."
	}
	return "Registration is closed on this instance."
}

// normalizeUsername checks a name and returns it trimmed. Names are compared
// without case by the store, so the stored spelling is the one the player chose.
// Only ASCII letters and digits are taken, with _ and -: a digit of another
// script looks like one of these and would let a name pass for another.
func normalizeUsername(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if n := len(name); n < minUsername || n > maxUsername {
		return "", false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return "", false
		}
	}
	return name, true
}

func (s *Server) newRecoveryCodes() (codes []string, macs [][]byte) {
	for i := 0; i < auth.RecoveryCodeCount; i++ {
		code := auth.NewCode()
		normalized, _ := auth.NormalizeCode(code)
		codes = append(codes, code)
		macs = append(macs, auth.CodeMAC(s.Config.Secret, auth.RecoveryCode, normalized))
	}
	return codes, macs
}

// usableInvite reads the invite code a registration brought, and reports its
// HMAC and whether it is one that was made and not used yet. Using it up is
// the account's own transaction.
func (s *Server) usableInvite(ctx context.Context, code string) ([]byte, bool, error) {
	normalized, err := auth.NormalizeCode(code)
	if err != nil {
		return nil, false, nil
	}
	mac := auth.CodeMAC(s.Config.Secret, auth.InviteCode, normalized)
	usable, err := s.Store.InviteUsable(ctx, mac)
	return mac, usable, err
}

func (s *Server) limitKey(r *http.Request) string {
	return auth.LimitKey(auth.ClientIP(r, s.Config.TrustedProxies))
}

// reserveRegistration takes a place in the registration limits, the
// network's and the instance's, in one step with the check and before any of
// the work: requests sent at the same moment cannot all pass a check that
// nothing has been counted against yet. A registration that then fails gives
// its place back with release, so only accounts made are counted.
func (s *Server) reserveRegistration(r *http.Request) (release func(), ok bool) {
	key := s.limitKey(r)
	now := s.Now()
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if !s.regHour.Allowed(key, now) || !s.regDay.Allowed(key, now) || !s.regGlobal.Allowed("", now) {
		return nil, false
	}
	s.regHour.Add(key, now)
	s.regDay.Add(key, now)
	s.regGlobal.Add("", now)
	return func() {
		s.regMu.Lock()
		defer s.regMu.Unlock()
		s.regHour.Remove(key, now)
		s.regDay.Remove(key, now)
		s.regGlobal.Remove("", now)
	}, true
}

func writeBadRequest(w http.ResponseWriter, err error) {
	var bad badRequest
	if errors.As(err, &bad) {
		writeError(w, http.StatusBadRequest, "bad_request", bad.msg)
		return
	}
	writeError(w, http.StatusBadRequest, "bad_request", "The request was not understood.")
}
