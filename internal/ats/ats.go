// Package ats reads open roles from the public job-board APIs of
// applicant tracking systems (Greenhouse, Lever, Ashby). These endpoints are
// published by the ATS vendors for companies to embed their careers pages,
// need no key, and return only what the company already shows publicly.
package ats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Job is one open role, normalised across providers.
type Job struct {
	ID          string // provider's id, unique within a board
	Title       string
	Department  string
	Location    string
	URL         string
	Description string    // plain text
	PostedAt    time.Time // zero if the provider does not say
}

// Provider fetches every open job on one company's board.
type Provider interface {
	Name() string
	Fetch(ctx context.Context, board string) ([]Job, error)
}

// ErrBoardNotFound means the board slug does not exist on that provider.
var ErrBoardNotFound = errors.New("job board not found")

// Client holds the HTTP client and base URLs; tests point the URLs at a fake server.
type Client struct {
	HTTP       *http.Client
	Greenhouse string
	Lever      string
	Ashby      string
}

// NewClient returns a client with production URLs and a sane timeout.
func NewClient() *Client {
	return &Client{
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		Greenhouse: "https://boards-api.greenhouse.io",
		Lever:      "https://api.lever.co",
		Ashby:      "https://api.ashbyhq.com",
	}
}

// Supported lists the provider names accepted by Provider().
var Supported = []string{"greenhouse", "lever", "ashby"}

// Provider returns the provider with that name.
func (c *Client) Provider(name string) (Provider, error) {
	switch strings.ToLower(name) {
	case "greenhouse":
		return greenhouse{c}, nil
	case "lever":
		return lever{c}, nil
	case "ashby":
		return ashby{c}, nil
	}
	return nil, fmt.Errorf("unknown ATS %q (supported: %s)", name, strings.Join(Supported, ", "))
}

// maxBody caps a response so one huge board cannot exhaust memory.
const maxBody = 64 << 20

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "stackwatch/1.0 (+https://github.com/arjunsingh-glitch/stackwatch)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrBoardNotFound
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GET %s: %s: %s", url, resp.Status, strings.TrimSpace(string(b)))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBody {
		return nil, fmt.Errorf("GET %s: response larger than %d MiB", url, maxBody>>20)
	}
	return b, nil
}

// Parse reads one board's API response, as fetched from BoardURL. It lets
// a caller that does its own HTTP (the in-browser checker) share the
// providers' parsing.
func Parse(provider string, body []byte) ([]Job, error) {
	switch strings.ToLower(provider) {
	case "greenhouse":
		return parseGreenhouse(body)
	case "lever":
		return parseLever(body)
	case "ashby":
		return parseAshby(body)
	}
	return nil, fmt.Errorf("unknown ATS %q (supported: %s)", provider, strings.Join(Supported, ", "))
}

// BoardURL is the API address of a board on a provider.
func (c *Client) BoardURL(provider, board string) (string, error) {
	b := pathEscape(board)
	switch strings.ToLower(provider) {
	case "greenhouse":
		return fmt.Sprintf("%s/v1/boards/%s/jobs?content=true", c.Greenhouse, b), nil
	case "lever":
		return fmt.Sprintf("%s/v0/postings/%s?mode=json", c.Lever, b), nil
	case "ashby":
		return fmt.Sprintf("%s/posting-api/job-board/%s", c.Ashby, b), nil
	}
	return "", fmt.Errorf("unknown ATS %q (supported: %s)", provider, strings.Join(Supported, ", "))
}

func (c *Client) fetch(ctx context.Context, provider, board string) ([]Job, error) {
	url, err := c.BoardURL(provider, board)
	if err != nil {
		return nil, err
	}
	body, err := c.get(ctx, url)
	if err != nil {
		return nil, err
	}
	return Parse(provider, body)
}

// ---------- Greenhouse ----------

type greenhouse struct{ c *Client }

func (greenhouse) Name() string { return "greenhouse" }

func (g greenhouse) Fetch(ctx context.Context, board string) ([]Job, error) {
	return g.c.fetch(ctx, "greenhouse", board)
}

func parseGreenhouse(body []byte) ([]Job, error) {
	var out struct {
		Jobs []struct {
			ID             int64  `json:"id"`
			Title          string `json:"title"`
			AbsoluteURL    string `json:"absolute_url"`
			Content        string `json:"content"`
			FirstPublished string `json:"first_published"`
			Location       struct {
				Name string `json:"name"`
			} `json:"location"`
			Departments []struct {
				Name string `json:"name"`
			} `json:"departments"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(out.Jobs))
	for _, j := range out.Jobs {
		dept := ""
		if len(j.Departments) > 0 {
			dept = CleanDepartment(j.Departments[0].Name)
		}
		jobs = append(jobs, Job{
			ID:         fmt.Sprint(j.ID),
			Title:      strings.TrimSpace(j.Title),
			Department: dept,
			Location:   j.Location.Name,
			URL:        j.AbsoluteURL,
			// Greenhouse escapes the HTML once more: unescape, then strip.
			Description: HTMLToText(html.UnescapeString(j.Content)),
			PostedAt:    parseTime(j.FirstPublished),
		})
	}
	return jobs, nil
}

// ---------- Lever ----------

type lever struct{ c *Client }

func (lever) Name() string { return "lever" }

func (l lever) Fetch(ctx context.Context, board string) ([]Job, error) {
	return l.c.fetch(ctx, "lever", board)
}

func parseLever(body []byte) ([]Job, error) {
	var out []struct {
		ID               string `json:"id"`
		Text             string `json:"text"`
		HostedURL        string `json:"hostedUrl"`
		DescriptionPlain string `json:"descriptionPlain"`
		AdditionalPlain  string `json:"additionalPlain"`
		CreatedAt        int64  `json:"createdAt"`
		Categories       struct {
			Team       string `json:"team"`
			Department string `json:"department"`
			Location   string `json:"location"`
		} `json:"categories"`
		Lists []struct {
			Text    string `json:"text"`
			Content string `json:"content"`
		} `json:"lists"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(out))
	for _, j := range out {
		var b strings.Builder
		b.WriteString(j.DescriptionPlain)
		for _, li := range j.Lists {
			b.WriteString("\n" + li.Text + "\n" + HTMLToText(li.Content))
		}
		b.WriteString("\n" + j.AdditionalPlain)
		dept := j.Categories.Department
		if dept == "" {
			dept = j.Categories.Team
		}
		dept = CleanDepartment(dept)
		var posted time.Time
		if j.CreatedAt > 0 {
			posted = time.UnixMilli(j.CreatedAt).UTC()
		}
		jobs = append(jobs, Job{
			ID: j.ID, Title: strings.TrimSpace(j.Text), Department: dept,
			Location: j.Categories.Location, URL: j.HostedURL,
			Description: strings.TrimSpace(b.String()), PostedAt: posted,
		})
	}
	return jobs, nil
}

// ---------- Ashby ----------

type ashby struct{ c *Client }

func (ashby) Name() string { return "ashby" }

func (a ashby) Fetch(ctx context.Context, board string) ([]Job, error) {
	return a.c.fetch(ctx, "ashby", board)
}

func parseAshby(body []byte) ([]Job, error) {
	var out struct {
		Jobs []struct {
			ID               string `json:"id"`
			Title            string `json:"title"`
			Department       string `json:"department"`
			Team             string `json:"team"`
			Location         string `json:"location"`
			JobURL           string `json:"jobUrl"`
			DescriptionPlain string `json:"descriptionPlain"`
			PublishedAt      string `json:"publishedAt"`
			IsListed         *bool  `json:"isListed"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(out.Jobs))
	for _, j := range out.Jobs {
		if j.IsListed != nil && !*j.IsListed {
			continue
		}
		dept := j.Department
		if dept == "" {
			dept = j.Team
		}
		dept = CleanDepartment(dept)
		jobs = append(jobs, Job{
			ID: j.ID, Title: strings.TrimSpace(j.Title), Department: dept,
			Location: j.Location, URL: j.JobURL,
			Description: j.DescriptionPlain, PostedAt: parseTime(j.PublishedAt),
		})
	}
	return jobs, nil
}

// ---------- helpers ----------

var (
	reBlock = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/li|/h[1-6]|li)[^>]*>`)
	reTag   = regexp.MustCompile(`<[^>]*>`)
	reSpace = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reLines = regexp.MustCompile(`\n\s*\n+`)
)

var reDeptCode = regexp.MustCompile(`^\s*\d{2,}\s*[-:]?\s+`)

// CleanDepartment drops internal cost-centre codes some boards prefix to
// department names ("1340 Customer Success" becomes "Customer Success").
func CleanDepartment(s string) string {
	return strings.TrimSpace(reDeptCode.ReplaceAllString(s, ""))
}

// HTMLToText turns a job description's HTML into readable plain text.
func HTMLToText(s string) string {
	s = reBlock.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpace.ReplaceAllString(s, " ")
	s = reLines.ReplaceAllString(s, "\n")
	return strings.TrimSpace(s)
}

func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999-07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// pathEscape keeps board slugs to a safe alphabet; anything else is rejected
// upstream by ValidBoard, this is a second guard against path tricks.
func pathEscape(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return -1
	}, s)
}

var reBoard = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ValidBoard reports whether s looks like a job-board slug.
func ValidBoard(s string) bool { return reBoard.MatchString(s) && !strings.Contains(s, "..") }

// Detect finds which provider hosts a board. Some companies leave an old,
// nearly empty board behind when they switch ATS, so every provider is
// asked and the board with the most open jobs wins.
func (c *Client) Detect(ctx context.Context, board string) (string, error) {
	type hit struct {
		name string
		n    int
		err  error
	}
	hits := make([]hit, len(Supported))
	var wg sync.WaitGroup
	for i, name := range Supported {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			p, _ := c.Provider(name)
			jobs, err := p.Fetch(ctx, board)
			hits[i] = hit{name, len(jobs), err}
		}(i, name)
	}
	wg.Wait()
	best, found := -1, false
	var lastErr error
	for i, h := range hits {
		if h.err != nil {
			if !errors.Is(h.err, ErrBoardNotFound) {
				lastErr = h.err
			}
			continue
		}
		if !found || h.n > hits[best].n {
			best, found = i, true
		}
	}
	if found {
		return hits[best].name, nil
	}
	if lastErr != nil {
		return "", fmt.Errorf("could not reach the job boards: %w", lastErr)
	}
	return "", fmt.Errorf("no Greenhouse, Lever or Ashby job board named %q", board)
}
