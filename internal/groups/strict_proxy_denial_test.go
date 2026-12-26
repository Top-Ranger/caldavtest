package groups

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

const strictProxyFakeUser2Inbox = "/calendars/bob/inbox/"

func strictProxyFakeDenialCollection(fake *strictProxyFake, path string) bool {
	return fake.calendars[path] || path == strictProxyFakeInbox || path == strictProxyFakeOutbox || path == strictProxyFakeUser2Inbox
}

func strictProxyFakeNeedPrivileges(fake *strictProxyFake, w http.ResponseWriter, path, space, local string) {
	if fake.fault == "denial-hidden" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if fake.fault == "denial-malformed" {
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	target := path
	if fake.fault == "denial-wrong-target" {
		target = strictProxyFakeOther
	}
	if fake.fault == "denial-wrong-privilege" {
		space, local = davNamespace, "read-free-busy"
	}
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:need-privileges><D:resource><D:href>%s</D:href><D:privilege><%s:%s/></D:privilege></D:resource></D:need-privileges></D:error>`, xmlEsc(target), prefix, local)
}

func strictProxyFakeMessage(fake *strictProxyFake, path string) (string, []byte, bool) {
	for collection, messages := range fake.messages {
		if body, ok := messages[path]; ok {
			return collection, body, true
		}
	}
	return "", nil, false
}

func strictProxyFakeCollectionResponse(w http.ResponseWriter, collection string, members []string) {
	sort.Strings(members)
	var response strings.Builder
	response.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, href := range append([]string{collection}, members...) {
		response.WriteString(`<D:response><D:href>` + xmlEsc(href) + `</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	response.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(response.String()))
}

func (f *strictProxyFake) serveDenial(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	user, _, _ := r.BasicAuth()
	text := string(body)
	if r.Method == "PROPFIND" && path == strictProxyFakeUser2 && (strings.Contains(text, "calendar-user-address-set") || strings.Contains(text, "schedule-inbox-URL")) {
		f.propfinds++
		var property string
		if strings.Contains(text, "calendar-user-address-set") {
			property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>`
		} else if f.fault != "denial-schedule-discovery-missing" {
			property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + strictProxyFakeUser2Inbox + `</D:href></C:schedule-inbox-URL>`
		} else {
			property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
		}
		strictProxyFakeMultistatus(w, path, []string{property}, []int{http.StatusOK})
		return true
	}
	if r.Method == "PROPFIND" && f.fault == "denial-hidden" && strings.Contains(text, "current-user-privilege-set") && strictProxyFakeDenialCollection(f, path) {
		f.propfinds++
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if r.Method == "PROPFIND" && strictProxyFakeDenialCollection(f, path) && !strings.Contains(text, "current-user-privilege-set") && (strings.Contains(text, "resourcetype") || strings.Contains(text, "displayname")) {
		f.propfinds++
		readAccess := strictProxyFakeReachable(f, strictProxyFakeRead, strictProxyFakeUser2, false) || strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
		if user == "bob" && path != strictProxyFakeUser2Inbox && !readAccess && f.fault != "denial-get-accepted" {
			strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "read")
			return true
		}
		if r.Header.Get("Depth") == "1" {
			var members []string
			for href := range f.objects {
				if strings.HasPrefix(href, strings.TrimSuffix(path, "/")+"/") {
					members = append(members, href)
				}
			}
			for href := range f.messages[path] {
				members = append(members, href)
			}
			strictProxyFakeCollectionResponse(w, path, members)
			return true
		}
		resource := `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`
		displayname := `<D:displayname xmlns:D="DAV:">` + xmlEsc(f.displaynames[path]) + `</D:displayname>`
		strictProxyFakeMultistatus(w, path, []string{displayname, resource}, []int{http.StatusOK, http.StatusOK})
		return true
	}
	if strings.HasSuffix(path, ".ics") {
		switch r.Method {
		case "GET":
			f.gets++
			if content, ok := f.objects[path]; ok {
				readAccess := strictProxyFakeReachable(f, strictProxyFakeRead, strictProxyFakeUser2, false) || strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
				readAccess = readAccess || f.fault == "public-baseline" || f.removalSeen && f.fault == "removal-access-stale"
				if user != "alice" && !readAccess && f.fault != "denial-get-accepted" {
					strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "read")
					return true
				}
				w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(content)
				return true
			}
			if _, content, ok := strictProxyFakeMessage(f, path); ok {
				w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(content)
				return true
			}
			w.WriteHeader(http.StatusNotFound)
			return true
		case "PUT":
			f.puts++
			index := strings.LastIndex(path, "/")
			collection := strings.TrimSuffix(path[:index+1], "/")
			if !f.calendars[collection] {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
			writeAccess := strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
			writeAccess = writeAccess || f.removalSeen && f.fault == "removal-access-stale"
			_, existed := f.objects[path]
			if f.fault == "denial-create-mutation" && user != "alice" && !writeAccess && existed {
				strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "write")
				return true
			}
			accepted := f.fault == "denial-put-accepted" || f.fault == "denial-put-mutation" || f.fault == "denial-create-mutation"
			if user != "alice" && !writeAccess && !accepted {
				strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "write")
				return true
			}
			f.objects[path] = append([]byte{}, body...)
			if (f.fault == "denial-put-mutation" || f.fault == "denial-create-mutation") && user != "alice" {
				strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "write")
				return true
			}
			if existed {
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusCreated)
			}
			return true
		case "DELETE":
			f.deletes++
			if _, ok := f.objects[path]; ok {
				delete(f.objects, path)
				w.WriteHeader(http.StatusNoContent)
				return true
			}
			if collection, _, ok := strictProxyFakeMessage(f, path); ok {
				if f.fault == "denial-schedule-cleanup-residual" {
					w.WriteHeader(http.StatusForbidden)
					return true
				}
				delete(f.messages[collection], path)
				w.WriteHeader(http.StatusNoContent)
				return true
			}
			w.WriteHeader(http.StatusNotFound)
			return true
		case "PROPFIND":
			f.propfinds++
			content, object := f.objects[path]
			_, message, messageOK := strictProxyFakeMessage(f, path)
			if !object && !messageOK {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
			readAccess := strictProxyFakeReachable(f, strictProxyFakeRead, strictProxyFakeUser2, false) || strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
			if object && user == "bob" && !readAccess {
				strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "read")
				return true
			}
			if len(content) == 0 && len(message) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
			resource := `<D:resourcetype xmlns:D="DAV:"/>`
			strictProxyFakeMultistatus(w, path, []string{resource}, []int{http.StatusOK})
			return true
		}
	}
	if r.Method == "PROPPATCH" && strictProxyFakeDenialCollection(f, path) && strings.Contains(text, "displayname") {
		f.patches++
		root, err := strictParseXML(body)
		nodes := strictSharingResourceChangeDescendants(root, davNamespace, "displayname")
		if err != nil || len(nodes) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		writeAccess := strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
		accepted := f.fault == "denial-property-accepted" || f.fault == "denial-property-mutation"
		if user != "alice" && !writeAccess && !accepted {
			strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "write")
			return true
		}
		f.displaynames[path] = strictXMLText(nodes[0])
		if f.fault == "denial-property-mutation" && user != "alice" {
			strictProxyFakeNeedPrivileges(f, w, path, davNamespace, "write")
			return true
		}
		property := `<D:displayname xmlns:D="DAV:"/>`
		strictProxyFakeMultistatus(w, path, []string{property}, []int{http.StatusOK})
		return true
	}
	if r.Method == "POST" && path == strictProxyFakeOutbox {
		f.posts++
		writeAccess := strictProxyFakeReachable(f, strictProxyFakeWrite, strictProxyFakeUser2, false)
		if f.fault == "denial-outbox-mutation" && user != "alice" && !writeAccess {
			f.displaynames[strictProxyFakeOutbox] = "Changed by denied scheduling"
			strictProxyFakeNeedPrivileges(f, w, path, caldavNamespace, "schedule")
			return true
		}
		accepted := f.fault == "denial-schedule-accepted" || f.fault == "denial-schedule-mutation" || f.fault == "denial-schedule-cleanup-residual"
		if user != "alice" && !writeAccess && !accepted {
			strictProxyFakeNeedPrivileges(f, w, path, caldavNamespace, "schedule")
			return true
		}
		f.messageCounter++
		href := fmt.Sprintf("message-%d.ics", f.messageCounter)
		f.messages[strictProxyFakeOutbox][strictProxyFakeOutbox+href] = append([]byte{}, body...)
		f.messages[strictProxyFakeUser2Inbox][strictProxyFakeUser2Inbox+href] = append([]byte{}, body...)
		if (f.fault == "denial-schedule-mutation" || f.fault == "denial-schedule-cleanup-residual") && user != "alice" {
			strictProxyFakeNeedPrivileges(f, w, path, caldavNamespace, "schedule")
			return true
		}
		w.WriteHeader(http.StatusCreated)
		return true
	}
	return false
}

func TestStrictProxyDenialCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		patches   int
		propfinds int
		gets      int
		puts      int
		posts     int
		deletes   int
	}{
		{name: "default", patches: 8, propfinds: 61, gets: 14, puts: 3, posts: 2, deletes: 2},
		{name: "public-baseline", fault: "public-baseline", patches: 8, propfinds: 56, gets: 13, puts: 3, posts: 0, deletes: 2},
		{name: "existence-hiding", fault: "denial-hidden", patches: 8, propfinds: 61, gets: 14, puts: 3, posts: 2, deletes: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.3a-proxy-operational-denial")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "denial responses and content/property/namespace/scheduling non-mutation verified") {
				t.Errorf("detail = %q", result.Detail)
			}
			strictProxyFakeClean(t, fake)
			if fake.patches != test.patches || fake.propfinds != test.propfinds || fake.gets != test.gets || fake.puts != test.puts || fake.posts != test.posts || fake.deletes != test.deletes {
				t.Errorf("requests = patches %d propfinds %d gets %d puts %d posts %d deletes %d, want %d/%d/%d/%d/%d/%d", fake.patches, fake.propfinds, fake.gets, fake.puts, fake.posts, fake.deletes, test.patches, test.propfinds, test.gets, test.puts, test.posts, test.deletes)
			}
		})
	}
}

func TestStrictProxyDenialSkip(t *testing.T) {
	fake := newStrictProxyFake("denial-schedule-discovery-missing")
	result := runStrictProxyCase(t, fake, "19i.3a-proxy-operational-denial")
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "second-user") {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictProxyFakeClean(t, fake)
}

func TestStrictProxyDenialFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "wrong-target", fault: "denial-wrong-target", detail: "need-privileges does not identify"},
		{name: "wrong-privilege", fault: "denial-wrong-privilege", detail: "need-privileges does not identify"},
		{name: "malformed", fault: "denial-malformed", detail: "malformed error XML"},
		{name: "get-accepted", fault: "denial-get-accepted", detail: "status 200, want 403"},
		{name: "put-accepted", fault: "denial-put-accepted", detail: "status 204, want 403"},
		{name: "put-mutation", fault: "denial-put-mutation", detail: "changed the protected object content"},
		{name: "create-mutation", fault: "denial-create-mutation", detail: "changed calendar namespace members"},
		{name: "property-accepted", fault: "denial-property-accepted", detail: "status 207, want 403"},
		{name: "property-mutation", fault: "denial-property-mutation", detail: "changed calendar properties"},
		{name: "schedule-accepted", fault: "denial-schedule-accepted", detail: "status 201, want 403"},
		{name: "schedule-mutation", fault: "denial-schedule-mutation", detail: "changed scheduling members"},
		{name: "outbox-mutation", fault: "denial-outbox-mutation", detail: "changed outbox properties"},
		{name: "cleanup-residual", fault: "denial-schedule-cleanup-residual", detail: "deferred schedule cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.3a-proxy-operational-denial")
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			if test.fault == "denial-schedule-cleanup-residual" {
				fake.mu.Lock()
				residual := len(fake.messages[strictProxyFakeOutbox]) + len(fake.messages[strictProxyFakeUser2Inbox])
				fake.messages[strictProxyFakeOutbox] = map[string][]byte{}
				fake.messages[strictProxyFakeUser2Inbox] = map[string][]byte{}
				fake.mu.Unlock()
				if residual == 0 {
					t.Error("cleanup fault left no residual fixture messages")
				}
			}
			strictProxyFakeClean(t, fake)
		})
	}
}
