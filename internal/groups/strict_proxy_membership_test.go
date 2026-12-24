package groups

import (
	"context"
	"fmt"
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

const (
	strictProxyFakeOwner = "/principals/alice/"
	strictProxyFakeUser2 = "/principals/bob/"
	strictProxyFakeRead  = "/principals/alice/calendar-proxy-read"
	strictProxyFakeWrite = "/principals/alice/calendar-proxy-write"
	strictProxyFakeOther = "/principals/charlie/"
)

type strictProxyFake struct {
	fault          string
	mu             sync.Mutex
	members        map[string][]string
	baseline       map[string][]string
	calendars      map[string]bool
	objects        map[string][]byte
	messages       map[string]map[string][]byte
	displaynames   map[string]string
	staleRead      bool
	removalSeen    bool
	removalCount   int
	invalidCount   int
	messageCounter int
	requests       int
	patches        int
	propfinds      int
	gets           int
	puts           int
	posts          int
	deletes        int
}

func newStrictProxyFake(fault string) *strictProxyFake {
	fake := &strictProxyFake{fault: fault, members: map[string][]string{
		strictProxyFakeRead:  {strictProxyFakeOther},
		strictProxyFakeWrite: {},
		strictProxyFakeOther: {},
	}}
	fake.calendars = map[string]bool{}
	fake.objects = map[string][]byte{}
	fake.messages = map[string]map[string][]byte{
		strictProxyFakeInbox:      {},
		strictProxyFakeOutbox:     {},
		strictProxyFakeUser2Inbox: {},
	}
	fake.displaynames = map[string]string{
		strictProxyFakeInbox:      "Alice Inbox",
		strictProxyFakeOutbox:     "Alice Outbox",
		strictProxyFakeUser2Inbox: "Bob Inbox",
	}
	if fault == "preexisting-indirect" {
		fake.members[strictProxyFakeOther] = []string{strictProxyFakeUser2}
	}
	if fault == "removal-unrelated" {
		fake.members[strictProxyFakeWrite] = []string{strictProxyFakeOther}
	}
	if fault == "invalid-cleanup-residual" {
		fake.members[strictProxyFakeRead] = append(fake.members[strictProxyFakeRead], strictProxyFakeWrite)
	}
	fake.baseline = map[string][]string{}
	for group, members := range fake.members {
		fake.baseline[group] = append([]string{}, members...)
	}
	return fake
}

func strictProxyFakeContains(hrefs []string, want string) bool {
	return strictHrefSetContains(hrefs, want)
}

func strictProxyFakeGroup(fake *strictProxyFake, href string) (string, bool) {
	for group := range fake.members {
		if strictSameHref(group, href) {
			return group, true
		}
	}
	return "", false
}

func strictProxyFakeReachable(fake *strictProxyFake, start, target string, directOnly bool) bool {
	visited := map[string]bool{}
	var visit func(string) bool
	visit = func(group string) bool {
		canonical := strictHrefPath(group)
		if visited[canonical] {
			return false
		}
		visited[canonical] = true
		members, ok := strictProxyFakeGroup(fake, group)
		if !ok {
			return false
		}
		for _, member := range fake.members[members] {
			if strictSameHref(member, target) {
				return true
			}
			if !directOnly {
				if _, ok := strictProxyFakeGroup(fake, member); ok && visit(member) {
					return true
				}
			}
		}
		return false
	}
	return visit(start)
}

func strictProxyFakeCycle(fake *strictProxyFake) bool {
	return strictProxyFakeContains(fake.members[strictProxyFakeRead], strictProxyFakeWrite) && strictProxyFakeContains(fake.members[strictProxyFakeWrite], strictProxyFakeRead)
}

func strictProxyFakeReverse(fake *strictProxyFake, local string) []string {
	if fake.fault == "direct-missing" {
		return nil
	}
	group := strictProxyFakeRead
	if local == "calendar-proxy-write-for" {
		group = strictProxyFakeWrite
	}
	reachable := strictProxyFakeReachable(fake, group, strictProxyFakeUser2, fake.fault == "indirect-missing")
	if !reachable && !(fake.removalSeen && fake.fault == "removal-reverse-stale") {
		return nil
	}
	if fake.fault == "duplicate-output" {
		return []string{strictProxyFakeOwner, strictProxyFakeOwner}
	}
	return []string{strictProxyFakeOwner}
}

func strictProxyFakeMemberships(fake *strictProxyFake) []string {
	var groups []string
	for group, members := range fake.members {
		if strictProxyFakeContains(members, strictProxyFakeUser2) {
			groups = append(groups, group)
		}
	}
	if fake.removalSeen && fake.fault == "removal-group-stale" {
		groups = append(groups, strictProxyFakeRead)
	}
	sort.Strings(groups)
	return groups
}

func strictProxyFakeProperty(space, local string, hrefs []string, present bool) (string, int) {
	prefix := "D"
	if space == calendarserverNS {
		prefix = "CS"
	}
	status := http.StatusNotFound
	if present {
		status = http.StatusOK
	}
	var body strings.Builder
	body.WriteString(`<` + prefix + `:` + local + ` xmlns:` + prefix + `="` + space + `">`)
	if present {
		for _, href := range hrefs {
			body.WriteString(`<D:href>` + xmlEsc(href) + `</D:href>`)
		}
	}
	body.WriteString(`</` + prefix + `:` + local + `>`)
	return body.String(), status
}

func strictProxyFakeMultistatus(w http.ResponseWriter, path string, properties []string, statuses []int) {
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:CS="` + csNS + `"><D:response><D:href>` + xmlEsc(path) + `</D:href>`)
	for index, property := range properties {
		status := statuses[index]
		text := "HTTP/1.1 200 OK"
		if status != http.StatusOK {
			text = "HTTP/1.1 404 Not Found"
		}
		body.WriteString(`<D:propstat><D:prop>` + property + `</D:prop><D:status>` + text + `</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response></D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func strictProxyFakePrincipalResponse(w http.ResponseWriter, path string, read, write bool) {
	marker := ""
	if read {
		marker = `<CS:calendar-proxy-read xmlns:CS="` + csNS + `"/>`
	}
	if write {
		marker = `<CS:calendar-proxy-write xmlns:CS="` + csNS + `"/>`
	}
	resource := `<D:resourcetype xmlns:D="DAV:" xmlns:CS="` + csNS + `"><D:principal/><D:collection/>` + marker + `</D:resourcetype>`
	strictProxyFakeMultistatus(w, path, []string{resource}, []int{http.StatusOK})
}

func (f *strictProxyFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	f.propfinds++
	user, _, _ := r.BasicAuth()
	if path == "/" && strings.Contains(string(body), "current-user-principal") {
		if f.fault == "second-user-missing" && user == "bob" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		principal := strictProxyFakeOwner
		if user == "bob" {
			principal = strictProxyFakeUser2
		}
		property := `<D:current-user-principal xmlns:D="DAV:"><D:href>` + principal + `</D:href></D:current-user-principal>`
		strictProxyFakeMultistatus(w, path, []string{property}, []int{http.StatusOK})
		return
	}
	if path == strictProxyFakeOwner && r.Header.Get("Depth") == "1" && strings.Contains(string(body), "resourcetype") {
		if f.fault == "children-missing" {
			strictProxyFakePrincipalResponse(w, path, true, false)
			return
		}
		var response strings.Builder
		response.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:CS="` + csNS + `">`)
		for _, item := range []struct {
			path  string
			read  bool
			write bool
		}{{strictProxyFakeOwner, false, false}, {strictProxyFakeRead, true, false}, {strictProxyFakeWrite, false, true}} {
			marker := ""
			if item.read {
				marker = `<CS:calendar-proxy-read/>`
			}
			if item.write {
				marker = `<CS:calendar-proxy-write/>`
			}
			response.WriteString(`<D:response><D:href>` + item.path + `</D:href><D:propstat><D:prop><D:resourcetype><D:principal/><D:collection/>` + marker + `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
		}
		response.WriteString(`</D:multistatus>`)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(response.String()))
		return
	}
	known := path == strictProxyFakeOwner || path == strictProxyFakeUser2 || path == strictProxyFakeOther || path == strictProxyFakeInbox || path == strictProxyFakeOutbox || f.calendars[path]
	_, group := strictProxyFakeGroup(f, path)
	if !known && !group {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "cycle-hang" && strictProxyFakeCycle(f) && strings.Contains(string(body), "calendar-proxy-") {
		<-r.Context().Done()
		return
	}
	if f.fault == "reverse-malformed" && strings.Contains(string(body), "calendar-proxy-") {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	var properties []string
	var statuses []int
	add := func(space, local string, hrefs []string, present bool) {
		property, status := strictProxyFakeProperty(space, local, hrefs, present)
		properties = append(properties, property)
		statuses = append(statuses, status)
	}
	if strings.Contains(string(body), "group-member-set") {
		add(davNamespace, "group-member-set", f.members[path], group)
	}
	if strings.Contains(string(body), "group-membership") {
		var hrefs []string
		if path == strictProxyFakeUser2 {
			hrefs = strictProxyFakeMemberships(f)
		}
		add(davNamespace, "group-membership", hrefs, known)
	}
	for _, local := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
		if strings.Contains(string(body), local) {
			var hrefs []string
			if path == strictProxyFakeUser2 && f.fault != "property-missing" {
				hrefs = strictProxyFakeReverse(f, local)
			}
			add(calendarserverNS, local, hrefs, known && f.fault != "property-missing")
		}
	}
	if strings.Contains(string(body), "current-user-privilege-set") {
		if f.fault == "privilege-malformed" {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`not-xml`))
			return
		}
		if f.fault == "privilege-baseline-hidden" && f.calendars[path] && !strictProxyFakeReachable(f, strictProxyFakeRead, strictProxyFakeUser2, false) && !strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "privilege-propstat-shape" {
			success, _ := strictProxyFakeProperty(davNamespace, "current-user-privilege-set", nil, true)
			missing, _ := strictProxyFakeProperty(davNamespace, "current-user-privilege-set", nil, false)
			properties = append(properties, success, missing)
			statuses = append(statuses, http.StatusOK, http.StatusNotFound)
		} else {
			properties = append(properties, strictProxyFakePrivilegeProperty(f, path))
			statuses = append(statuses, http.StatusOK)
		}
	}
	if len(properties) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	strictProxyFakeMultistatus(w, path, properties, statuses)
}

func (f *strictProxyFake) servePatch(w http.ResponseWriter, path string, body []byte) {
	f.patches++
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	nodes := strictSharingResourceChangeDescendants(root, davNamespace, "group-member-set")
	if len(nodes) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var members []string
	seen := map[string]bool{}
	duplicate := false
	for _, href := range strictXMLChildren(nodes[0], davNamespace, "href") {
		value := strings.TrimSpace(strictXMLText(href))
		canonical := strictHrefPath(value)
		duplicate = duplicate || seen[canonical]
		seen[canonical] = true
		members = append(members, value)
	}
	if f.fault == "duplicate-refused" && duplicate || f.fault == "proppatch-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "invalid-cleanup-residual" && f.invalidCount >= 5 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	removing := strictProxyFakeContains(f.members[path], strictProxyFakeUser2) && !strictProxyFakeContains(members, strictProxyFakeUser2)
	if removing {
		f.removalSeen = true
		f.removalCount++
	}
	if f.fault == "removal-refused" && removing && f.removalCount == 1 || f.fault == "removal-cleanup-residual" && f.removalCount >= 4 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	updated := map[string][]string{}
	for group, current := range f.members {
		updated[group] = current
	}
	updated[path] = members
	cycle := strictProxyFakeContains(updated[strictProxyFakeRead], strictProxyFakeWrite) && strictProxyFakeContains(updated[strictProxyFakeWrite], strictProxyFakeRead)
	if f.fault == "cycle-refused" && cycle {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "cleanup-residual" && strictProxyFakeCycle(f) && strictProxyMembershipEqual(members, f.baseline[path]) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "write-mutation" && strictProxyFakeContains(members, strictProxyFakeUser2) {
		f.members[path] = members
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.members[path] = members
	if removing && f.fault == "removal-unrelated-mutation" {
		other := strictProxyFakeWrite
		if path == strictProxyFakeWrite {
			other = strictProxyFakeRead
		}
		f.members[other] = append(f.members[other], strictProxyFakeOther)
	}
	property := `<D:group-member-set xmlns:D="DAV:"/>`
	strictProxyFakeMultistatus(w, path, []string{property}, []int{http.StatusOK})
}

func (f *strictProxyFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	path := r.URL.Path
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.serveInvalid(w, r, path, body) {
		return
	}
	if f.serveDenial(w, r, path, body) {
		return
	}
	if r.Method == "MKCALENDAR" && strings.HasPrefix(path, "/calendars/alice/") {
		if f.fault == "calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		f.displaynames[path] = "Strict proxy denial"
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.Method == "DELETE" && strings.HasPrefix(path, "/calendars/alice/") {
		if !f.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.calendars, path)
		delete(f.displaynames, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == "GET" && strings.HasPrefix(path, "/calendars/alice/") {
		if !f.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == "PROPFIND" {
		f.servePropfind(w, r, path, body)
		return
	}
	if r.Method == "PROPPATCH" {
		f.servePatch(w, path, body)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func runStrictProxyCase(t *testing.T, fake *strictProxyFake, id string) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	cl2, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2"})
	if err != nil {
		t.Fatal(err)
	}
	inbox := strictProxyFakeInbox
	if fake.fault == "schedule-missing" {
		inbox = ""
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"calendar-proxy": true, "calendar-access": true}, HasCalendarProxy: true, HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: strictProxyFakeOwner, HasSecondUser: true, CalendarUserAddresses: []string{"mailto:alice@example.test"}, ScheduleInboxURL: inbox, ScheduleOutboxURL: strictProxyFakeOutbox}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 73, FixturePrefixes: []string{strictProxyFakeOwner, "/calendars/alice/"}})
	registerProxy(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictProxyFakeClean(t *testing.T, fake *strictProxyFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for group, baseline := range fake.baseline {
		if !strictProxyMembershipEqual(fake.members[group], baseline) {
			t.Errorf("residual members for %s = %v, want %v", group, fake.members[group], baseline)
		}
	}
	if fake.propfinds == 0 {
		t.Errorf("request counts = patches %d propfinds %d", fake.patches, fake.propfinds)
	}
	if len(fake.calendars) != 0 {
		t.Errorf("residual calendars = %v", fake.calendars)
	}
	if len(fake.objects) != 0 {
		t.Errorf("residual objects = %v", fake.objects)
	}
	for collection, messages := range fake.messages {
		if len(messages) != 0 {
			t.Errorf("residual messages on %s = %v", collection, messages)
		}
	}
	if len(fake.displaynames) != 3 || fake.displaynames[strictProxyFakeInbox] != "Alice Inbox" || fake.displaynames[strictProxyFakeOutbox] != "Alice Outbox" || fake.displaynames[strictProxyFakeUser2Inbox] != "Bob Inbox" {
		t.Errorf("residual displaynames = %v", fake.displaynames)
	}
}

func TestStrictProxyMembershipCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		detail    string
		patches   int
		propfinds int
	}{
		{name: "default", detail: "direct/indirect membership and baseline-preserving verified cleanup completed", patches: 24, propfinds: 88},
		{name: "duplicate-output", fault: "duplicate-output", detail: "robustness duplicate policy", patches: 24, propfinds: 88},
		{name: "duplicate-refused", fault: "duplicate-refused", detail: "robustness policy", patches: 24, propfinds: 88},
		{name: "cycle-refused", fault: "cycle-refused", detail: "robustness cycle policy", patches: 24, propfinds: 86},
		{name: "cycle-hang", fault: "cycle-hang", detail: "robustness cycle policy", patches: 24, propfinds: 87},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			started := time.Now()
			result := runStrictProxyCase(t, fake, "19i.1-proxy-group-membership")
			if test.fault == "cycle-hang" && time.Since(started) > 4*time.Second {
				t.Errorf("cycle probe took %s, want a bounded single attempt", time.Since(started))
			}
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			for _, want := range []string{test.detail, "duplicate and cycle policies recorded separately as robustness observations"} {
				if !strings.Contains(result.Detail, want) {
					t.Errorf("detail = %q, want substring %q", result.Detail, want)
				}
			}
			strictProxyFakeClean(t, fake)
			if fake.patches == 0 {
				t.Error("compliant profile performed no membership writes")
			}
			if fake.patches != test.patches || fake.propfinds != test.propfinds {
				t.Errorf("request counts = patches %d propfinds %d, want %d/%d", fake.patches, fake.propfinds, test.patches, test.propfinds)
			}
		})
	}
}

func TestStrictProxyMembershipSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "second-user-missing", fault: "second-user-missing", detail: "second-user principal"},
		{name: "preexisting-indirect", fault: "preexisting-indirect", detail: "preexisting indirect membership"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.1-proxy-group-membership")
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictProxyFakeClean(t, fake)
		})
	}
}

func TestStrictProxyMembershipFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "children-missing", fault: "children-missing", detail: "child principals are unavailable"},
		{name: "direct-missing", fault: "direct-missing", detail: "owner presence = false, want true"},
		{name: "indirect-missing", fault: "indirect-missing", detail: "indirect-read reverse"},
		{name: "property-missing", fault: "property-missing", detail: "owner presence = false, want true"},
		{name: "reverse-malformed", fault: "reverse-malformed", detail: "character data outside the XML root"},
		{name: "proppatch-refused", fault: "proppatch-refused", detail: "was refused with HTTP 403"},
		{name: "write-mutation", fault: "write-mutation", detail: "but mutated members"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.1-proxy-group-membership")
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.fault == "cleanup-residual" {
				fake.mu.Lock()
				residual := strictProxyFakeCycle(fake)
				fake.mu.Unlock()
				if !residual {
					t.Fatal("cleanup fault left no residual cycle")
				}
				return
			}
			strictProxyFakeClean(t, fake)
		})
	}
}

func TestStrictProxyMembershipWriteResponse(t *testing.T) {
	other := &client.Response{Status: http.StatusMultiStatus, Body: []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictProxyFakeRead + `</D:href><D:propstat><D:prop><D:displayname/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)}
	accepted, err := strictProxyMembershipWriteAccepted(other, strictProxyFakeRead)
	if err != nil || accepted {
		t.Fatalf("unrelated successful propstat accepted = %v, err = %v", accepted, err)
	}
	duplicate := &client.Response{Status: http.StatusMultiStatus, Body: []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictProxyFakeRead + `</D:href><D:propstat><D:prop><D:group-member-set/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><D:group-member-set/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)}
	accepted, err = strictProxyMembershipWriteAccepted(duplicate, strictProxyFakeRead)
	if err == nil || accepted || !strings.Contains(err.Error(), "multiple successful target propstats") {
		t.Fatalf("duplicate target propstats accepted = %v, err = %v", accepted, err)
	}
}

func TestStrictProxyMembershipMultiset(t *testing.T) {
	if !strictProxyMembershipEqual([]string{"/a/", "/a/", "/b/"}, []string{"/b/", "/a/", "/a/"}) {
		t.Fatal("equivalent multisets differ")
	}
	if strictProxyMembershipEqual([]string{"/a/", "/a/"}, []string{"/a/"}) {
		t.Fatal("duplicate loss was accepted")
	}
	if got := fmt.Sprint(strictProxyMembershipMultiset([]string{"/a/", "/a/"})); got != "map[/a:2]" {
		t.Fatalf("multiset = %s", got)
	}
}
