package ats

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeBoards(t *testing.T) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/boards/acme/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("content") != "true" {
			t.Error("greenhouse: content=true missing")
		}
		w.Write([]byte(`{"jobs":[{"id":42,"title":" Data Engineer ","absolute_url":"https://acme.test/42",
		  "content":"&lt;p&gt;We run &lt;b&gt;Snowflake&lt;/b&gt; &amp;amp; dbt.&lt;/p&gt;&lt;ul&gt;&lt;li&gt;SQL&lt;/li&gt;&lt;/ul&gt;",
		  "first_published":"2026-12-01T10:00:00-05:00","location":{"name":"Remote"},"departments":[{"name":"Data"}]}]}`))
	})
	mux.HandleFunc("/v0/postings/acme", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"abc","text":"SDR","hostedUrl":"https://jobs.lever.co/acme/abc","descriptionPlain":"Use Outreach.io daily.",
		  "lists":[{"text":"You have","content":"<li>HubSpot</li>"}],"additionalPlain":"Benefits","createdAt":1764590400000,
		  "categories":{"team":"Sales","location":"NYC"}}]`))
	})
	mux.HandleFunc("/posting-api/job-board/acme", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"jobs":[{"id":"u1","title":"AE","department":"Sales","location":"SF","jobUrl":"https://jobs.ashbyhq.com/acme/u1",
		  "descriptionPlain":"Gong","publishedAt":"2026-12-02T00:00:00.000+00:00","isListed":true},
		  {"id":"u2","title":"Hidden","isListed":false}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := NewClient()
	c.Greenhouse, c.Lever, c.Ashby = srv.URL, srv.URL, srv.URL
	return c
}

func fetch(t *testing.T, c *Client, name, board string) ([]Job, error) {
	t.Helper()
	p, err := c.Provider(name)
	if err != nil {
		t.Fatal(err)
	}
	return p.Fetch(context.Background(), board)
}

func TestGreenhouse(t *testing.T) {
	jobs, err := fetch(t, fakeBoards(t), "greenhouse", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	j := jobs[0]
	if j.ID != "42" || j.Title != "Data Engineer" || j.Department != "Data" || j.Location != "Remote" {
		t.Errorf("bad job: %+v", j)
	}
	if strings.Contains(j.Description, "<") || !strings.Contains(j.Description, "Snowflake & dbt.") {
		t.Errorf("description not cleaned: %q", j.Description)
	}
	if j.PostedAt.IsZero() || j.PostedAt.Location().String() != "UTC" {
		t.Errorf("posted_at: %v", j.PostedAt)
	}
}

func TestLever(t *testing.T) {
	jobs, err := fetch(t, fakeBoards(t), "lever", "acme")
	if err != nil {
		t.Fatal(err)
	}
	j := jobs[0]
	if j.Department != "Sales" || !strings.Contains(j.Description, "HubSpot") || j.PostedAt.Year() != 2025 && j.PostedAt.Year() != 2026 {
		t.Errorf("bad job: %+v", j)
	}
}

func TestAshbySkipsUnlisted(t *testing.T) {
	jobs, err := fetch(t, fakeBoards(t), "ashby", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ID != "u1" {
		t.Fatalf("want only the listed job, got %+v", jobs)
	}
}

func TestNotFound(t *testing.T) {
	_, err := fetch(t, fakeBoards(t), "greenhouse", "nobody")
	if !errors.Is(err, ErrBoardNotFound) {
		t.Fatalf("want ErrBoardNotFound, got %v", err)
	}
}

func TestValidBoard(t *testing.T) {
	for _, ok := range []string{"stripe", "acme-inc", "a.b_c", "Ramp"} {
		if !ValidBoard(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "../x", "a/b", "a b", "-x", "a?b", strings.Repeat("a", 101)} {
		if ValidBoard(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestUnknownProvider(t *testing.T) {
	if _, err := NewClient().Provider("workable"); err == nil {
		t.Fatal("want error")
	}
}

func TestCleanDepartment(t *testing.T) {
	for in, want := range map[string]string{
		"1340 Customer Success Management": "Customer Success Management",
		"6514 - People Operations":         "People Operations",
		"Sales":                            "Sales",
		"3D Graphics":                      "3D Graphics",
	} {
		if got := CleanDepartment(in); got != want {
			t.Errorf("CleanDepartment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectPicksBiggestBoard(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/boards/ramp/jobs", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"jobs":[{"id":1,"title":"Old"}]}`))
	})
	mux.HandleFunc("/posting-api/job-board/ramp", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"jobs":[{"id":"a","title":"A"},{"id":"b","title":"B"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient()
	c.Greenhouse, c.Lever, c.Ashby = srv.URL, srv.URL, srv.URL
	got, err := c.Detect(context.Background(), "ramp")
	if err != nil || got != "ashby" {
		t.Fatalf("want ashby, got %q %v", got, err)
	}
	if _, err := c.Detect(context.Background(), "nobody"); err == nil || !strings.Contains(err.Error(), "no Greenhouse") {
		t.Fatalf("want not-found error, got %v", err)
	}
}
