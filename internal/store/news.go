// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Headline is a break-in the news wrote about: where it was, what was done
// there, and when, on the game's clock, the organisation noticed. It says
// nothing of whose doing it was.
type Headline struct {
	At      time.Time
	Server  string
	Offence string
}

// AddHeadline writes a headline for every player to read, and drops the ones
// from before a moment, which nobody is shown any more.
func (s *Store) AddHeadline(ctx context.Context, h Headline, before time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO headline (at, server, offence) VALUES ($1, $2, $3)",
			h.At, h.Server, h.Offence); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM headline WHERE at < $1", before)
		return err
	})
}

// Headlines returns the newest headlines since a moment of the game's clock,
// the newest first, and no more than limit of them.
func (s *Store) Headlines(ctx context.Context, since time.Time, limit int) ([]Headline, error) {
	return collect2(ctx, s, `SELECT at, server, offence FROM headline
		WHERE at >= $1 ORDER BY at DESC, id DESC LIMIT $2`, since, limit,
		func(row pgx.CollectableRow) (Headline, error) {
			var h Headline
			err := row.Scan(&h.At, &h.Server, &h.Offence)
			return h, err
		})
}

// PayBounty pays the run, in clean money, what a world event offered for root
// on a server, and reports whether it did: an event pays a run once.
func (s *Store) PayBounty(ctx context.Context, runID, event, amount int64, at time.Time) (bool, error) {
	paid := false
	err := s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO run_bounty (run_id, event, amount, paid_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, runID, event, amount, at)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		paid = true
		_, err = tx.Exec(ctx, `UPDATE bank_account SET balance_clean = balance_clean + $2
			WHERE run_id = $1 AND is_primary`, runID, amount)
		return err
	})
	return paid && err == nil, err
}

// BountiesPaid returns the numbers of the world events whose bounty the run
// was paid.
func (s *Store) BountiesPaid(ctx context.Context, runID int64) (map[int64]bool, error) {
	paid, err := collect(ctx, s, "SELECT event FROM run_bounty WHERE run_id = $1", runID, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(paid))
	for _, event := range paid {
		out[event] = true
	}
	return out, nil
}
