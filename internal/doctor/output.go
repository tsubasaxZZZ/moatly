package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// marks は、結果ごとの印。
var marks = map[Status]string{OK: "✓", Fail: "✗", Skip: "-"}

// WriteText は、人が読む形で結果を書く。
func WriteText(w io.Writer, r Report) {
	for _, c := range r.Checks {
		writeCheck(w, c)
	}
	switch n := r.Problems(); n {
	case 0:
		fmt.Fprintln(w, "No problems found.")
	case 1:
		fmt.Fprintln(w, "1 problem found.")
	default:
		fmt.Fprintf(w, "%d problems found.\n", n)
	}
}

// aside は、直し方のあとに添える注意（例: "  (large download; ask the user first)"）。
func aside(c Check) string {
	var notes []string
	if c.Note != "" {
		notes = append(notes, c.Note)
	}
	if c.NeedsHuman {
		notes = append(notes, "ask the user first")
	}
	if len(notes) == 0 {
		return ""
	}
	return "  (" + strings.Join(notes, "; ") + ")"
}

// WriteJSON は、AI エージェントやスクリプトが読む形で結果を書く。
func WriteJSON(w io.Writer, r Report) error {
	type check struct {
		ID         string `json:"id"`
		Status     Status `json:"status"`
		Detail     string `json:"detail"`
		Fix        string `json:"fix"`
		NeedsHuman bool   `json:"needs_human"`
	}
	out := struct {
		OK     bool    `json:"ok"`
		Checks []check `json:"checks"`
	}{OK: r.OK(), Checks: []check{}}
	for _, c := range r.Checks {
		fix := c.Fix
		if fix != "" && c.Note != "" {
			fix += " (" + c.Note + ")"
		}
		out.Checks = append(out.Checks, check{ID: c.ID, Status: c.Status, Detail: c.Detail, Fix: fix, NeedsHuman: c.NeedsHuman})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// WriteNotStarted は、起動の前の確かめで見つかった問題（✗ の項目）だけを書き、起動しなかったことを 1 行で書く。
func WriteNotStarted(w io.Writer, r Report) {
	for _, c := range r.Checks {
		if c.Status == Fail {
			writeCheck(w, c)
		}
	}
	fmt.Fprintln(w, `moatly did not start. Run "moatly doctor" for the full check.`)
}

// writeCheck は、1 つの項目を印・名前・詳細の行と、fix の行で書く。
func writeCheck(w io.Writer, c Check) {
	fmt.Fprintf(w, "  %s %-9s %s\n", marks[c.Status], strings.ReplaceAll(c.ID, "_", " "), c.Detail)
	if c.Fix != "" {
		fmt.Fprintf(w, "              fix: %s%s\n", c.Fix, aside(c))
	}
}

// WriteShellWarnings は、moatly --shell で止めなかった問題（✗ の項目）を書き、それでもシェルを起動する 1 行を足す。
func WriteShellWarnings(w io.Writer, r Report) {
	for _, c := range r.Checks {
		if c.Status == Fail {
			writeCheck(w, c)
		}
	}
	fmt.Fprintln(w, "moatly starts the shell anyway: the shell does not use the LLM. Fix these before you run the agent.")
}
