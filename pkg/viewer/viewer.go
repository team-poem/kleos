// Package viewer serves the local web UI (spec 6-4): session list, timeline,
// and commit reverse-lookup deep links. html/template provides contextual
// escaping — session titles and conversation text are user-controlled.
package viewer

import (
	"errors"
	"html/template"
	"net/http"
	"sort"
	"strings"

	"github.com/team-poem/kleos/pkg/archive"
	"github.com/team-poem/kleos/pkg/join"
	"github.com/team-poem/kleos/pkg/prlink"
	"github.com/team-poem/kleos/pkg/timeline"
)

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html><html><head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><style>
  :root { --bg:#0a0e16; --panel:#11151f; --line:#232a38; --gold:#c9a24b;
          --text:#d8dde6; --soft:#8b95a7; --green:#5fbf77; --amber:#d9a74a; }
  * { box-sizing:border-box; margin:0; }
  body { background:var(--bg); color:var(--text); font:15px/1.65 -apple-system,'Segoe UI',sans-serif; }
  .wrap { max-width:1000px; margin:0 auto; padding:36px 20px 80px; }
  header { border-bottom:1px solid var(--line); padding-bottom:14px; margin-bottom:24px;
           display:flex; align-items:baseline; gap:14px; }
  header a { color:var(--gold); text-decoration:none; font-family:Didot,Georgia,serif;
             font-size:26px; letter-spacing:4px; }
  header span { color:var(--soft); font-size:12.5px; }
  header .src { margin-left:auto; font-family:Menlo,monospace; font-size:11.5px;
                border:1px solid var(--line); border-radius:99px; padding:2px 10px; }
  table { border-collapse:collapse; width:100%; font-size:13.5px; background:var(--panel);
          border:1px solid var(--line); border-radius:10px; overflow:hidden; }
  th, td { padding:9px 12px; text-align:left; border-bottom:1px solid var(--line); vertical-align:top; }
  th { color:var(--soft); font-size:11.5px; letter-spacing:1px; text-transform:uppercase; }
  tr:last-child td { border-bottom:none; }
  a { color:var(--text); } a:hover { color:var(--gold); }
  .mono { font-family:Menlo,monospace; font-size:12px; }
  .soft { color:var(--soft); }
  .pill { display:inline-block; padding:0 8px; border-radius:99px; font-size:11.5px; font-weight:700; }
  .pill.confirmed { background:#14351f; color:var(--green); }
  .pill.inferred { background:#3d3115; color:var(--amber); }
  .tl { list-style:none; padding:0; }
  .tl li { display:flex; gap:10px; padding:7px 10px; border-radius:8px; }
  .tl li.human { background:var(--panel); border:1px solid var(--line); margin:10px 0 4px; }
  .tl li.commit { color:var(--green); }
  .tl li.tool { color:var(--soft); font-size:13px; }
  .tl .t { color:var(--soft); font-family:Menlo,monospace; font-size:11.5px; padding-top:3px; white-space:nowrap; }
  .tl .m { width:14px; text-align:center; }
  .meta { display:flex; gap:18px; flex-wrap:wrap; margin:14px 0 22px; font-size:13px; color:var(--soft); }
  .meta b { color:var(--text); }
  .toggle { font-size:12.5px; color:var(--soft); margin-bottom:10px; display:inline-block; }
</style></head><body><div class="wrap">
<header><a href="/">KLEOS</a><span>deeds vanish; the record endures</span>
<span class="src">{{.Source}}</span></header>
{{.Body}}</div></body></html>`))

var listTmpl = template.Must(template.New("list").Parse(`
<table><thead><tr><th>session</th><th>repo</th><th>commits</th><th>prompts</th><th>time</th></tr></thead><tbody>
{{range .}}<tr>
  <td><a href="/s/{{.ID}}"><b>{{if .Row.Title}}{{.Row.Title}}{{else}}(untitled){{end}}</b></a><br>
      <span class="mono soft">{{.ShortID}}</span></td>
  <td class="mono">{{if .Row.Repo}}{{.Row.Repo}}{{else}}&mdash;{{end}}<br>
      <span class="soft">{{.Branches}}</span></td>
  <td><span class="pill confirmed">{{.Row.Commits}}</span>
      <span class="pill inferred">{{.Row.InferredCommits}}?</span></td>
  <td>{{.Row.HumanPrompts}}</td>
  <td class="soft mono">{{.From}}<br>&rarr; {{.To}}</td>
</tr>{{end}}</tbody></table>`))

var timelineTmpl = template.Must(template.New("timeline").Parse(`
<h2>{{if .Title}}{{.Title}}{{else}}(untitled){{end}}</h2>
<div class="meta">
  <span>repo <b class="mono">{{.Repo}}</b></span>
  <span>branches <b class="mono">{{.Branches}}</b></span>
  <span>tokens <b>{{.TokensIn}}k in / {{.TokensOut}}k out</b></span>
  <span>commits <b>{{.Confirmed}} + {{.Inferred}}?</b></span>
</div>
<a class="toggle" href="?tools={{if .IncludeTools}}0{{else}}1{{end}}">{{if .IncludeTools}}hide{{else}}show{{end}} tool calls</a>
<ul class="tl">
{{range .Entries}}<li class="{{.Kind}}"><span class="t">{{.HHMM}}</span><span class="m">{{.Mark}}</span>
  <div>{{if eq .Kind "commit"}}<a class="mono" href="/c/{{.Text}}">{{.ShortText}}</a>{{else}}{{.Text}}{{end}}</div>
</li>{{end}}</ul>`))

var commitTmpl = template.Must(template.New("commit").Parse(`
{{range .}}
<h2 class="mono">{{.ShortSha}} <span class="soft">{{.Repo}}</span></h2>
<p class="soft">this commit was produced by:</p>
<table><tbody>
{{range .Sessions}}<tr>
  <td><a href="/s/{{.ID}}"><b>{{if .Title}}{{.Title}}{{else}}{{.ID}}{{end}}</b></a><br>
      <span class="soft">prompts {{.Prompts}} &middot; {{.Date}}</span></td>
  <td><span class="pill {{.Grade}}">{{.Grade}}</span></td>
</tr>{{end}}
</tbody></table>
{{end}}`))

// Server renders one Source — your own archive (Local) or a team store
// (FromStore). The routes are identical either way, which is the point: a
// /c/<sha> link a teammate pastes into a PR resolves the same way for
// everyone.
var prTmpl = template.Must(template.New("pr").Parse(`
{{range .}}
<h2 class="mono">{{.Label}}{{if .URL}} <a class="soft" href="{{.URL}}">↗</a>{{end}}</h2>
<p class="soft">this pull request was produced by:</p>
<table><tbody>
{{range .Sessions}}<tr>
  <td><a href="/s/{{.ID}}"><b>{{if .Title}}{{.Title}}{{else}}{{.ID}}{{end}}</b></a><br>
      <span class="soft">prompts {{.Prompts}} &middot; {{.Date}}</span></td>
</tr>{{end}}
</tbody></table>
{{end}}`))

type Server struct {
	Source Source
}

func (s *Server) render(w http.ResponseWriter, status int, title string, body template.HTML) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pageTmpl.Execute(w, struct {
		Title  string
		Source string
		Body   template.HTML
	}{title, s.Source.Label(), body})
}

func exec(t *template.Template, data any) (template.HTML, error) {
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return "", err
	}
	return template.HTML(sb.String()), nil //nolint:gosec // built from escaping templates
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleList)
	mux.HandleFunc("GET /s/{id}", s.handleTimeline)
	mux.HandleFunc("GET /c/{sha}", s.handleCommit)
	// spec 6-4: the link that goes into a PR comment.
	mux.HandleFunc("GET /pr/{owner}/{repo}/{number}", s.handlePR)
	mux.HandleFunc("GET /pr/{number}", s.handlePR)
	return mux
}

func (s *Server) handlePR(w http.ResponseWriter, r *http.Request) {
	idx, err := s.Source.Index()
	if err != nil {
		s.render(w, http.StatusNotFound, "no index", template.HTML("<p>no index yet</p>"))
		return
	}
	ref := prlink.Ref{Number: r.PathValue("number")}
	if owner := r.PathValue("owner"); owner != "" {
		ref.Repo = "github.com/" + owner + "/" + r.PathValue("repo")
	}
	found := idx.FindPR(ref)
	if found.Kind != "pr" {
		s.render(w, http.StatusNotFound, "not found", template.HTML("<p>no indexed session links to this pull request</p>"))
		return
	}
	type session struct {
		ID, Title, Date string
		Prompts         int
	}
	type block struct {
		Label, URL string
		Sessions   []session
	}
	var blocks []block
	for _, key := range found.PRs {
		entry := idx.PRs[key]
		b := block{Label: key, URL: entry.URL}
		for _, id := range entry.Sessions {
			row := idx.Sessions[id]
			b.Sessions = append(b.Sessions, session{
				ID: id, Title: row.Title,
				Date: shorten(row.TimeRange[0], 10), Prompts: row.HumanPrompts,
			})
		}
		blocks = append(blocks, b)
	}
	body, err := exec(prTmpl, blocks)
	if err != nil {
		s.render(w, http.StatusInternalServerError, "error", template.HTML("<p>render error</p>"))
		return
	}
	s.render(w, http.StatusOK, "pull request "+ref.Number, body)
}

func (s *Server) handleList(w http.ResponseWriter, _ *http.Request) {
	idx, err := s.Source.Index()
	if err != nil {
		s.render(w, http.StatusNotFound, "no index", template.HTML("<p class=\"soft\">no sessions yet — run kleos index (or kleos sync, for a team store)</p>"))
		return
	}
	type row struct {
		ID, ShortID, Branches, From, To string
		Row                             archive.SessionRow
	}
	var rows []row
	for id, r := range idx.Sessions {
		rows = append(rows, row{
			ID: id, ShortID: shorten(id, 8), Row: r,
			Branches: strings.Join(r.Branches, ", "),
			From:     shorten(r.TimeRange[0], 16), To: shorten(r.TimeRange[1], 16),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Row.TimeRange[1] > rows[j].Row.TimeRange[1] })
	body, err := exec(listTmpl, rows)
	if err != nil {
		s.render(w, http.StatusInternalServerError, "error", template.HTML("<p>render error</p>"))
		return
	}
	s.render(w, http.StatusOK, "Kleos — sessions", body)
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := s.Source.Manifest(id)
	if err != nil {
		s.render(w, http.StatusNotFound, "not found", template.HTML("<p>unknown session</p>"))
		return
	}
	includeTools := r.URL.Query().Get("tools") == "1"
	events, err := s.Source.Events(id)
	if errors.Is(err, ErrUnavailable) {
		s.render(w, http.StatusNotFound, "unavailable", template.HTML("<p>this conversation is not available here — it lives on the machine that produced it, or has not been synced</p>"))
		return
	}
	if err != nil {
		s.render(w, http.StatusInternalServerError, "error", template.HTML("<p>could not read transcript</p>"))
		return
	}
	marks := map[string]string{"human": "●", "assistant": "○", "tool": "·", "commit": "✓"}
	type entry struct {
		Kind, HHMM, Mark, Text, ShortText string
	}
	var entries []entry
	for _, e := range timeline.Build(events, includeTools) {
		hhmm := "--:--"
		if len(e.Time) >= 16 {
			hhmm = e.Time[11:16]
		}
		entries = append(entries, entry{Kind: e.Kind, HHMM: hhmm, Mark: marks[e.Kind], Text: e.Text, ShortText: shorten(e.Text, 12)})
	}
	confirmed, inferred := 0, 0
	for _, c := range m.Commits {
		if join.IsConfirmed(c) {
			confirmed++
		} else {
			inferred++
		}
	}
	body, err := exec(timelineTmpl, map[string]any{
		"Title": m.Title, "Repo": m.Repo.CanonicalID,
		"Branches": strings.Join(m.Branches, ", "),
		"TokensIn": m.Usage.InputTokens / 1000, "TokensOut": m.Usage.OutputTokens / 1000,
		"Confirmed": confirmed, "Inferred": inferred,
		"IncludeTools": includeTools, "Entries": entries,
	})
	if err != nil {
		s.render(w, http.StatusInternalServerError, "error", template.HTML("<p>render error</p>"))
		return
	}
	s.render(w, http.StatusOK, m.Title, body)
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	idx, err := s.Source.Index()
	if err != nil {
		s.render(w, http.StatusNotFound, "no index", template.HTML("<p>no index yet</p>"))
		return
	}
	found := idx.Find(r.PathValue("sha"))
	if found.Kind != "commit" {
		s.render(w, http.StatusNotFound, "not found", template.HTML("<p>unknown commit</p>"))
		return
	}
	type session struct {
		ID, Title, Grade, Date string
		Prompts                int
	}
	type block struct {
		ShortSha, Repo string
		Sessions       []session
	}
	var blocks []block
	for _, sha := range found.Shas {
		entry := idx.Commits[sha]
		grade := "inferred"
		if entry.Confirmed {
			grade = "confirmed"
		}
		b := block{ShortSha: shorten(sha, 12), Repo: entry.Repo}
		for _, id := range entry.Sessions {
			row := idx.Sessions[id]
			b.Sessions = append(b.Sessions, session{
				ID: id, Title: row.Title, Grade: grade,
				Date: shorten(row.TimeRange[0], 10), Prompts: row.HumanPrompts,
			})
		}
		blocks = append(blocks, b)
	}
	body, err := exec(commitTmpl, blocks)
	if err != nil {
		s.render(w, http.StatusInternalServerError, "error", template.HTML("<p>render error</p>"))
		return
	}
	s.render(w, http.StatusOK, "commit "+r.PathValue("sha"), body)
}

func shorten(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
