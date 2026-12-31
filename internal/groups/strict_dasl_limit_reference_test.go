package groups

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLLimitReferenceFixtures() []strictDASLLimitFixture {
	return []strictDASLLimitFixture{
		{path: "/dav/root/a.txt", value: "2"},
		{path: "/dav/root/b.txt", value: "10"},
		{path: "/dav/root/c.txt", value: "1"},
		{path: "/dav/root/d.txt", value: "100000000000000000000"},
	}
}

func TestStrictDASLLimitMatrixReference(t *testing.T) {
	fixturesOut := strictDASLLimitReferenceFixtures()
	directions := []string{"ascending", "descending", ""}
	limits := []int{0, 1, 2, 4, 5}
	profiles := []string{"complete", "complete-507", "highest-partial", "highest-partial-no-507", "non-highest", "empty-507", "unordered-507"}
	cells := 0
	valid := 0
	for _, direction := range directions {
		expected, err := strictDASLLimitExpected(fixturesOut, direction)
		if err != nil {
			t.Fatal(err)
		}
		wantFirst := "/dav/root/c.txt"
		wantLast := "/dav/root/d.txt"
		if direction == "descending" {
			wantFirst, wantLast = wantLast, wantFirst
		}
		if expected[0] != wantFirst || expected[3] != wantLast {
			t.Errorf("direction %q numeric order = %v", direction, expected)
		}
		for _, limit := range limits {
			for _, profile := range profiles {
				cells++
				probe := strictDASLLimitNewProbe("/dav/root", direction, limit)
				result := strictDASLLimitResult{}
				switch profile {
				case "complete":
					result = strictDASLLimitResult{order: append([]string(nil), expected...), responseCount: 4}
				case "complete-507":
					result = strictDASLLimitResult{order: append([]string(nil), expected...), responseCount: 5, truncated: true}
				case "highest-partial":
					result = strictDASLLimitResult{order: append([]string(nil), expected[:2]...), responseCount: 3, truncated: true}
				case "highest-partial-no-507":
					result = strictDASLLimitResult{order: append([]string(nil), expected[:2]...), responseCount: 2}
				case "non-highest":
					result = strictDASLLimitResult{order: []string{expected[1], expected[3]}, responseCount: 3, truncated: true}
				case "empty-507":
					result = strictDASLLimitResult{responseCount: 1, truncated: true}
				case "unordered-507":
					result = strictDASLLimitResult{order: []string{expected[1], expected[0]}, responseCount: 3, truncated: true}
				}
				assessment, err := strictDASLLimitAssess(probe, result, expected)
				wantError := limit == 0 && profile != "complete"
				if limit > 0 {
					switch profile {
					case "complete-507", "highest-partial-no-507", "unordered-507":
						wantError = true
					}
				}
				if wantError {
					if err == nil {
						t.Errorf("direction %q limit %d profile %s unexpectedly passed: %+v", direction, limit, profile, assessment)
					}
					continue
				}
				if err != nil {
					t.Errorf("direction %q limit %d profile %s: %v", direction, limit, profile, err)
					continue
				}
				valid++
				switch profile {
				case "complete":
					if !assessment.complete || assessment.partial || !assessment.meaningful || assessment.members != 4 || assessment.overLimit != (limit > 0 && limit < 4) {
						t.Errorf("direction %q limit %d complete assessment = %+v", direction, limit, assessment)
					}
				case "highest-partial":
					if assessment.complete || !assessment.partial || !assessment.meaningful || !assessment.highest || assessment.members != 2 || assessment.overLimit != (limit < 3) {
						t.Errorf("direction %q limit %d highest assessment = %+v", direction, limit, assessment)
					}
				case "non-highest":
					if assessment.complete || !assessment.partial || !assessment.meaningful || assessment.highest || assessment.members != 2 || assessment.overLimit != (limit < 3) {
						t.Errorf("direction %q limit %d non-highest assessment = %+v", direction, limit, assessment)
					}
				case "empty-507":
					if assessment.complete || !assessment.partial || assessment.meaningful || !assessment.highest || assessment.members != 0 || assessment.overLimit {
						t.Errorf("direction %q limit %d empty assessment = %+v", direction, limit, assessment)
					}
				}
			}
		}
	}
	if cells != 105 || valid != 51 {
		t.Fatalf("reference matrix cells/valid = %d/%d, want 105/51", cells, valid)
	}
	for _, test := range []struct {
		name     string
		fixtures []strictDASLLimitFixture
	}{
		{name: "empty", fixtures: nil},
		{name: "negative", fixtures: []strictDASLLimitFixture{{path: "/a", value: "-1"}}},
		{name: "equal", fixtures: []strictDASLLimitFixture{{path: "/a", value: "01"}, {path: "/b", value: "1"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := strictDASLLimitExpected(test.fixtures, "ascending"); err == nil {
				t.Error("ambiguous fixture ordering was accepted")
			}
		})
	}
	probe := strictDASLLimitNewProbe("/dav/root", "ascending", 1)
	for _, result := range []strictDASLLimitResult{
		{order: []string{"/outside"}, responseCount: 2, truncated: true},
		{order: []string{"/dav/root/c.txt", "/dav/root/c.txt"}, responseCount: 3, truncated: true},
	} {
		if _, err := strictDASLLimitAssess(probe, result, []string{"/dav/root/c.txt", "/dav/root/a.txt"}); err == nil {
			t.Errorf("invalid assessment input was accepted: %+v", result)
		}
	}
}

func TestStrictDASLLimitBodyReference(t *testing.T) {
	for _, direction := range []string{"ascending", "descending", ""} {
		for _, limit := range []int{0, 2} {
			probe := strictDASLLimitNewProbe("/dav/root", direction, limit)
			probe.scopeHref = "/dav/root&a"
			root, err := strictParseXML(strictDASLLimitBody(probe))
			if err != nil {
				t.Fatal(err)
			}
			basic := strictXMLFirst(root, davNamespace, "basicsearch")
			scope := strictXMLFirst(strictXMLFirst(basic, davNamespace, "from"), davNamespace, "scope")
			if href := strictXMLText(strictXMLFirst(scope, davNamespace, "href")); href != probe.scopeHref {
				t.Errorf("direction %q limit %d href = %q", direction, limit, href)
			}
			order := strictXMLFirst(strictXMLFirst(basic, davNamespace, "orderby"), davNamespace, "order")
			ascending := strictXMLFirst(order, davNamespace, "ascending") != nil
			descending := strictXMLFirst(order, davNamespace, "descending") != nil
			if ascending != (direction == "ascending") || descending != (direction == "descending") {
				t.Errorf("direction %q limit %d ascending/descending = %v/%v", direction, limit, ascending, descending)
			}
			limitNode := strictXMLFirst(basic, davNamespace, "limit")
			if limit == 0 && limitNode != nil {
				t.Errorf("direction %q control included limit", direction)
			}
			if limit > 0 && strictXMLText(strictXMLFirst(limitNode, davNamespace, "nresults")) != "2" {
				t.Errorf("direction %q limit node = %v", direction, limitNode)
			}
		}
	}
}

func strictDASLLimitReferenceMember(href, value string) string {
	return `<D:response><D:href>` + href + `</D:href><D:propstat><D:prop><D:getcontentlength>` + value + `</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
}

func strictDASLLimitReferenceArbiter(href string) string {
	return `<D:response><D:href>` + href + `</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`
}

func strictDASLLimitReferenceMultistatus(responses ...string) []byte {
	return []byte(`<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`)
}

func TestStrictDASLLimitResponseReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	probe := strictDASLLimitNewProbe("/dav/root", "ascending", 1)
	baselines := map[string]string{
		"/dav/root/a.txt": "1",
		"/dav/root/b.txt": "2",
	}
	memberA := strictDASLLimitReferenceMember("/dav/root/a.txt", "01")
	arbiter := strictDASLLimitReferenceArbiter("/dav/root")
	arbiterWithPropstat := `<D:response><D:href>/dav/root</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status><D:propstat><D:prop><D:getcontentlength>999</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	for _, test := range []struct {
		name            string
		body            []byte
		wantError       string
		wantUnsupported bool
		wantOrder       []string
		wantCount       int
		wantTruncated   bool
	}{
		{name: "valid-numeric", body: strictDASLLimitReferenceMultistatus(memberA, arbiter), wantOrder: []string{"/dav/root/a.txt"}, wantCount: 2, wantTruncated: true},
		{name: "arbiter-propstat", body: strictDASLLimitReferenceMultistatus(memberA, arbiterWithPropstat), wantOrder: []string{"/dav/root/a.txt"}, wantCount: 2, wantTruncated: true},
		{name: "duplicate-member", body: strictDASLLimitReferenceMultistatus(memberA, memberA), wantError: "duplicate href"},
		{name: "duplicate-arbiter", body: strictDASLLimitReferenceMultistatus(arbiter, arbiter), wantError: "duplicate href"},
		{name: "wrong-arbiter", body: strictDASLLimitReferenceMultistatus(memberA, strictDASLLimitReferenceArbiter("/dav/root/outside.txt")), wantError: "non-arbiter href"},
		{name: "member-status", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root/a.txt</D:href><D:status>HTTP/1.1 200 OK</D:status></D:response>`), wantError: "response-level status"},
		{name: "missing-propstat", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root/a.txt</D:href></D:response>`), wantError: "omitted DAV:propstat"},
		{name: "wrong-value", body: strictDASLLimitReferenceMultistatus(strictDASLLimitReferenceMember("/dav/root/a.txt", "2")), wantError: "differs from baseline"},
		{name: "negative-value", body: strictDASLLimitReferenceMultistatus(strictDASLLimitReferenceMember("/dav/root/a.txt", "-1")), wantError: "invalid unsigned"},
		{name: "structured-value", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root/a.txt</D:href><D:propstat><D:prop><D:getcontentlength><D:value>1</D:value></D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`), wantError: "structured content"},
		{name: "out-of-scope", body: strictDASLLimitReferenceMultistatus(strictDASLLimitReferenceMember("/dav/root/outside.txt", "1")), wantError: "out-of-scope href"},
		{name: "cross-origin", body: strictDASLLimitReferenceMultistatus(strictDASLLimitReferenceMember("http://other.invalid/dav/root/a.txt", "1")), wantUnsupported: true},
		{name: "multiple-hrefs", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root/a.txt</D:href><D:href>/dav/root/b.txt</D:href></D:response>`), wantError: "one nonempty href"},
		{name: "missing-arbiter-status", body: strictDASLLimitReferenceMultistatus(strictDASLLimitReferenceMember("/dav/root", "1")), wantError: "omitted its 507"},
		{name: "wrong-arbiter-status", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root</D:href><D:status>HTTP/1.1 200 OK</D:status></D:response>`), wantError: "instead of 507"},
		{name: "wrong-root", body: []byte(`<D:error xmlns:D="DAV:"/>`), wantError: "root is not DAV:multistatus"},
		{name: "malformed", body: []byte("not-xml"), wantError: "character data outside the XML root"},
		{name: "duplicate-property", body: strictDASLLimitReferenceMultistatus(`<D:response><D:href>/dav/root/a.txt</D:href><D:propstat><D:prop><D:getcontentlength>1</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><D:getcontentlength>1</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`), wantError: "occurred 2 times"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := &client.Response{Status: 207, Body: test.body, URL: &url.URL{Scheme: "http", Host: "example.com", Path: "/dav/root"}}
			result, err := strictDASLLimitParseResponse(cl, response, probe, baselines)
			if test.wantUnsupported {
				if !errors.Is(err, fixtures.ErrUnsupported) {
					t.Fatalf("error = %v, want ErrUnsupported", err)
				}
				return
			}
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("error = %v, want substring %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(result.order, test.wantOrder) || result.responseCount != test.wantCount || result.truncated != test.wantTruncated {
				t.Errorf("result = %+v, want order %v count %d truncated %v", result, test.wantOrder, test.wantCount, test.wantTruncated)
			}
		})
	}
}

func TestStrictDASLLimitRegistrationReference(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictDASLLimitCaseID {
				continue
			}
			found++
			if group.Name != "strict-dasl" || registered.Group != "strict-dasl" || registered.Kind != harness.Positive || registered.Run == nil {
				t.Fatalf("unexpected registration group = %s case = %+v", group.Name, registered)
			}
			features := strictDASLLimitFeatures()
			if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
				t.Fatal("complete DASL features did not satisfy the registration gate")
			}
			withoutToken := strictDASLLimitFeatures()
			withoutToken.DAVTokens = map[string]bool{}
			if withoutToken.Requires(registered.Requires...) {
				t.Fatal("registration gate accepted a missing basicsearch token")
			}
			withoutDASL := strictDASLLimitFeatures()
			withoutDASL.HasDASL = false
			if registered.RequiresFunc(withoutDASL) {
				t.Fatal("registration gate accepted HasDASL=false")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19f.8 cases, want exactly one", found)
	}
}
