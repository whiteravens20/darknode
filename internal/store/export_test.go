// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package store

import (
	"context"
	"io/fs"
	"strconv"
	"testing/fstest"
)

// MigrateUpTo applies the embedded migrations up to version n alone, so that
// a test can write data the way an older database held it and then migrate
// the rest of the way.
func (s *Store) MigrateUpTo(ctx context.Context, n int) error {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	older := fstest.MapFS{}
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if v, _ := strconv.Atoi(m[1]); v > n {
			continue
		}
		data, err := fs.ReadFile(migrationFiles, "migrations/"+e.Name())
		if err != nil {
			return err
		}
		older["migrations/"+e.Name()] = &fstest.MapFile{Data: data}
	}
	return s.migrate(ctx, older)
}

// Exec runs a statement, for a test that writes what no method of today
// writes any more.
func (s *Store) Exec(ctx context.Context, sql string, args ...any) error {
	_, err := s.pool.Exec(ctx, sql, args...)
	return err
}
