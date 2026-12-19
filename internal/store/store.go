// Package store keeps companies, their jobs, their technology profile and the
// signals found, in SQLite. SQLite keeps the product a single binary with one
// file to back up, which is plenty for thousands of tracked companies.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no CGO
)

// ErrExists is returned when adding a company that is already tracked.
var ErrExists = errors.New("already exists")

// ErrNotFound is returned when an id does not exist.
var ErrNotFound = errors.New("not found")

// Store wraps the database.
type Store struct{ db *sql.DB }

// querier is what *sql.DB and *sql.Tx have in common.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Q runs the per-poll queries, either directly or inside a sync transaction.
type Q struct{ q querier }

// Open opens (and migrates) the database at path. Use ":memory:" in tests.
func Open(path string) (*Store, error) {
	// temp_store(2): temp tables and big sorts in memory, so a read-only root
	// filesystem (as in the Kubernetes manifest) is fine.
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=temp_store(2)"
	if path != ":memory:" {
		dsn += "&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: SQLite serialises writes anyway, and this keeps an
	// in-memory database shared between calls.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

const schema = `
CREATE TABLE IF NOT EXISTS companies (
  id             INTEGER PRIMARY KEY,
  name           TEXT NOT NULL,
  ats            TEXT NOT NULL,
  board          TEXT NOT NULL,
  created_at     INTEGER NOT NULL,
  last_polled_at INTEGER,
  last_success_at INTEGER,
  not_found_since INTEGER,
  last_error     TEXT NOT NULL DEFAULT '',
  UNIQUE (ats, board)
);
CREATE TABLE IF NOT EXISTS jobs (
  id            INTEGER PRIMARY KEY,
  company_id    INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
  ext_id        TEXT NOT NULL,
  title         TEXT NOT NULL,
  department    TEXT NOT NULL DEFAULT '',
  location      TEXT NOT NULL DEFAULT '',
  url           TEXT NOT NULL DEFAULT '',
  posted_at     INTEGER,
  first_seen_at INTEGER NOT NULL,
  last_seen_at  INTEGER NOT NULL,
  closed_at     INTEGER,
  UNIQUE (company_id, ext_id)
);
CREATE INDEX IF NOT EXISTS jobs_open ON jobs(company_id, closed_at);
CREATE TABLE IF NOT EXISTS company_tech (
  company_id    INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
  tech_key      TEXT NOT NULL,
  label         TEXT NOT NULL,
  category      TEXT NOT NULL,
  mentions      INTEGER NOT NULL DEFAULT 0,
  first_seen_at INTEGER NOT NULL,
  last_seen_at  INTEGER NOT NULL,
  PRIMARY KEY (company_id, tech_key)
);
CREATE TABLE IF NOT EXISTS signals (
  id          INTEGER PRIMARY KEY,
  company_id  INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
  job_id      INTEGER REFERENCES jobs(id) ON DELETE SET NULL,
  kind        TEXT NOT NULL,
  key         TEXT NOT NULL,
  label       TEXT NOT NULL,
  category    TEXT NOT NULL DEFAULT '',
  evidence    TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,
  notified_at INTEGER
);
CREATE INDEX IF NOT EXISTS signals_recent ON signals(created_at DESC);
CREATE INDEX IF NOT EXISTS signals_company ON signals(company_id, kind, key, created_at);
CREATE TABLE IF NOT EXISTS webhooks (
  id         INTEGER PRIMARY KEY,
  url        TEXT NOT NULL UNIQUE,
  format     TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS deliveries (
  webhook_id   INTEGER NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
  signal_id    INTEGER NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
  delivered_at INTEGER NOT NULL,
  PRIMARY KEY (webhook_id, signal_id)
);
CREATE INDEX IF NOT EXISTS deliveries_signal ON deliveries(signal_id);
`

func (s *Store) migrate(ctx context.Context) error {
	// One transaction, so the deliveries table never exists without the
	// carry-over below (which would resend everything already delivered).
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hadDeliveries int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'deliveries'`).Scan(&hadDeliveries); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if hadDeliveries == 0 {
		// Delivery used to be one flag per signal (notified_at) for all
		// webhooks at once. Carry it over so nothing is sent twice.
		// Only recent signals matter: older ones are never resent.
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO deliveries (webhook_id, signal_id, delivered_at)
			SELECT w.id, g.id, g.notified_at FROM webhooks w, signals g
			WHERE g.notified_at IS NOT NULL AND g.created_at >= ?`, time.Now().Add(-48*time.Hour).Unix()); err != nil {
			return err
		}
	}
	// Columns added after the first release.
	for _, col := range []string{"last_success_at", "not_found_since"} {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE companies ADD COLUMN `+col+` INTEGER`); err != nil &&
			!strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return tx.Commit()
}

// ---------- companies ----------

// Company is a tracked company.
type Company struct {
	ID           int64      `json:"id"`
	Name         string     `json:"name"`
	ATS          string     `json:"ats"`
	Board        string     `json:"board"`
	CreatedAt    time.Time  `json:"created_at"`
	LastPolledAt *time.Time `json:"last_polled_at"`
	// LastSuccessAt is the last time the board was read and stored without
	// error. Nil means the next successful poll is the baseline import.
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastError     string     `json:"last_error,omitempty"`
	OpenJobs      int        `json:"open_jobs"`
	Techs         int        `json:"techs"`
	Signals30d    int        `json:"signals_30d"`
}

// AddCompany starts tracking a company's board.
func (s *Store) AddCompany(ctx context.Context, name, ats, board string) (Company, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO companies (name, ats, board, created_at) VALUES (?, ?, ?, ?)`,
		name, ats, board, now.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Company{}, ErrExists
		}
		return Company{}, err
	}
	id, _ := res.LastInsertId()
	return Company{ID: id, Name: name, ATS: ats, Board: board, CreatedAt: now.Truncate(time.Second)}, nil
}

const companyCols = `
  c.id, c.name, c.ats, c.board, c.created_at, c.last_polled_at, c.last_success_at, c.last_error,
  (SELECT COUNT(*) FROM jobs j WHERE j.company_id = c.id AND j.closed_at IS NULL),
  (SELECT COUNT(*) FROM company_tech t WHERE t.company_id = c.id),
  (SELECT COUNT(*) FROM signals g WHERE g.company_id = c.id AND g.created_at >= ?)`

func scanCompany(sc interface{ Scan(...any) error }) (Company, error) {
	var c Company
	var created int64
	var polled, success sql.NullInt64
	err := sc.Scan(&c.ID, &c.Name, &c.ATS, &c.Board, &created, &polled, &success, &c.LastError, &c.OpenJobs, &c.Techs, &c.Signals30d)
	c.CreatedAt = time.Unix(created, 0).UTC()
	if polled.Valid {
		t := time.Unix(polled.Int64, 0).UTC()
		c.LastPolledAt = &t
	}
	if success.Valid {
		t := time.Unix(success.Int64, 0).UTC()
		c.LastSuccessAt = &t
	}
	return c, err
}

// ListCompanies returns every tracked company with live counts.
func (s *Store) ListCompanies(ctx context.Context) ([]Company, error) {
	since := time.Now().Add(-30 * 24 * time.Hour).Unix()
	rows, err := s.db.QueryContext(ctx, `SELECT`+companyCols+` FROM companies c ORDER BY c.name COLLATE NOCASE`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Company{}
	for rows.Next() {
		c, err := scanCompany(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCompany returns one company.
func (s *Store) GetCompany(ctx context.Context, id int64) (Company, error) {
	since := time.Now().Add(-30 * 24 * time.Hour).Unix()
	c, err := scanCompany(s.db.QueryRowContext(ctx, `SELECT`+companyCols+` FROM companies c WHERE c.id = ?`, since, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Company{}, ErrNotFound
	}
	return c, err
}

// DeleteCompany stops tracking a company and drops its data.
func (s *Store) DeleteCompany(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM companies WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkPolled records the outcome of a poll.
func (s *Store) MarkPolled(ctx context.Context, id int64, at time.Time, pollErr error) error {
	msg := ""
	if pollErr != nil {
		msg = pollErr.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE companies SET last_polled_at = ?, last_error = ? WHERE id = ?`, at.Unix(), msg, id)
	return err
}

// MarkNotFound records that a company's board answered 404 and returns
// since when it has done so without a successful sync in between.
func (s *Store) MarkNotFound(ctx context.Context, companyID int64, at time.Time) (time.Time, error) {
	var since int64
	err := s.db.QueryRowContext(ctx,
		`UPDATE companies SET not_found_since = COALESCE(not_found_since, ?) WHERE id = ? RETURNING not_found_since`,
		at.Unix(), companyID).Scan(&since)
	return time.Unix(since, 0).UTC(), err
}

// CloseAllJobs closes every open job of a company, for a board that is gone.
// The jobs reopen if the board comes back.
func (s *Store) CloseAllJobs(ctx context.Context, companyID int64, at time.Time) (int, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE jobs SET closed_at = ? WHERE company_id = ? AND closed_at IS NULL`, at.Unix(), companyID)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return int(n), nil
}

// ---------- jobs ----------

// JobInput is a job as fetched from a board.
type JobInput struct {
	ExtID, Title, Department, Location, URL string
	PostedAt                                time.Time
}

// NewJob is a job seen for the first time in this sync.
type NewJob struct {
	ID int64
	JobInput
}

// SyncResult says what changed on a board.
type SyncResult struct {
	New    []NewJob
	Closed int
	Open   int
}

// SyncJobs stores the current open jobs of a company: it inserts jobs not
// seen before, refreshes last_seen on the rest, reopens jobs that came back,
// and closes jobs that are gone. Then it calls fn, if not nil, to record the
// signals of the new jobs, and marks the company as successfully synced.
// All of it is one transaction: if anything fails, the new jobs stay unknown
// and come back as new on the next poll, so no signal is lost.
func (s *Store) SyncJobs(ctx context.Context, companyID int64, jobs []JobInput, now time.Time, fn func(Q, SyncResult) error) (SyncResult, error) {
	var res SyncResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	known := map[string]int64{}
	rows, err := tx.QueryContext(ctx, `SELECT ext_id, id FROM jobs WHERE company_id = ?`, companyID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var ext string
		var id int64
		if err := rows.Scan(&ext, &id); err != nil {
			rows.Close()
			return res, err
		}
		known[ext] = id
	}
	rows.Close()

	ts := now.Unix()
	seen := make(map[string]bool, len(jobs))
	for _, j := range jobs {
		if j.ExtID == "" || seen[j.ExtID] {
			continue
		}
		seen[j.ExtID] = true
		if id, ok := known[j.ExtID]; ok {
			if _, err := tx.ExecContext(ctx,
				`UPDATE jobs SET title = ?, department = ?, location = ?, url = ?, last_seen_at = ?, closed_at = NULL WHERE id = ?`,
				j.Title, j.Department, j.Location, j.URL, ts, id); err != nil {
				return res, err
			}
			continue
		}
		var posted any
		if !j.PostedAt.IsZero() {
			posted = j.PostedAt.Unix()
		}
		r, err := tx.ExecContext(ctx,
			`INSERT INTO jobs (company_id, ext_id, title, department, location, url, posted_at, first_seen_at, last_seen_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			companyID, j.ExtID, j.Title, j.Department, j.Location, j.URL, posted, ts, ts)
		if err != nil {
			return res, err
		}
		id, _ := r.LastInsertId()
		res.New = append(res.New, NewJob{ID: id, JobInput: j})
	}

	// Close every known job that is no longer on the board. Decided by id,
	// not by timestamp, so two polls in the same second still close jobs.
	for ext, id := range known {
		if seen[ext] {
			continue
		}
		r, err := tx.ExecContext(ctx, `UPDATE jobs SET closed_at = ? WHERE id = ? AND closed_at IS NULL`, ts, id)
		if err != nil {
			return res, err
		}
		n, _ := r.RowsAffected()
		res.Closed += int(n)
	}
	res.Open = len(seen)
	if fn != nil {
		if err := fn(Q{tx}, res); err != nil {
			return res, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE companies SET last_success_at = ?, not_found_since = NULL WHERE id = ?`, ts, companyID); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// DeptCount is a department's open roles, and how many of them are recent.
type DeptCount struct {
	Recent, Open int
}

// DepartmentGrowth returns, per department, the open roles and how many of
// them were posted (or first seen) since `since`.
// With postedOnly, jobs without a posting date never count as recent (used
// on the baseline import, where first_seen is just "now").
func (q Q) DepartmentGrowth(ctx context.Context, companyID int64, since time.Time, postedOnly bool) (map[string]DeptCount, error) {
	recent := `COALESCE(posted_at, first_seen_at)`
	if postedOnly {
		recent = `COALESCE(posted_at, 0)`
	}
	rows, err := q.q.QueryContext(ctx, `
		SELECT department,
		       SUM(CASE WHEN `+recent+` >= ? THEN 1 ELSE 0 END),
		       COUNT(*)
		FROM jobs
		WHERE company_id = ? AND closed_at IS NULL AND department != ''
		GROUP BY department`, since.Unix(), companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]DeptCount{}
	for rows.Next() {
		var d string
		var c DeptCount
		if err := rows.Scan(&d, &c.Recent, &c.Open); err != nil {
			return nil, err
		}
		out[d] = c
	}
	return out, rows.Err()
}

// ---------- technology profile ----------

// TechMention is one technology found in one job.
type TechMention struct {
	Key, Label, Category string
}

// AddTech records a mention and reports whether the company had never
// mentioned this technology before.
func (q Q) AddTech(ctx context.Context, companyID int64, t TechMention, now time.Time) (isNew bool, err error) {
	res, err := q.q.ExecContext(ctx, `
		INSERT INTO company_tech (company_id, tech_key, label, category, mentions, first_seen_at, last_seen_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT (company_id, tech_key) DO NOTHING`,
		companyID, t.Key, t.Label, t.Category, now.Unix(), now.Unix())
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return true, nil
	}
	_, err = q.q.ExecContext(ctx,
		`UPDATE company_tech SET mentions = mentions + 1, last_seen_at = ? WHERE company_id = ? AND tech_key = ?`,
		now.Unix(), companyID, t.Key)
	return false, err
}

// StackItem is one entry of a company's technology profile.
type StackItem struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Category    string    `json:"category"`
	Mentions    int       `json:"mentions"`
	FirstSeenAt time.Time `json:"first_seen_at"`
}

// Stack returns a company's technologies, most mentioned first.
func (s *Store) Stack(ctx context.Context, companyID int64) ([]StackItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT tech_key, label, category, mentions, first_seen_at FROM company_tech
		WHERE company_id = ? ORDER BY mentions DESC, label`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StackItem{}
	for rows.Next() {
		var it StackItem
		var first int64
		if err := rows.Scan(&it.Key, &it.Label, &it.Category, &it.Mentions, &first); err != nil {
			return nil, err
		}
		it.FirstSeenAt = time.Unix(first, 0).UTC()
		out = append(out, it)
	}
	return out, rows.Err()
}

// ---------- signals ----------

// Signal is one finding shown to the user.
type Signal struct {
	ID          int64     `json:"id"`
	CompanyID   int64     `json:"company_id"`
	CompanyName string    `json:"company"`
	Kind        string    `json:"kind"`
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Category    string    `json:"category"`
	Evidence    string    `json:"evidence"`
	JobTitle    string    `json:"job_title,omitempty"`
	JobURL      string    `json:"job_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// NewSignal is what the poller records.
type NewSignal struct {
	CompanyID                            int64
	JobID                                int64 // 0 for company-level signals
	Kind, Key, Label, Category, Evidence string
}

// AddSignal stores a signal and returns its id.
func (q Q) AddSignal(ctx context.Context, sig NewSignal, now time.Time) (int64, error) {
	var job any
	if sig.JobID != 0 {
		job = sig.JobID
	}
	r, err := q.q.ExecContext(ctx, `
		INSERT INTO signals (company_id, job_id, kind, key, label, category, evidence, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sig.CompanyID, job, sig.Kind, sig.Key, sig.Label, sig.Category, sig.Evidence, now.Unix())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// HasRecentSignal reports whether the same signal was recorded since `since`,
// so a growth spike is reported once, not on every poll.
func (q Q) HasRecentSignal(ctx context.Context, companyID int64, kind, key string, since time.Time) (bool, error) {
	var n int
	err := q.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM signals WHERE company_id = ? AND kind = ? AND key = ? AND created_at >= ?`,
		companyID, kind, key, since.Unix()).Scan(&n)
	return n > 0, err
}

// SignalFilter narrows ListSignals.
type SignalFilter struct {
	CompanyID int64
	Kind      string
	Since     time.Time
	Limit     int
	BeforeID  int64 // for paging: only ids lower than this
}

// ListSignals returns signals, newest first.
func (s *Store) ListSignals(ctx context.Context, f SignalFilter) ([]Signal, error) {
	q := `SELECT g.id, g.company_id, c.name, g.kind, g.key, g.label, g.category, g.evidence,
	             COALESCE(j.title, ''), COALESCE(j.url, ''), g.created_at
	      FROM signals g JOIN companies c ON c.id = g.company_id
	      LEFT JOIN jobs j ON j.id = g.job_id WHERE 1=1`
	var args []any
	if f.CompanyID != 0 {
		q += ` AND g.company_id = ?`
		args = append(args, f.CompanyID)
	}
	if f.Kind != "" {
		q += ` AND g.kind = ?`
		args = append(args, f.Kind)
	}
	if !f.Since.IsZero() {
		q += ` AND g.created_at >= ?`
		args = append(args, f.Since.Unix())
	}
	if f.BeforeID > 0 {
		q += ` AND g.id < ?`
		args = append(args, f.BeforeID)
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 100
	}
	q += ` ORDER BY g.id DESC LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Signal{}
	for rows.Next() {
		var g Signal
		var created int64
		if err := rows.Scan(&g.ID, &g.CompanyID, &g.CompanyName, &g.Kind, &g.Key, &g.Label, &g.Category,
			&g.Evidence, &g.JobTitle, &g.JobURL, &created); err != nil {
			return nil, err
		}
		g.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// SignalsByID loads specific signals (used to notify after a poll).
func (s *Store) SignalsByID(ctx context.Context, ids []int64) ([]Signal, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id, g.company_id, c.name, g.kind, g.key, g.label, g.category, g.evidence,
		       COALESCE(j.title, ''), COALESCE(j.url, ''), g.created_at
		FROM signals g JOIN companies c ON c.id = g.company_id
		LEFT JOIN jobs j ON j.id = g.job_id WHERE g.id IN (`+ph+`) ORDER BY g.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Signal
	for rows.Next() {
		var g Signal
		var created int64
		if err := rows.Scan(&g.ID, &g.CompanyID, &g.CompanyName, &g.Kind, &g.Key, &g.Label, &g.Category,
			&g.Evidence, &g.JobTitle, &g.JobURL, &created); err != nil {
			return nil, err
		}
		g.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// PendingSignals returns the signals created since `since` that one
// webhook has not accepted yet, oldest first. Each webhook is tracked on its
// own, so one that is down neither blocks the others nor makes them get the
// same signals twice.
func (s *Store) PendingSignals(ctx context.Context, webhookID int64, since time.Time, limit int) ([]Signal, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id FROM signals g
		WHERE g.created_at >= ?
		  AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.webhook_id = ? AND d.signal_id = g.id)
		ORDER BY g.id LIMIT ?`,
		since.Unix(), webhookID, limit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.SignalsByID(ctx, ids)
}

// MarkDelivered records that a webhook accepted these signals, and forgets
// deliveries of signals older than `forget`, which are never resent anyway.
func (s *Store) MarkDelivered(ctx context.Context, webhookID int64, ids []int64, at, forget time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO deliveries (webhook_id, signal_id, delivered_at) VALUES (?, ?, ?)`,
			webhookID, id, at.Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE signals SET notified_at = COALESCE(notified_at, ?) WHERE id = ?`, at.Unix(), id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM deliveries WHERE signal_id IN (SELECT id FROM signals WHERE created_at < ?)`, forget.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- webhooks ----------

// Webhook is a destination for new signals.
type Webhook struct {
	ID        int64     `json:"id"`
	URL       string    `json:"url"`
	Format    string    `json:"format"` // "slack" or "json"
	CreatedAt time.Time `json:"created_at"`
}

// AddWebhook registers a destination. It starts with signals found from
// now on: the ones already found count as delivered to it, so a new webhook
// is not sent the last day's history.
func (s *Store) AddWebhook(ctx context.Context, url, format string) (Webhook, error) {
	now := time.Now().UTC().Truncate(time.Second)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Webhook{}, err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, `INSERT INTO webhooks (url, format, created_at) VALUES (?, ?, ?)`, url, format, now.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Webhook{}, ErrExists
		}
		return Webhook{}, err
	}
	id, _ := r.LastInsertId()
	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO deliveries (webhook_id, signal_id, delivered_at)
		SELECT ?, id, ? FROM signals WHERE created_at >= ?`, id, now.Unix(), now.Add(-48*time.Hour).Unix()); err != nil {
		return Webhook{}, err
	}
	if err := tx.Commit(); err != nil {
		return Webhook{}, err
	}
	return Webhook{ID: id, URL: url, Format: format, CreatedAt: now}, nil
}

// ListWebhooks returns all destinations.
func (s *Store) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, url, format, created_at FROM webhooks ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Webhook{}
	for rows.Next() {
		var w Webhook
		var created int64
		if err := rows.Scan(&w.ID, &w.URL, &w.Format, &created); err != nil {
			return nil, err
		}
		w.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, w)
	}
	return out, rows.Err()
}

// DeleteWebhook removes a destination.
func (s *Store) DeleteWebhook(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Stats are the headline numbers for the dashboard.
type Stats struct {
	Companies  int `json:"companies"`
	OpenJobs   int `json:"open_jobs"`
	Signals7d  int `json:"signals_7d"`
	Signals30d int `json:"signals_30d"`
}

// Stats returns headline numbers.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	now := time.Now()
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM companies),
		(SELECT COUNT(*) FROM jobs WHERE closed_at IS NULL),
		(SELECT COUNT(*) FROM signals WHERE created_at >= ?),
		(SELECT COUNT(*) FROM signals WHERE created_at >= ?)`,
		now.Add(-7*24*time.Hour).Unix(), now.Add(-30*24*time.Hour).Unix()).
		Scan(&st.Companies, &st.OpenJobs, &st.Signals7d, &st.Signals30d)
	return st, err
}

// Q returns the query helpers bound to the database (outside a transaction).
func (s *Store) Q() Q { return Q{s.db} }
