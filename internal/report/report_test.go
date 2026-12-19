package report

import (
	"testing"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/signals"
)

func TestBuild(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	fresh, old := now.AddDate(0, 0, -3), now.AddDate(0, -3, 0)
	jobs := []ats.Job{
		{ID: "1", Title: "SDR", Department: "Sales", Description: "Prospect in Salesforce and Gong.", PostedAt: fresh, URL: "https://x/1"},
		{ID: "2", Title: "SDR", Department: "Sales", Description: "Salesforce daily.", PostedAt: fresh},
		{ID: "3", Title: "Account Executive", Department: "Sales", PostedAt: fresh},
		{ID: "4", Title: "Data Engineer", Department: "Engineering", Description: "Snowflake, dbt. You will love Acme.", PostedAt: old},
		{ID: "5", Title: "Backend Engineer", Department: "Engineering", Description: "Go and Postgres", PostedAt: old},
		{ID: "6", Title: "Founding Designer", Department: "Design"}, // no date: never recent
	}
	dict := append([]signals.Tech{{Key: "acme", Label: "Acme", Category: "x", Patterns: []string{"acme"}}}, signals.Dictionary...)
	r := Build(signals.New(dict), "Acme", "greenhouse", "acme", jobs, now)

	if r.OpenJobs != 6 || r.RecentJobs != 3 {
		t.Fatalf("counts: open %d recent %d", r.OpenJobs, r.RecentJobs)
	}
	if r.Departments[0].Name != "Sales" || !r.Departments[0].Growing || r.Departments[1].Growing {
		t.Errorf("departments: %+v", r.Departments)
	}
	if r.Stack[0].Key != "salesforce" || r.Stack[0].Jobs != 2 || r.Stack[0].JobURL != "https://x/1" {
		t.Errorf("stack should lead with Salesforce in 2 jobs: %+v", r.Stack[0])
	}
	for _, s := range r.Stack {
		if s.Key == "acme" {
			t.Error("the company itself is not part of its stack")
		}
	}
	keys := map[string]int{}
	for _, h := range r.Hiring {
		keys[h.Key]++
	}
	if keys["sdr"] != 2 || keys["account-executive"] != 1 || keys["data"] != 0 || keys["founding"] != 0 {
		t.Errorf("hiring signals come only from recent roles: %v", keys)
	}
}
