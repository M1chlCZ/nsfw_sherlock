package scanner

import (
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"
)

type comparisonView struct {
	Roots          string
	Generated      string
	Profile        string
	Policy         string
	Duration       string
	Version        string
	Policies       []PolicySummary
	Evaluations    []Evaluation
	Rows           []comparisonRow
	Changed        []comparisonRow
	HasEvaluations bool
	HasChanged     bool
}

type comparisonRow struct {
	Path    string
	Cells   []comparisonCell
	Changed bool
	Error   string
}

type comparisonCell struct {
	Verdict string
	Class   string
	Score   string
}

func writeComparisonHTML(w io.Writer, report Report) error {
	view := newComparisonView(report)
	if err := comparisonTemplate.Execute(w, view); err != nil {
		return fmt.Errorf("scan: render comparison report: %w", err)
	}
	return nil
}

func newComparisonView(report Report) comparisonView {
	view := comparisonView{
		Roots:     strings.Join(report.Roots, ", "),
		Generated: report.GeneratedAt.Format("2006-01-02 15:04"),
		Profile:   report.Profile,
		Policy:    report.Policy,
		Duration:  (time.Duration(report.DurationMs) * time.Millisecond).Round(time.Millisecond).String(),
		Version:   report.Version,
		Policies:  report.Comparison.Policies,
		Rows:      make([]comparisonRow, 0, len(report.Items)),
	}
	if view.Profile == "" {
		view.Profile = defaultProfileName
	}
	view.HasEvaluations = len(report.Comparison.Evaluations) > 0
	view.Evaluations = report.Comparison.Evaluations
	for _, item := range report.Items {
		row := comparisonRow{Path: item.Path, Error: item.Error}
		first := ""
		same := true
		for _, policy := range report.PolicyNames {
			result, ok := item.Policies[policy]
			if !ok {
				row.Cells = append(row.Cells, comparisonCell{Verdict: "missing", Class: "missing", Score: ""})
				same = false
				continue
			}
			row.Cells = append(row.Cells, comparisonCell{
				Verdict: result.Verdict,
				Class:   result.Verdict,
				Score:   fmt.Sprintf("%.2f", result.Score),
			})
			if first == "" {
				first = result.Verdict
			} else if result.Verdict != first {
				same = false
			}
		}
		row.Changed = !same
		view.Rows = append(view.Rows, row)
		if row.Changed {
			view.Changed = append(view.Changed, row)
		}
	}
	view.HasChanged = len(view.Changed) > 0
	return view
}

var comparisonTemplate = template.Must(template.New("comparison").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>NSFW Sherlock policy comparison</title>
<style>
:root {
  color-scheme: light dark;
  --bg: #f5f6f8;
  --panel: #ffffff;
  --text: #1b1f24;
  --muted: #5b6572;
  --border: #d9dee5;
  --ok: #1a7f37;
  --warn: #9a6700;
  --bad: #b42318;
  --chip: #eef1f5;
}
@media (prefers-color-scheme: dark) {
  :root { --bg:#0d1117; --panel:#161b22; --text:#e6edf3; --muted:#9aa4b2; --border:#30363d; --ok:#3fb950; --warn:#d29922; --bad:#f85149; --chip:#21262d; }
}
* { box-sizing: border-box; }
body { margin:0; padding:2.25rem 1.5rem 3rem; background:var(--bg); color:var(--text); font-family:system-ui,-apple-system,"Segoe UI",sans-serif; line-height:1.55; }
header, main, footer { max-width:1180px; margin:0 auto; }
header { margin-bottom:2rem; }
.eyebrow { margin:0; color:var(--muted); font-size:.8rem; letter-spacing:.12em; text-transform:uppercase; }
h1 { margin:.2rem 0 .4rem; font-size:2rem; letter-spacing:-.02em; }
h2 { margin:0 0 .9rem; font-size:1.25rem; }
.meta { margin:0; color:var(--muted); }
section { margin-bottom:2.25rem; }
.table-wrap { overflow-x:auto; background:var(--panel); border:1px solid var(--border); border-radius:10px; }
table { width:100%; border-collapse:collapse; font-size:.9rem; }
th, td { padding:.55rem .8rem; text-align:left; border-bottom:1px solid var(--border); vertical-align:top; }
th { color:var(--muted); font-size:.75rem; text-transform:uppercase; letter-spacing:.06em; }
tbody tr:last-child td { border-bottom:0; }
td.path-cell { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:.8rem; overflow-wrap:anywhere; }
.badge { display:inline-block; padding:.1rem .5rem; border-radius:999px; font-size:.75rem; font-weight:650; text-transform:uppercase; letter-spacing:.05em; }
.badge.explicit { color:var(--bad); background:color-mix(in srgb,var(--bad) 14%,transparent); }
.badge.suggestive { color:var(--warn); background:color-mix(in srgb,var(--warn) 16%,transparent); }
.badge.sfw { color:var(--ok); background:color-mix(in srgb,var(--ok) 14%,transparent); }
.badge.missing, .badge.error { color:var(--muted); background:var(--chip); }
.score { color:var(--muted); font-size:.78rem; margin-left:.3rem; }
.changed { color:var(--warn); font-weight:650; }
.empty { padding:1.25rem; background:var(--panel); border:1px solid var(--border); border-radius:10px; color:var(--muted); }
.note { margin:.75rem 0 0; color:var(--muted); font-size:.85rem; }
.error-text { color:var(--bad); }
footer { margin-top:2.5rem; color:var(--muted); font-size:.82rem; }
</style>
</head>
<body>
<header>
  <p class="eyebrow">NSFW Sherlock</p>
  <h1>Policy comparison</h1>
  <p class="meta">{{.Roots}} &middot; {{.Generated}} &middot; profile {{.Profile}} &middot; {{.Duration}}</p>
</header>
<main>
  <section>
    <h2>Summaries</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Policy</th><th>Safe</th><th>Suggestive</th><th>Explicit</th><th>Errors</th></tr></thead>
        <tbody>
          {{range .Policies}}
          <tr><td>{{.Name}}</td><td>{{.Summary.SFW}}</td><td>{{.Summary.Suggestive}}</td><td>{{.Summary.Explicit}}</td><td>{{.Summary.Errors}}</td></tr>
          {{end}}
        </tbody>
      </table>
    </div>
  </section>
  {{if .HasEvaluations}}
  <section>
    <h2>Evaluation</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Policy</th><th>Labels</th><th>Accuracy</th><th>Class</th><th>Precision</th><th>Recall</th><th>F1</th><th>Support</th></tr></thead>
        <tbody>
          {{range $evaluation := .Evaluations}}
          {{range $evaluation.Classes}}
          <tr><td>{{$evaluation.Policy}}</td><td>{{$evaluation.Labels}}</td><td>{{printf "%.3f" $evaluation.Accuracy}}</td><td>{{.Label}}</td><td>{{printf "%.3f" .Precision}}</td><td>{{printf "%.3f" .Recall}}</td><td>{{printf "%.3f" .F1}}</td><td>{{.Support}}</td></tr>
          {{end}}
          {{end}}
        </tbody>
      </table>
    </div>
  </section>
  {{end}}
  <section>
    <h2>Verdicts that changed</h2>
    {{if .HasChanged}}
    <div class="table-wrap">
      <table>
        <thead><tr><th>File</th>{{range .Policies}}<th>{{.Name}}</th>{{end}}</tr></thead>
        <tbody>
          {{range .Changed}}
          <tr><td class="path-cell">{{.Path}}</td>{{range .Cells}}<td><span class="badge {{.Class}}">{{.Verdict}}</span><span class="score">{{.Score}}</span></td>{{end}}</tr>
          {{end}}
        </tbody>
      </table>
    </div>
    {{else}}
    <p class="empty">Every policy produced the same verdict.</p>
    {{end}}
  </section>
  <section>
    <h2>All files</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>File</th>{{range .Policies}}<th>{{.Name}}</th>{{end}}</tr></thead>
        <tbody>
          {{range .Rows}}
          <tr><td class="path-cell">{{.Path}}{{if .Changed}} <span class="changed">changed</span>{{end}}{{if .Error}}<div class="error-text">{{.Error}}</div>{{end}}</td>{{range .Cells}}<td><span class="badge {{.Class}}">{{.Verdict}}</span><span class="score">{{.Score}}</span></td>{{end}}</tr>
          {{end}}
        </tbody>
      </table>
    </div>
    <p class="note">Comparison reports have no thumbnails. Run a single-policy scan for annotated previews.</p>
  </section>
</main>
<footer>Generated by NSFW Sherlock {{.Version}}. Analysis ran locally; no image left this machine.</footer>
</body>
</html>
`))
