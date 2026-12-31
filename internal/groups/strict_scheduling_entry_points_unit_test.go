package groups

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
)

func TestStrictEntryPointResolveHref(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test/base/", User: "user", Password: "password"})
	if err != nil {
		t.Fatal(err)
	}
	base, err := url.Parse("http://example.test/base/")
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		href string
		want string
	}{
		{href: "/dav/cal%20one/", want: "/dav/cal one/"},
		{href: "http://example.test/dav/cal.ics", want: "/dav/cal.ics"},
		{href: "cal.ics", want: "/base/cal.ics"},
	} {
		got, err := strictEntryPointResolveHref(cl, base, probe.href)
		if err != nil || got != probe.want {
			t.Errorf("resolve %q = %q, %v; want %q", probe.href, got, err, probe.want)
		}
	}
	for _, href := range []string{"http://other.test/outside.ics", "https://example.test/outside.ics"} {
		if _, err := strictEntryPointResolveHref(cl, base, href); !errors.Is(err, fixtures.ErrUnsupported) {
			t.Errorf("cross-origin href %q error = %v, want unsupported", href, err)
		}
	}
	if _, err := strictEntryPointResolveHref(cl, base, "/dav/cal.ics?query=1"); err == nil || errors.Is(err, fixtures.ErrUnsupported) {
		t.Errorf("unsafe same-origin href error = %v, want ordinary validation failure", err)
	}
}

func TestStrictEntryPointImplicitFixtures(t *testing.T) {
	media := []strictImplicitFailureReferenceMedia{{contentType: "text/calendar", version: "2.0"}}
	components := map[string]bool{"VEVENT": true, "VTODO": true}
	for _, component := range []string{"VEVENT", "VTODO"} {
		for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
			uid := component + "-" + method + "@caldavtest.local"
			valid := strictSchedulingMatrixSourceBody(component, uid, "mailto:bob@example.test", "mailto:alice@example.test", "Reference")
			body, err := strictAllowedChangeEditProperty(valid, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
			if err != nil {
				t.Fatal(err)
			}
			for _, overwrite := range []bool{false, true} {
				objects := map[string][]byte{}
				if overwrite {
					objects["/calendars/bob/reference.ics"] = valid
				}
				got := strictImplicitFailureReference("/calendars/bob/reference.ics", "text/calendar; charset=utf-8", body, components, true, media, objects)
				if got != "valid-calendar-object-resource" {
					t.Errorf("%s %s overwrite=%v precondition = %q", component, method, overwrite, got)
				}
			}
		}
	}
}

func TestStrictEntryPointFreeBusyFixtures(t *testing.T) {
	organizer := "mailto:alice@example.test"
	attendee := "mailto:bob@example.test"
	if got := strictFreeBusyClassify(strictFreeBusyRequestBody("valid@caldavtest.local", organizer, attendee), organizer); got.status != 200 {
		t.Fatalf("valid control classification = %+v", got)
	}
	probes := strictEntryPointFreeBusyProbes(organizer, attendee)
	if len(probes) != 15 {
		t.Fatalf("free-busy probe count = %d, want 15", len(probes))
	}
	for i, probe := range probes {
		body, err := probe.body("probe-" + string(rune('a'+i)) + "@caldavtest.local")
		if err != nil {
			t.Errorf("%s fixture: %v", probe.name, err)
			continue
		}
		classification := strictFreeBusyClassify(body, organizer)
		switch probe.name {
		case "unsupported media":
			if classification.status != 200 || probe.precondition != "supported-calendar-data" || !reflectStatus(probe.statuses, 403, 409) || probe.contentType != "text/plain" {
				t.Errorf("unsupported media probe = %+v classification %+v", probe, classification)
			}
		case "wrong organizer":
			if classification.status != 403 || classification.precondition != "valid-organizer" || probe.precondition != "valid-organizer" || !reflectStatus(probe.statuses, 403) {
				t.Errorf("wrong organizer probe = %+v classification %+v", probe, classification)
			}
		case "METHOD REPLY":
			want := []strictEntryPointFreeBusyRejection{
				{precondition: "valid-scheduling-message", statuses: []int{400}},
				{precondition: "valid-organizer", statuses: []int{403}},
			}
			if classification.status != 400 || classification.precondition != "valid-scheduling-message" || !strictEntryPointRejectionsEqual(probe.alternatives, want) {
				t.Errorf("REPLY probe = %+v classification %+v", probe, classification)
			}
		case "malformed":
			want := []strictEntryPointFreeBusyRejection{
				{precondition: "valid-scheduling-message", statuses: []int{400}},
				{precondition: "valid-calendar-data", statuses: []int{403, 409}},
			}
			if classification.status != 400 || classification.precondition != "valid-scheduling-message" || !strictEntryPointRejectionsEqual(probe.alternatives, want) {
				t.Errorf("malformed probe = %+v classification %+v", probe, classification)
			}
		default:
			if classification.status != 400 || classification.precondition != "valid-scheduling-message" || probe.precondition != "valid-scheduling-message" || !reflectStatus(probe.statuses, 400) {
				t.Errorf("%s probe = %+v classification %+v", probe.name, probe, classification)
			}
		}
		if probe.name == "METHOD PUBLISH" && len(strictFreeBusyValues(body, "VFREEBUSY", "ATTENDEE")) != 0 {
			t.Errorf("PUBLISH fixture retains ATTENDEE")
		}
	}
}

func strictEntryPointRejectionsEqual(got, want []strictEntryPointFreeBusyRejection) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].precondition != want[i].precondition || !reflectStatus(got[i].statuses, want[i].statuses...) {
			return false
		}
	}
	return true
}

func reflectStatus(got []int, want ...int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestStrictEntryPointRegistrationGate(t *testing.T) {
	if strictEntryPointRequired(&discovery.Features{}) {
		t.Fatal("empty features satisfied the entry-point registration gate")
	}
	if !strings.Contains(strictEntryPointCaseID, "19d.12-") {
		t.Fatalf("case ID = %q", strictEntryPointCaseID)
	}
}
