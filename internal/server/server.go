// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

// Package server is the HTTP side of the game: the JSON API, the state stream
// and the files of the web client.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/whiteravens20/darknode/internal/auth"
	"github.com/whiteravens20/darknode/internal/config"
	"github.com/whiteravens20/darknode/internal/game"
	"github.com/whiteravens20/darknode/internal/store"
)

// Session lifetimes: a session ends after two weeks without use, and after
// sixty days in any case.
const (
	sessionIdle     = 14 * 24 * time.Hour
	sessionLifetime = 60 * 24 * time.Hour
	sessionTouch    = time.Hour // how often a used session's expiry is moved
)

// Options are what a Server is built from.
type Options struct {
	Config  config.Config
	Store   *store.Store
	Game    *game.Env
	Hasher  *auth.Hasher
	Puzzle  *auth.Puzzle
	Logger  *slog.Logger
	Version string
	// Now returns the real time; tests replace it.
	Now func() time.Time
	// StreamPing is how often an open stream is sent a comment, to keep it
	// open through proxies that close an idle one, and has its session read
	// again. Zero means 25 seconds; tests make it shorter.
	StreamPing time.Duration
}

// Server serves the game.
type Server struct {
	Options

	// Registration limits, per network and in total. regMu makes the check
	// and the count against all three one step.
	regMu                      sync.Mutex
	regHour, regDay, regGlobal *auth.Window
	// Slow-downs: sign-in per account and per network, and recovery and
	// invite codes per network. knownBackoff counts the failures of a
	// browser that signed in to the account before, by its mark, instead.
	loginBackoff, loginNetBackoff, recoverBackoff, inviteBackoff, knownBackoff *auth.Backoff

	hub *Hub
	// engine is the simulation: it advances the world and counts the time
	// players spend online.
	engine *game.Engine
	// commands remembers what each command answered, so a browser that
	// repeats one gets the answer instead of running it twice.
	commands *commandLog
}

// New returns a Server.
func New(o Options) *Server {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.StreamPing <= 0 {
		o.StreamPing = 25 * time.Second
	}
	s := &Server{
		Options:         o,
		regHour:         auth.NewWindow(3, time.Hour),
		regDay:          auth.NewWindow(10, 24*time.Hour),
		regGlobal:       auth.NewWindow(30, time.Minute),
		loginBackoff:    auth.NewBackoff(3, 30*time.Second, 15*time.Minute),
		loginNetBackoff: auth.NewBackoff(10, 30*time.Second, 15*time.Minute),
		recoverBackoff:  auth.NewBackoff(3, 30*time.Second, 15*time.Minute),
		inviteBackoff:   auth.NewBackoff(3, 30*time.Second, 15*time.Minute),
		knownBackoff:    auth.NewBackoff(5, 30*time.Second, 15*time.Minute),
		hub:             NewHub(5, 5000),
		commands:        newCommandLog(),
	}
	// The hub is how the simulation reaches the browsers, and the only thing
	// it knows about them.
	s.engine = game.NewEngine(o.Game, s.hub, o.Logger)
	return s
}

// Handler returns the server's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("POST /api/auth/challenge", s.challenge)
	mux.HandleFunc("POST /api/auth/register", s.register)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("POST /api/auth/recover", s.recoverAccount)
	mux.HandleFunc("GET /api/session", s.withSession(s.sessionInfo))
	mux.HandleFunc("POST /api/cmd", s.withSession(s.command))
	mux.HandleFunc("GET /api/commands", s.withSession(s.commandList))
	mux.HandleFunc("GET /api/stream", s.withSession(s.stream))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "No such endpoint.")
	})
	if s.Config.WebDir != "" {
		mux.Handle("/", spa(s.Config.WebDir))
	}
	return s.recoverPanics(s.securityHeaders(s.sameOrigin(mux)))
}

// Background runs the server's periodic work until ctx ends: the simulation
// loop, and the sweeps that forget old rate-limit entries, remembered command
// answers and expired sessions.
func (s *Server) Background(ctx context.Context) {
	go s.engine.Run(ctx)

	prune := time.NewTicker(time.Minute)
	sessions := time.NewTicker(time.Hour)
	defer prune.Stop()
	defer sessions.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-prune.C:
			now := s.Now()
			for _, w := range []*auth.Window{s.regHour, s.regDay, s.regGlobal} {
				w.Prune(now)
			}
			for _, b := range []*auth.Backoff{s.loginBackoff, s.loginNetBackoff, s.recoverBackoff, s.inviteBackoff, s.knownBackoff} {
				b.Prune(now)
			}
			s.Puzzle.Prune(now)
			s.commands.Prune(now)
		case <-sessions.C:
			if n, err := s.Store.DeleteExpiredSessions(ctx, s.Now()); err != nil && ctx.Err() == nil {
				s.Logger.Error("delete expired sessions", "err", err)
			} else if n > 0 {
				s.Logger.Info("deleted expired sessions", "count", n)
			}
		}
	}
}

// CloseStreams ends every open state stream, for a shutdown.
func (s *Server) CloseStreams() { s.hub.CloseAll() }

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}
