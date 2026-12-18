// Package signals turns a job posting into buying signals: technologies the
// company uses or is adopting, and the kind of team it is hiring for.
package signals

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Kinds of signal. Keep these strings stable: they are stored and exported.
const (
	KindTech    = "tech"     // a job mentions a technology
	KindNewTech = "new_tech" // the first time this company mentions it (set by the poller)
	KindRole    = "role"     // the company is hiring a role a buyer cares about
	KindGrowth  = "growth"   // a department is opening several roles at once (set by the poller)
)

// Match is one finding in a job.
type Match struct {
	Kind     string `json:"kind"`
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Evidence string `json:"evidence"`
}

// Role is a rule over job titles.
type Role struct {
	Key   string
	Label string
	re    *regexp.Regexp
}

var roles = []Role{
	{Key: "founding", Label: "Founding / first hire", re: regexp.MustCompile(`(?i)\bfounding\b|\bfirst\b.*\bhire\b`)},
	{Key: "sales-leadership", Label: "Sales leadership", re: regexp.MustCompile(`(?i)\b(head|vp|vice president|director)\b.*\b(sales|revenue|growth)\b|\bchief revenue\b|\bcro\b`)},
	{Key: "sdr", Label: "SDR / BDR", re: regexp.MustCompile(`(?i)\b(sdr|bdr|sales development|business development rep(resentative)?)\b`)},
	{Key: "account-executive", Label: "Account Executive", re: regexp.MustCompile(`(?i)\baccount executive\b|\bAE\b`)},
	{Key: "revops", Label: "RevOps / Sales Ops", re: regexp.MustCompile(`(?i)\b(revenue|sales|gtm|go-to-market) operations\b|\brevops\b|\bsales ops\b`)},
	{Key: "marketing-ops", Label: "Marketing Ops / Demand Gen", re: regexp.MustCompile(`(?i)\bmarketing operations\b|\bmarketing ops\b|\bdemand gen(eration)?\b|\bgrowth marketing\b|\blifecycle marketing\b`)},
	{Key: "customer-success", Label: "Customer Success", re: regexp.MustCompile(`(?i)\bcustomer success\b|\baccount manager\b`)},
	{Key: "data", Label: "Data / Analytics engineering", re: regexp.MustCompile(`(?i)\bdata (engineer|platform|infrastructure)\b|\banalytics engineer\b|\bhead of data\b`)},
	{Key: "ai-ml", Label: "AI / ML engineering", re: regexp.MustCompile(`(?i)\b(machine learning|ml|ai|llm|applied ai)\b.*\b(engineer|scientist|researcher)\b`)},
	{Key: "platform", Label: "DevOps / SRE / Platform", re: regexp.MustCompile(`(?i)\bdevops\b|\bsite reliability\b|\bsre\b|\bplatform engineer|\binfrastructure engineer`)},
	{Key: "security", Label: "Security", re: regexp.MustCompile(`(?i)\bsecurity\b|\bappsec\b|\bciso\b`)},
}

type compiled struct {
	Tech
	re *regexp.Regexp
}

// Extractor finds signals in jobs. It is safe for concurrent use.
type Extractor struct {
	techs []compiled
}

// New builds an extractor over the given dictionary (nil means the built-in one).
func New(dict []Tech) *Extractor {
	if dict == nil {
		dict = Dictionary
	}
	e := &Extractor{}
	for _, t := range dict {
		flags := "(?i)"
		if t.CaseSensitive {
			flags = ""
		}
		// \b does not work next to symbols like "#" or ".", so use explicit
		// non-word lookaround emulation: start or a non-word char on each side.
		pat := flags + `(?:^|[^A-Za-z0-9_])(?:` + strings.Join(t.Patterns, "|") + `)(?:$|[^A-Za-z0-9_])`
		e.techs = append(e.techs, compiled{Tech: t, re: regexp.MustCompile(pat)})
	}
	return e
}

// Techs returns the technologies mentioned in text, sorted by key, each with
// a short excerpt around its first mention.
func (e *Extractor) Techs(text string) []Match {
	var out []Match
	for _, t := range e.techs {
		loc := t.re.FindStringIndex(text)
		if loc == nil {
			continue
		}
		out = append(out, Match{
			Kind: KindTech, Key: t.Key, Label: t.Label, Category: t.Category,
			Evidence: excerpt(text, loc[0], loc[1], 90),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Roles returns the role categories a job title falls into.
func (e *Extractor) Roles(title string) []Match {
	var out []Match
	for _, r := range roles {
		if r.re.MatchString(title) {
			out = append(out, Match{Kind: KindRole, Key: r.Key, Label: r.Label, Category: "hiring", Evidence: title})
		}
	}
	return out
}

// Job runs every rule on one job and returns role matches first.
func (e *Extractor) Job(title, description string) []Match {
	return append(e.Roles(title), e.Techs(title+"\n"+description)...)
}

// excerpt returns about `pad` characters either side of [start,end), on
// rune boundaries, collapsed to one line.
func excerpt(s string, start, end, pad int) string {
	a, b := start-pad, end+pad
	if a < 0 {
		a = 0
	}
	if b > len(s) {
		b = len(s)
	}
	for a > 0 && !utf8.RuneStart(s[a]) {
		a--
	}
	for b < len(s) && !utf8.RuneStart(s[b]) {
		b++
	}
	out := strings.Join(strings.Fields(s[a:b]), " ")
	if a > 0 {
		out = "…" + out
	}
	if b < len(s) {
		out += "…"
	}
	return out
}

// Count returns how many technologies the dictionary knows (for the README and UI).
func Count() int { return len(Dictionary) }
