package report

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"caldavtest/assets"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type WebUI struct {
	addr        string
	srv         *http.Server
	handler     http.Handler
	results     *harness.Results
	featsMu     sync.RWMutex
	feats       *discovery.Features
	started     time.Time
	configMode  atomic.Bool
	runFinished atomic.Bool
	configCh    chan<- *config.Config
	cliCfg      *config.Config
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
	ui.featsMu.Lock()
	defer ui.featsMu.Unlock()
	ui.feats = feats
}

func (ui *WebUI) SetRunFinished() {
	ui.runFinished.Store(true)
}

func (ui *WebUI) features() *discovery.Features {
	ui.featsMu.RLock()
	defer ui.featsMu.RUnlock()
	return ui.feats
}

type configFormData struct {
	Error       string
	Server      string
	User        string
	Pass        string
	Netrc       string
	Auth        string
	Insecure    bool
	ReqTimeout  string
	User2       string
	Pass2       string
	User3       string
	Pass3       string
	WellKnown   bool
	FilesHome   string
	Parallel    string
	Timeout     string
	CaseTimeout string
	Seed        string
	Report      string
	Out         string
	LogFile     string
	Only        string
	Except      string
}

func (ui *WebUI) defaultFormData() configFormData {
	d := configFormData{
		Auth:        "auto",
		ReqTimeout:  "30s",
		WellKnown:   true,
		Parallel:    "1",
		Timeout:     "30m",
		CaseTimeout: "5m",
		Seed:        "0",
		Report:      "console",
	}
	if ui.cliCfg != nil {
		d.Server = ui.cliCfg.Client.Server
		d.User = ui.cliCfg.Client.User
		d.Pass = ui.cliCfg.Client.Password
		d.Netrc = ui.cliCfg.Client.Netrc
		d.Auth = ui.cliCfg.Client.Auth
		if d.Auth == "" {
			d.Auth = "auto"
		}
		d.Insecure = ui.cliCfg.Client.Insecure
		d.ReqTimeout = ui.cliCfg.Client.Timeout.String()
		d.User2 = ui.cliCfg.Client.User2
		d.Pass2 = ui.cliCfg.Client.Password2
		d.User3 = ui.cliCfg.Client.User3
		d.Pass3 = ui.cliCfg.Client.Password3
		d.WellKnown = ui.cliCfg.Discovery.WellKnown
		d.FilesHome = ui.cliCfg.Discovery.FilesHome
		d.Parallel = strconv.Itoa(ui.cliCfg.Parallel)
		d.Timeout = ui.cliCfg.Timeout.String()
		d.CaseTimeout = ui.cliCfg.CaseTimeout.String()
		d.Seed = strconv.FormatInt(ui.cliCfg.Seed, 10)
		d.Report = ui.cliCfg.Report
		d.Out = ui.cliCfg.Out
		d.LogFile = ui.cliCfg.LogFile
		d.Only = ui.cliCfg.Only
		d.Except = ui.cliCfg.Except
	}
	return d
}

func configFormFromValues(values map[string][]string) configFormData {
	get := func(key string) string {
		if len(values[key]) == 0 {
			return ""
		}
		return values[key][0]
	}
	_, insecure := values["insecure"]
	_, wellKnown := values["well-known"]
	return configFormData{
		Server:      get("server"),
		User:        get("user"),
		Pass:        get("pass"),
		Netrc:       get("netrc"),
		Auth:        get("auth"),
		Insecure:    insecure,
		ReqTimeout:  get("req-timeout"),
		User2:       get("user2"),
		Pass2:       get("pass2"),
		User3:       get("user3"),
		Pass3:       get("pass3"),
		WellKnown:   wellKnown,
		FilesHome:   get("files-home"),
		Parallel:    get("parallel"),
		Timeout:     get("timeout"),
		CaseTimeout: get("case-timeout"),
		Seed:        get("seed"),
		Report:      get("report"),
		Out:         get("out"),
		LogFile:     get("log-file"),
		Only:        get("only"),
		Except:      get("except"),
	}
}

func (d configFormData) args() []string {
	args := []string{
		"-server", d.Server,
		"-user", d.User,
		"-pass", d.Pass,
		"-pass-stdin=false",
		"-netrc", d.Netrc,
		"-auth", d.Auth,
		"-insecure=" + strconv.FormatBool(d.Insecure),
		"-user2", d.User2,
		"-pass2", d.Pass2,
		"-user3", d.User3,
		"-pass3", d.Pass3,
		"-well-known=" + strconv.FormatBool(d.WellKnown),
		"-files-home", d.FilesHome,
		"-report", d.Report,
		"-out", d.Out,
		"-log-file", d.LogFile,
		"-only", d.Only,
		"-except", d.Except,
	}
	for _, option := range []struct {
		name  string
		value string
	}{
		{name: "req-timeout", value: d.ReqTimeout},
		{name: "parallel", value: d.Parallel},
		{name: "timeout", value: d.Timeout},
		{name: "case-timeout", value: d.CaseTimeout},
		{name: "seed", value: d.Seed},
	} {
		if option.value != "" {
			args = append(args, "-"+option.name, option.value)
		}
	}
	return args
}

func (ui *WebUI) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if ui.configMode.Load() {
		configTemplate.Execute(w, ui.defaultFormData())
		return
	}
	feats := ui.features()
	indexTemplate.Execute(w, map[string]any{
		"Results":        ui.results.Snapshot(),
		"Features":       FormatFeatures(feats),
		"FeatureDetails": formatFeatureDetails(feats),
		"Progress":       ui.progress(),
		"CleanupErrors":  ui.results.CleanupErrors(),
		"Finished":       ui.runFinished.Load(),
	})
}

func (ui *WebUI) renderConfigError(w http.ResponseWriter, data configFormData, err error) {
	data.Error = err.Error()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	configTemplate.Execute(w, data)
}

func (ui *WebUI) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		ui.renderConfigError(w, ui.defaultFormData(), fmt.Errorf("bad form: %w", err))
		return
	}
	data := configFormFromValues(r.PostForm)
	cfg, err := config.LoadWithOutput(data.args(), io.Discard)
	if err != nil {
		ui.renderConfigError(w, data, err)
		return
	}
	if cfg.Client.Auth == "" {
		cfg.Client.Auth = "auto"
	}
	if cfg.Report == "" {
		cfg.Report = "console"
	}
	cfg.WebUI = true
	cfg.WebUIAddr = ui.addr

	if ui.configCh != nil {
		ui.configCh <- cfg
	}
	ui.configMode.Store(false)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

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
	w.Header().Set("Cache-Control", "no-store")
	feats := ui.features()
	payload := map[string]any{
		"results":      toResultJSON(ui.results.Snapshot()),
		"features":     feats,
		"featuresText": FormatFeatures(feats),
		"progress":     ui.progress(),
		"finished":     ui.runFinished.Load(),
		"time":         time.Now().UTC(),
	}
	if cleanupErrors := ui.results.CleanupErrors(); len(cleanupErrors) != 0 {
		payload["cleanupErrors"] = cleanupErrors
	}
	json.NewEncoder(w).Encode(payload)
}

func formatFeatureDetails(f *discovery.Features) string {
	if f == nil {
		return "discovery pending"
	}
	details, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return "feature details unavailable"
	}
	return string(details)
}

func FormatFeatures(f *discovery.Features) string {
	if f == nil {
		return "discovery pending"
	}
	return fmt.Sprintf("calendar=%v addressbook=%v acl=%v sync=%v scheduling=%v",
		f.HasCalendar, f.HasAddressbook, f.HasACL, f.HasSync, f.ScheduleInboxURL != "")
}
