package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func TestStrictParseETag(t *testing.T) {
	for _, probe := range []struct {
		value  string
		opaque string
		strong bool
		valid  bool
	}{
		{value: `  "abc"  `, opaque: `"abc"`, strong: true, valid: true},
		{value: `""`, opaque: `""`, strong: true, valid: true},
		{value: `"a,b\\c"`, opaque: `"a,b\\c"`, strong: true, valid: true},
		{value: `W/"abc"`, opaque: `"abc"`, strong: false, valid: true},
		{value: `abc`, valid: false},
		{value: `w/"abc"`, valid: false},
		{value: `W/ "abc"`, valid: false},
		{value: `"a b"`, valid: false},
		{value: `"a"junk`, valid: false},
		{value: "\"a\x7fb\"", valid: false},
	} {
		opaque, strong, valid := strictParseETag(probe.value)
		if opaque != probe.opaque || strong != probe.strong || valid != probe.valid {
			t.Errorf("strictParseETag(%q) = %q, %v, %v; want %q, %v, %v", probe.value, opaque, strong, valid, probe.opaque, probe.strong, probe.valid)
		}
	}
}

func TestStrictETagVariantAndContentLine(t *testing.T) {
	base := []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:etag@example.test\r\nSUMMARY:Valid event\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	variant, ok := strictETagVariant(base, "SUMMARY", "Valid event", "Updated event")
	if !ok || !strings.Contains(string(variant), "SUMMARY:Updated\r\n  event\r\n") {
		t.Fatalf("folded variant = %q, %v", variant, ok)
	}
	if !strictHasContentLine(variant, "summary", "Updated event") {
		t.Fatal("unfolded case-insensitive property did not match")
	}
	if strictHasContentLine(variant, "SUMMARY", "Valid event") {
		t.Fatal("old value matched the updated variant")
	}
	if !strictHasContentLine([]byte("item1.fn;LANGUAGE=en:Alice Example\r\n"), "FN", "Alice Example") {
		t.Fatal("grouped vCard property with parameters did not match")
	}
	if _, ok := strictETagVariant(base, "LOCATION", "Valid event", "Updated event"); ok {
		t.Fatal("missing source property produced a variant")
	}
}

func TestStrictCheckPUTResponseETag(t *testing.T) {
	for _, probe := range []struct {
		name       string
		submitted  string
		stored     string
		putHeaders http.Header
		want       harness.Status
		wantNote   bool
	}{
		{name: "octet equal without validator", submitted: "same", stored: "same", putHeaders: http.Header{}, want: harness.StatusPass, wantNote: true},
		{name: "octet equal strong", submitted: "same", stored: "same", putHeaders: http.Header{"Etag": []string{`"v1"`}}, want: harness.StatusPass},
		{name: "octet equal weak", submitted: "same", stored: "same", putHeaders: http.Header{"Etag": []string{`W/"v1"`}}, want: harness.StatusPass, wantNote: true},
		{name: "normalized strong forbidden", submitted: "folded", stored: "unfolded", putHeaders: http.Header{"Etag": []string{`"v1"`}}, want: harness.StatusFail},
		{name: "normalized weak allowed", submitted: "folded", stored: "unfolded", putHeaders: http.Header{"Etag": []string{`W/"v1"`}}, want: harness.StatusPass},
		{name: "mismatched validator", submitted: "same", stored: "same", putHeaders: http.Header{"Etag": []string{`"other"`}}, want: harness.StatusFail},
		{name: "malformed validator", submitted: "same", stored: "same", putHeaders: http.Header{"Etag": []string{`v1`}}, want: harness.StatusFail},
		{name: "multiple validators", submitted: "same", stored: "same", putHeaders: http.Header{"Etag": []string{`"v1"`, `"v1"`}}, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				strictCheckPUTResponseETag(ht, "PUT", &client.Response{Headers: probe.putHeaders}, &client.Response{Headers: http.Header{"Etag": []string{`"v1"`}}, Body: []byte(probe.stored)}, []byte(probe.submitted))
			})
			if result.Status != probe.want {
				t.Fatalf("result = %+v, want %s", result, probe.want)
			}
			if probe.wantNote && !strings.Contains(result.Detail, "SHOULD") {
				t.Fatalf("detail = %q, want SHOULD note", result.Detail)
			}
		})
	}
}

func TestStrictETagProfilesEndToEnd(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	etags := map[string]string{}
	collections := map[string]bool{}
	version := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := strings.TrimSuffix(r.URL.Path, "/")
		body, exists := objects[path]
		switch r.Method {
		case "MKCALENDAR", "MKCOL":
			collections[path] = true
			w.WriteHeader(201)
		case "PUT":
			if validator := r.Header.Get("If-Match"); validator != "" && validator != etags[path] {
				w.WriteHeader(412)
				return
			}
			payload, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			lines := ical.Unfold(string(payload))
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				lines = lines[:len(lines)-1]
			}
			objects[path] = []byte(strings.Join(lines, "\r\n") + "\r\n")
			version++
			etags[path] = fmt.Sprintf(`"etag-%d"`, version)
			if exists {
				w.WriteHeader(204)
			} else {
				w.WriteHeader(201)
			}
		case "GET":
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("ETag", etags[path])
			w.WriteHeader(200)
			_, _ = w.Write(body)
		case "PROPFIND":
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href> %s </D:href><D:propstat><D:prop><D:getetag>  %s  </D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, etags[path])
		case "DELETE":
			delete(objects, path)
			delete(etags, path)
			delete(collections, path)
			prefix := path + "/"
			for candidate := range objects {
				if strings.HasPrefix(candidate, prefix) {
					delete(objects, candidate)
					delete(etags, candidate)
				}
			}
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}))
	defer srv.Close()
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		HasCalendar: true, CalendarHome: "/calendars/",
		HasAddressbook: true, AddressbookHome: "/addressbooks/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 30,
		FixturePrefixes: []string{"/calendars/", "/addressbooks/"},
	})
	registerStrictETags(runner)
	runner.RunSelected(context.Background(), []string{"19d.30-strong-calendar-address-entity-tags"})
	items := results.Snapshot()
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("ETag case result = %+v", items)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(objects) != 0 || len(collections) != 0 || len(etags) != 0 {
		t.Fatalf("fixtures leaked: objects=%v collections=%v etags=%v", objects, collections, etags)
	}
}
