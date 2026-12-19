package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/notify"
	"github.com/arjunsingh-glitch/stackwatch/internal/store"
)

// board is a fake Greenhouse board whose jobs the test can change between polls.
type board struct {
	mu   sync.Mutex
	jobs []map[string]any
}

func (b *board) set(jobs ...map[string]any) { b.mu.Lock(); b.jobs = jobs; b.mu.Unlock() }

func (b *board) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"jobs": b.jobs})
}

func job(id int, title, dept, content string, posted time.Time) map[string]any {
	return map[string]any{
		"id": id, "title": title, "absolute_url": fmt.Sprintf("https://acme.test/%d", id),
		"content": content, "first_published": posted.Format(time.RFC3339),
		"location": map[string]string{"name": "Remote"}, "departments": []map[string]string{{"name": dept}},
	}
}

func TestEndToEnd(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, -6, 0)

	b := &board{}
	ghSrv := httptest.NewServer(http.StripPrefix("/v1/boards/acme/jobs", b))
	defer ghSrv.Close()

	var hookMu sync.Mutex
	var hookBodies []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		hookMu.Lock()
		hookBodies = append(hookBodies, string(body))
		hookMu.Unlock()
	}))
	defer hook.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, err := st.AddCompany(ctx, "Acme", "greenhouse", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddWebhook(ctx, hook.URL, "slack"); err != nil {
		t.Fatal(err)
	}

	client := ats.NewClient()
	client.Greenhouse = ghSrv.URL
	p := New(st, client)
	p.Sender = notify.NewSender(true) // the fake Slack is on 127.0.0.1
	p.Now = func() time.Time { return now }

	// Poll 1 (baseline): an old job and a recent one. Builds the stack; only
	// the recent role becomes a signal; no "new tech" on the baseline.
	b.set(
		job(1, "Backend Engineer", "Engineering", "We use Postgres and Kubernetes.", old),
		job(2, "Founding Account Executive", "Sales", "You will live in Salesforce.", now.AddDate(0, 0, -2)),
	)
	sum, err := p.PollAll(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.NewJobs != 2 || sum.Errors != 0 {
		t.Fatalf("poll 1: %+v", sum)
	}
	sigs, _ := st.ListSignals(ctx, store.SignalFilter{})
	if got := kinds(sigs); got != "role:account-executive,role:founding" {
		t.Fatalf("poll 1 signals: %s", got)
	}
	stack, _ := st.Stack(ctx, c.ID)
	if len(stack) != 3 { // postgres, kubernetes, salesforce
		t.Fatalf("stack after baseline: %+v", stack)
	}

	// Poll 2: job 1 closes, three new sales roles appear, one mentions a
	// technology the company never mentioned before (Gong).
	b.set(
		job(2, "Founding Account Executive", "Sales", "You will live in Salesforce.", now.AddDate(0, 0, -2)),
		job(3, "SDR", "Sales", "Prospect with Gong and Salesforce.", now),
		job(4, "SDR", "Sales", "Prospecting.", now),
		job(5, "Account Executive", "Sales", "Closing.", now),
	)
	sum, err = p.PollAll(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.NewJobs != 3 || sum.Closed != 1 {
		t.Fatalf("poll 2: %+v", sum)
	}
	sigs, _ = st.ListSignals(ctx, store.SignalFilter{Since: now.Add(-time.Minute)})
	got := kinds(sigs)
	for _, want := range []string{"new_tech:gong", "growth:sales", "role:sdr"} {
		if !strings.Contains(got, want) {
			t.Errorf("poll 2: missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "new_tech:salesforce") {
		t.Errorf("salesforce is not new: %s", got)
	}

	// Poll 3: nothing changed: no new signals, and the growth spike is not repeated.
	before, _ := st.ListSignals(ctx, store.SignalFilter{Limit: 1000})
	if _, err := p.PollAll(ctx, 0); err != nil {
		t.Fatal(err)
	}
	after, _ := st.ListSignals(ctx, store.SignalFilter{Limit: 1000})
	if len(after) != len(before) {
		t.Errorf("poll 3 added %d signals, want 0", len(after)-len(before))
	}

	hookMu.Lock()
	defer hookMu.Unlock()
	if len(hookBodies) != 2 {
		t.Fatalf("want 2 webhook posts (poll 1 and 2), got %d", len(hookBodies))
	}
	if !strings.Contains(hookBodies[1], "started mentioning Gong") || !strings.Contains(hookBodies[1], "Acme") {
		t.Errorf("slack text: %s", hookBodies[1])
	}
}

func TestBoardErrorIsRecorded(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	st, _ := store.Open(":memory:")
	defer st.Close()
	c, _ := st.AddCompany(ctx, "Gone", "greenhouse", "gone")
	client := ats.NewClient()
	client.Greenhouse = srv.URL
	sum, err := New(st, client).PollAll(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 {
		t.Fatalf("want 1 error, got %+v", sum)
	}
	got, _ := st.GetCompany(ctx, c.ID)
	if got.LastError == "" || got.LastPolledAt == nil {
		t.Errorf("error not recorded: %+v", got)
	}
}

func kinds(sigs []store.Signal) string {
	var out []string
	for _, g := range sigs {
		out = append(out, g.Kind+":"+g.Key)
	}
	sortStrings(out)
	return strings.Join(out, ",")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// A first poll that fails (rate limit, timeout) must not make the next
// successful poll treat a whole board of old jobs as new.
func TestFailedFirstPollIsStillBaseline(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	b := &board{}
	fail := true
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		b.ServeHTTP(w, r)
	}))
	defer srv.Close()
	st, _ := store.Open(":memory:")
	defer st.Close()
	st.AddCompany(ctx, "Acme", "greenhouse", "acme")
	client := ats.NewClient()
	client.Greenhouse = srv.URL
	p := New(st, client)
	p.Now = func() time.Time { return now }
	old := now.AddDate(-1, 0, 0)
	b.set(job(1, "Founding Engineer", "Eng", "Kafka and Snowflake", old), job(2, "SDR", "Sales", "Gong", old))

	if sum, _ := p.PollAll(ctx, 0); sum.Errors != 1 {
		t.Fatalf("first poll should fail: %+v", sum)
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	if sum, _ := p.PollAll(ctx, 0); sum.Signals != 0 || sum.NewJobs != 2 {
		t.Fatalf("baseline after a failed poll must not signal year-old jobs: %+v", sum)
	}
}

// A pass requested while one runs is not dropped: a full pass follows.
func TestBusyRequestRunsAfterwards(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	p := New(st, ats.NewClient())
	p.mu.Lock()
	if _, err := p.PollAll(context.Background(), 0); err != ErrBusy {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	p.mu.Unlock()
	p.pending.Lock()
	again := p.again
	p.pending.Unlock()
	if !again {
		t.Fatal("busy request was not remembered")
	}
	if _, err := p.PollAll(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if p.again {
		t.Fatal("pending pass was not run")
	}
}

func TestSlug(t *testing.T) {
	if slug("Sales & Ops") != "sales-ops" {
		t.Error(slug("Sales & Ops"))
	}
	a, b := slug("営業"), slug("マーケティング")
	if a == "" || a == b {
		t.Errorf("non-ASCII departments must get distinct keys: %q %q", a, b)
	}
}

// One webhook that is down must not hold back the others, nor make them
// receive the same signals again; it gets what it missed once it is back.
func TestWebhooksAreDeliveredIndependently(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	b := &board{}
	gh := httptest.NewServer(http.StripPrefix("/v1/boards/acme/jobs", b))
	defer gh.Close()

	type hook struct {
		mu    sync.Mutex
		down  bool
		posts []string
	}
	serve := func(h *hook) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.down {
				http.Error(w, "gone", http.StatusInternalServerError)
				return
			}
			h.posts = append(h.posts, string(body))
		}))
	}
	good, bad := &hook{}, &hook{down: true}
	goodSrv, badSrv := serve(good), serve(bad)
	defer goodSrv.Close()
	defer badSrv.Close()

	st, _ := store.Open(":memory:")
	defer st.Close()
	st.AddCompany(ctx, "Acme", "greenhouse", "acme")
	st.AddWebhook(ctx, badSrv.URL, "json") // first, so a failure here used to stop the loop
	st.AddWebhook(ctx, goodSrv.URL, "json")
	client := ats.NewClient()
	client.Greenhouse = gh.URL
	p := New(st, client)
	p.Sender = notify.NewSender(true)
	p.Now = func() time.Time { return now }

	b.set(job(1, "SDR", "Sales", "", now))
	if _, err := p.PollAll(ctx, 0); err != nil {
		t.Fatal(err)
	}
	b.set(job(1, "SDR", "Sales", "", now), job(2, "Account Executive", "Sales", "", now))
	if _, err := p.PollAll(ctx, 0); err != nil {
		t.Fatal(err)
	}
	good.mu.Lock()
	if len(good.posts) != 2 || strings.Contains(good.posts[1], "SDR") {
		t.Fatalf("healthy webhook: want 2 posts, the second without the first signal again; got %q", good.posts)
	}
	good.mu.Unlock()

	bad.mu.Lock()
	bad.down = false
	bad.mu.Unlock()
	if _, err := p.PollAll(ctx, 0); err != nil {
		t.Fatal(err)
	}
	bad.mu.Lock()
	defer bad.mu.Unlock()
	if len(bad.posts) != 1 || !strings.Contains(bad.posts[0], "SDR") || !strings.Contains(bad.posts[0], "Account Executive") {
		t.Fatalf("recovered webhook should get everything it missed in one post: %q", bad.posts)
	}
	good.mu.Lock()
	defer good.mu.Unlock()
	if len(good.posts) != 2 {
		t.Fatalf("healthy webhook got %d posts, want 2", len(good.posts))
	}
}

// A webhook added later starts with new signals, not the last day's history.
func TestNewWebhookGetsNoBacklog(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	b := &board{}
	gh := httptest.NewServer(http.StripPrefix("/v1/boards/acme/jobs", b))
	defer gh.Close()
	var mu sync.Mutex
	var posts []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		posts = append(posts, string(body))
		mu.Unlock()
	}))
	defer hook.Close()

	st, _ := store.Open(":memory:")
	defer st.Close()
	st.AddCompany(ctx, "Acme", "greenhouse", "acme")
	client := ats.NewClient()
	client.Greenhouse = gh.URL
	p := New(st, client)
	p.Sender = notify.NewSender(true)

	b.set(job(1, "SDR", "Sales", "", now))
	p.PollAll(ctx, 0) // a signal, with no webhook yet
	st.AddWebhook(ctx, hook.URL, "json")
	b.set(job(1, "SDR", "Sales", "", now), job(2, "Account Executive", "Sales", "", now))
	p.PollAll(ctx, 0)

	mu.Lock()
	defer mu.Unlock()
	if len(posts) != 1 || strings.Contains(posts[0], "SDR") || !strings.Contains(posts[0], "Account Executive") {
		t.Fatalf("new webhook should get only the new signal: %q", posts)
	}
}

// A board that stays gone has its jobs closed; a short 404 closes nothing,
// and the jobs reopen, without new signals, if the board comes back.
func TestRemovedBoardClosesItsJobs(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	b := &board{}
	var mu sync.Mutex
	gone := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			http.NotFound(w, r)
			return
		}
		b.ServeHTTP(w, r)
	}))
	defer srv.Close()
	st, _ := store.Open(":memory:")
	defer st.Close()
	c, _ := st.AddCompany(ctx, "Acme", "greenhouse", "acme")
	client := ats.NewClient()
	client.Greenhouse = srv.URL
	p := New(st, client)
	p.Now = func() time.Time { return now }
	setGone := func(v bool) { mu.Lock(); gone = v; mu.Unlock() }
	open := func() int { got, _ := st.GetCompany(ctx, c.ID); return got.OpenJobs }

	b.set(job(1, "SDR", "Sales", "", now), job(2, "Engineer", "Eng", "", now))
	p.PollAll(ctx, 0)

	// Days of other errors (the poller or the network down), then one 404:
	// that is not "gone for 3 days".
	now = now.Add(5 * 24 * time.Hour)
	setGone(true)
	if sum, _ := p.PollAll(ctx, 0); sum.Errors != 1 || sum.Closed != 0 || open() != 2 {
		t.Fatalf("the first 404 must close nothing, however old the last sync: %+v, open %d", sum, open())
	}
	now = now.Add(6 * time.Hour)
	if sum, _ := p.PollAll(ctx, 0); sum.Closed != 0 || open() != 2 {
		t.Fatalf("a short 404 must close nothing: %+v, open %d", sum, open())
	}
	now = now.Add(66 * time.Hour)
	if sum, _ := p.PollAll(ctx, 0); sum.Errors != 1 || sum.Closed != 2 || open() != 0 {
		t.Fatalf("a board gone for days must close its jobs: %+v, open %d", sum, open())
	}
	got, _ := st.GetCompany(ctx, c.ID)
	if !strings.Contains(got.LastError, "closed its 2 open jobs") {
		t.Errorf("last error should say the jobs were closed: %q", got.LastError)
	}
	if sum, _ := p.PollAll(ctx, 0); sum.Closed != 0 {
		t.Fatalf("closing again: %+v", sum)
	}
	if got, _ := st.GetCompany(ctx, c.ID); strings.Contains(got.LastError, "closed") {
		t.Errorf("later passes should not report closing again: %q", got.LastError)
	}

	setGone(false)
	now = now.Add(6 * time.Hour)
	if sum, _ := p.PollAll(ctx, 0); sum.NewJobs != 0 || sum.Signals != 0 || open() != 2 {
		t.Fatalf("returning board should reopen its jobs quietly: %+v, open %d", sum, open())
	}

	// A good sync resets the clock: a new 404 starts counting again.
	setGone(true)
	now = now.Add(6 * time.Hour)
	if sum, _ := p.PollAll(ctx, 0); sum.Closed != 0 || open() != 2 {
		t.Fatalf("404 after a good sync must start a new 3 days: %+v", sum)
	}
}
