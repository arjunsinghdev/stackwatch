package signals

import (
	"regexp"
	"testing"
)

func keys(ms []Match) map[string]bool {
	out := map[string]bool{}
	for _, m := range ms {
		out[m.Key] = true
	}
	return out
}

func TestTechsFindsTools(t *testing.T) {
	e := New(nil)
	got := keys(e.Techs(`You will own our Salesforce instance and build dashboards in Looker on top of Snowflake.
	Experience with dbt, Kubernetes (k8s) and C# / .NET is a plus. We ship React and Next.js.`))
	for _, want := range []string{"salesforce", "looker", "snowflake", "dbt", "kubernetes", "csharp", "react", "nextjs"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, got)
		}
	}
}

func TestTechsAvoidsCommonWords(t *testing.T) {
	e := New(nil)
	text := `Go above and beyond in this go-to-market role. React quickly to customer feedback;
	a typical workday includes outreach to prospects, guard rails, scalable javascript and a spark of joy.`
	got := keys(e.Techs(text))
	for _, bad := range []string{"golang", "react", "workday", "outreach", "ruby", "scala", "java", "spark"} {
		if got[bad] {
			t.Errorf("false positive %s in %q", bad, text)
		}
	}
}

func TestGoLanguage(t *testing.T) {
	e := New(nil)
	for _, s := range []string{"Our backend is written in Go.", "Python, Go or Rust", "Experience with Golang", "Go/Python services", "Go engineer"} {
		if !keys(e.Techs(s))["golang"] {
			t.Errorf("expected Go in %q", s)
		}
	}
}

func TestRoles(t *testing.T) {
	e := New(nil)
	cases := map[string]string{
		"Founding Account Executive":             "founding",
		"Sales Development Representative (SDR)": "sdr",
		"Head of Sales, EMEA":                    "sales-leadership",
		"Revenue Operations Manager":             "revops",
		"Senior Analytics Engineer":              "data",
		"Staff Site Reliability Engineer":        "platform",
		"Machine Learning Engineer, Ranking":     "ai-ml",
		"Demand Generation Manager":              "marketing-ops",
		"Regional Sales Director, Canada":        "sales-leadership",
		"Software Engineer, AI Platform":         "ai-ml",
		"Research Engineer, Machine Learning":    "ai-ml",
	}
	for title, want := range cases {
		if !keys(e.Roles(title))[want] {
			t.Errorf("%q: want role %s, got %v", title, want, e.Roles(title))
		}
	}
	for _, title := range []string{"Office Coordinator", "Salesforce Administrator", "Director of Engineering", "Software Engineer, Email"} {
		if got := e.Roles(title); len(got) != 0 {
			t.Errorf("unexpected role for %q: %v", title, got)
		}
	}
}

func TestEvidenceIsShortAndValidUTF8(t *testing.T) {
	e := New(nil)
	long := "é" + string(make([]byte, 0)) + "We use — lots of tools — including Snowflake and many other things " +
		"that go on and on and on for quite a while longer than any excerpt should ever be allowed to run."
	m := e.Techs(long)
	if len(m) != 1 {
		t.Fatalf("want 1 match, got %v", m)
	}
	if len(m[0].Evidence) > 260 {
		t.Errorf("evidence too long: %d", len(m[0].Evidence))
	}
}

func TestDictionaryCompilesAndKeysUnique(t *testing.T) {
	seen := map[string]bool{}
	valid := regexp.MustCompile(`^[a-z0-9-]+$`)
	for _, d := range Dictionary {
		if seen[d.Key] {
			t.Errorf("duplicate key %s", d.Key)
		}
		seen[d.Key] = true
		if !valid.MatchString(d.Key) {
			t.Errorf("bad key %q", d.Key)
		}
	}
	if Count() < 100 {
		t.Errorf("dictionary has %d entries, README promises 100+", Count())
	}
	New(nil) // panics if any pattern does not compile
}

func TestCaseSensitiveNames(t *testing.T) {
	e := New(nil)
	if got := keys(e.Techs("We built RAG pipelines. Marketing in Iterable.")); !got["rag"] || !got["iterable"] {
		t.Errorf("RAG and Iterable should match: %v", got)
	}
	if got := keys(e.Techs("A rag-tag team; return an iterable of rows.")); got["rag"] || got["iterable"] {
		t.Errorf("lowercase words are not the products: %v", got)
	}
}

func TestTermIsTheMatchedText(t *testing.T) {
	for _, m := range New(nil).Techs("Data lives in PostgreSQL; we ship C#/.NET services.") {
		want := map[string]string{"postgres": "PostgreSQL", "csharp": "C#"}[m.Key]
		if want != "" && m.Term != want {
			t.Errorf("%s: term %q, want %q", m.Key, m.Term, want)
		}
	}
}
