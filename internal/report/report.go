// Package report summarises one company's job board in a single pass, with
// no database: its technology stack, the roles a seller cares about and the
// teams that are growing. The in-browser checker on the website runs it.
package report

import (
	"sort"
	"strings"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/signals"
)

// Rules match the poller's defaults.
const (
	RecentWindow    = 14 * 24 * time.Hour
	GrowthThreshold = 3
	GrowthSharePct  = 50
)

// Report is what the checker shows for one board.
type Report struct {
	Company     string       `json:"company"`
	ATS         string       `json:"ats"`
	Board       string       `json:"board"`
	OpenJobs    int          `json:"open_jobs"`
	RecentJobs  int          `json:"recent_jobs"` // posted in the last 14 days
	Departments []Department `json:"departments"`
	Stack       []Tech       `json:"stack"`
	Hiring      []Hire       `json:"hiring"` // roles of interest posted in the last 14 days
	Generated   time.Time    `json:"generated_at"`
}

// Department is one team's openings.
type Department struct {
	Name    string `json:"name"`
	Open    int    `json:"open"`
	Recent  int    `json:"recent"`
	Growing bool   `json:"growing"`
}

// Tech is one technology and the jobs that mention it.
type Tech struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Jobs     int    `json:"jobs"`
	Evidence string `json:"evidence"`
	Term     string `json:"term"` // the words in Evidence that matched
	JobTitle string `json:"job_title"`
	JobURL   string `json:"job_url"`
}

// Hire is a recent role in a category buyers watch.
type Hire struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	PostedAt time.Time `json:"posted_at"`
}

// Build makes the report. company is the display name, used to leave the
// company's own product out of its stack.
func Build(e *signals.Extractor, company, provider, board string, jobs []ats.Job, now time.Time) Report {
	r := Report{Company: company, ATS: provider, Board: board, OpenJobs: len(jobs), Generated: now.UTC(),
		Departments: []Department{}, Stack: []Tech{}, Hiring: []Hire{}}
	since := now.Add(-RecentWindow)
	depts := map[string]*Department{}
	techs := map[string]*Tech{}
	for _, j := range jobs {
		recent := !j.PostedAt.IsZero() && j.PostedAt.After(since)
		if recent {
			r.RecentJobs++
		}
		if j.Department != "" {
			d := depts[j.Department]
			if d == nil {
				d = &Department{Name: j.Department}
				depts[j.Department] = d
			}
			d.Open++
			if recent {
				d.Recent++
			}
		}
		if recent {
			for _, m := range e.Roles(j.Title) {
				r.Hiring = append(r.Hiring, Hire{Key: m.Key, Label: m.Label, Title: j.Title, URL: j.URL, PostedAt: j.PostedAt})
			}
		}
		for _, m := range e.Techs(j.Title + "\n" + j.Description) {
			if isSelf(m.Key, m.Label, company, board) {
				continue
			}
			t := techs[m.Key]
			if t == nil {
				t = &Tech{Key: m.Key, Label: m.Label, Category: m.Category, Evidence: m.Evidence, Term: m.Term, JobTitle: j.Title, JobURL: j.URL}
				techs[m.Key] = t
			}
			t.Jobs++
		}
	}
	for _, d := range depts {
		d.Growing = d.Recent >= GrowthThreshold && d.Recent*100 >= d.Open*GrowthSharePct
		r.Departments = append(r.Departments, *d)
	}
	sort.Slice(r.Departments, func(a, b int) bool {
		x, y := r.Departments[a], r.Departments[b]
		if x.Open != y.Open {
			return x.Open > y.Open
		}
		return x.Name < y.Name
	})
	for _, t := range techs {
		r.Stack = append(r.Stack, *t)
	}
	sort.Slice(r.Stack, func(a, b int) bool {
		x, y := r.Stack[a], r.Stack[b]
		if x.Jobs != y.Jobs {
			return x.Jobs > y.Jobs
		}
		return x.Label < y.Label
	})
	sort.SliceStable(r.Hiring, func(a, b int) bool { return r.Hiring[a].PostedAt.After(r.Hiring[b].PostedAt) })
	return r
}

// isSelf reports whether a technology is the company itself (Stripe's
// postings all mention Stripe). Same rule as the poller.
func isSelf(key, label, company, board string) bool {
	name := strings.ToLower(company)
	return strings.EqualFold(key, board) || strings.EqualFold(label, company) ||
		(len(name) > 2 && strings.HasPrefix(strings.ToLower(label), name))
}
