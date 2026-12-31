package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictVersionLifecycleFakeResource struct {
	body             string
	color            string
	typeInner        string
	collection       bool
	history          bool
	version          bool
	controlled       bool
	checkedOut       bool
	current          string
	historyPath      string
	name             string
	predecessors     []string
	successors       []string
	checkouts        []string
	versions         []string
	root             string
	checkoutFork     string
	checkinFork      string
	autoVersion      string
	profile          string
	locks            map[string]bool
	lockTimeout      string
	bindingHistories map[string]string
}

type strictVersionLifecycleFakeExchange struct {
	method string
	path   string
	body   []byte
	header http.Header
}

type strictVersionLifecycleFake struct {
	mu                  sync.Mutex
	objects             map[string]*strictVersionLifecycleFakeResource
	requests            []string
	exchanges           []strictVersionLifecycleFakeExchange
	fault               string
	relative            bool
	responseBody        bool
	changedType         bool
	versionCalls        int
	historyCalls        int
	lockCalls           int
	profileFaultName    string
	profileFault        string
	collectionToken     bool
	class2              bool
	deleteAccepted      bool
	predecessorReadonly bool
	lockRefused         bool
	lockedPutRefused    bool
	autoRefused         bool
	autoCheckout        bool
	topLevelErrors      bool
	errorStatus         int
}

func newStrictVersionLifecycleFake(fault string) *strictVersionLifecycleFake {
	fake := &strictVersionLifecycleFake{
		objects: map[string]*strictVersionLifecycleFakeResource{
			"/home/":             {collection: true},
			"/home/original.txt": {body: "original", color: "original"},
		},
		fault: fault, class2: true, errorStatus: http.StatusConflict,
	}
	switch fault {
	case "relative-hrefs", "unsorted-hrefs":
		fake.relative = fault == "relative-hrefs"
	case "response-bodies", "wrong-response-root", "malformed-response", "wrong-version-control-response":
		fake.responseBody = true
	case "changed-vc-type":
		fake.changedType = true
	case "fork-markers":
	}
	return fake
}

func strictVersionLifecycleFakeEscape(value string) string {
	var builder strings.Builder
	_ = xml.EscapeText(&builder, []byte(value))
	return builder.String()
}

func strictVersionLifecycleFakeHref(r *http.Request, fake *strictVersionLifecycleFake, path string) string {
	if fake.relative {
		return path
	}
	return "http://" + r.Host + path
}

func strictVersionLifecycleFakeExternal(path string) string {
	return "http://127.0.0.1:1" + path
}

func strictVersionLifecycleFakeRequested(body []byte) map[string]bool {
	requested := map[string]bool{}
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return requested
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "propfind", "prop", "allprop", "propname":
			continue
		}
		requested[start.Name.Local] = true
	}
}

func strictVersionLifecycleFakeResourceType(resource *strictVersionLifecycleFakeResource, fault string, path string) string {
	if fault == "wrong-history-type" && resource.history {
		return "<D:collection/>"
	}
	if fault == "type-mutation" && resource.version && resource.name == "2" {
		return "<D:collection/>"
	}
	if resource.typeInner != "" {
		return resource.typeInner
	}
	if resource.history {
		return "<D:version-history/>"
	}
	if resource.collection {
		return "<D:collection/>"
	}
	return ""
}

func strictVersionLifecycleFakeHrefs(values []string) string {
	var builder strings.Builder
	for _, value := range values {
		builder.WriteString("<D:href>")
		builder.WriteString(strictVersionLifecycleFakeEscape(value))
		builder.WriteString("</D:href>")
	}
	return builder.String()
}

func strictVersionLifecycleFakeProperty(fake *strictVersionLifecycleFake, r *http.Request, path string, resource *strictVersionLifecycleFakeResource, local string) (string, int) {
	href := func(value string) string {
		return strictVersionLifecycleFakeHref(r, fake, value)
	}
	single := func(value string) string {
		return strictVersionLifecycleFakeHrefs([]string{href(value)})
	}
	switch local {
	case "resourcetype":
		return strictVersionLifecycleFakeResourceType(resource, fake.fault, path), http.StatusOK
	case "color":
		if fake.fault == "color-mutation" && resource.version && resource.name == "2" {
			return "green", http.StatusOK
		}
		if resource.color == "" {
			return "", http.StatusNotFound
		}
		return resource.color, http.StatusOK
	case "checked-in":
		if fake.fault == "baseline-versioned" && !resource.controlled {
			return single("/history/existing"), http.StatusOK
		}
		if !resource.controlled || resource.checkedOut || fake.fault == "missing-checked-in" {
			return "", http.StatusNotFound
		}
		value := resource.current
		if fake.fault == "wrong-checked-in" {
			value = resource.historyPath + "/missing"
		}
		if fake.fault == "cross-origin-checked-in" {
			return strictVersionLifecycleFakeHrefs([]string{strictVersionLifecycleFakeExternal(value)}), http.StatusOK
		}
		if fake.fault == "duplicate-href" {
			return strictVersionLifecycleFakeHrefs([]string{href(value), href(value)}), http.StatusOK
		}
		return single(value), http.StatusOK
	case "checked-out":
		if !resource.controlled || !resource.checkedOut || fake.fault == "missing-checked-out" {
			return "", http.StatusNotFound
		}
		return single(resource.current), http.StatusOK
	case "version-history":
		if resource.historyPath == "" || fake.fault == "missing-history" {
			return "", http.StatusNotFound
		}
		value := resource.historyPath
		if fake.fault == "wrong-history" && resource.controlled || fake.fault == "wrong-version-history" && resource.version {
			value = "/history/missing"
		}
		if fake.fault == "cross-origin-history" && resource.controlled || fake.fault == "cross-origin-version-link" && resource.version {
			return strictVersionLifecycleFakeHrefs([]string{strictVersionLifecycleFakeExternal(value)}), http.StatusOK
		}
		return single(value), http.StatusOK
	case "predecessor-set":
		if resource.controlled {
			if !resource.checkedOut {
				return "", http.StatusNotFound
			}
			if fake.fault == "wrong-checkout-predecessor" {
				return "", http.StatusOK
			}
			values := resource.predecessors
			if len(values) == 0 {
				values = []string{resource.current}
			}
			parts := make([]string, 0, len(values))
			for _, value := range values {
				parts = append(parts, href(value))
			}
			return strictVersionLifecycleFakeHrefs(parts), http.StatusOK
		}
		if !resource.version {
			return "", http.StatusNotFound
		}
		values := resource.predecessors
		if fake.fault == "wrong-predecessor" && resource.name == "2" {
			values = nil
		}
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, href(value))
		}
		return strictVersionLifecycleFakeHrefs(parts), http.StatusOK
	case "successor-set":
		if !resource.version {
			return "", http.StatusNotFound
		}
		values := resource.successors
		if fake.fault == "wrong-successor" && resource.name == "1" {
			values = nil
		}
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, href(value))
		}
		return strictVersionLifecycleFakeHrefs(parts), http.StatusOK
	case "checkout-set":
		if !resource.version {
			return "", http.StatusNotFound
		}
		values := resource.checkouts
		if fake.fault == "wrong-checkout-set" && resource.name == "1" {
			values = nil
		}
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, href(value))
		}
		return strictVersionLifecycleFakeHrefs(parts), http.StatusOK
	case "version-name":
		if !resource.version || fake.fault == "missing-version-name" {
			return "", http.StatusNotFound
		}
		if fake.fault == "empty-version-name" {
			return "", http.StatusOK
		}
		return resource.name, http.StatusOK
	case "version-set":
		if !resource.history {
			return "", http.StatusNotFound
		}
		values := append([]string(nil), resource.versions...)
		if fake.fault == "wrong-version-set" && len(values) == 2 {
			values = values[:1]
		}
		if fake.fault == "duplicate-version-set" && len(values) > 0 {
			values = append(values, values[0])
		}
		if fake.fault == "unsorted-hrefs" {
			for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
				values[left], values[right] = values[right], values[left]
			}
		}
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, href(value))
		}
		return strictVersionLifecycleFakeHrefs(parts), http.StatusOK
	case "root-version":
		if !resource.history {
			return "", http.StatusNotFound
		}
		value := resource.root
		if fake.fault == "wrong-root-version" && len(resource.versions) == 2 {
			value = resource.versions[1]
		}
		return single(value), http.StatusOK
	case "checkout-fork", "checkin-fork":
		inner := resource.checkoutFork
		if local == "checkin-fork" {
			inner = resource.checkinFork
		}
		if resource.controlled && !resource.checkedOut || !resource.controlled && !resource.version {
			return "", http.StatusNotFound
		}
		if fake.fault == "fork-mismatch" && resource.version && resource.name == "2" && local == "checkout-fork" {
			inner = "<D:forbidden/>"
		}
		if fake.fault == "fork-unstable" && resource.controlled && resource.body == "v2" && local == "checkout-fork" {
			inner = "<D:forbidden/>"
		}
		if inner == "" {
			return "", http.StatusOK
		}
		return inner, http.StatusOK
	case "auto-version":
		if !resource.controlled {
			return "", http.StatusNotFound
		}
		if resource.autoVersion == "" {
			return "", http.StatusOK
		}
		return "<D:" + resource.autoVersion + "/>", http.StatusOK
	case "lockdiscovery":
		tokens := make([]string, 0, len(resource.locks))
		for token := range resource.locks {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		var builder strings.Builder
		for _, token := range tokens {
			builder.WriteString(`<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`)
			builder.WriteString(strictVersionLifecycleFakeEscape(token))
			builder.WriteString(`</D:href></D:locktoken><D:lockroot><D:href>`)
			builder.WriteString(strictVersionLifecycleFakeEscape(href(path)))
			builder.WriteString(`</D:href></D:lockroot><D:timeout>`)
			timeout := resource.lockTimeout
			if timeout == "" {
				timeout = "Second-300"
			}
			builder.WriteString(timeout)
			builder.WriteString(`</D:timeout></D:activelock>`)
		}
		return builder.String(), http.StatusOK
	case "supportedlock":
		return `<D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry>`, http.StatusOK
	case "eclipsed-set":
		if !resource.controlled || !resource.collection {
			return "", http.StatusNotFound
		}
		return "", http.StatusOK
	case "version-controlled-binding-set":
		if !resource.version || !resource.collection {
			return "", http.StatusNotFound
		}
		names := make([]string, 0, len(resource.bindingHistories))
		for name := range resource.bindingHistories {
			names = append(names, name)
		}
		sort.Strings(names)
		var builder strings.Builder
		for _, name := range names {
			builder.WriteString(`<D:version-controlled-binding><D:binding-name>`)
			builder.WriteString(strictVersionLifecycleFakeEscape(name))
			builder.WriteString(`</D:binding-name><D:version-history>`)
			builder.WriteString(strictVersionLifecycleFakeHrefs([]string{href(resource.bindingHistories[name])}))
			builder.WriteString(`</D:version-history></D:version-controlled-binding>`)
		}
		return builder.String(), http.StatusOK
	}
	return "", http.StatusNotFound
}

func strictVersionLifecycleFakePropertyXML(local, value string, status int) string {
	if status != http.StatusOK {
		if local == "color" {
			return "<X:color/>"
		}
		return "<D:" + local + "/>"
	}
	if local == "color" {
		return "<X:color>" + strictVersionLifecycleFakeEscape(value) + "</X:color>"
	}
	if local == "version-name" {
		return "<D:version-name>" + strictVersionLifecycleFakeEscape(value) + "</D:version-name>"
	}
	if local == "resourcetype" {
		return "<D:resourcetype>" + value + "</D:resourcetype>"
	}
	if local == "checkout-fork" || local == "checkin-fork" {
		if value == "" {
			return "<D:" + local + "/>"
		}
		return "<D:" + local + ">" + value + "</D:" + local + ">"
	}
	return "<D:" + local + ">" + value + "</D:" + local + ">"
}

func strictVersionLifecycleFakeResponse(fake *strictVersionLifecycleFake, r *http.Request, path string, resource *strictVersionLifecycleFakeResource, requested map[string]bool) string {
	var ok []string
	var missing []string
	locals := make([]string, 0, len(requested))
	for local := range requested {
		locals = append(locals, local)
	}
	sort.Strings(locals)
	for _, local := range locals {
		value, status := strictVersionLifecycleFakeProperty(fake, r, path, resource, local)
		item := strictVersionLifecycleFakePropertyXML(local, value, status)
		if status == http.StatusOK {
			ok = append(ok, item)
		} else {
			missing = append(missing, item)
		}
	}
	var builder strings.Builder
	builder.WriteString("<D:response><D:href>")
	builder.WriteString(strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, fake, path)))
	builder.WriteString("</D:href>")
	if len(ok) > 0 {
		builder.WriteString("<D:propstat><D:prop>")
		for _, item := range ok {
			builder.WriteString(item)
		}
		builder.WriteString("</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>")
	}
	if len(missing) > 0 {
		builder.WriteString("<D:propstat><D:prop>")
		for _, item := range missing {
			builder.WriteString(item)
		}
		builder.WriteString("</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>")
	}
	builder.WriteString("</D:response>")
	return builder.String()
}

func strictVersionLifecycleFakeWriteMultistatus(w http.ResponseWriter, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test">`+strings.Join(responses, "")+`</D:multistatus>`)
}

func strictVersionLifecycleFakeParent(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	index := strings.LastIndex(trimmed, "/")
	if index <= 0 {
		return "/"
	}
	return trimmed[:index+1]
}

func strictVersionLifecycleFakeDirectChild(path, home string) bool {
	if path == home || !strings.HasPrefix(path, home) {
		return false
	}
	return !strings.Contains(strings.TrimPrefix(path, home), "/")
}

func (f *strictVersionLifecycleFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	if f.fault == "home-refused" && path == "/home/" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource == nil && path == "/home" {
		path = "/home/"
		resource = f.objects[path]
	}
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	requested := strictVersionLifecycleFakeRequested(body)
	if r.Header.Get("Depth") == "1" {
		paths := []string{path}
		for candidate := range f.objects {
			if strictVersionLifecycleFakeDirectChild(candidate, path) {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		responses := make([]string, 0, len(paths))
		for _, candidate := range paths {
			responses = append(responses, strictVersionLifecycleFakeResponse(f, r, candidate, f.objects[candidate], requested))
		}
		strictVersionLifecycleFakeWriteMultistatus(w, responses)
		return
	}
	strictVersionLifecycleFakeWriteMultistatus(w, []string{strictVersionLifecycleFakeResponse(f, r, path, resource, requested)})
}

func (f *strictVersionLifecycleFake) serveOptions(w http.ResponseWriter, r *http.Request) {
	if f.fault == "options-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	tokens := "1, 2, version-control, checkout-in-place, version-history"
	if f.fault == "no-version-control-token" {
		tokens = "1, 2, checkout-in-place, version-history"
	}
	if !f.class2 {
		tokens = strings.Replace(tokens, "1, 2", "1", 1)
	}
	if f.collectionToken {
		tokens += ", version-controlled-collection"
	}
	w.Header().Set("DAV", tokens)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if f.fault == "malformed-options" {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<D:options-response`)
		return
	}
	set := "<D:href>/history/</D:href>"
	if f.fault == "no-history-collection" {
		set = ""
	}
	if f.fault == "options-cross-origin" {
		set = "<D:href>" + strictVersionLifecycleFakeExternal("/history/") + "</D:href>"
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:options-response xmlns:D="DAV:"><D:version-history-collection-set>`+set+`</D:version-history-collection-set></D:options-response>`)
}

func (f *strictVersionLifecycleFake) serveProppatchBase(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Space != testNamespace || start.Name.Local != "color" {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err == nil {
			resource.color = value
		}
	}
	response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f, path)) + `</D:href><D:propstat><D:prop><X:color/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
}

func strictVersionLifecycleFakeBindings(bindings map[string]string) map[string]string {
	if len(bindings) == 0 {
		return nil
	}
	result := make(map[string]string, len(bindings))
	for name, history := range bindings {
		result[name] = history
	}
	return result
}

func (f *strictVersionLifecycleFake) newVersionLocked(targetPath string, number string) (string, string) {
	target := f.objects[targetPath]
	f.historyCalls++
	historyPath := fmt.Sprintf("/history/h%d", f.historyCalls)
	if f.fault == "history-outside-prefix" {
		historyPath = fmt.Sprintf("/outside/h%d", f.historyCalls)
	}
	versionPath := historyPath + "/" + number
	history := &strictVersionLifecycleFakeResource{history: true, versions: []string{versionPath}, root: versionPath}
	if target.collection {
		bindings := strictVersionLifecycleFakeBindings(target.bindingHistories)
		if bindings == nil {
			bindings = map[string]string{}
		}
		parent := strings.TrimSuffix(targetPath, "/") + "/"
		for candidate, resource := range f.objects {
			if resource.controlled && !resource.version && resource.historyPath != "" && strictVersionLifecycleFakeDirectChild(candidate, parent) {
				bindings[candidate[strings.LastIndex(candidate, "/")+1:]] = resource.historyPath
			}
		}
		target.bindingHistories = bindings
	}
	version := &strictVersionLifecycleFakeResource{
		body: target.body, color: target.color, typeInner: target.typeInner, version: true,
		historyPath: historyPath, name: number, checkoutFork: target.checkoutFork, checkinFork: target.checkinFork,
		collection: target.collection, profile: target.profile, bindingHistories: strictVersionLifecycleFakeBindings(target.bindingHistories),
	}
	if number == "1" && f.fault == "fork-markers" {
		version.checkoutFork = "<D:discouraged/>"
		version.checkinFork = "<D:forbidden/>"
	}
	f.objects[historyPath] = history
	f.objects[versionPath] = version
	target.controlled = true
	target.checkedOut = false
	target.current = versionPath
	target.historyPath = historyPath
	target.checkoutFork = version.checkoutFork
	target.checkinFork = version.checkinFork
	if f.changedType {
		target.typeInner = `<X:changed xmlns:X="urn:caldavtest:test"/>`
	}
	return historyPath, versionPath
}

func (f *strictVersionLifecycleFake) serveVersionControl(w http.ResponseWriter, r *http.Request, path string) {
	if f.parentBlocks(path) {
		if f.reject(w, r, path, "", "cannot-modify-checked-in-parent") {
			return
		}
	}
	if f.fault == "version-control-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	target := f.objects[path]
	if target == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.versionCalls++
	if !target.controlled {
		f.newVersionLocked(path, "1")
	} else if f.fault == "idempotence-mutation" {
		history := f.objects[target.historyPath]
		roguePath := target.historyPath + "/rogue"
		rogue := *f.objects[target.current]
		rogue.name = "rogue"
		f.objects[roguePath] = &rogue
		history.versions = append(history.versions, roguePath)
		target.current = roguePath
	}
	status := http.StatusCreated
	if target.controlled && f.versionCalls > 1 || f.fault == "status-200" {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if f.responseBody {
		if f.fault == "wrong-version-control-response" {
			_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		} else {
			_, _ = io.WriteString(w, `<D:version-control-response xmlns:D="DAV:"/>`)
		}
	}
}

func (f *strictVersionLifecycleFake) serveCheckoutBase(w http.ResponseWriter, r *http.Request, path string) {
	target := f.objects[path]
	if target == nil || !target.controlled {
		w.WriteHeader(http.StatusConflict)
		return
	}
	old := f.objects[target.current]
	target.checkedOut = true
	target.predecessors = []string{target.current}
	target.checkoutFork = old.checkoutFork
	target.checkinFork = old.checkinFork
	old.checkouts = []string{path}
	if f.fault != "missing-checkout-no-cache" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	status := http.StatusOK
	if f.fault == "checkout-204" {
		status = http.StatusNoContent
	}
	w.WriteHeader(status)
	if f.responseBody && status != http.StatusNoContent {
		if f.fault == "wrong-response-root" {
			_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		} else {
			_, _ = io.WriteString(w, `<D:checkout-response xmlns:D="DAV:"/>`)
		}
	}
}

func (f *strictVersionLifecycleFake) serveCheckinBase(w http.ResponseWriter, r *http.Request, path string) {
	target := f.objects[path]
	if target == nil || !target.controlled || !target.checkedOut {
		w.WriteHeader(http.StatusConflict)
		return
	}
	oldPath := target.current
	old := f.objects[oldPath]
	history := f.objects[target.historyPath]
	number := fmt.Sprintf("%d", len(history.versions)+1)
	newPath := target.historyPath + "/" + number
	predecessors := append([]string(nil), target.predecessors...)
	if len(predecessors) == 0 {
		predecessors = []string{oldPath}
	}
	newVersion := &strictVersionLifecycleFakeResource{
		body: target.body, color: target.color, typeInner: target.typeInner, version: true,
		historyPath: target.historyPath, name: number, predecessors: predecessors,
		checkoutFork: target.checkoutFork, checkinFork: target.checkinFork,
		collection: target.collection, profile: target.profile, bindingHistories: strictVersionLifecycleFakeBindings(target.bindingHistories),
	}
	if f.fault == "duplicate-version-name" {
		newVersion.name = old.name
	}
	f.objects[newPath] = newVersion
	history.versions = append(history.versions, newPath)
	old.successors = []string{newPath}
	old.checkouts = nil
	target.current = newPath
	target.checkedOut = f.fault == "checkin-left-checked-out"
	target.predecessors = nil
	if f.fault == "sentinel-mutation" {
		for candidate, resource := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				resource.body = "mutated"
				resource.color = "red"
			}
		}
	}
	if f.fault != "missing-checkin-no-cache" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	location := "http://" + r.Host + newPath
	if f.fault == "cross-origin-location" {
		location = strictVersionLifecycleFakeExternal(newPath)
	}
	if f.fault == "reused-location" {
		location = "http://" + r.Host + oldPath
	}
	if f.fault != "missing-location" {
		w.Header().Set("Location", location)
	}
	status := http.StatusCreated
	if f.fault == "status-200" {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if f.responseBody {
		if f.fault == "malformed-response" {
			_, _ = io.WriteString(w, `<D:checkin-response`)
		} else {
			_, _ = io.WriteString(w, `<D:checkin-response xmlns:D="DAV:"/>`)
		}
	}
}

func (f *strictVersionLifecycleFake) serveDeleteBase(w http.ResponseWriter, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "cleanup-refused" || f.fault == "history-delete-refused" && resource.history {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "cleanup-residual-sentinel" && strings.HasSuffix(path, "/sentinel.txt") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if resource.history {
		if f.fault != "residual-version" {
			for _, version := range resource.versions {
				delete(f.objects, version)
			}
		}
		delete(f.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	delete(f.objects, path)
	if resource.collection {
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, strings.TrimSuffix(path, "/")+"/") {
				delete(f.objects, candidate)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictVersionLifecycleFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.EscapedPath()
	if path == "/home" {
		path = "/home/"
	}
	f.requests = append(f.requests, r.Method+" "+path)
	body, _ := io.ReadAll(r.Body)
	f.exchanges = append(f.exchanges, strictVersionLifecycleFakeExchange{method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
	switch r.Method {
	case "OPTIONS":
		f.serveOptions(w, r)
	case "PROPFIND":
		f.servePropfind(w, r, path, body)
	case "PROPPATCH":
		f.serveProppatch(w, r, path, body)
	case "MKCOL":
		if f.fault == "mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.objects[path] != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := strictVersionLifecycleFakeParent(path)
		if parent != "/" && f.objects[parent] == nil && f.objects[strings.TrimSuffix(parent, "/")] == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.objects[path] = f.newResource(path, true)
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		f.servePut(w, r, path, body)
	case "GET":
		resource := f.objects[path]
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		value := resource.body
		if f.fault == "content-mutation" && resource.version && resource.name == "2" || f.fault == "old-content-mutation" && resource.version && resource.name == "1" {
			value = "mutated"
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, value)
	case "VERSION-CONTROL":
		f.serveVersionControl(w, r, path)
	case "CHECKOUT":
		f.serveCheckout(w, r, path)
	case "CHECKIN":
		f.serveCheckin(w, r, path)
	case "UNCHECKOUT":
		f.serveUncheckout(w, r, path)
	case "COPY":
		f.serveCopy(w, r, path)
	case "MOVE":
		f.serveMove(w, r, path)
	case "LOCK":
		f.serveLock(w, r, path)
	case "UNLOCK":
		f.serveUnlock(w, r, path)
	case "DELETE":
		f.serveDelete(w, r, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictVersionLifecycleFake) exchangeSnapshot() []strictVersionLifecycleFakeExchange {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]strictVersionLifecycleFakeExchange, len(f.exchanges))
	for index, exchange := range f.exchanges {
		out[index] = strictVersionLifecycleFakeExchange{method: exchange.method, path: exchange.path, body: append([]byte(nil), exchange.body...), header: exchange.header.Clone()}
	}
	return out
}

func (f *strictVersionLifecycleFake) counters() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	counts := map[string]int{"total": len(f.requests)}
	for _, request := range f.requests {
		method := strings.SplitN(request, " ", 2)[0]
		counts[method]++
	}
	return counts
}

func (f *strictVersionLifecycleFake) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects = map[string]*strictVersionLifecycleFakeResource{
		"/home/":             {collection: true},
		"/home/original.txt": {body: "original", color: "original"},
	}
	f.versionCalls = 0
	f.historyCalls = 0
}

func strictVersionLifecycleFakeClean(t *testing.T, fake *strictVersionLifecycleFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.objects) != 2 || fake.objects["/home/"] == nil || fake.objects["/home/original.txt"] == nil || fake.objects["/home/original.txt"].body != "original" || fake.objects["/home/original.txt"].color != "original" {
		t.Errorf("fake baseline was not restored: %+v", fake.objects)
	}
}
