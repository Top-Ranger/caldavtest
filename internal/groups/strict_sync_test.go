package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictValidSyncToken(t *testing.T) {
	for _, valid := range []string{"urn:uuid:12345", "https://example.test/sync/1", "mailto:sync@example.test", "custom:/state/1"} {
		if !strictValidSyncToken(valid) {
			t.Errorf("valid sync token %q was rejected", valid)
		}
	}
	for _, invalid := range []string{"", "relative/token", "urn:", "http://", "https:///path", "urn:uuid:bad token", " urn:uuid:trimmed", "urn:uuid:bad\ntoken"} {
		if strictValidSyncToken(invalid) {
			t.Errorf("invalid sync token %q was accepted", invalid)
		}
	}
}

func TestStrictExpectInitialSyncResponses(t *testing.T) {
	for _, probe := range []struct {
		name string
		body string
		want harness.Status
	}{
		{
			name: "property 404 is not a removed member",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href> https://example.test/col/a </D:href><D:propstat><D:prop><D:getetag/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`,
			want: harness.StatusPass,
		},
		{
			name: "response 404 is removed",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/a</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			want: harness.StatusFail,
		},
		{
			name: "wrong member set",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/b</D:href><D:propstat><D:prop><D:getetag>"x"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			want: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			ms, err := dav.ParseMultistatus([]byte(probe.body))
			if err != nil {
				t.Fatal(err)
			}
			result := runStrictHelper(t, func(ht *harness.T) {
				strictExpectInitialSyncResponses(ht, "initial", ms, "/col/a")
			})
			if result.Status != probe.want {
				t.Fatalf("result = %+v, want %s", result, probe.want)
			}
		})
	}
}

func TestStrictExpectRemovedSyncResponses(t *testing.T) {
	for _, probe := range []struct {
		name   string
		body   string
		want   []string
		status harness.Status
	}{
		{
			name: "single collection tombstone",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href> https://example.test/col/child </D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			want: []string{"/col/child"}, status: harness.StatusPass,
		},
		{
			name: "descendant tombstone is extra",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/child</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response><D:response><D:href>/col/child/nested</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			want: []string{"/col/child"}, status: harness.StatusFail,
		},
		{
			name: "tombstone with propstat",
			body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/child</D:href><D:propstat><D:prop><D:getetag/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			want: []string{"/col/child"}, status: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			ms, err := dav.ParseMultistatus([]byte(probe.body))
			if err != nil {
				t.Fatal(err)
			}
			result := runStrictHelper(t, func(ht *harness.T) {
				strictExpectRemovedSyncResponses(ht, "removed", ms, probe.want...)
			})
			if result.Status != probe.status {
				t.Fatalf("result = %+v, want %s", result, probe.status)
			}
		})
	}
}

func TestStrictExpectSubsequentSyncResponses(t *testing.T) {
	for _, probe := range []struct {
		name   string
		body   string
		status harness.Status
	}{
		{
			name:   "changed and removed sets",
			body:   `<D:multistatus xmlns:D="DAV:"><D:response><D:href>https://example.test/col/a</D:href><D:propstat><D:prop><D:getetag>"new"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>/col/b</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			status: harness.StatusPass,
		},
		{
			name:   "duplicate changed member",
			body:   `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/a</D:href><D:propstat><D:prop><D:getetag>"new"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>https://example.test/col/a</D:href><D:propstat><D:prop><D:getetag>"new"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>/col/b</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`,
			status: harness.StatusFail,
		},
		{
			name:   "unchanged member leaked",
			body:   `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/col/a</D:href><D:propstat><D:prop><D:getetag>"new"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>/col/b</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response><D:response><D:href>/col/c</D:href><D:propstat><D:prop><D:getetag>"same"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			status: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			ms, err := dav.ParseMultistatus([]byte(probe.body))
			if err != nil {
				t.Fatal(err)
			}
			result := runStrictHelper(t, func(ht *harness.T) {
				strictExpectSubsequentSyncResponses(ht, "subsequent", ms, []string{"/col/a"}, []string{"/col/b"})
			})
			if result.Status != probe.status {
				t.Fatalf("result = %+v, want %s", result, probe.status)
			}
		})
	}
}

type strictSyncEvent struct {
	revision int
	href     string
	removed  bool
}

type strictSyncFake struct {
	mu                    sync.Mutex
	collections           map[string]string
	objects               map[string][]byte
	aliases               map[string]string
	dead                  map[string]map[string]string
	events                map[string][]strictSyncEvent
	issued                map[string]map[string]int
	created               int
	binds                 int
	patches               int
	puts                  int
	mkcols                int
	revisions             int
	reportLevels          map[string]int
	unsupported           map[string]string
	unsupportedSuffix     string
	unsupportedReason     string
	honorLimits           bool
	disregardLimits       bool
	preserveCopyMoveToken bool
	refuseDead            bool
}

func newStrictSyncFake() *strictSyncFake {
	return &strictSyncFake{
		collections:  map[string]string{},
		objects:      map[string][]byte{},
		aliases:      map[string]string{},
		dead:         map[string]map[string]string{},
		events:       map[string][]strictSyncEvent{},
		issued:       map[string]map[string]int{},
		reportLevels: map[string]int{},
		unsupported:  map[string]string{},
	}
}

func (f *strictSyncFake) nextToken() string {
	f.revisions++
	return fmt.Sprintf("urn:uuid:sync-%d", f.revisions)
}

func (f *strictSyncFake) issueToken(path string) string {
	token := f.nextToken()
	f.collections[path] = token
	if f.issued[path] == nil {
		f.issued[path] = map[string]int{}
	}
	f.issued[path][token] = f.revisions
	return token
}

func (f *strictSyncFake) advanceParent(path, href string, removed bool) {
	for {
		index := strings.LastIndex(path, "/")
		if index <= 0 {
			return
		}
		parent := path[:index]
		if _, exists := f.collections[parent]; exists {
			f.issueToken(parent)
			f.events[parent] = append(f.events[parent], strictSyncEvent{revision: f.revisions, href: href, removed: removed})
		}
		path = parent
	}
}

func (f *strictSyncFake) advanceResource(path string) {
	f.advanceParent(path, path, false)
	for alias, target := range f.aliases {
		if target == path {
			f.advanceParent(alias, alias, false)
		}
	}
}

func (f *strictSyncFake) traversalBlocked(parent, candidate, level string) bool {
	if level != "infinite" {
		return false
	}
	for child := range f.unsupported {
		if child != parent && strings.HasPrefix(child, parent+"/") && strings.HasPrefix(candidate, child+"/") {
			return true
		}
	}
	return false
}

func (f *strictSyncFake) ifMatches(header string) (bool, error) {
	if header == "" {
		return true, nil
	}
	if !strings.HasPrefix(header, "<") {
		return false, fmt.Errorf("missing resource tag")
	}
	tagEnd := strings.Index(header, ">")
	if tagEnd < 0 {
		return false, fmt.Errorf("unterminated resource tag")
	}
	collection := strings.TrimSuffix(header[1:tagEnd], "/")
	rest := strings.TrimSpace(header[tagEnd+1:])
	if len(rest) < 4 || !strings.HasPrefix(rest, "(<") || !strings.HasSuffix(rest, ">)") {
		return false, fmt.Errorf("invalid tagged condition")
	}
	token := rest[2 : len(rest)-2]
	current, exists := f.collections[collection]
	return exists && token != "" && current == token, nil
}

func (f *strictSyncFake) latestRevision(path, href string) int {
	revision := 0
	for _, event := range f.events[path] {
		if event.href == href && event.revision > revision {
			revision = event.revision
		}
	}
	return revision
}

func (f *strictSyncFake) tokenAtRevision(path string, revision int) string {
	for token, candidate := range f.issued[path] {
		if candidate == revision {
			return token
		}
	}
	return ""
}

func (f *strictSyncFake) writeReportResult(w http.ResponseWriter, event strictSyncEvent, level string) {
	if reason := f.unsupported[event.href]; level == "infinite" && reason != "" && !event.removed {
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:%s/></D:error></D:response>`, event.href, reason)
		return
	}
	if event.removed {
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response>`, event.href)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"member"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, event.href)
}

func (f *strictSyncFake) serveReport(w http.ResponseWriter, r *http.Request, path, token string, collectionExists bool) {
	if !collectionExists {
		w.WriteHeader(404)
		return
	}
	if f.unsupported[path] == "supported-report" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(403)
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:supported-report/></D:error>`)
		return
	}
	payload, _ := io.ReadAll(r.Body)
	var request struct {
		Token string `xml:"sync-token"`
		Level string `xml:"sync-level"`
		Limit *struct {
			NResults int `xml:"nresults"`
		} `xml:"limit"`
	}
	if err := xml.Unmarshal(payload, &request); err != nil {
		w.WriteHeader(400)
		return
	}
	f.reportLevels[request.Level]++
	revision := 0
	if request.Token != "" {
		var valid bool
		revision, valid = f.issued[path][request.Token]
		if !valid {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(403)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:valid-sync-token/></D:error>`)
			return
		}
	}
	var results []strictSyncEvent
	if request.Token == "" {
		prefix := path + "/"
		add := func(candidate string) {
			if candidate == path || !strings.HasPrefix(candidate, prefix) {
				return
			}
			remainder := strings.TrimPrefix(candidate, prefix)
			if f.traversalBlocked(path, candidate, request.Level) {
				return
			}
			if request.Level != "infinite" && strings.Contains(remainder, "/") {
				return
			}
			results = append(results, strictSyncEvent{revision: f.latestRevision(path, candidate), href: candidate})
		}
		for candidate := range f.objects {
			add(candidate)
		}
		for candidate := range f.aliases {
			add(candidate)
		}
		for candidate := range f.collections {
			add(candidate)
		}
	} else {
		latest := map[string]strictSyncEvent{}
		for _, event := range f.events[path] {
			if event.revision <= revision {
				continue
			}
			relative := strings.TrimPrefix(event.href, path+"/")
			if request.Level != "infinite" && strings.Contains(relative, "/") {
				continue
			}
			if f.traversalBlocked(path, event.href, request.Level) {
				continue
			}
			latest[event.href] = event
		}
		for _, event := range latest {
			results = append(results, event)
		}
	}
	truncated := false
	if request.Limit != nil && len(results) > request.Limit.NResults && !f.disregardLimits {
		if request.Limit.NResults <= 0 || !f.honorLimits {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(507)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:number-of-matches-within-limits/></D:error>`)
			return
		}
		sort.Slice(results, func(i, j int) bool {
			if results[i].revision == results[j].revision {
				return results[i].href < results[j].href
			}
			return results[i].revision < results[j].revision
		})
		results = results[:request.Limit.NResults]
		token = f.tokenAtRevision(path, results[len(results)-1].revision)
		if token == "" {
			w.WriteHeader(500)
			return
		}
		truncated = true
	} else {
		sort.Slice(results, func(i, j int) bool { return results[i].href < results[j].href })
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:sync-token>`+token+`</D:sync-token>`)
	for _, event := range results {
		f.writeReportResult(w, event, request.Level)
	}
	if truncated {
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status><D:error><D:number-of-matches-within-limits/></D:error></D:response>`, path)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictSyncFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	token, collectionExists := f.collections[path]
	target := path
	if aliasTarget, ok := f.aliases[path]; ok {
		target = aliasTarget
	}
	body, objectExists := f.objects[target]
	switch r.Method {
	case "MKCALENDAR", "MKCOL":
		if r.Method == "MKCOL" {
			f.mkcols++
		}
		matches, err := f.ifMatches(r.Header.Get("If"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if !matches {
			w.WriteHeader(412)
			return
		}
		f.created++
		f.issueToken(path)
		f.dead[path] = map[string]string{}
		if f.unsupportedSuffix != "" && strings.HasSuffix(path, f.unsupportedSuffix) {
			reason := f.unsupportedReason
			if reason == "" {
				reason = "supported-report"
			}
			f.unsupported[path] = reason
		}
		if r.Method == "MKCOL" {
			f.advanceParent(path, path, false)
		}
		w.WriteHeader(201)
	case "PUT":
		f.puts++
		matches, err := f.ifMatches(r.Header.Get("If"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if !matches {
			w.WriteHeader(412)
			return
		}
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		f.objects[target] = payload
		f.advanceResource(target)
		if objectExists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "PROPFIND":
		if !collectionExists && !objectExists {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		allprop := bytes.Contains(payload, []byte("allprop"))
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href> %s </D:href>`, path)
		if collectionExists && f.unsupported[path] != "supported-report" {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype><D:supported-report-set><D:supported-report><D:report><D:sync-collection/></D:report></D:supported-report></D:supported-report-set>`)
			if !allprop {
				_, _ = fmt.Fprint(w, `<D:sync-token>`+token+`</D:sync-token>`)
			}
			_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
			for _, property := range []string{"before", "after"} {
				value, present := f.dead[path][property]
				status := "HTTP/1.1 404 Not Found"
				if present {
					status = "HTTP/1.1 200 OK"
				}
				_, _ = fmt.Fprintf(w, `<D:propstat><D:prop><X:%s>%s</X:%s></D:prop><D:status>%s</D:status></D:propstat>`, property, value, property, status)
			}
		} else {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><D:supported-report-set/><D:sync-token/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
		}
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	case "PROPPATCH":
		f.patches++
		payload, _ := io.ReadAll(r.Body)
		requestBody := string(payload)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>%s</D:href>`, path)
		if strings.Contains(requestBody, "sync-token") {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><D:sync-token/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:cannot-modify-protected-property/></D:error></D:propstat>`)
			if strings.Contains(requestBody, "X:before") {
				_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:before/></D:prop><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:propstat>`)
			}
			if strings.Contains(requestBody, "X:after") {
				_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:after/></D:prop><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:propstat>`)
			}
		} else {
			if f.refuseDead {
				_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:before/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat>`)
				_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
				return
			}
			f.dead[path]["before"] = "old"
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:before>old</X:before></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
		}
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	case "BIND":
		f.binds++
		payload, _ := io.ReadAll(r.Body)
		var request struct {
			Segment string `xml:"segment"`
			Href    string `xml:"href"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		targetURL, err := url.Parse(request.Href)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		bindTarget := strings.TrimSuffix(targetURL.Path, "/")
		if _, exists := f.objects[bindTarget]; !exists {
			w.WriteHeader(404)
			return
		}
		alias := path + "/" + request.Segment
		f.aliases[alias] = bindTarget
		f.advanceParent(alias, alias, false)
		w.WriteHeader(201)
	case "COPY", "MOVE":
		if !collectionExists {
			w.WriteHeader(404)
			return
		}
		destinationURL, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		destination := strings.TrimSuffix(destinationURL.Path, "/")
		if _, present := f.collections[destination]; present {
			w.WriteHeader(412)
			return
		}
		f.created++
		if f.preserveCopyMoveToken {
			f.collections[destination] = token
			if f.issued[destination] == nil {
				f.issued[destination] = map[string]int{}
			}
			f.issued[destination][token] = f.revisions
		} else {
			f.issueToken(destination)
		}
		f.dead[destination] = map[string]string{}
		prefix := path + "/"
		moved := []string{}
		for candidate, payload := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				f.objects[destination+strings.TrimPrefix(candidate, path)] = payload
				moved = append(moved, candidate)
			}
		}
		if r.Method == "MOVE" {
			for _, candidate := range moved {
				delete(f.objects, candidate)
			}
			delete(f.collections, path)
			delete(f.dead, path)
		}
		w.WriteHeader(201)
	case "REPORT":
		f.serveReport(w, r, path, token, collectionExists)
	case "GET":
		if objectExists {
			w.WriteHeader(200)
			_, _ = w.Write(body)
			return
		}
		if !collectionExists {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	case "DELETE":
		if _, aliased := f.aliases[path]; aliased {
			f.advanceParent(path, path, true)
			delete(f.aliases, path)
			w.WriteHeader(204)
			return
		}
		if collectionExists || objectExists {
			f.advanceParent(path, path, true)
		}
		delete(f.collections, path)
		delete(f.objects, path)
		delete(f.dead, path)
		delete(f.unsupported, path)
		prefix := path + "/"
		for candidate := range f.collections {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.collections, candidate)
				delete(f.dead, candidate)
				delete(f.unsupported, candidate)
			}
		}
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		for candidate := range f.aliases {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.aliases, candidate)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func TestStrictInfiniteSyncNestedChangesEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.18-infinite-sync-nested-changes")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("infinite sync nested changes result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 4 || fake.reportLevels["1"] != 1 || fake.reportLevels["infinite"] != 4 {
		t.Fatalf("created=%d report levels=%v; want 4, one level-1 report, and four infinite reports", fake.created, fake.reportLevels)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictInfiniteSyncUnsupportedChildEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name     string
		setup    func(*strictSyncFake)
		want     harness.Status
		levelOne int
		note     string
	}{
		{
			name: "report not supported",
			setup: func(fake *strictSyncFake) {
				fake.unsupportedSuffix = "/unsupported"
			},
			want: harness.StatusPass,
			note: "DAV:supported-report",
		},
		{
			name: "traversal refused",
			setup: func(fake *strictSyncFake) {
				fake.unsupportedSuffix = "/unsupported"
				fake.unsupportedReason = "sync-traversal-supported"
			},
			want:     harness.StatusPass,
			levelOne: 2,
			note:     "DAV:sync-traversal-supported",
		},
		{
			name:     "traversal honored",
			want:     harness.StatusSkip,
			levelOne: 2,
			note:     "negative refusal variant not applicable",
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictSyncFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictSyncFakeCase(t, "19d.18a-infinite-sync-unsupported-child", setups...)
			if len(items) != 1 || items[0].Status != probe.want || !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("unsupported child result = %+v, want status %s and note %q", items, probe.want, probe.note)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.created != 6 || fake.reportLevels["infinite"] != 2 || fake.reportLevels["1"] != probe.levelOne {
				t.Fatalf("created=%d report levels=%v; want 6, two infinite reports, and %d level-1 reports", fake.created, fake.reportLevels, probe.levelOne)
			}
			if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 || len(fake.unsupported) != 0 {
				t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v unsupported=%v", fake.collections, fake.dead, fake.objects, fake.unsupported)
			}
		})
	}
}

func TestStrictSyncLimitCannotApplyEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name      string
		honor     bool
		disregard bool
		want      harness.Status
		note      string
	}{
		{name: "limit refused", want: harness.StatusPass, note: "12 precondition failures, 0 honored truncation responses and 0 disregarded limits"},
		{name: "limit honored", honor: true, want: harness.StatusSkip, note: "negative failure variant not applicable"},
		{name: "limit disregarded", disregard: true, want: harness.StatusSkip, note: "disregarding the limit"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSyncFakeCase(t, "19d.20a-sync-limit-cannot-apply", func(fake *strictSyncFake) {
				fake.honorLimits = probe.honor
				fake.disregardLimits = probe.disregard
			})
			if len(items) != 1 || items[0].Status != probe.want || !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("sync limit result = %+v, want status %s and note %q", items, probe.want, probe.note)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.created != 3 || fake.reportLevels["1"] != 12 {
				t.Fatalf("created=%d report levels=%v; want 3 collections and twelve level-1 reports", fake.created, fake.reportLevels)
			}
			if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
				t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
			}
		})
	}
}

func runStrictSyncFakeCase(t *testing.T, id string, setups ...func(*strictSyncFake)) (*strictSyncFake, []harness.Result) {
	t.Helper()
	fake := newStrictSyncFake()
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"sync-collection": true, "bind": true},
		HasSync:   true, HasBind: true, HasCalendar: true, CalendarHome: "/calendars/",
		HasAddressbook: true, AddressbookHome: "/addressbooks/", PlainHome: "/plain/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/addressbooks/", "/plain/"},
	})
	registerStrictSync(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictSyncIfHeader(t *testing.T) {
	got := strictSyncIfHeader(" /dav/collection/ ", "urn:uuid:current")
	want := "</dav/collection/> (<urn:uuid:current>)"
	if got != want {
		t.Fatalf("If header = %q, want %q", got, want)
	}
}

func TestStrictProtectedSyncTokenEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.34a-proppatch-sync-token-protected")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("protected sync-token result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 3 || fake.patches != 12 {
		t.Fatalf("created collections = %d, PROPPATCH requests = %d; want 3 and 12", fake.created, fake.patches)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictProtectedSyncTokenDeadPropertyRefusalSkipsAfterMandatoryProbes(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.34a-proppatch-sync-token-protected", func(fake *strictSyncFake) {
		fake.refuseDead = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "SHOULD") {
		t.Fatalf("protected sync-token refusal result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 3 || fake.patches != 9 {
		t.Fatalf("created collections = %d, PROPPATCH requests = %d; want 3 and 9 mandatory-plus-optional probes", fake.created, fake.patches)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictSyncCopyMoveEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name     string
		preserve bool
		note     string
	}{
		{name: "distinct tokens"},
		{name: "same opaque token", preserve: true, note: "same opaque token"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictSyncFake)
			if probe.preserve {
				setups = append(setups, func(fake *strictSyncFake) {
					fake.preserveCopyMoveToken = true
				})
			}
			fake, items := runStrictSyncFakeCase(t, "19d.34-sync-token-allprop-copy-move", setups...)
			if len(items) != 1 || items[0].Status != harness.StatusPass || probe.note != "" && !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("sync COPY/MOVE result = %+v", items)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.created != 12 || fake.patches != 0 {
				t.Fatalf("created collections = %d, PROPPATCH requests = %d; want 12 and 0", fake.created, fake.patches)
			}
			if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
				t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
			}
		})
	}
}

func TestStrictCurrentSyncTokenIfEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.21-current-sync-token-if-header")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("current sync-token If result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 4 || fake.patches != 0 {
		t.Fatalf("created collections = %d, PROPPATCH requests = %d; want 4 and 0", fake.created, fake.patches)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictStaleSyncTokenIfEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.21a-stale-sync-token-if-header")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("stale sync-token If result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 3 || fake.patches != 0 || fake.puts != 12 || fake.mkcols != 3 {
		t.Fatalf("created=%d patches=%d puts=%d mkcols=%d; want 3, 0, 12, 3", fake.created, fake.patches, fake.puts, fake.mkcols)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictInitialFullSyncEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.23-initial-full-synchronization")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("initial full sync result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 4 || fake.reportLevels["1"] != 3 || fake.reportLevels["infinite"] != 3 {
		t.Fatalf("created=%d report levels=%v; want 4 and three reports at each level", fake.created, fake.reportLevels)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictInfiniteSyncCollectionDeletionEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.25-infinite-sync-collection-deletion")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("infinite sync deletion result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 4 || fake.reportLevels["infinite"] != 2 {
		t.Fatalf("created=%d report levels=%v; want 4 and two infinite reports", fake.created, fake.reportLevels)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v", fake.collections, fake.dead, fake.objects)
	}
}

func TestStrictSubsequentSyncCoalescingEndToEnd(t *testing.T) {
	fake, items := runStrictSyncFakeCase(t, "19d.24-subsequent-sync-coalescing")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("subsequent sync coalescing result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created != 3 || fake.reportLevels["1"] != 7 || fake.binds != 1 {
		t.Fatalf("created=%d reports=%v binds=%d; want 3, seven level-1 reports, and one BIND", fake.created, fake.reportLevels, fake.binds)
	}
	if len(fake.collections) != 0 || len(fake.dead) != 0 || len(fake.objects) != 0 || len(fake.aliases) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v objects=%v aliases=%v", fake.collections, fake.dead, fake.objects, fake.aliases)
	}
}
