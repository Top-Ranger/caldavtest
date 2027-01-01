package report

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"caldavtest/assets"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type WebUI struct {
	addr       string
	srv        *http.Server
	handler    http.Handler
	results    *harness.Results
	feats      *discovery.Features
	started    time.Time
	configMode atomic.Bool
	configCh   chan<- *config.Config
	cliCfg     *config.Config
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
	return NewWebUIWithConfig(addr, results, feats, nil, nil)
}

func NewWebUIWithConfig(addr string, results *harness.Results, feats *discovery.Features, cliCfg *config.Config, configCh chan<- *config.Config) *WebUI {
	ui := &WebUI{addr: addr, results: results, feats: feats, started: time.Now(), cliCfg: cliCfg, configCh: configCh}
	if configCh != nil {
		ui.configMode.Store(true)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", ui.handleIndex)
	mux.HandleFunc("/config", ui.handleConfig)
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

func (ui *WebUI) ConfigMode() bool {
	return ui.configMode.Load()
}

func (ui *WebUI) SetResultsMode() {
	ui.configMode.Store(false)
}

func (ui *WebUI) SetFeatures(feats *discovery.Features) {
	ui.feats = feats
}

var configTemplate = template.Must(template.New("config").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8">
<title>caldavtest — configuration</title>
<style>
body{font-family:sans-serif;margin:2em;max-width:640px}
label{display:block;margin-top:0.8em;font-weight:bold}
input,select{width:100%;padding:4px;margin-top:2px;box-sizing:border-box}
input[type=checkbox]{width:auto}
button{margin-top:1.2em;padding:8px 24px;font-size:1em}
.attribution{color:#555;font-size:0.85em}
h1{font-size:1.4em}
</style></head><body>
<img src="/logo.svg" alt="caldavtest logo" width="120">
<p class="attribution">The logo is derived from the Go gopher, originally designed by <a href="https://reneefrench.blogspot.com/">Renée French</a> and licensed under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</p>
<h1>caldavtest — configure run</h1>
<form method="POST" action="/config">
<label>Server URL <input name="server" value="{{.Server}}" placeholder="https://dav.example.com" required></label>
<label>Username <input name="user" value="{{.User}}" required></label>
<label>Password <input name="pass" type="password" value="{{.Pass}}"></label>
<label>Auth scheme
<select name="auth">
<option value="auto"{{if eq .Auth "auto"}} selected{{end}}>auto</option>
<option value="basic"{{if eq .Auth "basic"}} selected{{end}}>basic</option>
<option value="digest"{{if eq .Auth "digest"}} selected{{end}}>digest</option>
</select></label>
<label><input type="checkbox" name="insecure" value="1"{{if .Insecure}} checked{{end}}> Skip TLS verification (insecure)</label>
<label>Per-request timeout <input name="req-timeout" value="{{.ReqTimeout}}" placeholder="30s"></label>
<label>Second username (optional) <input name="user2" value="{{.User2}}"></label>
<label>Second password (optional) <input name="pass2" type="password" value="{{.Pass2}}"></label>
<label><input type="checkbox" name="well-known" value="1"{{if .WellKnown}} checked{{end}}> Probe /.well-known endpoints</label>
<label>Parallel <input name="parallel" type="number" value="{{.Parallel}}" min="1"></label>
<label>Global timeout <input name="timeout" value="{{.Timeout}}" placeholder="30m"></label>
<label>Per-case timeout (0 disables) <input name="case-timeout" value="{{.CaseTimeout}}" placeholder="5m"></label>
<label>Seed (0 = random) <input name="seed" type="number" value="{{.Seed}}"></label>
<label>Report format
<select name="report">
<option value="console"{{if eq .Report "console"}} selected{{end}}>console</option>
<option value="junit"{{if eq .Report "junit"}} selected{{end}}>junit</option>
<option value="json"{{if eq .Report "json"}} selected{{end}}>json</option>
</select></label>
<label>Report output file <input name="out" value="{{.Out}}"></label>
<label>Log file <input name="log-file" value="{{.LogFile}}"></label>
<button type="submit">Start tests</button>
</form>
</body></html>`))

type configFormData struct {
	Server      string
	User        string
	Pass        string
	Auth        string
	Insecure    bool
	ReqTimeout  string
	User2       string
	Pass2       string
	WellKnown   bool
	Parallel    int
	Timeout     string
	CaseTimeout string
	Seed        int64
	Report      string
	Out         string
	LogFile     string
}

func (ui *WebUI) defaultFormData() configFormData {
	d := configFormData{
		Auth:        "auto",
		ReqTimeout:  "30s",
		WellKnown:   true,
		Parallel:    1,
		Timeout:     "30m",
		CaseTimeout: "5m",
		Report:      "console",
	}
	if ui.cliCfg != nil {
		d.Server = ui.cliCfg.Client.Server
		d.User = ui.cliCfg.Client.User
		d.Pass = ui.cliCfg.Client.Password
		d.Auth = ui.cliCfg.Client.Auth
		if d.Auth == "" {
			d.Auth = "auto"
		}
		d.Insecure = ui.cliCfg.Client.Insecure
		d.ReqTimeout = ui.cliCfg.Client.Timeout.String()
		d.User2 = ui.cliCfg.Client.User2
		d.Pass2 = ui.cliCfg.Client.Password2
		d.WellKnown = ui.cliCfg.Discovery.WellKnown
		d.Parallel = ui.cliCfg.Parallel
		d.Timeout = ui.cliCfg.Timeout.String()
		d.CaseTimeout = ui.cliCfg.CaseTimeout.String()
		d.Seed = ui.cliCfg.Seed
		d.Report = ui.cliCfg.Report
		d.Out = ui.cliCfg.Out
		d.LogFile = ui.cliCfg.LogFile
	}
	return d
}

func (ui *WebUI) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if ui.configMode.Load() {
		configTemplate.Execute(w, ui.defaultFormData())
		return
	}
	indexTemplate.Execute(w, map[string]any{
		"Results":  ui.results.Snapshot(),
		"Features": ui.feats,
		"Progress": ui.progress(),
	})
}

func (ui *WebUI) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form: "+err.Error(), http.StatusBadRequest)
		return
	}
	f := r.PostForm
	get := func(key string) string { return f.Get(key) }

	cfg := &config.Config{}
	cfg.Client.Server = get("server")
	cfg.Client.User = get("user")
	cfg.Client.Password = get("pass")
	cfg.Client.Auth = get("auth")
	if cfg.Client.Auth == "" {
		cfg.Client.Auth = "auto"
	}
	cfg.Client.Insecure = f.Has("insecure")
	cfg.Client.User2 = get("user2")
	cfg.Client.Password2 = get("pass2")

	if v := get("req-timeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			http.Error(w, "invalid -req-timeout: "+err.Error(), http.StatusBadRequest)
			return
		}
		cfg.Client.Timeout = d
	} else {
		cfg.Client.Timeout = 30 * time.Second
	}

	cfg.Discovery.WellKnown = f.Has("well-known")

	if v := get("parallel"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			http.Error(w, "invalid -parallel (must be >= 1)", http.StatusBadRequest)
			return
		}
		cfg.Parallel = n
	} else {
		cfg.Parallel = 1
	}

	if v := get("timeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			http.Error(w, "invalid -timeout: "+err.Error(), http.StatusBadRequest)
			return
		}
		cfg.Timeout = d
	} else {
		cfg.Timeout = 30 * time.Minute
	}

	if v := get("case-timeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			http.Error(w, "invalid -case-timeout (must be >= 0): "+v, http.StatusBadRequest)
			return
		}
		cfg.CaseTimeout = d
	} else {
		cfg.CaseTimeout = 5 * time.Minute
	}

	if v := get("seed"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.Error(w, "invalid -seed: "+err.Error(), http.StatusBadRequest)
			return
		}
		cfg.Seed = n
	}

	cfg.Report = get("report")
	if cfg.Report == "" {
		cfg.Report = "console"
	}
	cfg.Out = get("out")
	cfg.LogFile = get("log-file")

	if cfg.Client.Server == "" {
		http.Error(w, "server is required", http.StatusBadRequest)
		return
	}
	if cfg.Client.User == "" {
		http.Error(w, "username is required", http.StatusBadRequest)
		return
	}

	cfg.WebUI = true
	cfg.WebUIAddr = ui.addr

	if ui.configCh != nil {
		ui.configCh <- cfg
	}
	ui.configMode.Store(false)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="2"><title>caldavtest</title></head><body><p>Configuration submitted. Run starting… <a href="/">view results</a></p></body></html>`)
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
	payload := map[string]any{
		"results":  toResultJSON(ui.results.Snapshot()),
		"features": ui.feats,
		"progress": ui.progress(),
		"time":     time.Now().UTC(),
	}
	if cleanupErrors := ui.results.CleanupErrors(); len(cleanupErrors) != 0 {
		payload["cleanupErrors"] = cleanupErrors
	}
	json.NewEncoder(w).Encode(payload)
}

func FormatFeatures(f *discovery.Features) string {
	return fmt.Sprintf("calendar=%v addressbook=%v acl=%v sync=%v scheduling=%v",
		f.HasCalendar, f.HasAddressbook, f.HasACL, f.HasSync, f.ScheduleInboxURL != "")
}
