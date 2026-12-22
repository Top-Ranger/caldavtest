package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictQuotaFake struct {
	mu              sync.Mutex
	collections     map[string]bool
	objects         map[string][]byte
	used            int64
	total           int64
	reportAvailable bool
	rejectPut       bool
	overReport      bool
	deleteIncreases bool
	requests        []string
	unexpected      []string
}

func newStrictQuotaFake() *strictQuotaFake {
	return &strictQuotaFake{
		collections:     map[string]bool{"/dav/": true},
		objects:         map[string][]byte{},
		total:           65536,
		reportAvailable: true,
	}
}

func (f *strictQuotaFake) quotaBody(path string) []byte {
	used := f.used
	if f.overReport && len(f.objects) != 0 {
		used = f.total + 1
	}
	available := f.total - used
	if available < 0 {
		available = 0
	}
	availableProp := `<D:propstat><D:prop><D:quota-available-bytes/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
	if f.reportAvailable {
		availableProp = `<D:propstat><D:prop><D:quota-available-bytes>` + strconv.FormatInt(available, 10) + `</D:quota-available-bytes></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	}
	return []byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + path + `</D:href><D:propstat><D:prop><D:quota-used-bytes>` + strconv.FormatInt(used, 10) + `</D:quota-used-bytes></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>` + availableProp + `</D:response></D:multistatus>`)
}

func (f *strictQuotaFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	path := r.URL.Path
	switch r.Method {
	case "MKCOL":
		if f.collections[path] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.collections[path] = true
		w.WriteHeader(http.StatusCreated)
	case "PROPFIND":
		if !f.collections[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(f.quotaBody(path))
	case http.MethodPut:
		if f.rejectPut {
			w.WriteHeader(http.StatusInsufficientStorage)
			return
		}
		parent := path[:strings.LastIndex(path, "/")+1]
		if !f.collections[strings.TrimSuffix(parent, "/")] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		old, exists := f.objects[path]
		newUsed := f.used - int64(len(old)) + int64(len(body))
		if newUsed > f.total {
			w.WriteHeader(http.StatusInsufficientStorage)
			return
		}
		f.objects[path] = append([]byte(nil), body...)
		f.used = newUsed
		if exists {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case http.MethodGet:
		if content, ok := f.objects[path]; ok {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		if f.collections[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case http.MethodDelete:
		if content, ok := f.objects[path]; ok {
			delete(f.objects, path)
			if f.deleteIncreases {
				f.used += int64(len(content))
			} else {
				f.used -= int64(len(content))
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.collections[path] {
			delete(f.collections, path)
			for objectPath, content := range f.objects {
				if strings.HasPrefix(objectPath, path+"/") {
					delete(f.objects, objectPath)
					f.used -= int64(len(content))
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		f.unexpected = append(f.unexpected, fmt.Sprintf("%s %s", r.Method, path))
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictQuotaFake) snapshot() ([]string, []string, int64, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...), append([]string(nil), f.unexpected...), f.used, len(f.objects), len(f.collections)
}

func runStrictQuotaFakeCase(t *testing.T, fake *strictQuotaFake) []harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"quota": true}, HasQuota: true, PlainHome: "/dav/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 73,
		FixturePrefixes: []string{"/dav/"},
	})
	registerStrictQuota(runner)
	runner.RunSelected(context.Background(), []string{"19g.1-quota-accounting"})
	return results.Snapshot()
}

func TestStrictQuotaAccountingEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name            string
		configure       func(*strictQuotaFake)
		want            harness.Status
		wantDetail      string
		wantRequests    int
		wantUsed        int64
		wantObjects     int
		wantCollections int
	}{
		{name: "compliant accounting", want: harness.StatusPass, wantDetail: "PUT create", wantRequests: 21, wantCollections: 1},
		{name: "available quota omitted", configure: func(f *strictQuotaFake) { f.reportAvailable = false }, want: harness.StatusPass, wantDetail: "available-delta=unreported", wantRequests: 21, wantCollections: 1},
		{name: "insufficient advertised quota", configure: func(f *strictQuotaFake) { f.total = 0 }, want: harness.StatusSkip, wantDetail: "too small for bounded accounting fixtures", wantRequests: 5, wantCollections: 1},
		{name: "control PUT refused", configure: func(f *strictQuotaFake) { f.rejectPut = true }, want: harness.StatusSkip, wantDetail: "server refuses fixture", wantRequests: 6, wantCollections: 1},
		{name: "used exceeds previous allocation", configure: func(f *strictQuotaFake) { f.overReport = true }, want: harness.StatusFail, wantDetail: "exceeds previous allocation", wantRequests: 10, wantObjects: 0, wantCollections: 1},
		{name: "DELETE increases usage", configure: func(f *strictQuotaFake) { f.deleteIncreases = true }, want: harness.StatusFail, wantDetail: "DELETE increased quota usage", wantRequests: 20, wantUsed: 4096, wantObjects: 0, wantCollections: 1},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictQuotaFake()
			if profile.configure != nil {
				profile.configure(fake)
			}
			items := runStrictQuotaFakeCase(t, fake)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			requests, unexpected, used, objects, collections := fake.snapshot()
			if len(requests) != profile.wantRequests {
				t.Errorf("requests = %q, want %d", requests, profile.wantRequests)
			}
			if len(unexpected) != 0 {
				t.Errorf("unexpected requests = %q", unexpected)
			}
			if used != profile.wantUsed || objects != profile.wantObjects || collections != profile.wantCollections {
				t.Errorf("residual used=%d objects=%d collections=%d, want %d/%d/%d", used, objects, collections, profile.wantUsed, profile.wantObjects, profile.wantCollections)
			}
		})
	}
}

func TestStrictQuotaAccountingOperationSequence(t *testing.T) {
	fake := newStrictQuotaFake()
	items := runStrictQuotaFakeCase(t, fake)
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v", items)
	}
	requests, _, _, _, _ := fake.snapshot()
	var operations []string
	for _, request := range requests {
		if strings.HasPrefix(request, "PUT ") || strings.HasPrefix(request, "DELETE ") || strings.HasPrefix(request, "GET ") {
			operations = append(operations, strings.SplitN(request, " ", 2)[0])
		}
	}
	want := []string{"PUT", "GET", "PUT", "GET", "DELETE", "GET", "DELETE", "GET", "DELETE", "GET", "DELETE", "GET"}
	if strings.Join(operations, ",") != strings.Join(want, ",") {
		t.Errorf("operations = %q, want %q", operations, want)
	}
}
