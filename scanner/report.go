package scanner

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"

	"nsfw_sherlock/engine"
)

const (
	verdictError   = "error"
	verdictUnknown = "unknown"
	failOff        = "off"
	failExplicit   = "explicit"
	failSuggestive = "suggestive"
	failError      = "error"
)

type reportView struct {
	Roots        string
	Generated    string
	Profile      string
	Policy       string
	Duration     string
	Version      string
	Summary      Summary
	Flagged      []itemView
	Rows         []itemView
	HasThumbnail bool
	HasFlagged   bool
}

type itemView struct {
	Path         string
	Verdict      string
	VerdictClass string
	VerdictLabel string
	Score        string
	Labels       string
	Regions      int
	Elapsed      string
	Error        string
	Reasons      []string
	Thumbnail    string
}

// WriteHTML renders a self-contained report. Thumbnails are embedded as data
// URLs; the document uses no scripts and no external assets.
func WriteHTML(w io.Writer, report Report) error {
	if report.Comparison != nil {
		return writeComparisonHTML(w, report)
	}
	view := newReportView(report)
	if err := reportTemplate.Execute(w, view); err != nil {
		return fmt.Errorf("scan: render report: %w", err)
	}
	return nil
}

// WriteJSONL writes one JSON object per item in report order.
func WriteJSONL(w io.Writer, items []Item) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	for _, item := range items {
		if err := encoder.Encode(item); err != nil {
			return fmt.Errorf("scan: write jsonl: %w", err)
		}
	}
	return nil
}

func newReportView(report Report) reportView {
	view := reportView{
		Roots:     strings.Join(report.Roots, ", "),
		Generated: report.GeneratedAt.Format("2006-01-02 15:04"),
		Profile:   report.Profile,
		Policy:    report.Policy,
		Duration:  (time.Duration(report.DurationMs) * time.Millisecond).Round(time.Millisecond).String(),
		Version:   report.Version,
		Summary:   report.Summary,
		Rows:      make([]itemView, 0, len(report.Items)),
	}
	if view.Profile == "" {
		view.Profile = defaultProfileName
	}
	if view.Policy == "" {
		view.Policy = "balanced"
	}
	for _, item := range report.Items {
		row := newItemView(item)
		view.Rows = append(view.Rows, row)
		if row.Thumbnail != "" {
			view.HasThumbnail = true
		}
		if item.Error != "" || item.Verdict == engine.VerdictSuggestive || item.Verdict == engine.VerdictExplicit {
			view.Flagged = append(view.Flagged, row)
		}
	}
	view.HasFlagged = len(view.Flagged) > 0
	return view
}

func newItemView(item Item) itemView {
	view := itemView{
		Path:    item.Path,
		Verdict: item.Verdict,
		Score:   fmt.Sprintf("%.2f", item.Score),
		Labels:  labelSummary(item.Labels),
		Regions: len(item.Detections),
		Elapsed: fmt.Sprintf("%d ms", item.ElapsedMs),
		Error:   item.Error,
	}
	view.VerdictLabel, view.VerdictClass = verdictText(item)
	for _, reason := range item.Reasons {
		view.Reasons = append(view.Reasons, fmt.Sprintf(
			"%s %s %.2f is at or above %.2f (%s)",
			reason.Rule,
			reason.Label,
			reason.Score,
			reason.Threshold,
			reason.Verdict,
		))
	}
	if len(item.Thumbnail) > 0 {
		view.Thumbnail = base64.StdEncoding.EncodeToString(item.Thumbnail)
	}
	return view
}

func verdictText(item Item) (string, string) {
	if item.Error != "" {
		return verdictError, verdictError
	}
	switch item.Verdict {
	case engine.VerdictExplicit:
		return engine.VerdictExplicit, engine.VerdictExplicit
	case engine.VerdictSuggestive:
		return engine.VerdictSuggestive, engine.VerdictSuggestive
	case engine.VerdictSFW:
		return engine.VerdictSFW, engine.VerdictSFW
	default:
		return verdictUnknown, verdictUnknown
	}
}

func labelSummary(labels engine.Labels) string {
	parts := make([]string, 0, 3)
	for _, entry := range []struct {
		name  string
		score float32
	}{
		{"porn", labels.Porn},
		{"hentai", labels.Hentai},
		{"sexy", labels.Sexy},
	} {
		if entry.score >= 0.01 {
			parts = append(parts, fmt.Sprintf("%s %.2f", entry.name, entry.score))
		}
	}
	if len(parts) == 0 {
		return "neutral"
	}
	return strings.Join(parts, " · ")
}

var reportTemplate = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>NSFW Sherlock scan report</title>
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
  :root {
    --bg: #0d1117;
    --panel: #161b22;
    --text: #e6edf3;
    --muted: #9aa4b2;
    --border: #30363d;
    --ok: #3fb950;
    --warn: #d29922;
    --bad: #f85149;
    --chip: #21262d;
  }
}
* { box-sizing: border-box; }
body {
  margin: 0;
  padding: 2.25rem 1.5rem 3rem;
  background: var(--bg);
  color: var(--text);
  font-family: system-ui, -apple-system, "Segoe UI", sans-serif;
  line-height: 1.55;
}
header, main, footer { max-width: 1180px; margin: 0 auto; }
header { margin-bottom: 2rem; }
.eyebrow { margin: 0; color: var(--muted); font-size: 0.8rem; letter-spacing: 0.12em; text-transform: uppercase; }
h1 { margin: 0.2rem 0 0.4rem; font-size: 2rem; letter-spacing: -0.02em; }
h2 { margin: 0 0 0.9rem; font-size: 1.25rem; }
.meta { margin: 0; color: var(--muted); }
.cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr)); gap: 0.75rem; margin-bottom: 2rem; }
.card { padding: 0.9rem 1rem; background: var(--panel); border: 1px solid var(--border); border-radius: 10px; }
.card .label { color: var(--muted); font-size: 0.78rem; text-transform: uppercase; letter-spacing: 0.08em; }
.card .value { font-size: 1.7rem; font-weight: 650; }
.card.explicit .value { color: var(--bad); }
.card.suggestive .value { color: var(--warn); }
.card.sfw .value { color: var(--ok); }
section { margin-bottom: 2.25rem; }
.flagged { display: grid; grid-template-columns: repeat(auto-fill, minmax(20rem, 1fr)); gap: 1rem; }
.flag { background: var(--panel); border: 1px solid var(--border); border-radius: 12px; overflow: hidden; }
.flag img { display: block; width: 100%; height: auto; background: var(--chip); }
.flag-body { padding: 0.85rem 1rem 1rem; }
.path { margin: 0 0 0.35rem; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.82rem; overflow-wrap: anywhere; }
.badge { display: inline-block; padding: 0.1rem 0.5rem; border-radius: 999px; font-size: 0.75rem; font-weight: 650; text-transform: uppercase; letter-spacing: 0.05em; }
.badge.explicit { color: var(--bad); background: color-mix(in srgb, var(--bad) 14%, transparent); }
.badge.suggestive { color: var(--warn); background: color-mix(in srgb, var(--warn) 16%, transparent); }
.badge.sfw { color: var(--ok); background: color-mix(in srgb, var(--ok) 14%, transparent); }
.badge.error, .badge.unknown { color: var(--muted); background: var(--chip); }
.flag ul { margin: 0.5rem 0 0; padding-left: 1.1rem; color: var(--muted); font-size: 0.85rem; }
.empty { padding: 1.25rem; background: var(--panel); border: 1px solid var(--border); border-radius: 10px; color: var(--muted); }
.table-wrap { overflow-x: auto; background: var(--panel); border: 1px solid var(--border); border-radius: 10px; }
table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
th, td { padding: 0.55rem 0.8rem; text-align: left; border-bottom: 1px solid var(--border); vertical-align: top; }
th { color: var(--muted); font-size: 0.75rem; text-transform: uppercase; letter-spacing: 0.06em; }
tbody tr:last-child td { border-bottom: 0; }
td.path-cell { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.8rem; overflow-wrap: anywhere; }
.error-text { color: var(--bad); }
.note { margin: 0.75rem 0 0; color: var(--muted); font-size: 0.85rem; }
footer { margin-top: 2.5rem; color: var(--muted); font-size: 0.82rem; }
</style>
</head>
<body>
<header>
  <p class="eyebrow">NSFW Sherlock</p>
  <h1>Scan report</h1>
  <p class="meta">{{.Roots}} &middot; {{.Generated}} &middot; profile {{.Profile}} &middot; policy {{.Policy}} &middot; {{.Duration}}</p>
</header>
<main>
  <section class="cards" aria-label="Summary">
    <div class="card"><div class="label">Files</div><div class="value">{{.Summary.Total}}</div></div>
    <div class="card sfw"><div class="label">Safe</div><div class="value">{{.Summary.SFW}}</div></div>
    <div class="card suggestive"><div class="label">Suggestive</div><div class="value">{{.Summary.Suggestive}}</div></div>
    <div class="card explicit"><div class="label">Explicit</div><div class="value">{{.Summary.Explicit}}</div></div>
    <div class="card"><div class="label">Errors</div><div class="value">{{.Summary.Errors}}</div></div>
  </section>
  <section>
    <h2>Needs review</h2>
    {{if .HasFlagged}}
    <div class="flagged">
      {{range .Flagged}}
      <article class="flag">
        {{if .Thumbnail}}<img src="data:image/jpeg;base64,{{.Thumbnail}}" alt="Annotated preview of {{.Path}}" loading="lazy">{{end}}
        <div class="flag-body">
          <p class="path">{{.Path}}</p>
          <span class="badge {{.VerdictClass}}">{{.VerdictLabel}}</span>
          {{if not .Error}}<span class="meta">score {{.Score}} &middot; {{.Regions}} regions &middot; {{.Elapsed}}</span>{{end}}
          {{if .Error}}<p class="error-text">{{.Error}}</p>{{end}}
          {{if .Reasons}}<ul>{{range .Reasons}}<li>{{.}}</li>{{end}}</ul>{{end}}
        </div>
      </article>
      {{end}}
    </div>
    {{else}}
    <p class="empty">No images need review.</p>
    {{end}}
    {{if .HasThumbnail}}<p class="note">This report embeds images that the model flagged. Store and share it accordingly.</p>{{end}}
  </section>
  <section>
    <h2>All files</h2>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>File</th><th>Verdict</th><th>NSFW</th><th>Labels</th><th>Regions</th><th>Time</th></tr>
        </thead>
        <tbody>
          {{range .Rows}}
          <tr>
            <td class="path-cell">{{.Path}}</td>
            <td><span class="badge {{.VerdictClass}}">{{.VerdictLabel}}</span>{{if .Error}}<div class="error-text">{{.Error}}</div>{{end}}</td>
            <td>{{.Score}}</td>
            <td>{{.Labels}}</td>
            <td>{{.Regions}}</td>
            <td>{{.Elapsed}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
    </div>
  </section>
</main>
<footer>Generated by NSFW Sherlock {{.Version}}. Analysis ran locally; no image left this machine.</footer>
</body>
</html>
`))
