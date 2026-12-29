package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"
)

type strictVersionGraphFakeOptions struct {
	fault                      string
	relative                   bool
	unsorted                   bool
	splitPropstats             bool
	predecessorReadonly        bool
	predecessorRefusedMutation bool
	forkRefused                bool
	forkRefusedMutation        bool
	expandStatus               int
	expandRefusedMutation      bool
	reportFault                string
}

type strictVersionGraphFake struct {
	*strictVersionLifecycleFake
	options    strictVersionGraphFakeOptions
	activePath string
	linkDepth  int
}

func newStrictVersionGraphFake(options strictVersionGraphFakeOptions) *strictVersionGraphFake {
	base := newStrictVersionWrongStateFake(strictVersionWrongStateFakeOptions{fault: options.fault, relative: options.relative, predecessorReadonly: options.predecessorReadonly})
	return &strictVersionGraphFake{strictVersionLifecycleFake: base, options: options}
}

func (f *strictVersionGraphFake) record(r *http.Request, path string, body []byte) {
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictVersionLifecycleFakeExchange{method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
}

func (f *strictVersionGraphFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "PROPPATCH" && f.options.predecessorRefusedMutation {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		if !strings.Contains(string(body), "predecessor-set") {
			f.strictVersionLifecycleFake.ServeHTTP(w, r)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		path := r.URL.EscapedPath()
		f.record(r, path, body)
		if resource := f.objects[path]; resource != nil {
			resource.body = "mutated"
			resource.color = "black"
		}
		f.strictVersionLifecycleFake.serveProppatch(w, r, path, body)
		return
	}
	if r.Method != "REPORT" && r.Method != "CHECKIN" {
		f.strictVersionLifecycleFake.ServeHTTP(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.EscapedPath()
	if path == "/home" {
		path = "/home/"
	}
	body, _ := io.ReadAll(r.Body)
	f.record(r, path, body)
	if r.Method == "CHECKIN" {
		f.serveCheckin(w, r, path)
		return
	}
	f.serveReport(w, r, path, body)
}

func (f *strictVersionGraphFake) serveCheckin(w http.ResponseWriter, r *http.Request, path string) {
	target := f.objects[path]
	if f.options.forkRefused && target != nil && target.controlled && target.checkedOut && len(target.predecessors) != 0 && target.predecessors[0] != target.current {
		if f.options.forkRefusedMutation {
			target.body = "mutated"
			target.color = "black"
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<D:error xmlns:D="DAV:"><D:checkin-fork-forbidden/></D:error>`)
		return
	}
	oldCurrent := ""
	if target != nil {
		oldCurrent = target.current
	}
	f.strictVersionLifecycleFake.serveCheckin(w, r, path)
	if target == nil || target.current == oldCurrent {
		return
	}
	for path, resource := range f.objects {
		if resource.version {
			resource.successors = []string{}
		}
		_ = path
	}
	for path, resource := range f.objects {
		if !resource.version {
			continue
		}
		for _, predecessor := range resource.predecessors {
			if container := f.objects[predecessor]; container != nil && container.version {
				container.successors = append(container.successors, path)
			}
		}
	}
	for _, resource := range f.objects {
		if resource.version {
			sort.Strings(resource.successors)
		}
	}
}

func (f *strictVersionGraphFake) href(r *http.Request, path string) string {
	return strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path)
}

func (f *strictVersionGraphFake) response(r *http.Request, hrefPath, contentPath string, properties []string) string {
	var builder strings.Builder
	builder.WriteString(`<D:response><D:href>`)
	builder.WriteString(strictVersionLifecycleFakeEscape(f.href(r, hrefPath)))
	builder.WriteString(`</D:href>`)
	if f.options.splitPropstats {
		for _, property := range properties {
			builder.WriteString(`<D:propstat><D:prop>`)
			builder.WriteString(property)
			builder.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
		}
	} else {
		builder.WriteString(`<D:propstat><D:prop>`)
		for _, property := range properties {
			builder.WriteString(property)
		}
		builder.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	builder.WriteString(`</D:response>`)
	return builder.String()
}

func (f *strictVersionGraphFake) nameProperty(r *http.Request, path string) string {
	resource := f.objects[path]
	name := ""
	if resource != nil {
		name = resource.name
	}
	fault := f.options.reportFault
	active := f.objects[f.activePath]
	if fault == "version-tree-wrong-name" && (active == nil || !active.version) {
		fault = ""
	}
	if fault == "history-expand-wrong-name" && (active == nil || !active.history) {
		fault = ""
	}
	if fault == "expand-wrong-linked-name" && f.linkDepth == 0 {
		fault = ""
	}
	if fault == "tree-wrong-name" || fault == "expand-wrong-name" || fault == "version-tree-wrong-name" || fault == "history-expand-wrong-name" || fault == "expand-wrong-linked-name" {
		name = "wrong"
	}
	return `<D:version-name>` + strictVersionLifecycleFakeEscape(name) + `</D:version-name>`
}

func (f *strictVersionGraphFake) nameResponse(r *http.Request, path string) string {
	return f.response(r, path, path, []string{f.nameProperty(r, path)})
}

func (f *strictVersionGraphFake) linkProperty(r *http.Request, path, local string, values []string, expanded bool) string {
	if f.options.reportFault == "expand-unexpanded" && expanded && len(values) != 0 {
		var builder strings.Builder
		builder.WriteString(`<D:` + local + `>`)
		for _, value := range values {
			builder.WriteString(`<D:href>` + strictVersionLifecycleFakeEscape(f.href(r, value)) + `</D:href>`)
		}
		builder.WriteString(`</D:` + local + `>`)
		return builder.String()
	}
	fault := f.options.reportFault
	if fault == "tree-wrong-predecessor" && local == "predecessor-set" || fault == "tree-wrong-successor" && local == "successor-set" || fault == "expand-wrong-predecessor" && local == "predecessor-set" || fault == "expand-wrong-successor" && local == "successor-set" {
		values = nil
	}
	if (fault == "tree-branch-successor" && !expanded || fault == "expand-branch-successor" && expanded) && local == "successor-set" && len(values) > 1 {
		values = nil
	}
	var builder strings.Builder
	builder.WriteString(`<D:` + local + `>`)
	for _, value := range values {
		if expanded {
			f.linkDepth++
			builder.WriteString(f.nameResponse(r, value))
			f.linkDepth--
		} else {
			builder.WriteString(`<D:href>` + strictVersionLifecycleFakeEscape(f.href(r, value)) + `</D:href>`)
		}
	}
	builder.WriteString(`</D:` + local + `>`)
	return builder.String()
}

func (f *strictVersionGraphFake) historyResponse(r *http.Request, historyPath string) string {
	history := f.objects[historyPath]
	versions := append([]string(nil), history.versions...)
	if f.options.unsorted {
		for left, right := 0, len(versions)-1; left < right; left, right = left+1, right-1 {
			versions[left], versions[right] = versions[right], versions[left]
		}
	}
	active := f.objects[f.activePath]
	historyOnly := f.options.reportFault == "history-expand-missing-version" && active != nil && active.history
	if (f.options.reportFault == "expand-missing-version" || historyOnly) && len(versions) > 1 {
		versions = versions[:len(versions)-1]
	}
	responses := []string{}
	for _, path := range versions {
		responses = append(responses, f.versionResponse(r, path, false))
	}
	if f.options.reportFault == "expand-extra-version" && len(versions) != 0 {
		rogue := historyPath + "/rogue"
		responses = append(responses, f.response(r, rogue, versions[len(versions)-1], []string{f.nameProperty(r, versions[len(versions)-1])}))
	}
	if f.options.reportFault == "expand-duplicate-version" && len(responses) != 0 {
		responses = append(responses, responses[0])
	}
	property := `<D:version-set>` + strings.Join(responses, "") + `</D:version-set>`
	return f.response(r, historyPath, historyPath, []string{property})
}

func (f *strictVersionGraphFake) versionResponse(r *http.Request, path string, includeHistory bool) string {
	resource := f.objects[path]
	properties := []string{
		f.nameProperty(r, path),
		f.linkProperty(r, path, "predecessor-set", resource.predecessors, true),
		f.linkProperty(r, path, "successor-set", resource.successors, true),
	}
	if includeHistory {
		historyPath := resource.historyPath
		history := f.historyResponse(r, historyPath)
		if f.options.reportFault == "expand-wrong-history" {
			oldHref := `<D:href>` + strictVersionLifecycleFakeEscape(f.href(r, historyPath)) + `</D:href>`
			newHref := `<D:href>` + strictVersionLifecycleFakeEscape(f.href(r, historyPath+"/missing")) + `</D:href>`
			history = strings.Replace(history, oldHref, newHref, 1)
		}
		properties = append(properties, `<D:version-history>`+history+`</D:version-history>`)
	}
	return f.response(r, path, path, properties)
}

func (f *strictVersionGraphFake) controlledExpansion(r *http.Request, path string) string {
	resource := f.objects[path]
	current := resource.current
	responsePath := current
	if f.options.reportFault == "expand-wrong-current" {
		responsePath = resource.historyPath + "/rogue"
	}
	version := f.versionResponse(r, current, true)
	if responsePath != current {
		version = f.response(r, responsePath, current, []string{f.nameProperty(r, current)})
	}
	return f.response(r, path, path, []string{`<D:checked-in>` + version + `</D:checked-in>`})
}

func (f *strictVersionGraphFake) treeResponses(r *http.Request, historyPath string) []string {
	history := f.objects[historyPath]
	versions := append([]string(nil), history.versions...)
	if f.options.unsorted {
		for left, right := 0, len(versions)-1; left < right; left, right = left+1, right-1 {
			versions[left], versions[right] = versions[right], versions[left]
		}
	}
	if f.options.reportFault == "tree-missing-version" && len(versions) > 1 {
		versions = versions[:len(versions)-1]
	}
	responses := []string{}
	for _, path := range versions {
		resource := f.objects[path]
		properties := []string{
			f.nameProperty(r, path),
			f.linkProperty(r, path, "predecessor-set", resource.predecessors, false),
			f.linkProperty(r, path, "successor-set", resource.successors, false),
		}
		historyValue := strictVersionLifecycleFakeHrefs([]string{f.href(r, resource.historyPath)})
		if f.options.reportFault == "tree-wrong-history" {
			historyValue = strictVersionLifecycleFakeHrefs([]string{f.href(r, "/history/missing")})
		}
		properties = append(properties, `<D:version-history>`+historyValue+`</D:version-history>`)
		if f.options.reportFault == "tree-missing-propstat" {
			properties = []string{properties[0], properties[1], properties[3]}
		}
		if f.options.reportFault == "tree-duplicate-prop" {
			properties = append(properties, f.nameProperty(r, path))
		}
		responses = append(responses, f.response(r, path, path, properties))
	}
	if f.options.reportFault == "tree-extra-version" && len(versions) != 0 {
		last := versions[len(versions)-1]
		responses = append(responses, f.response(r, historyPath+"/rogue", last, []string{f.nameProperty(r, last)}))
	}
	if f.options.reportFault == "tree-duplicate-version" && len(responses) != 0 {
		responses = append(responses, responses[0])
	}
	return responses
}

func (f *strictVersionGraphFake) reportHistory(path string) (string, *strictVersionLifecycleFakeResource) {
	resource := f.objects[path]
	if resource == nil {
		return "", nil
	}
	if resource.history {
		return path, resource
	}
	if resource.historyPath != "" {
		return resource.historyPath, f.objects[resource.historyPath]
	}
	return "", nil
}

func (f *strictVersionGraphFake) serveReport(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	f.activePath = path
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if root.Name.Local == "expand-property" && f.options.expandStatus != 0 {
		if f.options.expandRefusedMutation {
			for _, resource := range f.objects {
				if resource.controlled && !resource.version {
					resource.body = "mutated"
					resource.color = "black"
				}
			}
		}
		w.WriteHeader(f.options.expandStatus)
		return
	}
	if f.options.reportFault == "tree-status-500" && root.Name.Local == "version-tree" || f.options.reportFault == "expand-status-500" && root.Name.Local == "expand-property" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	historyPath, history := f.reportHistory(path)
	if history == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	responses := []string{}
	switch root.Name.Local {
	case "version-tree":
		responses = f.treeResponses(r, historyPath)
	case "expand-property":
		resource := f.objects[path]
		if resource.history {
			responses = []string{f.historyResponse(r, historyPath)}
		} else if resource.controlled && !resource.version {
			responses = []string{f.controlledExpansion(r, path)}
		} else {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.options.reportFault == "report-mutation" {
		for candidate, resource := range f.objects {
			if resource.controlled && !resource.version {
				resource.body = "mutated"
				resource.color = "black"
			}
			_ = candidate
		}
	}
	if f.options.reportFault == "report-history-color-mutation" {
		history.color = "black"
	}
	if f.options.reportFault == "sentinel-mutation" {
		for candidate, resource := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				resource.body = "mutated"
				resource.color = "red"
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	if f.options.reportFault == "malformed-report" {
		_, _ = io.WriteString(w, `<D:multistatus`)
		return
	}
	if f.options.reportFault == "wrong-report-root" {
		_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		return
	}
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`+strings.Join(responses, "")+`</D:multistatus>`)
}

func (f *strictVersionGraphFake) counters() map[string]int {
	return f.strictVersionLifecycleFake.counters()
}

func (f *strictVersionGraphFake) reset() {
	f.strictVersionLifecycleFake.reset()
}

func strictVersionGraphFakeClean(t *testing.T, fake *strictVersionGraphFake) {
	t.Helper()
	strictVersionLifecycleFakeClean(t, fake.strictVersionLifecycleFake)
}

func strictVersionGraphFaultDetail(fault string) string {
	switch fault {
	case "tree-missing-version", "expand-missing-version", "history-expand-missing-version":
		return "response membership"
	case "tree-extra-version", "expand-extra-version":
		return "response membership"
	case "tree-duplicate-version", "expand-duplicate-version":
		return "duplicate response"
	case "tree-wrong-name", "expand-wrong-name", "version-tree-wrong-name", "history-expand-wrong-name", "expand-wrong-linked-name":
		return "version-name"
	case "tree-wrong-predecessor", "expand-wrong-predecessor":
		return "predecessor-set"
	case "tree-wrong-successor", "expand-wrong-successor", "tree-branch-successor", "expand-branch-successor":
		return "successor-set"
	case "tree-wrong-history", "expand-wrong-history":
		return "version-history"
	case "tree-missing-propstat":
		return "successor-set"
	case "tree-duplicate-prop":
		return "version-name"
	case "expand-unexpanded":
		return "unexpanded"
	case "expand-wrong-current":
		return "response membership"
	case "tree-status-500", "expand-status-500":
		return "HTTP 500"
	case "malformed-report":
		return "malformed XML"
	case "wrong-report-root":
		return "response root"
	case "report-mutation":
		return "controlled baseline differs"
	case "report-history-color-mutation":
		return "changed content, dead properties"
	case "sentinel-mutation":
		return "sentinel"
	}
	return fmt.Sprintf("fault %s", fault)
}
