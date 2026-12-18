package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/poller"
	"github.com/arjunsingh-glitch/stackwatch/internal/store"
	"github.com/arjunsingh-glitch/stackwatch/web"
)

func newServer(t *testing.T, key string) (*httptest.Server, *store.Store) {
	t.Helper()
	boards := http.NewServeMux()
	boards.HandleFunc("/posting-api/job-board/acme", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"jobs":[{"id":"1","title":"=Head of Sales","department":"Sales","jobUrl":"https://x.test/1",
		  "descriptionPlain":"HubSpot","publishedAt":"` + time.Now().UTC().Format(time.RFC3339) + `"}]}`))
	})
	bs := httptest.NewServer(boards)
	t.Cleanup(bs.Close)
	c := ats.NewClient()
	c.Greenhouse, c.Lever, c.Ashby = bs.URL, bs.URL, bs.URL

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := poller.New(st, c)
	p.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{Store: st, ATS: c, Poller: p, APIKey: key, Static: web.FS(), Log: p.Log, Version: "test"}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, st
}

func do(t *testing.T, method, url, key, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

func TestFlow(t *testing.T) {
	srv, _ := newServer(t, "")
	res, body := do(t, "POST", srv.URL+"/api/companies", "", `{"board":"acme","ats":"auto","name":"Acme"}`)
	if res.StatusCode != 201 || !strings.Contains(body, `"ats":"ashby"`) {
		t.Fatalf("add: %d %s", res.StatusCode, body)
	}
	var c store.Company
	json.Unmarshal([]byte(body), &c)

	if res, _ := do(t, "POST", srv.URL+"/api/companies", "", `{"board":"acme","ats":"ashby"}`); res.StatusCode != 409 {
		t.Errorf("duplicate: want 409, got %d", res.StatusCode)
	}
	if res, body := do(t, "POST", srv.URL+"/api/companies", "", `{"board":"nope","ats":"auto"}`); res.StatusCode != 400 {
		t.Errorf("unknown board: want 400, got %d %s", res.StatusCode, body)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/companies", "", `{"board":"../etc"}`); res.StatusCode != 400 {
		t.Errorf("bad slug: want 400, got %d", res.StatusCode)
	}

	// wait for the background first poll, or run it ourselves if it lost the race
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body = do(t, "GET", srv.URL+"/api/signals", "", "")
		if strings.Contains(body, "sales-leadership") || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(body, `"summary":"hiring: Sales leadership"`) {
		t.Fatalf("signals: %s", body)
	}
	if _, body := do(t, "GET", srv.URL+"/api/companies/1/stack", "", ""); !strings.Contains(body, "HubSpot") {
		t.Errorf("stack: %s", body)
	}

	res, body = do(t, "GET", srv.URL+"/api/signals.csv", "", "")
	if res.Header.Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(body, "'=Head of Sales") {
		t.Errorf("csv must neutralise formulas: %s", body)
	}

	if res, _ := do(t, "POST", srv.URL+"/api/webhooks", "", `{"url":"https://hooks.slack.com/services/x"}`); res.StatusCode != 201 {
		t.Errorf("webhook: %d", res.StatusCode)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/webhooks", "", `{"url":"file:///etc/passwd"}`); res.StatusCode != 400 {
		t.Errorf("bad webhook scheme: want 400, got %d", res.StatusCode)
	}
	if res, _ := do(t, "DELETE", srv.URL+"/api/companies/1", "", ""); res.StatusCode != 204 {
		t.Errorf("delete: %d", res.StatusCode)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/companies/1", "", ""); res.StatusCode != 404 {
		t.Errorf("after delete: want 404, got %d", res.StatusCode)
	}
}

func TestAuth(t *testing.T) {
	srv, _ := newServer(t, "s3cret")
	if res, _ := do(t, "GET", srv.URL+"/api/companies", "", ""); res.StatusCode != 401 {
		t.Errorf("no key: want 401, got %d", res.StatusCode)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/companies", "wrong", ""); res.StatusCode != 401 {
		t.Errorf("wrong key: want 401, got %d", res.StatusCode)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/companies", "s3cret", ""); res.StatusCode != 200 {
		t.Errorf("right key: want 200, got %d", res.StatusCode)
	}
	// health and dashboard stay open so probes and the login screen work
	for _, p := range []string{"/healthz", "/readyz", "/"} {
		if res, _ := do(t, "GET", srv.URL+p, "", ""); res.StatusCode != 200 {
			t.Errorf("%s: want 200, got %d", p, res.StatusCode)
		}
	}
}

func TestCSRF(t *testing.T) {
	srv, _ := newServer(t, "")
	req, _ := http.NewRequest("POST", srv.URL+"/api/webhooks", strings.NewReader(`{"url":"https://evil.test"}`))
	req.Header.Set("Content-Type", "text/plain")
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain POST: want 415, got %d", res.StatusCode)
	}
	req, _ = http.NewRequest("POST", srv.URL+"/api/poll", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, _ = http.DefaultClient.Do(req)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site POST: want 403, got %d", res.StatusCode)
	}
}
