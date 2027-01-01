package report

import "html/template"

const webUIStyles = `
:root{color-scheme:light;--ink:#17253a;--muted:#64748b;--paper:#f3f6fa;--card:#ffffff;--line:#dce5ee;--brand:#0f766e;--brand-dark:#115e59;--brand-soft:#e7f6f2;--pass:#18794e;--pass-soft:#e8f5ee;--fail:#c43d4b;--fail-soft:#fdecef;--skip:#64748b;--skip-soft:#eef2f6;--error:#b45309;--error-soft:#fff4df;--shadow:0 18px 50px rgba(30,55,90,.08)}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:radial-gradient(circle at 8% 0%,rgba(20,184,166,.10),transparent 28rem),radial-gradient(circle at 95% 12%,rgba(59,130,246,.08),transparent 25rem),var(--paper);color:var(--ink);font-family:ui-sans-serif,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;line-height:1.5}
a{color:var(--brand-dark);text-underline-offset:3px}
button,input,select{font:inherit}
code{font-family:ui-monospace,SFMono-Regular,Consolas,"Liberation Mono",monospace}
.shell{width:min(1080px,calc(100% - 32px));margin:0 auto;padding:28px 0 44px}
.masthead{display:flex;align-items:center;justify-content:space-between;gap:20px;margin-bottom:34px}
.brand{display:flex;align-items:center;gap:13px}
.brand img{width:54px;height:54px;padding:7px;background:rgba(255,255,255,.9);border:1px solid var(--line);border-radius:16px;box-shadow:0 8px 24px rgba(30,55,90,.08)}
.brand-name{font-size:1.25rem;font-weight:800;letter-spacing:-.035em}
.brand-tag{color:var(--muted);font-size:.78rem}
.loopback{display:inline-flex;align-items:center;gap:8px;padding:7px 11px;border:1px solid #cfe3dc;border-radius:999px;background:rgba(255,255,255,.72);color:var(--brand-dark);font-size:.74rem;font-weight:750;white-space:nowrap}
.loopback-dot{width:7px;height:7px;border-radius:50%;background:#10b981;box-shadow:0 0 0 4px rgba(16,185,129,.12)}
.hero{max-width:740px;margin-bottom:26px}
.eyebrow{margin-bottom:8px;color:var(--brand);font-size:.72rem;font-weight:800;letter-spacing:.14em;text-transform:uppercase}
h1{margin:0;font-size:clamp(2rem,5vw,3.25rem);line-height:1.08;letter-spacing:-.055em}
.hero p{max-width:660px;margin:14px 0 0;color:var(--muted);font-size:1rem}
.card{border:1px solid rgba(220,229,238,.95);border-radius:18px;background:rgba(255,255,255,.94);box-shadow:var(--shadow)}
form{display:grid;gap:16px}
.form-section{padding:24px}
.section-heading{display:flex;align-items:center;gap:12px;margin-bottom:20px}
.step{display:grid;place-items:center;flex:none;width:30px;height:30px;border-radius:9px;background:var(--brand-soft);color:var(--brand-dark);font-size:.78rem;font-weight:800}
h2{margin:0;font-size:1rem;letter-spacing:-.015em}
.section-heading p{margin:2px 0 0;color:var(--muted);font-size:.78rem}
.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
.grid-three{grid-template-columns:repeat(3,minmax(0,1fr))}
.field{display:flex;flex-direction:column;gap:7px;min-width:0}
.field.full{grid-column:1/-1}
.field>label,.field>span,legend{color:#34445a;font-size:.78rem;font-weight:750}
input,select{width:100%;min-height:44px;padding:10px 12px;border:1px solid #cfdbe7;border-radius:10px;outline:none;background:#fbfdff;color:var(--ink);transition:border-color .15s,box-shadow .15s,background .15s}
input::placeholder{color:#94a3b8}
input:hover,select:hover{border-color:#aebfd0}
input:focus,select:focus{border-color:var(--brand);background:#fff;box-shadow:0 0 0 3px rgba(15,118,110,.12)}
.hint{margin:0;color:var(--muted);font-size:.75rem;line-height:1.55}
.check{display:flex;align-items:flex-start;gap:10px;padding:12px 13px;border:1px solid var(--line);border-radius:11px;background:#fbfdff;cursor:pointer}
.check input{flex:none;width:18px;height:18px;min-height:18px;margin:2px 0 0;padding:0;accent-color:var(--brand)}
.check span{color:#34445a;font-size:.8rem;font-weight:700}
.check small{display:block;margin-top:2px;color:var(--muted);font-size:.73rem;font-weight:400}
.account-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
.account{min-width:0;margin:0;padding:16px;border:1px solid var(--line);border-radius:13px;background:#fbfdff}
.account legend{padding:0 7px;color:var(--brand-dark)}
.account .grid{grid-template-columns:1fr}
.alert{display:flex;flex-direction:column;gap:3px;margin-bottom:16px;padding:14px 16px;border:1px solid #f2c5cb;border-radius:12px;background:var(--fail-soft);color:#8f2633;font-size:.85rem}
.alert strong{font-size:.8rem;text-transform:uppercase;letter-spacing:.05em}
.actions{display:flex;align-items:center;justify-content:space-between;gap:20px;padding:20px 24px}
.actions .hint{max-width:560px}
button,.button{display:inline-flex;align-items:center;justify-content:center;min-height:44px;padding:11px 20px;border:0;border-radius:11px;text-decoration:none;font-weight:750;cursor:pointer;transition:transform .15s,box-shadow .15s,background .15s}
button{flex:none;background:linear-gradient(135deg,var(--brand),#0d9488);color:#fff;box-shadow:0 9px 22px rgba(15,118,110,.22)}
button:hover{transform:translateY(-1px);box-shadow:0 12px 26px rgba(15,118,110,.28)}
button:focus-visible,.button:focus-visible,a:focus-visible,summary:focus-visible{outline:3px solid rgba(15,118,110,.28);outline-offset:3px}
.button.secondary{border:1px solid var(--line);background:#fff;color:#34445a;box-shadow:none}
.button.secondary:hover{background:#f8fafc}
.cli-note{margin:2px 4px 0;color:var(--muted);font-size:.73rem;text-align:center}
.attribution{margin-top:20px;color:var(--muted);font-size:.73rem;line-height:1.6}
.attribution summary{cursor:pointer;color:#526277;font-weight:650}
.attribution p{max-width:760px;margin:8px 0 0}
.summary{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:12px;margin-bottom:16px}
.metric{padding:17px 18px;border:1px solid var(--line);border-radius:14px;background:rgba(255,255,255,.9)}
.metric span{display:block;color:var(--muted);font-size:.7rem;font-weight:750;letter-spacing:.06em;text-transform:uppercase}
.metric strong{display:block;margin-top:4px;font-size:1.65rem;line-height:1.2;font-variant-numeric:tabular-nums;letter-spacing:-.04em}
.metric.pass strong{color:var(--pass)}.metric.fail strong{color:var(--fail)}.metric.skip strong{color:var(--skip)}.metric.error strong{color:var(--error)}
.progress-card{padding:22px 24px;margin-bottom:16px}
.progress-heading{display:flex;align-items:center;justify-content:space-between;gap:16px}
.live{display:inline-flex;align-items:center;gap:7px;color:var(--brand-dark);font-size:.7rem;font-weight:800;letter-spacing:.08em;text-transform:uppercase}
.live::before{content:"";width:7px;height:7px;border-radius:50%;background:#10b981;box-shadow:0 0 0 4px rgba(16,185,129,.12)}
.bar{display:flex;width:100%;height:14px;margin:17px 0 12px;overflow:hidden;border-radius:999px;background:#e8eef4}
.seg{height:100%}
.seg.pass{background:#22a06b}.seg.fail{background:#d94b59}.seg.skip{background:#94a3b8}.seg.error{background:#e99a2d}
.bartext{margin:0;color:#526277;font-size:.8rem;font-variant-numeric:tabular-nums}
.features{margin-top:16px;padding-top:15px;border-top:1px solid var(--line);color:var(--muted);font-size:.75rem}
.features summary{cursor:pointer;color:#526277;font-weight:650}
.features code{margin-left:8px;color:#42536a;font-weight:400;overflow-wrap:anywhere}
.features-details{max-height:24rem;overflow:auto;margin:12px 0 0;padding:14px 16px;border:1px solid var(--line);border-radius:10px;background:#f8fafc;color:#42536a;font-size:.72rem;line-height:1.55;white-space:pre;tab-size:2}
.cleanup{margin-bottom:16px;padding:18px 20px;border-color:#f2c5cb;background:var(--fail-soft)}
.cleanup h2{color:#8f2633}.cleanup ul{margin:10px 0 0;padding-left:20px;color:#8f2633;font-size:.82rem;white-space:pre-wrap}
.table-card{overflow:hidden}
.table-heading{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:20px 22px;border-bottom:1px solid var(--line)}
.table-heading span{color:var(--muted);font-size:.75rem}
.table-scroll{overflow-x:auto}
table{width:100%;border-collapse:collapse;font-size:.82rem}
th{padding:11px 16px;background:#f8fafc;color:#66788e;font-size:.68rem;letter-spacing:.07em;text-align:left;text-transform:uppercase;white-space:nowrap}
td{padding:14px 16px;border-top:1px solid #edf1f5;vertical-align:top}
tbody tr:hover{background:#fbfdfd}
.status{display:inline-flex;align-items:center;padding:4px 8px;border-radius:999px;font-size:.66rem;font-weight:850;letter-spacing:.055em;white-space:nowrap}
.status.PASS{background:var(--pass-soft);color:var(--pass)}.status.FAIL{background:var(--fail-soft);color:var(--fail)}.status.SKIP{background:var(--skip-soft);color:var(--skip)}.status.ERROR{background:var(--error-soft);color:var(--error)}
.group{color:#526277;white-space:nowrap}.case-id{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-weight:700;white-space:nowrap}.detail{min-width:260px;max-width:560px;color:#526277;white-space:pre-wrap;overflow-wrap:anywhere}.duration{color:#526277;font-variant-numeric:tabular-nums;white-space:nowrap}
.empty{padding:46px 24px;color:var(--muted);text-align:center}
.empty strong{display:block;margin-bottom:5px;color:#34445a}
.results-footer{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-top:18px}
.results-footer .attribution{margin:0}
@media(max-width:760px){.shell{width:min(100% - 22px,1080px);padding-top:18px}.masthead{margin-bottom:26px}.brand-tag{display:none}.loopback{font-size:.68rem}.grid,.grid-three,.account-grid{grid-template-columns:1fr}.summary{grid-template-columns:repeat(2,minmax(0,1fr))}.metric:first-child{grid-column:1/-1}.form-section{padding:19px}.actions{align-items:stretch;flex-direction:column;padding:18px}button{width:100%}.features code{display:block;margin:5px 0 0 18px}.results-footer{align-items:flex-start;flex-direction:column}.table-heading{align-items:flex-start;flex-direction:column;gap:4px}h1{font-size:2.25rem}}
.metric .metric-number{display:inline;color:inherit;font:inherit;letter-spacing:inherit;text-transform:none}
.table-controls{display:flex;align-items:center;justify-content:flex-end;gap:10px;flex-wrap:wrap}
.table-controls label{color:var(--muted);font-size:.75rem;font-weight:700}
.table-controls select{width:auto;min-height:38px;padding:7px 34px 7px 10px}
.live.finished{color:var(--muted)}.live.finished::before{background:#94a3b8;box-shadow:0 0 0 4px rgba(100,116,139,.12)}
.live.error{color:var(--fail)}.live.error::before{background:var(--fail);box-shadow:0 0 0 4px rgba(196,61,75,.12)}
.case-detail summary{cursor:pointer;color:var(--brand-dark);font-weight:750}
.case-detail .detail-text{margin-top:8px;white-space:pre-wrap;overflow-wrap:anywhere}
.no-detail{color:var(--muted)}[hidden]{display:none!important}
@media(max-width:760px){.table-controls{width:100%;justify-content:flex-start}.table-controls select{flex:1}}
@media(prefers-reduced-motion:reduce){*{scroll-behavior:auto!important;transition:none!important}button:hover{transform:none}}
`

func newWebUITemplate(name, source string) *template.Template {
	return template.Must(template.New(name).Funcs(template.FuncMap{
		"styles": func() template.CSS { return template.CSS(webUIStyles) },
		"script": func() template.JS { return template.JS(webUIScript) },
	}).Parse(source))
}

var configTemplate = newWebUITemplate("config", `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>caldavtest — configuration</title><style>{{styles}}</style></head><body>
<main class="shell">
<header class="masthead"><div class="brand"><img src="/logo.svg" alt="caldavtest logo"><div><div class="brand-name">caldavtest</div><div class="brand-tag">CalDAV + CardDAV conformance</div></div></div><span class="loopback"><span class="loopback-dot"></span>Loopback only</span></header>
<section class="hero"><div class="eyebrow">New test run</div><h1>caldavtest — configure run</h1><p>Point the suite at a dedicated test account, tune discovery and execution, then follow every result here in real time.</p></section>
{{if .Error}}<div class="alert" role="alert"><strong>Check your settings</strong><span>{{.Error}}</span></div>{{end}}
<form method="POST" action="/config">
<section class="card form-section"><div class="section-heading"><span class="step">01</span><div><h2>Server connection</h2><p>The base URL and transport behavior for every request.</p></div></div><div class="grid">
<div class="field full"><label for="server">Server URL</label><input id="server" name="server" type="url" value="{{.Server}}" placeholder="https://dav.example.com" autocomplete="url" required></div>
<div class="field"><label for="auth">Authentication scheme</label><select id="auth" name="auth"><option value="auto"{{if eq .Auth "auto"}} selected{{end}}>Automatic negotiation</option><option value="basic"{{if eq .Auth "basic"}} selected{{end}}>Basic</option><option value="digest"{{if eq .Auth "digest"}} selected{{end}}>Digest (RFC 7616)</option></select></div>
<div class="field"><label for="req-timeout">Per-request timeout</label><input id="req-timeout" name="req-timeout" value="{{.ReqTimeout}}" placeholder="30s" spellcheck="false"><p class="hint">Go duration, for example <code>500ms</code> or <code>30s</code>.</p></div>
<div class="field full"><label class="check"><input type="checkbox" name="insecure" value="1"{{if .Insecure}} checked{{end}}><span>Skip TLS certificate verification<small>Insecure; use only for lab servers with self-signed certificates.</small></span></label></div>
</div></section>
<section class="card form-section"><div class="section-heading"><span class="step">02</span><div><h2>Credentials</h2><p>Use dedicated test accounts; runs create and clean up real server data.</p></div></div><div class="grid">
<div class="field"><label for="user">Username</label><input id="user" name="user" value="{{.User}}" autocomplete="username" required></div>
<div class="field"><label for="pass">Password</label><input id="pass" name="pass" type="password" value="{{.Pass}}" autocomplete="current-password"></div>
<div class="field full"><label for="netrc">netrc file <span class="hint">(optional)</span></label><input id="netrc" name="netrc" value="{{.Netrc}}" placeholder="/home/alice/.netrc" spellcheck="false"><p class="hint">Leave blank to use <code>~/.netrc</code> when present. Matching entries can supply a missing username or password.</p></div>
</div></section>
<section class="card form-section"><div class="section-heading"><span class="step">03</span><div><h2>Additional accounts</h2><p>Optional accounts for multi-user ACL, proxy, and sharing cases.</p></div></div><div class="account-grid">
<fieldset class="account"><legend>Second account</legend><div class="grid"><div class="field"><label for="user2">Username</label><input id="user2" name="user2" value="{{.User2}}" autocomplete="off"></div><div class="field"><label for="pass2">Password</label><input id="pass2" name="pass2" type="password" value="{{.Pass2}}" autocomplete="off"></div></div></fieldset>
<fieldset class="account"><legend>Third account</legend><div class="grid"><div class="field"><label for="user3">Username</label><input id="user3" name="user3" value="{{.User3}}" autocomplete="off"></div><div class="field"><label for="pass3">Password</label><input id="pass3" name="pass3" type="password" value="{{.Pass3}}" autocomplete="off"></div></div></fieldset>
</div></section>
<section class="card form-section"><div class="section-heading"><span class="step">04</span><div><h2>Discovery and execution</h2><p>Control feature probes, concurrency, deadlines, and fixture randomness.</p></div></div><div class="grid">
<div class="field full"><label class="check"><input type="checkbox" name="well-known" value="1"{{if .WellKnown}} checked{{end}}><span>Probe <code>/.well-known</code> endpoints<small>Enable standards-based CalDAV and CardDAV service discovery.</small></span></label></div>
<div class="field full"><label for="files-home">Plain WebDAV files home <span class="hint">(optional)</span></label><input id="files-home" name="files-home" value="{{.FilesHome}}" placeholder="/dav/files/alice/" spellcheck="false"><p class="hint">Path used by generic WebDAV cases. Leave blank for automatic detection.</p></div>
<div class="field"><label for="parallel">Parallel cases</label><input id="parallel" name="parallel" type="number" value="{{.Parallel}}" min="1" step="1"><p class="hint">Use more than one only for isolated cases.</p></div>
<div class="field"><label for="seed">Random seed</label><input id="seed" name="seed" type="text" inputmode="numeric" pattern="-?[0-9]+" value="{{.Seed}}" spellcheck="false"><p class="hint"><code>0</code> chooses a random seed and records it.</p></div>
<div class="field"><label for="timeout">Global run timeout</label><input id="timeout" name="timeout" value="{{.Timeout}}" placeholder="30m" spellcheck="false"></div>
<div class="field"><label for="case-timeout">Per-case timeout</label><input id="case-timeout" name="case-timeout" value="{{.CaseTimeout}}" placeholder="5m" spellcheck="false"><p class="hint"><code>0</code> disables the case watchdog.</p></div>
</div></section>
<section class="card form-section"><div class="section-heading"><span class="step">05</span><div><h2>Test selection</h2><p>Run the full inventory or narrow it with comma-separated case and section IDs.</p></div></div><div class="grid">
<div class="field"><label for="only">Only these tests</label><input id="only" name="only" value="{{.Only}}" placeholder="0.1-options-dav-header,5.2-mkcalendar-creates" spellcheck="false"><p class="hint">Leave blank to select every registered test.</p></div>
<div class="field"><label for="except">Exclude these tests</label><input id="except" name="except" value="{{.Except}}" placeholder="5.2-mkcalendar-creates" spellcheck="false"><p class="hint">Applied after the inclusion filter; exclusion wins.</p></div>
</div></section>
<section class="card form-section"><div class="section-heading"><span class="step">06</span><div><h2>Reports and logs</h2><p>Choose the final report format and optional files written by the tester.</p></div></div><div class="grid grid-three">
<div class="field"><label for="report">Report format</label><select id="report" name="report"><option value="console"{{if eq .Report "console"}} selected{{end}}>Console</option><option value="junit"{{if eq .Report "junit"}} selected{{end}}>JUnit XML</option><option value="json"{{if eq .Report "json"}} selected{{end}}>JSON</option></select></div>
<div class="field"><label for="out">Report output file</label><input id="out" name="out" value="{{.Out}}" placeholder="stdout" spellcheck="false"></div>
<div class="field"><label for="log-file">Sanitized run log</label><input id="log-file" name="log-file" value="{{.LogFile}}" placeholder="Optional file path" spellcheck="false"></div>
</div></section>
<div class="card actions"><p class="hint">Credentials are used for the run and redacted from logs and reports. The web UI refuses non-loopback listeners.</p><button type="submit">Start tests</button></div>
</form>
<p class="cli-note">Launch controls (<code>-webui</code>, <code>-webui-addr</code>, <code>-list-tests</code>) and stdin password input (<code>-pass-stdin</code>) remain command-line options.</p>
<details class="attribution"><summary>Logo attribution</summary><p>The logo is derived from the Go gopher, originally designed by <a href="https://reneefrench.blogspot.com/">Renée French</a> and licensed under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</p></details>
</main></body></html>`)

var indexTemplate = newWebUITemplate("index", `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>caldavtest — results</title><style>{{styles}}</style></head><body>
<main class="shell" id="results-app" data-finished="{{.Finished}}">
<header class="masthead"><div class="brand"><img src="/logo.svg" alt="caldavtest logo"><div><div class="brand-name">caldavtest</div><div class="brand-tag">CalDAV + CardDAV conformance</div></div></div><span class="loopback"><span class="loopback-dot"></span>Loopback only</span></header>
<section class="hero"><div class="eyebrow">Live results</div><h1>caldavtest results</h1><p>A live view of case outcomes, discovered capabilities, and cleanup health. Results update in place while the run is active.</p></section>
<section class="summary" aria-label="Result summary">
<div class="metric"><span>Completed</span><strong><span class="metric-number" id="done-count">{{.Progress.Done}}</span><small> / <span class="metric-number" id="total-count">{{.Progress.Total}}</span></small></strong></div>
<div class="metric pass"><span>Passed</span><strong id="pass-count">{{.Progress.Pass}}</strong></div>
<div class="metric fail"><span>Failed</span><strong id="fail-count">{{.Progress.Fail}}</strong></div>
<div class="metric skip"><span>Skipped</span><strong id="skip-count">{{.Progress.Skip}}</strong></div>
<div class="metric error"><span>Errors</span><strong id="error-count">{{.Progress.Error}}</strong></div>
</section>
<section class="card progress-card"><div class="progress-heading"><h2>Run progress</h2><span class="live{{if .Finished}} finished{{end}}" id="run-state">{{if .Finished}}Finished{{else}}Live{{end}}</span></div>
<div class="bar" role="img" aria-label="Test result progress"><div class="seg pass" id="pass-bar" style="width:{{.Progress.PassPct}}%"></div><div class="seg fail" id="fail-bar" style="width:{{.Progress.FailPct}}%"></div><div class="seg error" id="error-bar" style="width:{{.Progress.ErrPct}}%"></div><div class="seg skip" id="skip-bar" style="width:{{.Progress.SkipPct}}%"></div></div>
<p class="bartext" id="progress-text">{{.Progress.Percent}}% — {{.Progress.Done}}/{{.Progress.Total}} tests · {{.Progress.Pass}} passed, {{.Progress.Fail}} failed, {{.Progress.Skip}} skipped, {{.Progress.Error}} errors · elapsed {{.Progress.Elapsed}}</p>
<details class="features"><summary><span>Discovered features</span><code id="features">{{.Features}}</code></summary><pre class="features-details" id="features-details">{{.FeatureDetails}}</pre></details></section>
<section class="card cleanup" id="cleanup-errors"{{if not .CleanupErrors}} hidden{{end}}><h2>Cleanup errors</h2><ul id="cleanup-list">{{range .CleanupErrors}}<li>{{.}}</li>{{end}}</ul></section>
<section class="card table-card"><div class="table-heading"><h2>Case results</h2><div class="table-controls"><label for="status-filter">Status</label><select id="status-filter"><option value="">All statuses</option><option value="PASS">Passed</option><option value="FAIL">Failed</option><option value="SKIP">Skipped</option><option value="ERROR">Errors</option></select><span id="result-count">{{.Progress.Done}} recorded</span></div></div>
<div class="table-scroll" id="results-table"{{if not .Results}} hidden{{end}}><table><thead><tr><th>Status</th><th>Group</th><th>Case</th><th>Detail</th><th>Duration</th></tr></thead><tbody id="result-rows">{{range .Results}}<tr class="result-row {{.Status}}" data-case-id="{{.Case.ID}}" data-status="{{.Status}}"><td><span class="status {{.Status}}">{{.Status}}</span></td><td class="group">{{.Case.Group}}</td><td class="case-id">{{.Case.ID}}</td><td class="detail">{{if .Detail}}<details class="case-detail"><summary>View details</summary><div class="detail-text">{{.Detail}}</div></details>{{else}}<span class="no-detail">—</span>{{end}}</td><td class="duration">{{.Duration}}</td></tr>{{end}}</tbody></table></div>
<div class="empty" id="empty-results"{{if .Results}} hidden{{end}}><strong>No results yet</strong>Discovery and test execution are starting. New cases will appear here automatically.</div>
<div class="empty" id="no-matches" hidden><strong>No matching cases</strong>Choose another status filter.</div></section>
<div class="results-footer"><a class="button secondary" href="/results.json">View results.json</a><details class="attribution"><summary>Logo attribution</summary><p>The logo is derived from the Go gopher, originally designed by <a href="https://reneefrench.blogspot.com/">Renée French</a> and licensed under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</p></details></div>
</main><script>{{script}}</script></body></html>`)
