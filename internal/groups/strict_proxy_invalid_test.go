package groups

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictProxyInvalidErrorXML(target string) string {
	return `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + xmlEsc(target) + `</D:href><D:privilege><D:write/></D:privilege></D:resource></D:need-privileges></D:error>`
}

func strictProxyInvalidMultistatus(w http.ResponseWriter, target, errorTarget string, codes []int, withError, duplicate bool) {
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for response := 0; response < 2; response++ {
		if response == 1 && !duplicate {
			break
		}
		body.WriteString(`<D:response><D:href>` + xmlEsc(target) + `</D:href>`)
		for _, code := range codes {
			body.WriteString(`<D:propstat><D:prop><D:group-member-set/></D:prop><D:status>`)
			body.WriteString(fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code)))
			body.WriteString(`</D:status>`)
			if withError {
				body.WriteString(strictProxyInvalidErrorXML(errorTarget))
			}
			body.WriteString(`</D:propstat>`)
		}
		body.WriteString(`</D:response>`)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func strictProxyInvalidMutate(fake *strictProxyFake, path string) {
	if !strictProxyFakeContains(fake.members[path], strictProxyFakeUser2) {
		fake.members[path] = append(fake.members[path], strictProxyFakeUser2)
	}
}

func (f *strictProxyFake) serveInvalid(w http.ResponseWriter, r *http.Request, path string, body []byte) bool {
	text := string(body)
	if r.Method == "PROPFIND" && f.fault == "invalid-privilege-hidden" && (path == strictProxyFakeRead || path == strictProxyFakeWrite) && strings.Contains(text, "current-user-privilege-set") {
		f.propfinds++
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if r.Method != "PROPPATCH" {
		return false
	}
	_, group := strictProxyFakeGroup(f, path)
	if !group {
		return false
	}
	user, _, _ := r.BasicAuth()
	root, _ := strictParseXML(body)
	nodes := strictSharingResourceChangeDescendants(root, davNamespace, "group-member-set")
	ownerInvalid := strings.Contains(text, "/calendars/alice/") || strings.Contains(text, "mailto:caldavtest-invalid@example.invalid") || strings.Contains(text, "/missing-principal") || len(nodes) > 1
	if user == "alice" && !ownerInvalid {
		return false
	}
	f.patches++
	f.invalidCount++
	if user != "alice" {
		if f.fault == "invalid-high-level-400" {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		if f.fault == "invalid-high-level" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(strictProxyInvalidErrorXML(path)))
			return true
		}
		codes := []int{http.StatusForbidden}
		withError := true
		errorTarget := path
		switch f.fault {
		case "invalid-unauthorized-accepted":
			codes = []int{http.StatusOK}
			withError = false
			strictProxyInvalidMutate(f, path)
		case "invalid-unauthorized-missing-error":
			withError = false
		case "invalid-unauthorized-wrong-target":
			errorTarget = strictProxyFakeOther
		case "invalid-unauthorized-partial":
			strictProxyInvalidMutate(f, path)
		}
		strictProxyInvalidMultistatus(w, path, errorTarget, codes, withError, false)
		return true
	}
	if f.fault == "invalid-high-level" {
		w.WriteHeader(http.StatusConflict)
		return true
	}
	if f.fault == "invalid-high-level-400" {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	if f.fault == "invalid-malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return true
	}
	atomic := len(nodes) > 1
	codes := []int{http.StatusConflict}
	if atomic {
		codes = []int{http.StatusFailedDependency, http.StatusConflict}
	}
	duplicate := false
	switch f.fault {
	case "invalid-atomic-coalesced":
		if atomic {
			codes = []int{http.StatusConflict}
		}
	case "invalid-wrong-status":
		codes = []int{http.StatusBadRequest}
	case "invalid-success-propstat":
		codes = []int{http.StatusOK, http.StatusConflict}
	case "invalid-accepted":
		codes = []int{http.StatusOK}
		strictProxyInvalidMutate(f, path)
	case "invalid-partial-mutation":
		strictProxyInvalidMutate(f, path)
	case "invalid-atomic-partial":
		if atomic {
			strictProxyInvalidMutate(f, path)
		}
	case "invalid-duplicate-response":
		duplicate = true
	}
	strictProxyInvalidMultistatus(w, path, path, codes, false, duplicate)
	return true
}

func TestStrictProxyInvalidCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		detail    string
		extra     []string
		total     int
		patches   int
		propfinds int
	}{
		{name: "default", detail: "unauthorized coverage=true", extra: []string{"recorded group-member-set propstat statuses [409]"}, total: 128, patches: 19, propfinds: 102},
		{name: "high-level", fault: "invalid-high-level", detail: "unauthorized coverage=true", extra: []string{"recorded high-level HTTP 409", "recorded high-level HTTP 403"}, total: 128, patches: 19, propfinds: 102},
		{name: "alternate-status", fault: "invalid-high-level-400", detail: "unauthorized coverage=true", extra: []string{"recorded high-level HTTP 400", "recorded high-level HTTP 404"}, total: 128, patches: 19, propfinds: 102},
		{name: "atomic-coalesced", fault: "invalid-atomic-coalesced", detail: "coalesced or omitted the 424", total: 128, patches: 19, propfinds: 102},
		{name: "public-write", fault: "invalid-public-write", detail: "unauthorized coverage=false", extra: []string{"already has DAV:write"}, total: 122, patches: 18, propfinds: 97},
		{name: "privilege-hidden", fault: "invalid-privilege-hidden", detail: "unauthorized coverage=false", extra: []string{"authorization baseline is inconclusive"}, total: 122, patches: 18, propfinds: 97},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4a-invalid-group-hrefs")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			for _, extra := range test.extra {
				if !strings.Contains(result.Detail, extra) {
					t.Errorf("detail = %q, want substring %q", result.Detail, extra)
				}
			}
			strictProxyFakeClean(t, fake)
			if fake.requests != test.total || fake.patches != test.patches || fake.propfinds != test.propfinds {
				t.Errorf("requests = total %d patches %d propfinds %d, want %d/%d/%d", fake.requests, fake.patches, fake.propfinds, test.total, test.patches, test.propfinds)
			}
		})
	}
}

func TestStrictProxyInvalidSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "second-user-missing", fault: "second-user-missing", detail: "second-user principal"},
		{name: "calendar-refused", fault: "calendar-refused", detail: "MKCALENDAR"},
		{name: "preexisting-indirect", fault: "preexisting-indirect", detail: "preexisting indirect membership"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4a-invalid-group-hrefs")
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			strictProxyFakeClean(t, fake)
		})
	}
}

func TestStrictProxyInvalidFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "children-missing", fault: "children-missing", detail: "19i.4a proxy read/write child principals are unavailable"},
		{name: "accepted", fault: "invalid-accepted", detail: "non-failing propstat status 200"},
		{name: "partial-mutation", fault: "invalid-partial-mutation", detail: "rollback groups members on"},
		{name: "atomic-partial", fault: "invalid-atomic-partial", detail: "multi-instruction-rollback rollback groups members on"},
		{name: "wrong-status", fault: "invalid-wrong-status", detail: "want exactly one 409"},
		{name: "malformed", fault: "invalid-malformed", detail: "malformed multistatus XML"},
		{name: "duplicate-response", fault: "invalid-duplicate-response", detail: "returned 2 target responses"},
		{name: "success-propstat", fault: "invalid-success-propstat", detail: "non-failing propstat status 200"},
		{name: "unauthorized-accepted", fault: "invalid-unauthorized-accepted", detail: "non-failing propstat status 200"},
		{name: "unauthorized-missing-error", fault: "invalid-unauthorized-missing-error", detail: "DAV:need-privileges does not identify"},
		{name: "unauthorized-wrong-target", fault: "invalid-unauthorized-wrong-target", detail: "DAV:need-privileges does not identify"},
		{name: "unauthorized-partial", fault: "invalid-unauthorized-partial", detail: "rollback groups members on"},
		{name: "cleanup-residual", fault: "invalid-cleanup-residual", detail: "cleanup restore read was refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4a-invalid-group-hrefs")
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			if test.fault == "invalid-cleanup-residual" {
				fake.mu.Lock()
				residual := false
				for group, baseline := range fake.baseline {
					residual = residual || !strictProxyMembershipEqual(fake.members[group], baseline)
				}
				fake.members = map[string][]string{}
				for group, baseline := range fake.baseline {
					fake.members[group] = append([]string{}, baseline...)
				}
				fake.mu.Unlock()
				if !residual {
					t.Error("cleanup fault left no residual membership")
				}
			}
			strictProxyFakeClean(t, fake)
		})
	}
}
