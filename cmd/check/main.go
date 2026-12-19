//go:build js && wasm

// Command check is the in-browser company checker on the Stackwatch
// website. The page fetches a board from the ATS's public API (they allow
// cross-origin reads) and hands the response here; this runs the same
// parsing and signal rules as the server and returns a JSON report.
//
//	GOOS=js GOARCH=wasm go build -o site/check.wasm ./cmd/check
package main

import (
	"encoding/json"
	"syscall/js"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/ats"
	"github.com/arjunsingh-glitch/stackwatch/internal/report"
	"github.com/arjunsingh-glitch/stackwatch/internal/signals"
)

func main() {
	ex := signals.New(nil)
	// stackwatchReport(provider, board, company, body) -> JSON string:
	// {"report": {...}} or {"error": "..."}.
	js.Global().Set("stackwatchReport", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 4 {
			return result(nil, "stackwatchReport needs provider, board, company and body")
		}
		provider, board, company := args[0].String(), args[1].String(), args[2].String()
		jobs, err := ats.Parse(provider, []byte(args[3].String()))
		if err != nil {
			return result(nil, "could not read the "+provider+" board: "+err.Error())
		}
		r := report.Build(ex, company, provider, board, jobs, time.Now())
		return result(&r, "")
	}))
	js.Global().Set("stackwatchTechCount", signals.Count())
	select {} // keep the functions alive
}

func result(r *report.Report, msg string) string {
	var b []byte
	if r != nil {
		b, _ = json.Marshal(map[string]any{"report": r})
	} else {
		b, _ = json.Marshal(map[string]string{"error": msg})
	}
	return string(b)
}
