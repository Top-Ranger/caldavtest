package report

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"time"

	"caldavtest/assets"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type WebUI struct {
	addr    string
	srv     *http.Server
	handler http.Handler
	results *harness.Results
	feats   *discovery.Features
	started time.Time
}

type Progress struct {
	Total   int
	Done    int
	Percent int
	Pass    int
	Fail    int
	Skip    int
	Error   int
	PassPct float64
	FailPct float64
	SkipPct float64
	ErrPct  float64
	Elapsed string
}

func NewWebUI(addr string, results *harness.Results, feats *discovery.Features) *WebUI {
	ui := &WebUI{addr: addr, results: results, feats: feats, started: time.Now()}
	mux := http.NewServeMux()
	mux.HandleFunc("/", ui.handleIndex)
	mux.HandleFunc("/results.json", ui.handleJSON)
	mux.HandleFunc("/logo.svg", ui.handleLogo)
	ui.srv = &http.Server{
		Addr:    addr,
		Handler: mux,
	}
	ui.handler = mux
	return ui
}

func (ui *WebUI) Handler() http.Handler {
	return ui.handler
}

func (ui *WebUI) Start() error {
	ln, err := net.Listen("tcp", ui.addr)
	if err != nil {
		return err
	}
	go func() {
		ui.srv.Serve(ln)
	}()
	return nil
}

func (ui *WebUI) Shutdown(ctx context.Context) error {
	return ui.srv.Shutdown(ctx)
}

func (ui *WebUI) URL() string {
	return "http://" + ui.addr + "/"
}

var indexTemplate = template.Must(template.New("index").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta http-equiv="refresh" content="2">
<title>caldavtest</title>
<style>
body{font-family:sans-serif;margin:2em}
table{border-collapse:collapse}
td,th{border:1px solid #ccc;padding:2px 8px}
.PASS{color:green}.FAIL{color:red}.SKIP{color:#888}.ERROR{color:orange}
.attribution{color:#555;font-size:0.85em}
.bar{width:100%;height:24px;background:#eee;border:1px solid #ccc;margin:8px 0}
.seg{height:100%;float:left}
.seg.pass{background:#4caf7d}.seg.fail{background:#e05555}.seg.skip{background:#aaa}.seg.error{background:#f0a030}
.bartext{font-family:monospace;font-size:0.9em;margin-bottom:1em}
</style></head><body>
<img src="/logo.svg" alt="caldavtest logo" width="120">
<p class="attribution">The logo is derived from the Go gopher, originally designed by <a href="https://reneefrench.blogspot.com/">Renée French</a> and licensed under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</p>
<h1>caldavtest results</h1>
<div class="bar"><div class="seg pass" style="width:{{.Progress.PassPct}}%"></div><div class="seg fail" style="width:{{.Progress.FailPct}}%"></div><div class="seg error" style="width:{{.Progress.ErrPct}}%"></div><div class="seg skip" style="width:{{.Progress.SkipPct}}%"></div></div>
<div class="bartext">{{.Progress.Percent}}% — {{.Progress.Done}}/{{.Progress.Total}} tests · {{.Progress.Pass}} passed, {{.Progress.Fail}} failed, {{.Progress.Skip}} skipped, {{.Progress.Error}} errors · elapsed {{.Progress.Elapsed}}</div>
<p>features: <code>{{.Features}}</code></p>
<table><tr><th>Status</th><th>Group</th><th>Case</th><th>Detail</th><th>Duration</th></tr>
{{range .Results}}<tr><td class="{{.Status}}">{{.Status}}</td><td>{{.Case.Group}}</td><td>{{.Case.ID}}</td><td>{{.Detail}}</td><td>{{.Duration}}</td></tr>
{{end}}</table>
<p><a href="/results.json">results.json</a></p>
</body></html>`))

func (ui *WebUI) progress() Progress {
	items := ui.results.Snapshot()
	total := ui.results.Total()
	p := Progress{Total: total, Done: len(items), Elapsed: time.Since(ui.started).Round(time.Second).String()}
	for _, it := range items {
		switch it.Status {
		case harness.StatusPass:
			p.Pass++
		case harness.StatusFail:
			p.Fail++
		case harness.StatusSkip:
			p.Skip++
		case harness.StatusError:
			p.Error++
		}
	}
	if total > 0 {
		p.Percent = p.Done * 100 / total
		p.PassPct = float64(p.Pass) * 100 / float64(total)
		p.FailPct = float64(p.Fail) * 100 / float64(total)
		p.SkipPct = float64(p.Skip) * 100 / float64(total)
		p.ErrPct = float64(p.Error) * 100 / float64(total)
	}
	return p
}

func (ui *WebUI) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	indexTemplate.Execute(w, map[string]any{
		"Results":  ui.results.Snapshot(),
		"Features": ui.feats,
		"Progress": ui.progress(),
	})
}

func (ui *WebUI) handleLogo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(assets.Logo())
}

type resultJSON struct {
	ID       string `json:"id"`
	Group    string `json:"group"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Duration string `json:"duration"`
}

func toResultJSON(items []harness.Result) []resultJSON {
	out := make([]resultJSON, 0, len(items))
	for _, it := range items {
		kind := "P"
		if it.Case.Kind == harness.Negative {
			kind = "N"
		}
		out = append(out, resultJSON{
			ID:       it.Case.ID,
			Group:    it.Case.Group,
			Kind:     kind,
			Status:   string(it.Status),
			Detail:   it.Detail,
			Duration: it.Duration.Round(time.Millisecond).String(),
		})
	}
	return out
}

func (ui *WebUI) handleJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"results":  toResultJSON(ui.results.Snapshot()),
		"features": ui.feats,
		"progress": ui.progress(),
		"time":     time.Now().UTC(),
	})
}

func FormatFeatures(f *discovery.Features) string {
	return fmt.Sprintf("calendar=%v addressbook=%v acl=%v sync=%v scheduling=%v",
		f.HasCalendar, f.HasAddressbook, f.HasACL, f.HasSync, f.ScheduleInboxURL != "")
}
