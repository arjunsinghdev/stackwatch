package signals

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// The literal pre-check only skips work: with and without it, every text
// must give exactly the same matches.
func TestPrefilterChangesNothing(t *testing.T) {
	fast := New(nil)
	slow := New(nil)
	for i := range slow.techs {
		slow.techs[i].needs = nil
	}
	texts := []string{
		`You will own our Salesforce instance and build dashboards in Looker on top of Snowflake.`,
		`Experience with dbt, Kubernetes (k8s) and C# / .NET is a plus. We ship React and Next.js.`,
		`Our backend is written in Go. Python, Go or Rust. Golang. Go/Python services. Go engineer.`,
		`POSTGRESQL, PostgreSQL 16, Power BI, PowerBI, GPT-4, gpt4, Retrieval-Augmented Generation, RAG.`,
		`ReactJS, react.js, using React, React/Redux, React Native, SwiftUI, PySpark, Apache Spark.`,
		`go-to-market, a typical workday, outreach to prospects, guard rails, javascript.`,
		`Experience with ſnowflake, poſtgreſql and the Kelvin sign in Kafka; İstanbul office.`,
	}
	if f := os.Getenv("STACKWATCH_CORPUS"); f != "" { // e.g. a dumped board, one job per line
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, strings.Split(string(b), "\n")...)
	}
	for _, s := range texts {
		if a, b := fast.Techs(s), slow.Techs(s); !reflect.DeepEqual(a, b) {
			t.Errorf("pre-check changed the result for %.80q:\nfast %v\nslow %v", s, a, b)
		}
	}
}

func TestEveryTechHasAHint(t *testing.T) {
	for _, c := range New(nil).techs {
		if c.needs == nil {
			t.Errorf("%s has no literal hint, so every text runs its regexp: %v", c.Key, c.Patterns)
		}
	}
}

func BenchmarkTechs(b *testing.B) {
	e := New(nil)
	text := strings.Repeat("We are hiring engineers to build payments infrastructure with Postgres and Kafka. ", 80)
	b.ResetTimer()
	for b.Loop() {
		e.Techs(text)
	}
}
