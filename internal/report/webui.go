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
	results *harness.Results
	feats   *discovery.Features
}

func NewWebUI(addr string, results *harness.Results, feats *discovery.Features) *WebUI {
	ui := &WebUI{addr: addr, results: results, feats: feats}
	mux := http.NewServeMux()
	mux.HandleFunc("/", ui.handleIndex)
	mux.HandleFunc("/results.json", ui.handleJSON)
	mux.HandleFunc("/logo.svg", ui.handleLogo)
	ui.srv = &http.Server{
		Addr:    addr,
		Handler: mux,
	}
	return ui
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
</style></head><body>
<img src="/logo.svg" alt="caldavtest logo" width="120">
<p class="attribution">The logo is derived from the Go gopher, originally designed by <a href="https://reneefrench.blogspot.com/">Renée French</a> and licensed under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</p>
<h1>caldavtest results</h1>
<p>features: <code>{{.Features}}</code></p>
<table><tr><th>Status</th><th>Group</th><th>Case</th><th>Detail</th><th>Duration</th></tr>
{{range .Results}}<tr><td class="{{.Status}}">{{.Status}}</td><td>{{.Case.Group}}</td><td>{{.Case.ID}}</td><td>{{.Detail}}</td><td>{{.Duration}}</td></tr>
{{end}}</table>
<p><a href="/results.json">results.json</a></p>
</body></html>`))

func (ui *WebUI) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	indexTemplate.Execute(w, map[string]any{
		"Results":  ui.results.Snapshot(),
		"Features": ui.feats,
	})
}

func (ui *WebUI) handleLogo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(assets.Logo())
}

func (ui *WebUI) handleJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"results":  ui.results.Snapshot(),
		"features": ui.feats,
		"time":     time.Now().UTC(),
	})
}

func FormatFeatures(f *discovery.Features) string {
	return fmt.Sprintf("calendar=%v addressbook=%v acl=%v sync=%v scheduling=%v",
		f.HasCalendar, f.HasAddressbook, f.HasACL, f.HasSync, f.ScheduleInboxURL != "")
}
