package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func TestStrictAgentIncrementalInboxGetGrowth(t *testing.T) {
	var mu sync.Mutex
	bodies := map[string][]byte{
		"/inbox/a.ics": []byte("old-a"),
		"/inbox/b.ics": []byte("old-b"),
	}
	etags := map[string]string{"/inbox/a.ics": `"1"`, "/inbox/b.ics": `"1"`}
	gets := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/inbox/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
			for path := range bodies {
				fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype/><D:getetag>%s</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, path, etags[path])
			}
			fmt.Fprint(w, `</D:multistatus>`)
		case "GET":
			gets[r.URL.Path]++
			body, exists := bodies[r.URL.Path]
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(200)
			_, _ = w.Write(body)
		default:
			w.WriteHeader(405)
		}
	}))
	defer server.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	tt := &harness.T{Client: cl, Feats: &discovery.Features{}, Fixtures: fixtures.NewRun(cl, 1, []string{"/"})}
	endpoint := &strictAgentEndpoint{client: cl, inbox: "/inbox/"}
	if err := endpoint.initializeOperations(context.Background(), tt); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 20; index++ {
		path := fmt.Sprintf("/inbox/m%02d.ics", index)
		mu.Lock()
		bodies[path] = []byte("new")
		etags[path] = `"1"`
		mu.Unlock()
		changes, err := endpoint.refreshInbox(context.Background(), tt)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes.added) != 1 || changes.added[0] != path {
			t.Fatalf("addition %d changes = %+v, want only %s", index, changes, path)
		}
	}
	mu.Lock()
	getTotal := 0
	for _, count := range gets {
		getTotal += count
	}
	mu.Unlock()
	if getTotal != 22 {
		t.Fatalf("GET count after 20 additions = %d, want 22 (2 initial + 20 new)", getTotal)
	}
	oldBody := strictAgentBody("uid", "ORGANIZER:mailto:organizer@example.test", "")
	newBody := []byte(strings.Replace(string(oldBody), "Agent baseline", "Changed baseline", 1))
	mu.Lock()
	bodies["/inbox/a.ics"] = newBody
	etags["/inbox/a.ics"] = `"2"`
	mu.Unlock()
	changes, err := endpoint.refreshInbox(context.Background(), tt)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes.changed) != 1 || changes.changed[0] != "/inbox/a.ics" {
		t.Fatalf("ETag change results = %+v, want changed a.ics", changes)
	}
	mu.Lock()
	getTotal = 0
	for _, count := range gets {
		getTotal += count
	}
	mu.Unlock()
	if getTotal != 23 {
		t.Fatalf("GET count after one changed ETag = %d, want 23", getTotal)
	}
	if _, err := endpoint.refreshInbox(context.Background(), tt); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	unchangedTotal := 0
	for _, count := range gets {
		unchangedTotal += count
	}
	mu.Unlock()
	if unchangedTotal != getTotal {
		t.Fatalf("unchanged refresh performed extra GETs: before=%d after=%d", getTotal, unchangedTotal)
	}
}
