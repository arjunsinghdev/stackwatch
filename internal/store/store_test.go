package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// A database from before per-webhook delivery must not resend what was
// already delivered, and must still send what was not.
func TestMigrateKeepsDeliveredSignals(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	now := time.Now().Unix()

	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE companies (id INTEGER PRIMARY KEY, name TEXT NOT NULL, ats TEXT NOT NULL, board TEXT NOT NULL,
		  created_at INTEGER NOT NULL, last_polled_at INTEGER, last_error TEXT NOT NULL DEFAULT '', UNIQUE (ats, board))`,
		`CREATE TABLE signals (id INTEGER PRIMARY KEY, company_id INTEGER NOT NULL, job_id INTEGER, kind TEXT NOT NULL,
		  key TEXT NOT NULL, label TEXT NOT NULL, category TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '',
		  created_at INTEGER NOT NULL, notified_at INTEGER)`,
		`CREATE TABLE webhooks (id INTEGER PRIMARY KEY, url TEXT NOT NULL UNIQUE, format TEXT NOT NULL, created_at INTEGER NOT NULL)`,
		`INSERT INTO companies (id, name, ats, board, created_at) VALUES (1, 'Acme', 'greenhouse', 'acme', 0)`,
		`INSERT INTO webhooks (id, url, format, created_at) VALUES (1, 'https://example.com/hook', 'json', 0)`,
	}
	for _, q := range stmts {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	old.Exec(`INSERT INTO signals (id, company_id, kind, key, label, created_at, notified_at) VALUES (1, 1, 'role', 'sdr', 'SDR', ?, ?)`, now, now)
	old.Exec(`INSERT INTO signals (id, company_id, kind, key, label, created_at) VALUES (2, 1, 'role', 'ae', 'AE', ?)`, now)
	old.Close()

	for range 2 { // opening twice must not change the answer
		st, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		sigs, err := st.PendingSignals(ctx, 1, time.Unix(now-60, 0), 10)
		st.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(sigs) != 1 || sigs[0].ID != 2 {
			t.Fatalf("pending after migration: %+v, want only signal 2", sigs)
		}
	}
}
