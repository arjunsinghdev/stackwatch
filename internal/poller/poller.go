// Package poller fetches every tracked board, stores what changed, turns new
// jobs into signals and sends them to the webhooks.
package poller

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/notify"
	"github.com/arjunsingh-glitch/stackwatch/internal/signals"
	"github.com/arjunsingh-glitch/stackwatch/internal/store"
)

// Poller does one pass over all companies at a time.
type Poller struct {
	Store     *store.Store
	ATS       *ats.Client
	Extractor *signals.Extractor
	Sender    *notify.Sender
	Log       *slog.Logger

	Concurrency     int           // boards fetched at once
	GrowthWindow    time.Duration // window for "opened N roles" spikes
	GrowthThreshold int           // roles in one department that count as a spike
	GrowthSharePct  int           // ...and the share of that department's open roles they must be
	BoardGoneAfter  time.Duration // a board missing (404) this long after its last good sync has its jobs closed
	Now             func() time.Time

	mu      sync.Mutex // one pass at a time
	pending sync.Mutex // guards again
	again   bool       // a pass was requested while one was running
}

// New returns a poller with defaults.
func New(st *store.Store, client *ats.Client) *Poller {
	return &Poller{
		Store: st, ATS: client, Extractor: signals.New(nil), Sender: notify.NewSender(false),
		Log: slog.Default(), Concurrency: 3, GrowthWindow: 14 * 24 * time.Hour, GrowthThreshold: 3, GrowthSharePct: 50, BoardGoneAfter: 72 * time.Hour,
		Now: func() time.Time { return time.Now().UTC() },
	}
}

// Summary describes one pass.
type Summary struct {
	Companies int           `json:"companies"`
	NewJobs   int           `json:"new_jobs"`
	Closed    int           `json:"closed_jobs"`
	Signals   int           `json:"signals"`
	Errors    int           `json:"errors"`
	Took      time.Duration `json:"took_ms"`
}

// ErrBusy is returned when a pass is already running. The request is not
// lost: the running pass does one more full pass when it finishes.
var ErrBusy = errors.New("a poll is already running; another pass will follow it")

// PollAll polls every company. If companyID is not 0, only that one.
func (p *Poller) PollAll(ctx context.Context, companyID int64) (Summary, error) {
	if !p.mu.TryLock() {
		p.pending.Lock()
		p.again = true
		p.pending.Unlock()
		return Summary{}, ErrBusy
	}
	defer p.mu.Unlock()

	sum, err := p.pass(ctx, companyID)
	for err == nil && ctx.Err() == nil {
		p.pending.Lock()
		again := p.again
		p.again = false
		p.pending.Unlock()
		if !again {
			break
		}
		var more Summary
		more, err = p.pass(ctx, 0)
		sum.Companies += more.Companies
		sum.NewJobs += more.NewJobs
		sum.Closed += more.Closed
		sum.Signals += more.Signals
		sum.Errors += more.Errors
		sum.Took += more.Took
	}
	return sum, err
}

func (p *Poller) pass(ctx context.Context, companyID int64) (Summary, error) {
	start := time.Now()
	companies, err := p.Store.ListCompanies(ctx)
	if err != nil {
		return Summary{}, err
	}
	if companyID != 0 {
		var only []store.Company
		for _, c := range companies {
			if c.ID == companyID {
				only = append(only, c)
			}
		}
		companies = only
	}

	results := make([]companyResult, len(companies))
	sem := make(chan struct{}, max(1, p.Concurrency))
	var wg sync.WaitGroup
	for i, c := range companies {
		wg.Add(1)
		go func(i int, c store.Company) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = p.pollCompany(ctx, c)
			if results[i].err != nil {
				p.Log.Warn("poll failed", "company", c.Name, "ats", c.ATS, "board", c.Board, "err", results[i].err)
			}
		}(i, c)
	}
	wg.Wait()

	sum := Summary{Companies: len(companies)}
	for _, r := range results {
		sum.NewJobs += r.newJobs
		sum.Closed += r.closed
		sum.Signals += r.signals
		if r.err != nil {
			sum.Errors++
		}
	}
	p.deliver(ctx)
	sum.Took = time.Since(start) / time.Millisecond
	p.Log.Info("poll done", "companies", sum.Companies, "new_jobs", sum.NewJobs, "signals", sum.Signals, "errors", sum.Errors)
	return sum, nil
}

type companyResult struct {
	signals, newJobs, closed int
	err                      error
}

func (p *Poller) pollCompany(ctx context.Context, c store.Company) (out companyResult) {
	now := p.Now()
	defer func() {
		// Recorded even if the caller's context ended, for the dashboard.
		mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := p.Store.MarkPolled(mctx, c.ID, now, out.err); err != nil && out.err == nil {
			out.err = err
		}
	}()

	prov, err := p.ATS.Provider(c.ATS)
	if err != nil {
		return companyResult{err: err}
	}
	fctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	jobs, err := prov.Fetch(fctx, c.Board)
	if errors.Is(err, ats.ErrBoardNotFound) && c.LastSuccessAt != nil && p.BoardGoneAfter > 0 {
		// The company may have deleted the board or moved to another ATS.
		// Once it has answered 404 on every poll for BoardGoneAfter, its
		// roles are not open any more; left open they would stay in the
		// counts and the growth maths for good. A shorter 404 (an outage, a
		// renamed board being fixed) closes nothing, other errors do not
		// count either way, and the jobs reopen if the board comes back.
		since, merr := p.Store.MarkNotFound(ctx, c.ID, now)
		if merr != nil {
			return companyResult{err: merr}
		}
		if now.Sub(since) < p.BoardGoneAfter {
			return companyResult{err: err}
		}
		n, cerr := p.Store.CloseAllJobs(ctx, c.ID, now)
		if cerr != nil {
			return companyResult{err: cerr}
		}
		msg := fmt.Errorf("%w since %s", err, since.Format("2006-01-02"))
		if n > 0 {
			msg = fmt.Errorf("%w; closed its %d open jobs", msg, n)
		}
		return companyResult{closed: n, err: msg}
	}
	if err != nil {
		return companyResult{err: err}
	}

	inputs := make([]store.JobInput, 0, len(jobs))
	desc := make(map[string]string, len(jobs))
	for _, j := range jobs {
		inputs = append(inputs, store.JobInput{
			ExtID: j.ID, Title: j.Title, Department: j.Department,
			Location: j.Location, URL: j.URL, PostedAt: j.PostedAt,
		})
		desc[j.ID] = j.Description
	}

	// The first successful sync of a board imports everything already open.
	// That builds the company's technology profile, but only recently posted
	// roles become signals: a year-old job is not news. A failed first poll
	// does not count, so it cannot turn the whole board into "new" jobs later.
	baseline := c.LastSuccessAt == nil
	recent := now.Add(-p.GrowthWindow)
	days := int(p.GrowthWindow.Hours() / 24)
	count := 0

	res, err := p.Store.SyncJobs(ctx, c.ID, inputs, now, func(q store.Q, res store.SyncResult) error {
		count = 0 // reset in case of a retry
		add := func(sig store.NewSignal) error {
			_, err := q.AddSignal(ctx, sig, now)
			if err == nil {
				count++
			}
			return err
		}
		for _, j := range res.New {
			isRecent := !baseline || (!j.PostedAt.IsZero() && j.PostedAt.After(recent))
			if isRecent {
				for _, m := range p.Extractor.Roles(j.Title) {
					if err := add(store.NewSignal{CompanyID: c.ID, JobID: j.ID, Kind: signals.KindRole,
						Key: m.Key, Label: m.Label, Category: m.Category, Evidence: m.Evidence}); err != nil {
						return err
					}
				}
			}
			for _, m := range p.Extractor.Techs(j.Title + "\n" + desc[j.ExtID]) {
				if isSelf(m.Key, m.Label, c) {
					continue // every Stripe posting mentions Stripe
				}
				isNew, err := q.AddTech(ctx, c.ID, store.TechMention{Key: m.Key, Label: m.Label, Category: m.Category}, now)
				if err != nil {
					return err
				}
				if isNew && !baseline {
					if err := add(store.NewSignal{CompanyID: c.ID, JobID: j.ID, Kind: signals.KindNewTech,
						Key: m.Key, Label: m.Label, Category: m.Category, Evidence: m.Evidence}); err != nil {
						return err
					}
				}
			}
		}

		growth, err := q.DepartmentGrowth(ctx, c.ID, recent, baseline)
		if err != nil {
			return err
		}
		for dept, dc := range growth {
			// A spike is several new roles that are also a large share of the
			// team's openings: 3 new roles means a lot at a 20-person startup,
			// nothing in a department that always has 50 open.
			n := dc.Recent
			if n < p.GrowthThreshold || n*100 < dc.Open*p.GrowthSharePct {
				continue
			}
			key := slug(dept)
			seen, err := q.HasRecentSignal(ctx, c.ID, signals.KindGrowth, key, recent)
			if err != nil {
				return err
			}
			if seen {
				continue
			}
			if err := add(store.NewSignal{CompanyID: c.ID, Kind: signals.KindGrowth, Key: key,
				Label: dept + " team growing", Category: "hiring",
				Evidence: fmt.Sprintf("opened %d %s roles in %d days", n, dept, days)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return companyResult{err: err}
	}
	return companyResult{signals: count, newJobs: len(res.New), closed: res.Closed}
}

// deliver sends each webhook the signals of the last day it has not
// accepted yet. Webhooks are tracked one by one, each with its own time
// limit: one that is down or slow does not hold back the others, and it
// gets what it missed on a later pass.
func (p *Poller) deliver(ctx context.Context) {
	if p.Sender == nil {
		return
	}
	base := context.WithoutCancel(ctx)
	lctx, cancel := context.WithTimeout(base, 10*time.Second)
	hooks, err := p.Store.ListWebhooks(lctx)
	cancel()
	if err != nil {
		p.Log.Warn("list webhooks", "err", err)
		return
	}
	now := p.Now()
	for _, h := range hooks {
		p.deliverTo(base, h, now)
	}
}

func (p *Poller) deliverTo(base context.Context, h store.Webhook, now time.Time) {
	ctx, cancel := context.WithTimeout(base, 30*time.Second)
	defer cancel()
	sigs, err := p.Store.PendingSignals(ctx, h.ID, now.Add(-24*time.Hour), 500)
	if err != nil {
		p.Log.Warn("load signals for delivery", "webhook", h.ID, "err", err)
		return
	}
	if len(sigs) == 0 {
		return
	}
	if err := p.Sender.Send(ctx, h, sigs); err != nil {
		p.Log.Warn("webhook failed; will retry next pass", "webhook", h.ID, "err", err)
		return
	}
	ids := make([]int64, len(sigs))
	for i, g := range sigs {
		ids[i] = g.ID
	}
	if err := p.Store.MarkDelivered(ctx, h.ID, ids, now, now.Add(-48*time.Hour)); err != nil {
		p.Log.Warn("mark delivered", "webhook", h.ID, "err", err)
	}
}

// Run polls now and then every interval until ctx ends.
func (p *Poller) Run(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		// ErrBusy is fine: the running pass will do a full pass after itself.
		if _, err := p.PollAll(ctx, 0); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			p.Log.Error("poll pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// isSelf reports whether a technology is the company itself.
func isSelf(key, label string, c store.Company) bool {
	name := strings.ToLower(c.Name)
	return strings.EqualFold(key, c.Board) || strings.EqualFold(label, c.Name) ||
		(len(name) > 2 && strings.HasPrefix(strings.ToLower(label), name))
}

// slug makes a stable key for a department name. Names with no ASCII
// letters (e.g. Japanese) fall back to a hash so they do not collide.
func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimSuffix(b.String(), "-")
	if out == "" {
		h := fnv.New32a()
		h.Write([]byte(s))
		out = fmt.Sprintf("dept-%08x", h.Sum32())
	}
	return out
}
