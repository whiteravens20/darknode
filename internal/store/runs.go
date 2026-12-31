// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrRunActive is returned when an account that already has an active run
// asks for a new one.
var ErrRunActive = errors.New("an active run exists")

// Gateway is the player's computer.
type Gateway struct {
	CPUMHz    int
	RAMMB     int
	ModemMbps int
	StorageMB int
	NICCount  int
	Security  int
}

// Installed names one installed version of a program.
type Installed struct {
	Software string
	Version  int
}

// Known is a server whose address the run has, and whether it has been
// probed: until it is, the player sees the address and the name and nothing
// else about it.
type Known struct {
	Server string
	Probed bool
}

// BankAccount is one of the player's bank accounts.
type BankAccount struct {
	Server  string
	Clean   int64
	Dirty   int64
	Primary bool
	// Heat is the attention the bank pays to the dirty money spent from the
	// account.
	Heat int
}

// NewRun is what a new run starts with.
type NewRun struct {
	AccountID int64
	Gateway   Gateway
	Bank      string
	Balance   int64
	Software  []Installed
	Known     []string
}

// Run is the state of an active run that the client is shown.
type Run struct {
	ID int64
	// Agent is the name of the account the run belongs to: the name a
	// record the police keep on the agent is under.
	Agent           string
	Reputation      int
	ExposureSeconds int64
	CreatedAt       time.Time
	Gateway         Gateway
	Accounts        []BankAccount
	Software        []Installed
	Known           []Known
	// Root are the servers this run has won root on, each with when. The
	// layers of a connection close when it ends; root outlives it, for as
	// long as the game says root lasts.
	Root []HeldRoot
	// Factions is how each faction regards the run, from FactionMin to
	// FactionMax; a faction missing from it regards the run as nothing
	// either way.
	Factions map[string]int
	// GiftTaken says the run has had the one research program the
	// universities give an ally.
	GiftTaken bool
	// Noticed are the servers where something loud the run did was noticed,
	// each with the run's online time the last time it was.
	Noticed map[string]int64
}

// HeldRoot is root a run won on a server, and the online time its day counts
// from: when it was won, or, on a server with a key layer, when the key that
// opened it was taken, so that root ends with the key.
type HeldRoot struct {
	Server         string
	OpenedExposure int64
}

// Knows reports whether the run has the address of the given server.
func (r *Run) Knows(server string) bool {
	for _, k := range r.Known {
		if k.Server == server {
			return true
		}
	}
	return false
}

// CreateRun starts a run. It fails with ErrRunActive when the account has one.
func (s *Store) CreateRun(ctx context.Context, n NewRun) (int64, error) {
	var id int64
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "INSERT INTO run (account_id) VALUES ($1) RETURNING id", n.AccountID).Scan(&id)
		if isUniqueViolation(err, "run_one_active_idx") {
			return ErrRunActive
		}
		if err != nil {
			return err
		}
		g := n.Gateway
		if _, err := tx.Exec(ctx, `INSERT INTO gateway (run_id, cpu_mhz, ram_mb, modem_mbps, storage_mb, nic_count, security)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, g.CPUMHz, g.RAMMB, g.ModemMbps, g.StorageMB, g.NICCount, g.Security); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bank_account (run_id, bank_server, balance_clean, is_primary)
			VALUES ($1, $2, $3, true)`, id, n.Bank, n.Balance); err != nil {
			return err
		}
		for _, sw := range n.Software {
			if _, err := tx.Exec(ctx, "INSERT INTO run_software (run_id, software, version) VALUES ($1, $2, $3)",
				id, sw.Software, sw.Version); err != nil {
				return err
			}
		}
		for _, server := range n.Known {
			if _, err := tx.Exec(ctx, "INSERT INTO known_server (run_id, server) VALUES ($1, $2)", id, server); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// ActiveRun returns the account's active run, or nil when it has none.
func (s *Store) ActiveRun(ctx context.Context, accountID int64) (*Run, error) {
	r := &Run{}
	err := s.pool.QueryRow(ctx, `SELECT r.id, a.username, r.reputation, r.exposure_seconds, r.created_at, r.gift_taken,
			g.cpu_mhz, g.ram_mb, g.modem_mbps, g.storage_mb, g.nic_count, g.security
		FROM run r JOIN gateway g ON g.run_id = r.id JOIN account a ON a.id = r.account_id
		WHERE r.account_id = $1 AND r.active`, accountID).
		Scan(&r.ID, &r.Agent, &r.Reputation, &r.ExposureSeconds, &r.CreatedAt, &r.GiftTaken,
			&r.Gateway.CPUMHz, &r.Gateway.RAMMB, &r.Gateway.ModemMbps, &r.Gateway.StorageMB,
			&r.Gateway.NICCount, &r.Gateway.Security)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	r.Accounts, err = collect(ctx, s, `SELECT bank_server, balance_clean, balance_dirty, is_primary, heat
		FROM bank_account WHERE run_id = $1 ORDER BY is_primary DESC, id`, r.ID,
		func(row pgx.CollectableRow) (BankAccount, error) {
			var b BankAccount
			err := row.Scan(&b.Server, &b.Clean, &b.Dirty, &b.Primary, &b.Heat)
			return b, err
		})
	if err != nil {
		return nil, err
	}
	r.Software, err = collect(ctx, s, `SELECT software, version FROM run_software
		WHERE run_id = $1 ORDER BY software, version`, r.ID,
		func(row pgx.CollectableRow) (Installed, error) {
			var i Installed
			err := row.Scan(&i.Software, &i.Version)
			return i, err
		})
	if err != nil {
		return nil, err
	}
	r.Root, err = collect(ctx, s, "SELECT server, opened_exposure FROM run_root WHERE run_id = $1 ORDER BY server", r.ID,
		func(row pgx.CollectableRow) (HeldRoot, error) {
			var h HeldRoot
			err := row.Scan(&h.Server, &h.OpenedExposure)
			return h, err
		})
	if err != nil {
		return nil, err
	}
	r.Known, err = collect(ctx, s, "SELECT server, probed FROM known_server WHERE run_id = $1 ORDER BY server", r.ID,
		func(row pgx.CollectableRow) (Known, error) {
			var k Known
			err := row.Scan(&k.Server, &k.Probed)
			return k, err
		})
	if err != nil {
		return nil, err
	}
	type standing struct {
		faction string
		value   int
	}
	factions, err := collect(ctx, s, "SELECT faction, standing FROM run_faction WHERE run_id = $1", r.ID,
		func(row pgx.CollectableRow) (standing, error) {
			var f standing
			err := row.Scan(&f.faction, &f.value)
			return f, err
		})
	if err != nil {
		return nil, err
	}
	r.Factions = make(map[string]int, len(factions))
	for _, f := range factions {
		r.Factions[f.faction] = f.value
	}
	type notice struct {
		server string
		at     int64
	}
	notices, err := collect(ctx, s, `SELECT target, max(noticed) FROM investigation
		WHERE run_id = $1 AND noticed IS NOT NULL GROUP BY target`, r.ID,
		func(row pgx.CollectableRow) (notice, error) {
			var n notice
			err := row.Scan(&n.server, &n.at)
			return n, err
		})
	if err != nil {
		return nil, err
	}
	r.Noticed = make(map[string]int64, len(notices))
	for _, n := range notices {
		r.Noticed[n.server] = n.at
	}
	return r, nil
}

// FactionMin and FactionMax are as far as a faction's regard for a run goes.
const (
	FactionMin = -100
	FactionMax = 100
)

// Repute is a change to how the world regards a run: its reputation, which
// never falls below nothing, and how each faction named regards it, which
// stays within FactionMin and FactionMax.
type Repute struct {
	Reputation int
	Factions   map[string]int
}

// apply makes the change, in the transaction of whatever caused it.
func (r Repute) apply(ctx context.Context, tx pgx.Tx, runID int64) error {
	if r.Reputation != 0 {
		if _, err := tx.Exec(ctx, "UPDATE run SET reputation = GREATEST(reputation + $2, 0) WHERE id = $1",
			runID, r.Reputation); err != nil {
			return err
		}
	}
	// In the order of the names, so that two changes made at once take
	// their rows in the same order and never wait on each other.
	for _, faction := range slices.Sorted(maps.Keys(r.Factions)) {
		move := r.Factions[faction]
		if move == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO run_faction (run_id, faction, standing)
			VALUES ($1, $2, LEAST(GREATEST($3::int, $4::int), $5::int))
			ON CONFLICT (run_id, faction) DO UPDATE
			SET standing = LEAST(GREATEST(run_faction.standing + $3, $4), $5)`,
			runID, faction, move, FactionMin, FactionMax); err != nil {
			return err
		}
	}
	return nil
}

// LearnServer gives the run an address it did not have. Contracts and the
// files on other machines are how the list grows.
func (s *Store) LearnServer(ctx context.Context, runID int64, server string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO known_server (run_id, server) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`, runID, server)
	return err
}

// MarkProbed records that the run has probed the server, which is what makes
// its type, its security level and its layers visible to the player. It
// reports whether the run knows that address at all.
func (s *Store) MarkProbed(ctx context.Context, runID int64, server string) (bool, error) {
	tag, err := s.pool.Exec(ctx, "UPDATE known_server SET probed = true WHERE run_id = $1 AND server = $2",
		runID, server)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// LogEntry is one line a run left in a server's log.
type LogEntry struct {
	ID        int64
	Server    string
	HopIndex  int
	WorldTime time.Time
	Action    string
	// SourceIP is the node the connection came from, empty for the hop the
	// player's own gateway talked to.
	SourceIP string
	// WipedWith is the version of the LogWiper that cleared the line, or 0
	// while it stands.
	WipedWith int
	// Severity is how heavy the act was, which is what a fine is weighed
	// against.
	Severity int
	// EditedWith is the version of the LogEditor that last changed where the
	// line says it came from, 0 for a line never edited, and EditedAt when.
	EditedWith int
	EditedAt   *time.Time
}

// Wiped reports whether the line has been cleared.
func (e LogEntry) Wiped() bool { return e.WipedWith > 0 }

// Edited reports whether the LogEditor changed where the line says it came
// from.
func (e LogEntry) Edited() bool { return e.EditedWith > 0 }

// AddLogs writes the lines a run left, in one statement.
func (s *Store) AddLogs(ctx context.Context, runID int64, entries []LogEntry) error {
	if len(entries) == 0 {
		return nil
	}
	rows := make([][]any, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, []any{runID, e.Server, e.HopIndex, e.WorldTime, e.Action, e.SourceIP, e.Severity})
	}
	_, err := s.pool.CopyFrom(ctx, pgx.Identifier{"run_log"},
		[]string{"run_id", "server", "hop_index", "world_time", "action", "source_ip", "severity"},
		pgx.CopyFromRows(rows))
	return err
}

// logColumns are the columns a LogEntry is read from, in scanLog's order.
const logColumns = `id, server, hop_index, world_time, action, source_ip, wiped_with, severity,
	edited_with, edited_at`

// LogsOn returns the lines this run left on one server, oldest first.
func (s *Store) LogsOn(ctx context.Context, runID int64, server string) ([]LogEntry, error) {
	return collect2(ctx, s, `SELECT `+logColumns+`
		FROM run_log WHERE run_id = $1 AND server = $2 ORDER BY id`, runID, server, scanLog)
}

// LogsOfRun returns every line this run left, oldest first. An investigation
// reads them to walk the route back.
func (s *Store) LogsOfRun(ctx context.Context, runID int64) ([]LogEntry, error) {
	return collect(ctx, s, `SELECT `+logColumns+`
		FROM run_log WHERE run_id = $1 ORDER BY id`, runID, scanLog)
}

func scanLog(row pgx.CollectableRow) (LogEntry, error) {
	var e LogEntry
	err := row.Scan(&e.ID, &e.Server, &e.HopIndex, &e.WorldTime, &e.Action, &e.SourceIP, &e.WipedWith, &e.Severity,
		&e.EditedWith, &e.EditedAt)
	return e, err
}

// EditLog changes where one of the run's lines says it came from, and
// reports whether there was such a line still standing to change.
func (s *Store) EditLog(ctx context.Context, runID, id int64, source string, version int, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE run_log SET source_ip = $3, edited_with = $4, edited_at = $5
		WHERE run_id = $1 AND id = $2 AND wiped_with = 0`, runID, id, source, version, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// WorldLogEdit is what the run's LogEditor made of a line somebody else left
// in a server's log: the address it says now, with which version and when.
// The line is known by Written, when it was written.
type WorldLogEdit struct {
	Written    time.Time
	Source     string
	EditedWith int
	EditedAt   time.Time
}

// EditWorldLog writes down that the run changed where a line of the
// catalogue's says it came from. A later edit of the same line replaces the
// earlier one.
func (s *Store) EditWorldLog(ctx context.Context, runID int64, server string, written time.Time, source string, version int, at time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_world_log (run_id, server, written, source, edited_with, edited_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (run_id, server, written) DO UPDATE
		SET source = EXCLUDED.source, edited_with = EXCLUDED.edited_with, edited_at = EXCLUDED.edited_at`,
		runID, server, written, source, version, at)
	return err
}

// WorldLogEdits returns what the run made of the catalogue's lines, by
// server and by when the line was written, in Unix seconds.
func (s *Store) WorldLogEdits(ctx context.Context, runID int64) (map[string]map[int64]WorldLogEdit, error) {
	rows, err := s.pool.Query(ctx, `SELECT server, written, source, edited_with, edited_at FROM run_world_log
		WHERE run_id = $1`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[int64]WorldLogEdit{}
	for rows.Next() {
		var server string
		var e WorldLogEdit
		if err := rows.Scan(&server, &e.Written, &e.Source, &e.EditedWith, &e.EditedAt); err != nil {
			return nil, err
		}
		if out[server] == nil {
			out[server] = map[int64]WorldLogEdit{}
		}
		out[server][e.Written.Unix()] = e
	}
	return out, rows.Err()
}

// WipeLogs clears the lines this run left on one server and reports how many
// it cleared. A line already clear is left as it was: the first wipe is the
// one that counts, and a worse program cannot undo a better one.
func (s *Store) WipeLogs(ctx context.Context, runID int64, server string, version int) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE run_log SET wiped_with = $3
		WHERE run_id = $1 AND server = $2 AND wiped_with = 0`, runID, server, version)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// WipeOneLog clears the oldest of the run's lines still standing on a server,
// with the version of the LogWiper given, and reports whether there was one.
func (s *Store) WipeOneLog(ctx context.Context, runID int64, server string, version int) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE run_log SET wiped_with = $3 WHERE id = (
		SELECT id FROM run_log WHERE run_id = $1 AND server = $2 AND wiped_with = 0
		ORDER BY world_time, id LIMIT 1 FOR UPDATE)`, runID, server, version)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// The states an investigation can be in.
const (
	// InvestigationRunning is a walk still coming.
	InvestigationRunning = "RUNNING"
	// InvestigationStalled is a walk that found a cleared log and has
	// nothing left to follow.
	InvestigationStalled = "STALLED"
	// InvestigationAtGateway is a walk that reached the player.
	InvestigationAtGateway = "REACHED_GATEWAY"
)

// Investigation is an organisation walking a route back after a break-in.
type Investigation struct {
	ID            int64
	RunID         int64
	AccountID     int64
	Target        string
	Route         []string
	Severity      int
	Position      int
	State         string
	Due           int64
	Reconstructed bool
	Fined, Seized bool
	StartedAt     time.Time
	// LastLine is the run's newest log line when the walk began. The walk
	// reads no line written after it.
	LastLine int64
	// Noticed is the run's online time when the organisation noticed
	// something loud in this visit, nil when it has not, or found nothing
	// loud there.
	Noticed *int64
}

// StartInvestigation writes down a walk that is about to begin, with the
// run's newest log line as the last one the walk may read.
func (s *Store) StartInvestigation(ctx context.Context, in Investigation) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO investigation
		(run_id, target, route, severity, state, due, started_at, last_line)
		VALUES ($1, $2, $3, $4, $5, $6, $7,
			(SELECT COALESCE(max(id), 0) FROM run_log WHERE run_id = $1)) RETURNING id`,
		in.RunID, in.Target, in.Route, in.Severity, in.State, in.Due, in.StartedAt).Scan(&id)
	return id, err
}

// DueInvestigations returns the walks whose next step has come: the run's
// online time has passed what the step was waiting for. The account is
// carried along, because what happens next has to reach the player's browser.
func (s *Store) DueInvestigations(ctx context.Context) ([]Investigation, error) {
	rows, err := s.pool.Query(ctx, `SELECT i.id, i.run_id, r.account_id, i.target, i.route,
			i.severity, i.position, i.state, i.due, i.reconstructed, i.fined, i.seized, i.started_at,
			i.last_line, i.noticed
		FROM investigation i JOIN run r ON r.id = i.run_id
		WHERE i.state = $1 AND r.active AND i.due <= r.exposure_seconds
		ORDER BY i.id`, InvestigationRunning)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanInvestigation)
}

// InvestigationsOfRun returns every walk against this run, oldest first.
func (s *Store) InvestigationsOfRun(ctx context.Context, runID int64) ([]Investigation, error) {
	return collect(ctx, s, `SELECT i.id, i.run_id, r.account_id, i.target, i.route,
			i.severity, i.position, i.state, i.due, i.reconstructed, i.fined, i.seized, i.started_at,
			i.last_line, i.noticed
		FROM investigation i JOIN run r ON r.id = i.run_id
		WHERE i.run_id = $1 ORDER BY i.id`, runID, scanInvestigation)
}

func scanInvestigation(row pgx.CollectableRow) (Investigation, error) {
	var in Investigation
	err := row.Scan(&in.ID, &in.RunID, &in.AccountID, &in.Target, &in.Route, &in.Severity,
		&in.Position, &in.State, &in.Due, &in.Reconstructed, &in.Fined, &in.Seized, &in.StartedAt,
		&in.LastLine, &in.Noticed)
	return in, err
}

// SaveInvestigation writes back where a walk has got to.
func (s *Store) SaveInvestigation(ctx context.Context, in Investigation) error {
	_, err := s.pool.Exec(ctx, `UPDATE investigation
		SET position = $2, state = $3, due = $4, reconstructed = $5, fined = $6, seized = $7, noticed = $8
		WHERE id = $1`, in.ID, in.Position, in.State, in.Due, in.Reconstructed, in.Fined, in.Seized, in.Noticed)
	return err
}

// NoticedUpTo returns the last of the run's log lines a server's organisation
// had to go on when it last noticed something loud there, or 0 when it never
// has: what was done after that line has not been noticed yet.
func (s *Store) NoticedUpTo(ctx context.Context, runID int64, server string) (int64, error) {
	var line int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(max(last_line), 0) FROM investigation
		WHERE run_id = $1 AND target = $2 AND noticed IS NOT NULL`, runID, server).Scan(&line)
	return line, err
}

// CloseWalks ends the walks still coming from a server that began at or after
// a moment: the visit they follow has been answered for already.
func (s *Store) CloseWalks(ctx context.Context, runID int64, server string, since time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE investigation SET state = $4
		WHERE run_id = $1 AND target = $2 AND started_at >= $3 AND state = $5`,
		runID, server, since, InvestigationAtGateway, InvestigationRunning)
	return err
}

// Fine takes money whether the account holds it or not: an obligation is not
// a purchase, and what is left of the balance is a debt. It returns the
// balance afterwards.
func (s *Store) Fine(ctx context.Context, runID int64, amount int64) (int64, error) {
	var left int64
	err := s.pool.QueryRow(ctx, `UPDATE bank_account SET balance_clean = balance_clean - $2
		WHERE run_id = $1 AND is_primary RETURNING balance_clean`, runID, amount).Scan(&left)
	return left, err
}

// SeizeSoftware takes one program off the gateway and reports which. The
// dearest version goes: a seizure is meant to hurt.
func (s *Store) SeizeSoftware(ctx context.Context, runID int64, software string, version int) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM run_software WHERE run_id = $1 AND software = $2 AND version = $3",
		runID, software, version)
	return err
}

// Debtor is a run that owes money, or has been owing it.
type Debtor struct {
	RunID     int64
	AccountID int64
	Exposure  int64
	Balance   int64
	Since     *int64
	Charged   int
	Missed    int
}

// Debtors returns the active runs whose balance has fallen below the
// threshold, and those still inside a window they have not climbed out of.
// One query serves the whole instance.
func (s *Store) Debtors(ctx context.Context, threshold int64) ([]Debtor, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id, r.account_id, r.exposure_seconds,
			b.balance_clean, r.debt_since, r.debt_charged, r.debt_missed
		FROM run r JOIN bank_account b ON b.run_id = r.id AND b.is_primary
		WHERE r.active AND (b.balance_clean < $1 OR r.debt_since IS NOT NULL)
		ORDER BY r.id`, threshold)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Debtor, error) {
		var d Debtor
		err := row.Scan(&d.RunID, &d.AccountID, &d.Exposure, &d.Balance, &d.Since, &d.Charged, &d.Missed)
		return d, err
	})
}

// SaveDebt writes back where a debt stands. A nil since clears it: the player
// has climbed out.
func (s *Store) SaveDebt(ctx context.Context, runID int64, since *int64, charged, missed int) error {
	_, err := s.pool.Exec(ctx, `UPDATE run SET debt_since = $2, debt_charged = $3, debt_missed = $4
		WHERE id = $1`, runID, since, charged, missed)
	return err
}

// Purchase is how a purchase in the shop came out. A purchase never makes a
// player poorer than nothing; an obligation can, which is why a fine is not a
// purchase.
type Purchase int

const (
	// Bought is a purchase paid for and delivered.
	Bought Purchase = iota
	// TooDear is one the clean and dirty money together could not pay for.
	// Nothing changed.
	TooDear
	// AlreadyOwned is one of something the run has already, or better.
	// Nothing changed.
	AlreadyOwned
)

// Watch is how a run's own bank watches the dirty money spent from it. A
// payment with dirty money in it adds a point of heat for every Unit of it
// and for any part of one; heat past Limit costs a fine of Percent of the
// dirty money spent since the heat last started from nothing, at most Cap,
// and the heat starts again.
type Watch struct {
	Unit    int64
	Limit   int
	Percent int64
	Cap     int64
}

// Paid is what a payment took from the run's own account, and what it left.
type Paid struct {
	Clean, Dirty int64
	// Heat is the bank's attention after the payment.
	Heat int
	// Fine is what the bank took when the heat went past its limit: dirty
	// money first, then clean, and past both a debt.
	Fine int64
	// LeftClean and LeftDirty are what the account holds afterwards.
	LeftClean, LeftDirty int64
	// Gift says nothing was paid: it was the run's one research program
	// from the universities.
	Gift bool
}

// Price is what a purchase costs. List is the price with any surcharge in
// it; CleanOff is the discount, in percent, on the part paid with clean money
// — dirty money pays the list price. Gift asks for the run's one research
// program from the universities: free while the run has not had it, and at
// the price otherwise.
type Price struct {
	List     int64
	CleanOff int
	Gift     bool
}

// account is the run's own account, held by a purchase until it ends.
type account struct {
	runID               int64
	clean, dirty, spent int64
	heat                int
}

// holdAccount reads the run's own account and holds it until the
// transaction ends, so that two payments made at once are taken one after
// the other.
func holdAccount(ctx context.Context, tx pgx.Tx, runID int64) (account, error) {
	a := account{runID: runID}
	err := tx.QueryRow(ctx, `SELECT balance_clean, balance_dirty, heat, dirty_spent FROM bank_account
		WHERE run_id = $1 AND is_primary FOR UPDATE`, runID).Scan(&a.clean, &a.dirty, &a.heat, &a.spent)
	return a, err
}

// pay takes a price out of the held account: clean money first, and dirty
// when the clean runs out. A discount on clean money makes each clean dollar
// cover more of the list price; what the clean money does not cover, the
// dirty pays at the list price. It reports false, with nothing taken, when
// the two together fall short.
func (a account) pay(ctx context.Context, tx pgx.Tx, list int64, cleanOff int, w Watch) (Paid, bool, error) {
	clean := max(a.clean, 0)
	p := Paid{Heat: a.heat}
	if whole := list * int64(100-cleanOff) / 100; clean >= whole {
		p.Clean = whole
	} else {
		p.Clean = clean
		p.Dirty = list - clean*100/int64(100-cleanOff)
	}
	if p.Dirty > a.dirty {
		return Paid{}, false, nil
	}
	p.LeftClean, p.LeftDirty = a.clean-p.Clean, a.dirty-p.Dirty
	spent := a.spent
	if p.Dirty > 0 {
		p.Heat += int((p.Dirty + w.Unit - 1) / w.Unit)
		spent += p.Dirty
		if p.Heat > w.Limit {
			p.Fine = min(spent*w.Percent/100, w.Cap)
			dirty := min(p.Fine, p.LeftDirty)
			p.LeftDirty -= dirty
			p.LeftClean -= p.Fine - dirty
			p.Heat, spent = 0, 0
		}
	}
	_, err := tx.Exec(ctx, `UPDATE bank_account SET balance_clean = $2, balance_dirty = $3, heat = $4, dirty_spent = $5
		WHERE run_id = $1 AND is_primary`, a.runID, p.LeftClean, p.LeftDirty, p.Heat, spent)
	return p, err == nil, err
}

// BuySoftware installs a version of a program and pays for it, in one step.
// The run's account is held while it happens, so two purchases of the same
// version made at once charge for it once, and a gift asked for twice at
// once is given once.
func (s *Store) BuySoftware(ctx context.Context, runID int64, id string, version int, price Price, w Watch) (Purchase, Paid, error) {
	out, paid := Bought, Paid{}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := holdAccount(ctx, tx, runID)
		if err != nil {
			return err
		}
		var owned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM run_software
			WHERE run_id = $1 AND software = $2 AND version = $3)`, runID, id, version).Scan(&owned); err != nil {
			return err
		}
		if owned {
			out = AlreadyOwned
			return nil
		}
		gift := false
		if price.Gift {
			tag, err := tx.Exec(ctx, "UPDATE run SET gift_taken = true WHERE id = $1 AND NOT gift_taken", runID)
			if err != nil {
				return err
			}
			gift = tag.RowsAffected() == 1
		}
		if gift {
			price = Price{}
		}
		p, ok, err := a.pay(ctx, tx, price.List, price.CleanOff, w)
		if err != nil || !ok {
			out = TooDear
			return err
		}
		paid = p
		paid.Gift = gift
		_, err = tx.Exec(ctx, `INSERT INTO run_software (run_id, software, version) VALUES ($1, $2, $3)`,
			runID, id, version)
		return err
	})
	return out, paid, err
}

// gatewayPart is a part of the gateway the shop replaces: the queries that
// read it, holding the gateway, and set it. The column is written here and
// nowhere else, never taken from input.
type gatewayPart struct{ read, set string }

var (
	cpuPart = gatewayPart{
		read: `SELECT cpu_mhz FROM gateway WHERE run_id = $1 FOR UPDATE`,
		set:  `UPDATE gateway SET cpu_mhz = $2 WHERE run_id = $1`,
	}
	ramPart = gatewayPart{
		read: `SELECT ram_mb FROM gateway WHERE run_id = $1 FOR UPDATE`,
		set:  `UPDATE gateway SET ram_mb = $2 WHERE run_id = $1`,
	}
	diskPart = gatewayPart{
		read: `SELECT storage_mb FROM gateway WHERE run_id = $1 FOR UPDATE`,
		set:  `UPDATE gateway SET storage_mb = $2 WHERE run_id = $1`,
	}
	modemPart = gatewayPart{
		read: `SELECT modem_mbps FROM gateway WHERE run_id = $1 FOR UPDATE`,
		set:  `UPDATE gateway SET modem_mbps = $2 WHERE run_id = $1`,
	}
	nicPart = gatewayPart{
		read: `SELECT nic_count FROM gateway WHERE run_id = $1 FOR UPDATE`,
		set:  `UPDATE gateway SET nic_count = $2 WHERE run_id = $1`,
	}
)

// BuyCPU puts a processor of the given MHz in the run's gateway and pays for it.
func (s *Store) BuyCPU(ctx context.Context, runID int64, mhz int, price Price, w Watch) (Purchase, Paid, error) {
	return s.buyPart(ctx, runID, cpuPart, mhz, price, w)
}

// BuyRAM puts memory of the given MB in the run's gateway and pays for it.
func (s *Store) BuyRAM(ctx context.Context, runID int64, mb int, price Price, w Watch) (Purchase, Paid, error) {
	return s.buyPart(ctx, runID, ramPart, mb, price, w)
}

// BuyDisk puts a disk of the given MB in the run's gateway, with everything
// on the old one, and pays for it.
func (s *Store) BuyDisk(ctx context.Context, runID int64, mb int, price Price, w Watch) (Purchase, Paid, error) {
	return s.buyPart(ctx, runID, diskPart, mb, price, w)
}

// BuyModem puts a modem of the given Mbps in the run's gateway and pays for it.
func (s *Store) BuyModem(ctx context.Context, runID int64, mbps int, price Price, w Watch) (Purchase, Paid, error) {
	return s.buyPart(ctx, runID, modemPart, mbps, price, w)
}

// BuyNIC puts the given number of network cards in the run's gateway and pays
// for them.
func (s *Store) BuyNIC(ctx context.Context, runID int64, cards int, price Price, w Watch) (Purchase, Paid, error) {
	return s.buyPart(ctx, runID, nicPart, cards, price, w)
}

// buyPart replaces a part of the gateway and pays for it, in one step. The
// gateway is held while it happens, so two purchases made at once are never
// both charged for one part, and a part is never swapped for one no bigger.
func (s *Store) buyPart(ctx context.Context, runID int64, part gatewayPart, size int, price Price, w Watch) (Purchase, Paid, error) {
	out, paid := Bought, Paid{}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var current int
		if err := tx.QueryRow(ctx, part.read, runID).Scan(&current); err != nil {
			return err
		}
		if current >= size {
			out = AlreadyOwned
			return nil
		}
		a, err := holdAccount(ctx, tx, runID)
		if err != nil {
			return err
		}
		p, ok, err := a.pay(ctx, tx, price.List, price.CleanOff, w)
		if err != nil || !ok {
			out = TooDear
			return err
		}
		paid = p
		_, err = tx.Exec(ctx, part.set, runID, size)
		return err
	})
	return out, paid, err
}

// Credit pays money into the run's primary account. Clean money is what work
// through the board pays; dirty is what is taken.
func (s *Store) Credit(ctx context.Context, runID int64, clean, dirty int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE bank_account
		SET balance_clean = balance_clean + $2, balance_dirty = balance_dirty + $3
		WHERE run_id = $1 AND is_primary`, runID, clean, dirty)
	return err
}

// InstallSoftware puts a version of a program on the gateway. Owning it twice
// is owning it once.
func (s *Store) InstallSoftware(ctx context.Context, runID int64, id string, version int) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_software (run_id, software, version)
		VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, runID, id, version)
	return err
}

// GrantRoot records that the run won root on a server, at the online time the
// run has played so far. Root won again, once the last lapsed, starts over.
func (s *Store) GrantRoot(ctx context.Context, runID int64, server string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_root (run_id, server, opened_at, opened_exposure)
		SELECT id, $2, $3, exposure_seconds FROM run WHERE id = $1
		ON CONFLICT (run_id, server) DO UPDATE
		SET opened_at = EXCLUDED.opened_at, opened_exposure = EXCLUDED.opened_exposure`, runID, server, at)
	return err
}

// GrantRootFrom records root won on a server whose day counts from the given
// online time, not from now: root opened with a private key ends when the
// key does.
func (s *Store) GrantRootFrom(ctx context.Context, runID int64, server string, at time.Time, from int64) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_root (run_id, server, opened_at, opened_exposure)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (run_id, server) DO UPDATE
		SET opened_at = EXCLUDED.opened_at, opened_exposure = EXCLUDED.opened_exposure`, runID, server, at, from)
	return err
}

// RootsLapsing returns those of the given accounts whose active run has root
// that ran out within the last window seconds of play, lasting as it does
// for lasts seconds of it: the ones whose list of servers has just changed.
func (s *Store) RootsLapsing(ctx context.Context, accountIDs []int64, lasts, window int64) ([]int64, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT r.account_id FROM run_root rr JOIN run r ON r.id = rr.run_id
		WHERE r.active AND r.account_id = ANY($1)
		  AND rr.opened_exposure + $2 <= r.exposure_seconds
		  AND rr.opened_exposure + $2 > r.exposure_seconds - $3
		ORDER BY r.account_id`, accountIDs, lasts, window)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// BackFromBackups returns those of the given accounts whose active run had a
// file it destroyed, or a criminal record it cleared, put back from a backup
// within the last window seconds of play, backupAfter seconds of it after
// it was done. A record cleared on its backup too, which nothing puts back,
// counts as well: one look too many changes nothing.
func (s *Store) BackFromBackups(ctx context.Context, accountIDs []int64, backupAfter, window int64) ([]int64, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT r.account_id FROM run_file f JOIN run r ON r.id = f.run_id
		WHERE r.active AND r.account_id = ANY($1) AND f.deleted
		  AND f.deleted_exposure + $2 <= r.exposure_seconds
		  AND f.deleted_exposure + $2 > r.exposure_seconds - $3
		UNION
		SELECT r.account_id FROM run_record_clear c JOIN run r ON r.id = c.run_id
		WHERE r.active AND r.account_id = ANY($1)
		  AND c.exposure + $2 <= r.exposure_seconds
		  AND c.exposure + $2 > r.exposure_seconds - $3
		ORDER BY 1`, accountIDs, backupAfter, window)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// Why a run ended.
const (
	// OutcomeBusted is a live trace that reached the gateway.
	OutcomeBusted = "BUSTED"
	// OutcomeArrest is an investigation that caught up with the player.
	OutcomeArrest = "ARREST"
	// OutcomeDebt is a second window on a debt that ran out.
	OutcomeDebt = "DEBT"
	// OutcomePrison is a run that ended with the agent's third entry on the
	// record the police keep.
	OutcomePrison = "PRISON"
)

// EndRun closes a run and writes down why. A run ends once, so the first
// reason given is the one kept.
func (s *Store) EndRun(ctx context.Context, runID int64, at time.Time, outcome string) error {
	_, err := s.pool.Exec(ctx, `UPDATE run SET active = false, ended_at = $2, outcome = $3
		WHERE id = $1 AND active`, runID, at, outcome)
	return err
}

// EndedRun is how a run ended, and what it came to.
type EndedRun struct {
	// Outcome is why it ended; empty for a run that ended before the reason
	// was written down.
	Outcome         string
	EndedAt         time.Time
	Reputation      int
	ExposureSeconds int64
	// Contracts is how many contracts were done in it, and Paid what they paid.
	Contracts int
	Paid      int64
}

// LastRun reads how the account's last run ended. It is nil while the account
// has an active run, and for an account that never had one.
func (s *Store) LastRun(ctx context.Context, accountID int64) (*EndedRun, error) {
	var r EndedRun
	var outcome *string
	err := s.pool.QueryRow(ctx, `SELECT r.outcome, r.ended_at, r.reputation, r.exposure_seconds,
			count(m.id)::integer, coalesce(sum(m.reward), 0)::bigint
		FROM run r LEFT JOIN mission m ON m.run_id = r.id AND m.state = $2
		WHERE r.account_id = $1 AND NOT r.active
			AND NOT EXISTS (SELECT 1 FROM run a WHERE a.account_id = $1 AND a.active)
		GROUP BY r.id
		ORDER BY r.ended_at DESC, r.id DESC
		LIMIT 1`, accountID, MissionDone).
		Scan(&outcome, &r.EndedAt, &r.Reputation, &r.ExposureSeconds, &r.Contracts, &r.Paid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if outcome != nil {
		r.Outcome = *outcome
	}
	return &r, nil
}

// HoldingDeadlines returns those of the given accounts whose active run holds
// a contract with a deadline: the ones whose time left changes as they play.
func (s *Store) HoldingDeadlines(ctx context.Context, accountIDs []int64) ([]int64, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT r.account_id FROM mission m JOIN run r ON r.id = m.run_id
		WHERE r.active AND m.state = $2 AND m.deadline > 0 AND r.account_id = ANY($1)
		ORDER BY r.account_id`, accountIDs, MissionAccepted)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// AddExposure adds seconds of online time to the active runs of the given accounts.
func (s *Store) AddExposure(ctx context.Context, accountIDs []int64, seconds int64) error {
	if len(accountIDs) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE run SET exposure_seconds = exposure_seconds + $2
		WHERE active AND account_id = ANY($1)`, accountIDs, seconds)
	return err
}

func collect[T any](ctx context.Context, s *Store, sql string, arg any, scan pgx.RowToFunc[T]) ([]T, error) {
	rows, err := s.pool.Query(ctx, sql, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

func collect2[T any](ctx context.Context, s *Store, sql string, a, b any, scan pgx.RowToFunc[T]) ([]T, error) {
	rows, err := s.pool.Query(ctx, sql, a, b)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// GatewayFile is a copy of somebody's file, on the player's own machine.
// BankTransfer is money a run moved out of an account a bank holds: from
// which account, how much, where to — empty for the run's own account — on
// which day of the game's clock, and when.
type BankTransfer struct {
	Server    string
	Account   string
	Amount    int64
	ToAccount string
	Day       time.Time
	MadeAt    time.Time
}

// Transfer moves money out of an account a bank holds, if the account still
// has that much today: what the catalogue says it holds at the start of the
// day, less what the run took from it that day. Money for the run's own
// account lands there dirty. The run's account is held while it happens, so
// two transfers made at once cannot take the same money twice. It reports
// whether the money moved.
func (s *Store) Transfer(ctx context.Context, runID int64, t BankTransfer, holds int64) (bool, error) {
	moved := false
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM bank_account WHERE run_id = $1 AND is_primary FOR UPDATE`, runID); err != nil {
			return err
		}
		var taken int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM run_bank_transfer
			WHERE run_id = $1 AND server = $2 AND account = $3 AND day = $4`,
			runID, t.Server, t.Account, t.Day).Scan(&taken); err != nil {
			return err
		}
		if holds-taken < t.Amount {
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO run_bank_transfer (run_id, server, account, amount, to_account, day, made_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			runID, t.Server, t.Account, t.Amount, t.ToAccount, t.Day, t.MadeAt); err != nil {
			return err
		}
		if t.ToAccount == "" {
			if _, err := tx.Exec(ctx, `UPDATE bank_account SET balance_dirty = balance_dirty + $2
				WHERE run_id = $1 AND is_primary`, runID, t.Amount); err != nil {
				return err
			}
		}
		moved = true
		return nil
	})
	return moved, err
}

// Transfers returns the money the run moved out of a bank's accounts, oldest
// first.
func (s *Store) Transfers(ctx context.Context, runID int64) ([]BankTransfer, error) {
	return collect(ctx, s, `SELECT server, account, amount, to_account, day, made_at FROM run_bank_transfer
		WHERE run_id = $1 ORDER BY id`, runID,
		func(row pgx.CollectableRow) (BankTransfer, error) {
			var t BankTransfer
			err := row.Scan(&t.Server, &t.Account, &t.Amount, &t.ToAccount, &t.Day, &t.MadeAt)
			return t, err
		})
}

// Shutdown is a server the run took down, and the run's play time from which
// it is down and at which it is back.
type Shutdown struct {
	Server     string
	MadeAt     time.Time
	Down, Back int64
}

// ShutDown writes down that the run took a server down.
func (s *Store) ShutDown(ctx context.Context, runID int64, d Shutdown) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_shutdown (run_id, server, made_at, down, back)
		VALUES ($1, $2, $3, $4, $5)`, runID, d.Server, d.MadeAt, d.Down, d.Back)
	return err
}

// Shutdowns returns the servers the run took down, oldest first.
func (s *Store) Shutdowns(ctx context.Context, runID int64) ([]Shutdown, error) {
	return collect(ctx, s, `SELECT server, made_at, down, back FROM run_shutdown
		WHERE run_id = $1 ORDER BY id`, runID, func(row pgx.CollectableRow) (Shutdown, error) {
		var d Shutdown
		err := row.Scan(&d.Server, &d.MadeAt, &d.Down, &d.Back)
		return d, err
	})
}

// RecordClear is a criminal record the run cleared on a server: the one
// that keeps it, or the one it is backed up to.
type RecordClear struct {
	Server, Person string
	// Exposure is the run's play time at the clearing.
	Exposure int64
}

// ClearRecords writes down that the run cleared people's criminal records on
// a server, at its play time now.
func (s *Store) ClearRecords(ctx context.Context, runID int64, server string, people []string) error {
	return clearRecords(ctx, s.pool, runID, server, people)
}

// PurgeRecords destroys a file that lists criminal records, as DeleteFile
// does, and clears every record it lists with it.
func (s *Store) PurgeRecords(ctx context.Context, runID int64, server, path string, people []string, at time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := deleteFile(ctx, tx, runID, server, path, at); err != nil {
			return err
		}
		return clearRecords(ctx, tx, runID, server, people)
	})
}

func clearRecords(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, runID int64, server string, people []string) error {
	_, err := db.Exec(ctx, `INSERT INTO run_record_clear (run_id, server, person, exposure)
		SELECT r.id, $2, p.person, r.exposure_seconds
		FROM run r, unnest($3::text[]) WITH ORDINALITY AS p(person, n) WHERE r.id = $1 ORDER BY p.n`,
		runID, server, people)
	return err
}

// RecordClears returns the criminal records the run cleared, oldest first.
func (s *Store) RecordClears(ctx context.Context, runID int64) ([]RecordClear, error) {
	return collect(ctx, s, `SELECT server, person, exposure FROM run_record_clear
		WHERE run_id = $1 ORDER BY id`, runID, func(row pgx.CollectableRow) (RecordClear, error) {
		var c RecordClear
		err := row.Scan(&c.Server, &c.Person, &c.Exposure)
		return c, err
	})
}

// Booking is an entry the police wrote on the agent's own record, for a
// small offence the trace or a walk caught them at.
type Booking struct {
	ID int64
	// Server is where the offence was, and Offence what the record says was
	// done there.
	Server, Offence string
	// Month is the month of the game's clock the entry is dated, as the
	// record writes it.
	Month string
	// Exposure is the run's play time at the booking: a clearing made
	// before it does not cover it.
	Exposure int64
}

// Book writes an entry on the agent's own record, at the run's play time now.
func (s *Store) Book(ctx context.Context, runID int64, b Booking, r Repute) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO run_booking (run_id, server, offence, month, exposure)
			SELECT id, $2, $3, $4, exposure_seconds FROM run WHERE id = $1`, runID, b.Server, b.Offence, b.Month); err != nil {
			return err
		}
		return r.apply(ctx, tx, runID)
	})
}

// Bookings returns the entries on the agent's own record, oldest first.
func (s *Store) Bookings(ctx context.Context, runID int64) ([]Booking, error) {
	return collect(ctx, s, `SELECT id, server, offence, month, exposure FROM run_booking
		WHERE run_id = $1 ORDER BY id`, runID, func(row pgx.CollectableRow) (Booking, error) {
		var b Booking
		err := row.Scan(&b.ID, &b.Server, &b.Offence, &b.Month, &b.Exposure)
		return b, err
	})
}

// Social is what a run has made of somebody on a server's staff.
type Social struct {
	Server, Person string
	// Analyzed says the run has looked into them; Tries is how many times it
	// has tried them for the password; SilentUntil is the run's online time
	// until which they will not talk to it.
	Analyzed    bool
	Tries       int
	SilentUntil int64
}

// SocialOf returns what the run has made of anybody it has looked into or
// tried.
func (s *Store) SocialOf(ctx context.Context, runID int64) ([]Social, error) {
	return collect(ctx, s, `SELECT server, person, analyzed, tries, silent_until FROM run_social
		WHERE run_id = $1 ORDER BY server, person`, runID, func(row pgx.CollectableRow) (Social, error) {
		var o Social
		err := row.Scan(&o.Server, &o.Person, &o.Analyzed, &o.Tries, &o.SilentUntil)
		return o, err
	})
}

// Analyze writes down that the run has looked into somebody.
func (s *Store) Analyze(ctx context.Context, runID int64, server, person string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_social (run_id, server, person, analyzed) VALUES ($1, $2, $3, true)
		ON CONFLICT (run_id, server, person) DO UPDATE SET analyzed = true`, runID, server, person)
	return err
}

// Try writes down a try at somebody and returns how many there were before
// it: what a try's chance and its dice are counted from.
func (s *Store) Try(ctx context.Context, runID int64, server, person string) (int, error) {
	var before int
	err := s.pool.QueryRow(ctx, `INSERT INTO run_social (run_id, server, person, tries) VALUES ($1, $2, $3, 1)
		ON CONFLICT (run_id, server, person) DO UPDATE SET tries = run_social.tries + 1
		RETURNING tries - 1`, runID, server, person).Scan(&before)
	return before, err
}

// Silence writes down that somebody will not talk to the run until an online
// time of it.
func (s *Store) Silence(ctx context.Context, runID int64, server, person string, until int64) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_social (run_id, server, person, silent_until) VALUES ($1, $2, $3, $4)
		ON CONFLICT (run_id, server, person) DO UPDATE SET silent_until = GREATEST(run_social.silent_until, $4)`,
		runID, server, person, until)
	return err
}

// Laundering is dirty money on its way back clean.
type Laundering struct {
	ID    int64
	RunID int64
	// AccountID is the player's, carried along so that the money coming
	// back can be told to them.
	AccountID   int64
	Amount, Fee int64
	// Due is the run's online time at which the money is back.
	Due int64
	// Noticed says a bank looking into the run saw the laundering.
	Noticed   bool
	StartedAt time.Time
}

// StartLaundering takes dirty money out of the run's own account to be
// laundered, and reports false, with nothing taken, when the account holds
// less dirty money than that.
func (s *Store) StartLaundering(ctx context.Context, l Laundering) (int64, bool, error) {
	var id int64
	err := s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE bank_account SET balance_dirty = balance_dirty - $2
			WHERE run_id = $1 AND is_primary AND balance_dirty >= $2`, l.RunID, l.Amount)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO run_laundering (run_id, amount, fee, due, started_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, l.RunID, l.Amount, l.Fee, l.Due, l.StartedAt).Scan(&id)
	})
	if err != nil {
		return 0, false, err
	}
	return id, id != 0, nil
}

// Launderings returns the run's launderings still in progress, oldest first.
func (s *Store) Launderings(ctx context.Context, runID int64) ([]Laundering, error) {
	return collect(ctx, s, `SELECT l.id, l.run_id, r.account_id, l.amount, l.fee, l.due, l.noticed, l.started_at
		FROM run_laundering l JOIN run r ON r.id = l.run_id
		WHERE l.run_id = $1 AND l.paid_at IS NULL ORDER BY l.id`, runID, scanLaundering)
}

// DueLaunderings returns the launderings whose money is due back: the run's
// online time has passed what they wait for.
func (s *Store) DueLaunderings(ctx context.Context) ([]Laundering, error) {
	rows, err := s.pool.Query(ctx, `SELECT l.id, l.run_id, r.account_id, l.amount, l.fee, l.due, l.noticed, l.started_at
		FROM run_laundering l JOIN run r ON r.id = l.run_id
		WHERE l.paid_at IS NULL AND r.active AND l.due <= r.exposure_seconds
		ORDER BY l.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLaundering)
}

func scanLaundering(row pgx.CollectableRow) (Laundering, error) {
	var l Laundering
	err := row.Scan(&l.ID, &l.RunID, &l.AccountID, &l.Amount, &l.Fee, &l.Due, &l.Noticed, &l.StartedAt)
	return l, err
}

// PayLaundering pays laundered money back into the run's own account, clean
// and less the fee, and closes the laundering in the same step: it is paid
// once, however many times it is asked.
func (s *Store) PayLaundering(ctx context.Context, id int64, at time.Time) (bool, error) {
	paid := false
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var runID, back int64
		err := tx.QueryRow(ctx, `UPDATE run_laundering SET paid_at = $2 WHERE id = $1 AND paid_at IS NULL
			RETURNING run_id, amount - fee`, id, at).Scan(&runID, &back)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bank_account SET balance_clean = balance_clean + $2
			WHERE run_id = $1 AND is_primary`, runID, back); err != nil {
			return err
		}
		paid = true
		return nil
	})
	return paid, err
}

// NoticeLaunderings marks the run's launderings in progress that no bank has
// seen yet as seen by a bank's walk, and adds weight to the walk for each of
// them. It returns how many there were.
func (s *Store) NoticeLaunderings(ctx context.Context, runID, investigation int64, weight int) (int, error) {
	n := 0
	err := s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE run_laundering SET noticed = true
			WHERE run_id = $1 AND paid_at IS NULL AND NOT noticed`, runID)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if n == 0 {
			return nil
		}
		tag, err = tx.Exec(ctx, `UPDATE investigation SET severity = severity + $3
			WHERE id = $1 AND run_id = $2`, investigation, runID, n*weight)
		if err == nil && tag.RowsAffected() != 1 {
			err = fmt.Errorf("investigation %d is not one of run %d", investigation, runID)
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// TakenOn returns what the run took from the accounts of a bank's server on
// a day of the game's clock, by account.
func (s *Store) TakenOn(ctx context.Context, runID int64, server string, day time.Time) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT account, sum(amount) FROM run_bank_transfer
		WHERE run_id = $1 AND server = $2 AND day = $3 GROUP BY account`, runID, server, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var account string
		var amount int64
		if err := rows.Scan(&account, &amount); err != nil {
			return nil, err
		}
		out[account] = amount
	}
	return out, rows.Err()
}

type GatewayFile struct {
	Server   string
	Path     string
	SizeMB   int
	CopiedAt time.Time
	// CopiedExposure is the online time the copy was taken at, which says
	// how long a private key still opens its server; nil for a copy taken
	// before it was written down.
	CopiedExposure *int64
}

// CopyToGateway writes down a copy the player took, at the online time the
// run has played so far. A copy taken again replaces the one before.
func (s *Store) CopyToGateway(ctx context.Context, runID int64, f GatewayFile) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO gateway_file (run_id, server, path, size_mb, copied_at, copied_exposure)
		SELECT id, $2, $3, $4, $5, exposure_seconds FROM run WHERE id = $1
		ON CONFLICT (run_id, server, path) DO UPDATE
		SET size_mb = EXCLUDED.size_mb, copied_at = EXCLUDED.copied_at, copied_exposure = EXCLUDED.copied_exposure`,
		runID, f.Server, f.Path, f.SizeMB, f.CopiedAt)
	return err
}

// GatewayFiles returns what the run has taken, oldest first.
func (s *Store) GatewayFiles(ctx context.Context, runID int64) ([]GatewayFile, error) {
	return collect(ctx, s, `SELECT server, path, size_mb, copied_at, copied_exposure FROM gateway_file
		WHERE run_id = $1 ORDER BY copied_at, path`, runID,
		func(row pgx.CollectableRow) (GatewayFile, error) {
			var f GatewayFile
			err := row.Scan(&f.Server, &f.Path, &f.SizeMB, &f.CopiedAt, &f.CopiedExposure)
			return f, err
		})
}

// DeleteGatewayFile deletes a copy from the run's gateway, and reports whether
// there was one to delete.
func (s *Store) DeleteGatewayFile(ctx context.Context, runID int64, server, path string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM gateway_file WHERE run_id = $1 AND server = $2 AND path = $3`,
		runID, server, path)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// DeleteFile writes down that the run destroyed a file on a server, and how
// much it had played by then. Destroying it again starts that over. What the
// run had done to the file goes with it — the decryption, the fields written
// into it — because what its owner puts back is the owner's own copy.
func (s *Store) DeleteFile(ctx context.Context, runID int64, server, path string, at time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error { return deleteFile(ctx, tx, runID, server, path, at) })
}

// deleteFile is DeleteFile in a transaction of the caller's.
func deleteFile(ctx context.Context, tx pgx.Tx, runID int64, server, path string, at time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO run_file (run_id, server, path, deleted, deleted_at, deleted_exposure)
		SELECT id, $2, $3, true, $4, exposure_seconds FROM run WHERE id = $1
		ON CONFLICT (run_id, server, path) DO UPDATE
		SET deleted = true, deleted_at = $4, deleted_exposure = EXCLUDED.deleted_exposure, decrypted_at = NULL`,
		runID, server, path, at); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM run_file_field WHERE run_id = $1 AND server = $2 AND path = $3`,
		runID, server, path)
	return err
}

// Deletion is a file the run destroyed: when, and whether its owner has put
// it back from a backup since.
type Deletion struct {
	At   time.Time
	Back bool
}

// DeletedFiles returns the files this run has destroyed on one server, by
// path. A file is back once the run has played backupAfter seconds since it
// was destroyed.
func (s *Store) DeletedFiles(ctx context.Context, runID int64, server string, backupAfter int64) (map[string]Deletion, error) {
	rows, err := s.pool.Query(ctx, `SELECT f.path, f.deleted_at,
			coalesce(r.exposure_seconds - f.deleted_exposure >= $3, false)
		FROM run_file f JOIN run r ON r.id = f.run_id
		WHERE f.run_id = $1 AND f.server = $2 AND f.deleted`, runID, server, backupAfter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Deletion{}
	for rows.Next() {
		var path string
		var at *time.Time
		var d Deletion
		if err := rows.Scan(&path, &at, &d.Back); err != nil {
			return nil, err
		}
		if at != nil {
			d.At = *at
		}
		out[path] = d
	}
	return out, rows.Err()
}

// MarkDecrypted writes down that the run decrypted a file on a server: for the
// run alone, it reads plain from then on.
func (s *Store) MarkDecrypted(ctx context.Context, runID int64, server, path string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_file (run_id, server, path, decrypted_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (run_id, server, path) DO UPDATE SET decrypted_at = $4`,
		runID, server, path, at)
	return err
}

// DecryptedFiles returns the paths this run has decrypted on one server.
func (s *Store) DecryptedFiles(ctx context.Context, runID int64, server string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT path FROM run_file
		WHERE run_id = $1 AND server = $2 AND decrypted_at IS NOT NULL`, runID, server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		out[path] = true
	}
	return out, rows.Err()
}

// GoneFiles returns every file this run has destroyed and its owner has not
// put back yet, keyed by server and path, so that nothing offers work on
// something that is not there.
func (s *Store) GoneFiles(ctx context.Context, runID int64, backupAfter int64) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT f.server, f.path
		FROM run_file f JOIN run r ON r.id = f.run_id
		WHERE f.run_id = $1 AND f.deleted
		AND NOT coalesce(r.exposure_seconds - f.deleted_exposure >= $2, false)`, runID, backupAfter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var server, path string
		if err := rows.Scan(&server, &path); err != nil {
			return nil, err
		}
		out[server+"\x00"+path] = true
	}
	return out, rows.Err()
}

// The states a contract passes through.
const (
	MissionAvailable = "AVAILABLE"
	MissionAccepted  = "ACCEPTED"
	MissionDone      = "DONE"
	MissionFailed    = "FAILED"
	// MissionWithdrawn is a contract its client took back, on the board or
	// held, because the file it named is gone from its owner's machine.
	MissionWithdrawn = "WITHDRAWN"
)

// Mission is one contract, generated for one run from the catalogue.
type Mission struct {
	ID     int64
	RunID  int64
	Kind   string
	Target string
	File   string
	// Field and Value are, for a contract to change data, the field of the
	// record and the value it wants written there.
	Field string
	Value string
	// Person and Evidence are, for a contract to frame somebody, who it is
	// and the evidence the client sends to do it with; EvidenceCopies is how
	// many copies of it the client has sent, the first included.
	Person         string
	Evidence       string
	EvidenceCopies int
	// ToAccount is, for a contract to move money out of a bank, the
	// client's own account, where the money is to go.
	ToAccount string
	// Moment and Route are, for a contract to trace a hacker, when they
	// broke into the target, and the servers they came through, the nearest
	// first.
	Moment             *time.Time
	Route              []string
	Client             string
	Difficulty         string
	Reward             int64
	ReputationRequired int
	ReputationGain     int
	Deadline           int64
	State              string
	AcceptedAtExposure *int64
	// AcceptedAt is when the contract was taken on. What counts as done has
	// to have happened after it.
	AcceptedAt *time.Time
	CreatedAt  time.Time
}

// AddMissions writes new contracts onto the board.
func (s *Store) AddMissions(ctx context.Context, missions []Mission) error {
	for _, m := range missions {
		if _, err := s.pool.Exec(ctx, `INSERT INTO mission (run_id, kind, target, file, field, value, person,
				evidence, client, difficulty, reward, reputation_required, reputation_gain, deadline, state, created_at, to_account,
				moment, route)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`,
			m.RunID, m.Kind, m.Target, m.File, m.Field, m.Value, m.Person, m.Evidence, m.Client, m.Difficulty, m.Reward,
			m.ReputationRequired, m.ReputationGain, m.Deadline, m.State, m.CreatedAt, m.ToAccount, m.Moment, route(m.Route)); err != nil {
			return err
		}
	}
	return nil
}

// MissionsOfRun returns the run's contracts: what is on the board and what it
// has taken on, oldest first.
func (s *Store) MissionsOfRun(ctx context.Context, runID int64) ([]Mission, error) {
	return collect(ctx, s, `SELECT id, run_id, kind, target, file, field, value, person, evidence, evidence_copies, client, difficulty, reward,
			reputation_required, reputation_gain, deadline, state, accepted_at_exposure,
			accepted_at, created_at, to_account, moment, route
		FROM mission WHERE run_id = $1 ORDER BY id`, runID,
		func(row pgx.CollectableRow) (Mission, error) {
			var m Mission
			err := row.Scan(&m.ID, &m.RunID, &m.Kind, &m.Target, &m.File, &m.Field, &m.Value, &m.Person, &m.Evidence, &m.EvidenceCopies, &m.Client, &m.Difficulty,
				&m.Reward, &m.ReputationRequired, &m.ReputationGain, &m.Deadline, &m.State,
				&m.AcceptedAtExposure, &m.AcceptedAt, &m.CreatedAt, &m.ToAccount, &m.Moment, &m.Route)
			return m, err
		})
}

// route is a contract's route as the database keeps it: never null.
func route(servers []string) []string {
	if servers == nil {
		return []string{}
	}
	return servers
}

// FieldEdit is a value this run wrote into a field of a record.
type FieldEdit struct {
	Server   string
	Path     string
	Field    string
	Value    string
	EditedAt time.Time
}

// EditField writes a value into a field of a record, for this run alone. A
// later change of the same field replaces the earlier one.
func (s *Store) EditField(ctx context.Context, runID int64, e FieldEdit) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_file_field (run_id, server, path, field, value, edited_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (run_id, server, path, field) DO UPDATE SET value = EXCLUDED.value, edited_at = EXCLUDED.edited_at`,
		runID, e.Server, e.Path, e.Field, e.Value, e.EditedAt)
	return err
}

// FieldEdits are the values this run has written into records.
func (s *Store) FieldEdits(ctx context.Context, runID int64) ([]FieldEdit, error) {
	return collect(ctx, s, `SELECT server, path, field, value, edited_at FROM run_file_field
		WHERE run_id = $1 ORDER BY server, path, field`, runID,
		func(row pgx.CollectableRow) (FieldEdit, error) {
			var e FieldEdit
			err := row.Scan(&e.Server, &e.Path, &e.Field, &e.Value, &e.EditedAt)
			return e, err
		})
}

// Planted is a piece of evidence this run planted on a server.
type Planted struct {
	MissionID int64
	Server    string
	Path      string
	Evidence  string
	PlantedAt time.Time
}

// Plant writes down evidence planted on a server.
func (s *Store) Plant(ctx context.Context, runID int64, p Planted) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO run_planted (run_id, mission_id, server, path, evidence, planted_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		runID, p.MissionID, p.Server, p.Path, p.Evidence, p.PlantedAt)
	return err
}

// PlantedEvidence is the evidence this run has planted, oldest first, what
// it destroyed since included.
func (s *Store) PlantedEvidence(ctx context.Context, runID int64) ([]Planted, error) {
	return collect(ctx, s, `SELECT mission_id, server, path, evidence, planted_at FROM run_planted
		WHERE run_id = $1 ORDER BY id`, runID,
		func(row pgx.CollectableRow) (Planted, error) {
			var p Planted
			err := row.Scan(&p.MissionID, &p.Server, &p.Path, &p.Evidence, &p.PlantedAt)
			return p, err
		})
}

// ErrMissionMoved is returned when a contract is no longer in the state a
// change starts from: something else moved it first.
var ErrMissionMoved = errors.New("the contract has moved on")

// A contract moves only from the state it is in, and each change below says
// which one in its own UPDATE. The state is the gate: two requests for the
// same change cannot both pass it, so a contract is never accepted, closed or
// paid twice.

// AcceptMission takes a contract off the board, with the online time and the
// moment it was taken on, and what it pays: the reward agreed then.
func (s *Store) AcceptMission(ctx context.Context, runID, id, exposure int64, at time.Time, reward int64) error {
	return moveMission(ctx, s.pool, `UPDATE mission SET state = $3, accepted_at_exposure = $4, accepted_at = $5, reward = $7
		WHERE id = $1 AND run_id = $2 AND state = $6`, id, runID, MissionAccepted, exposure, at, MissionAvailable, reward)
}

// FailMission closes a contract the run held without paying for it — out of
// time, dropped, or done wrong — and makes the change to the run's name that
// comes of it, in the same transaction: a contract closed twice at once
// costs the run once.
func (s *Store) FailMission(ctx context.Context, runID, id int64, r Repute) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := moveMission(ctx, tx, `UPDATE mission SET state = $3
			WHERE id = $1 AND run_id = $2 AND state = $4`, id, runID, MissionFailed, MissionAccepted); err != nil {
			return err
		}
		return r.apply(ctx, tx, runID)
	})
}

// WithdrawMission closes a contract on a file its owner no longer keeps, on
// the board or held, without paying for it and without holding it against
// the run.
func (s *Store) WithdrawMission(ctx context.Context, runID, id int64) error {
	return moveMission(ctx, s.pool, `UPDATE mission SET state = $3
		WHERE id = $1 AND run_id = $2 AND state IN ($4, $5)`, id, runID, MissionWithdrawn, MissionAvailable, MissionAccepted)
}

// CompleteMission closes a contract the run held as done and pays for it in
// the same transaction: the clean reward into the primary account, and the
// change to the run's name it earns.
func (s *Store) CompleteMission(ctx context.Context, runID, id, reward int64, r Repute) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := moveMission(ctx, tx, `UPDATE mission SET state = $3
			WHERE id = $1 AND run_id = $2 AND state = $4`, id, runID, MissionDone, MissionAccepted); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bank_account SET balance_clean = balance_clean + $2
			WHERE run_id = $1 AND is_primary`, runID, reward); err != nil {
			return err
		}
		return r.apply(ctx, tx, runID)
	})
}

// AnotherCopy buys another copy of a contract's evidence, and reports
// whether there was money enough. The contract has to be held still: one
// moved meanwhile is ErrMissionMoved, and nothing is paid.
func (s *Store) AnotherCopy(ctx context.Context, runID, id, price int64, w Watch) (bool, Paid, error) {
	bought, paid := false, Paid{}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := holdAccount(ctx, tx, runID)
		if err != nil {
			return err
		}
		p, ok, err := a.pay(ctx, tx, price, 0, w)
		if err != nil || !ok {
			return err
		}
		if err := moveMission(ctx, tx, `UPDATE mission SET evidence_copies = evidence_copies + 1
			WHERE id = $1 AND run_id = $2 AND state = $3`, id, runID, MissionAccepted); err != nil {
			return err
		}
		bought, paid = true, p
		return nil
	})
	if err != nil {
		return false, Paid{}, err
	}
	return bought, paid, nil
}

// moveMission runs one guarded change of a contract's state and reports
// ErrMissionMoved when the contract was not where the change starts from.
func moveMission(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrMissionMoved
	}
	return nil
}
