// Package api serves the REST API and the dashboard.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/notify"
	"github.com/arjunsingh-glitch/stackwatch/internal/poller"
	"github.com/arjunsingh-glitch/stackwatch/internal/store"
)

// Server wires the HTTP handlers.
type Server struct {
	Store   *store.Store
	ATS     *ats.Client
	Poller  *poller.Poller
	APIKey  string // empty disables auth (local use)
	Static  fs.FS  // dashboard files
	Log     *slog.Logger
	Version string
}

// Handler returns the full HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", s.ready)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/stats", s.stats)
	api.HandleFunc("GET /api/companies", s.listCompanies)
	api.HandleFunc("POST /api/companies", s.addCompany)
	api.HandleFunc("GET /api/companies/{id}", s.getCompany)
	api.HandleFunc("DELETE /api/companies/{id}", s.deleteCompany)
	api.HandleFunc("GET /api/companies/{id}/stack", s.stack)
	api.HandleFunc("POST /api/companies/{id}/poll", s.pollOne)
	api.HandleFunc("POST /api/poll", s.pollAll)
	api.HandleFunc("GET /api/signals", s.listSignals)
	api.HandleFunc("GET /api/signals.csv", s.signalsCSV)
	api.HandleFunc("GET /api/webhooks", s.listWebhooks)
	api.HandleFunc("POST /api/webhooks", s.addWebhook)
	api.HandleFunc("DELETE /api/webhooks/{id}", s.deleteWebhook)
	api.HandleFunc("GET /api/meta", s.meta)
	mux.Handle("/api/", s.auth(api))

	if s.Static != nil {
		mux.Handle("/", http.FileServerFS(s.Static))
	}
	return s.logRequests(securityHeaders(mux))
}

// ---------- middleware ----------

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// CSRF: a web page the operator visits must not be able to drive the
		// API, even when no key is set. Browsers send Sec-Fetch-Site, and a
		// JSON Content-Type forces a CORS preflight that we never approve.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
				writeErr(w, http.StatusForbidden, "cross-site request refused")
				return
			}
			if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeErr(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
				return
			}
		}
		if s.APIKey != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.APIKey)) != 1 {
				writeErr(w, http.StatusUnauthorized, "missing or wrong API key")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" {
			s.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrExists):
		writeErr(w, http.StatusConflict, "already exists")
	default:
		s.Log.Error("request failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func decode(r *http.Request, into any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

// ---------- handlers ----------

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"version": s.Version, "ats": ats.Supported})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.Store.Stats(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) listCompanies(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.ListCompanies(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, cs)
}

func (s *Server) getCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	c, err := s.Store.GetCompany(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, c)
}

type addCompanyReq struct {
	Name  string `json:"name"`
	ATS   string `json:"ats"`   // greenhouse, lever, ashby, or "auto"
	Board string `json:"board"` // the slug in the careers URL
}

func (s *Server) addCompany(w http.ResponseWriter, r *http.Request) {
	var req addCompanyReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	req.Board = strings.TrimSpace(req.Board)
	req.Name = strings.TrimSpace(req.Name)
	if !ats.ValidBoard(req.Board) {
		writeErr(w, 400, "board must be the job-board slug, e.g. \"stripe\" from boards.greenhouse.io/stripe")
		return
	}
	if req.Name == "" {
		req.Name = req.Board
	}
	if len(req.Name) > 120 {
		writeErr(w, 400, "name is too long")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	found, err := s.detect(ctx, strings.ToLower(strings.TrimSpace(req.ATS)), req.Board)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c, err := s.Store.AddCompany(r.Context(), req.Name, found, req.Board)
	if err != nil {
		s.fail(w, err)
		return
	}
	// Import the board now so the dashboard fills in without waiting for the next pass.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := s.Poller.PollAll(ctx, c.ID); err != nil && !errors.Is(err, poller.ErrBusy) {
			s.Log.Warn("first poll failed", "company", c.Name, "err", err)
		}
	}()
	writeJSON(w, http.StatusCreated, c)
}

// detect checks the board exists; with "auto" or "" it asks every provider
// and picks the board with the most open jobs.
func (s *Server) detect(ctx context.Context, want, board string) (string, error) {
	if want == "" || want == "auto" {
		return s.ATS.Detect(ctx, board)
	}
	p, err := s.ATS.Provider(want)
	if err != nil {
		return "", err
	}
	if _, err := p.Fetch(ctx, board); err != nil {
		if errors.Is(err, ats.ErrBoardNotFound) {
			return "", fmt.Errorf("no %s job board named %q", want, board)
		}
		return "", fmt.Errorf("could not reach the job board: %v", err)
	}
	return p.Name(), nil
}

func (s *Server) deleteCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	if err := s.Store.DeleteCompany(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stack(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	if _, err := s.Store.GetCompany(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	st, err := s.Store.Stack(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) pollOne(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	if _, err := s.Store.GetCompany(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	sum, err := s.Poller.PollAll(r.Context(), id)
	if errors.Is(err, poller.ErrBusy) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, sum)
}

func (s *Server) pollAll(w http.ResponseWriter, r *http.Request) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if _, err := s.Poller.PollAll(ctx, 0); err != nil && !errors.Is(err, poller.ErrBusy) {
			s.Log.Warn("manual poll failed", "err", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func signalFilter(q url.Values) (store.SignalFilter, error) {
	var f store.SignalFilter
	var err error
	if v := q.Get("company"); v != "" {
		if f.CompanyID, err = strconv.ParseInt(v, 10, 64); err != nil {
			return f, errors.New("company must be an id")
		}
	}
	f.Kind = q.Get("kind")
	if v := q.Get("since"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			if f.Since, err = time.Parse(time.RFC3339, v); err != nil {
				return f, errors.New("since must be a duration like 168h or an RFC 3339 time")
			}
		} else {
			f.Since = time.Now().Add(-d)
		}
	}
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil {
			return f, errors.New("limit must be a number")
		}
	}
	if v := q.Get("before"); v != "" {
		if f.BeforeID, err = strconv.ParseInt(v, 10, 64); err != nil {
			return f, errors.New("before must be an id")
		}
	}
	return f, nil
}

func (s *Server) listSignals(w http.ResponseWriter, r *http.Request) {
	f, err := signalFilter(r.URL.Query())
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	sigs, err := s.Store.ListSignals(r.Context(), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	type out struct {
		store.Signal
		Summary string `json:"summary"`
	}
	res := make([]out, len(sigs))
	for i, g := range sigs {
		res[i] = out{g, notify.Describe(g)}
	}
	writeJSON(w, 200, res)
}

func (s *Server) signalsCSV(w http.ResponseWriter, r *http.Request) {
	f, err := signalFilter(r.URL.Query())
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	f.Limit = 1000
	sigs, err := s.Store.ListSignals(r.Context(), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="stackwatch-signals.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"date", "company", "kind", "signal", "summary", "job_title", "job_url", "evidence"})
	for _, g := range sigs {
		cw.Write([]string{
			g.CreatedAt.Format("2006-01-02"), csvSafe(g.CompanyName), g.Kind, csvSafe(g.Label),
			csvSafe(notify.Describe(g)), csvSafe(g.JobTitle), csvSafe(g.JobURL), csvSafe(g.Evidence),
		})
	}
	cw.Flush()
}

// csvSafe stops spreadsheet formula injection from text that came off the web.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	hs, err := s.Store.ListWebhooks(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, hs)
}

func (s *Server) addWebhook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL    string `json:"url"`
		Format string `json:"format"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(req.URL) > 500 {
		writeErr(w, 400, "url must be an http(s) URL")
		return
	}
	if req.Format == "" {
		req.Format = "json"
		if u.Host == "hooks.slack.com" {
			req.Format = "slack"
		}
	}
	if req.Format != "slack" && req.Format != "json" {
		writeErr(w, 400, `format must be "slack" or "json"`)
		return
	}
	h, err := s.Store.AddWebhook(r.Context(), u.String(), req.Format)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, h)
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad id")
		return
	}
	if err := s.Store.DeleteWebhook(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
