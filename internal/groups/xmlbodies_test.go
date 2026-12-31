package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

// unboundPrefixes returns element/attribute prefixes used in an XML document
// without a namespace declaration. Go's decoder tolerates these (it reports
// the bare prefix as the namespace), but namespace-strict parsers such as
// Python's expat or libxml2 reject the document.
func unboundPrefixes(body []byte) (unbound []string, wellFormed bool) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	seen := map[string]bool{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return unbound, false
		}
		if se, ok := tok.(xml.StartElement); ok {
			names := []xml.Name{se.Name}
			for _, a := range se.Attr {
				if a.Name.Space != "xmlns" && a.Name.Local != "xmlns" {
					names = append(names, a.Name)
				}
			}
			for _, n := range names {
				// A bound namespace is a URI (contains ':' or '/'); an unbound
				// prefix is reported verbatim.
				if n.Space != "" && n.Space != "xml" && !strings.ContainsAny(n.Space, ":/") && !seen[n.Space] {
					seen[n.Space] = true
					unbound = append(unbound, n.Space)
				}
			}
		}
	}
	return unbound, true
}

func TestUnboundPrefixes(t *testing.T) {
	if u, ok := unboundPrefixes([]byte(`<a xmlns="DAV:"><D:b/></a>`)); !ok || len(u) != 1 || u[0] != "D" {
		t.Errorf("got %v %v", u, ok)
	}
	if u, ok := unboundPrefixes([]byte(`<D:a xmlns:D="DAV:" xmlns:C="urn:x"><C:b D:c="1"/></D:a>`)); !ok || len(u) != 0 {
		t.Errorf("got %v %v", u, ok)
	}
}

// TestRequestBodiesNamespaceBound runs every case against a trivial fake
// server and checks that no XML request body uses an undeclared prefix.
func TestRequestBodiesNamespaceBound(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	type rec struct{ method, path string }
	bad := map[string]rec{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) > 0 && bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
			if u, ok := unboundPrefixes(body); ok && len(u) > 0 {
				mu.Lock()
				bad[string(body)] = rec{r.Method, r.URL.Path}
				mu.Unlock()
			}
		}
		switch r.Method {
		case "PROPFIND", "REPORT":
			w.WriteHeader(207)
			w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"/>`))
		case "MKCOL", "MKCALENDAR", "PUT":
			w.WriteHeader(201)
		case "DELETE":
			w.WriteHeader(204)
		default:
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()

	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]bool{}
	for _, k := range []string{"acl", "addressbook", "bind", "calendar-access", "calendar-proxy",
		"dav:basicsearch", "ordered-collections", "quota", "redirectrefs", "sync-collection", "version-control"} {
		tokens[k] = true
	}
	allow := map[string]bool{}
	for _, m := range []string{"LOCK", "UNLOCK", "PROPFIND", "PROPPATCH", "REPORT", "MKCALENDAR", "MKCOL", "COPY", "MOVE", "PATCH", "SEARCH", "ACL", "BIND", "UNBIND", "POST"} {
		allow[m] = true
	}
	feats := &discovery.Features{
		DAVTokens: tokens, Allow: allow,
		HasCalendar: true, HasAddressbook: true, HasACL: true, HasVersioning: true,
		HasCheckout: true, HasCheckin: true, HasCalendarProxy: true, HasSync: true,
		HasDASL: true, HasBind: true, HasOrdered: true, HasRedirectRefs: true, HasQuota: true,
		CurrentPrincipal:   "/dav/alice/",
		CalendarHomeSet:    []string{"/dav/alice/calendars/"},
		AddressbookHomeSet: []string{"/dav/alice/contacts/"},
		CalendarHome:       "/dav/alice/calendars/", AddressbookHome: "/dav/alice/contacts/",
		ScheduleInboxURL: "/dav/alice/inbox/", ScheduleOutboxURL: "/dav/alice/outbox/",
		CalendarUserAddresses: []string{"mailto:alice@example.com"},
		PrincipalCollections:  []string{"/dav/principals/"},
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: feats, Parallel: 8, Timeout: 90 * time.Second,
		Results: &harness.Results{}, Seed: 1, FixturePrefixes: []string{"/dav/"},
	})
	Register(runner)
	runner.Run(context.Background())

	mu.Lock()
	defer mu.Unlock()
	var msgs []string
	for body, r := range bad {
		if len(body) > 200 {
			body = body[:200]
		}
		msgs = append(msgs, r.method+" "+r.path+": "+body)
	}
	sort.Strings(msgs)
	for _, m := range msgs {
		t.Errorf("request body uses undeclared namespace prefix: %s", m)
	}
}
