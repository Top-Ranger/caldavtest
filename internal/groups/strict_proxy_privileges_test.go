package groups

import (
	"sort"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

const (
	strictProxyFakeInbox  = "/calendars/alice/inbox/"
	strictProxyFakeOutbox = "/calendars/alice/outbox/"
)

func strictProxyFakePrivilegeProperty(fake *strictProxyFake, path string) string {
	baseline := map[string]bool{}
	scheduling := path == strictProxyFakeInbox || path == strictProxyFakeOutbox
	switch path {
	case strictProxyFakeInbox:
		baseline[strictProxyPrivilegeKey(davNamespace, "read")] = true
	case strictProxyFakeOutbox:
	default:
		baseline[strictProxyPrivilegeKey(davNamespace, "read-free-busy")] = true
	}
	if fake.fault == "public-baseline" {
		baseline[strictProxyPrivilegeKey(davNamespace, "read")] = true
		if path == strictProxyFakeOutbox {
			baseline[strictProxyPrivilegeKey(davNamespace, "write")] = true
		}
	}
	if fake.fault == "invalid-public-write" && (path == strictProxyFakeRead || path == strictProxyFakeWrite) {
		baseline[strictProxyPrivilegeKey(davNamespace, "write")] = true
	}
	readAccess := strictProxyFakeReachable(fake, strictProxyFakeRead, strictProxyFakeUser2, false)
	writeAccess := strictProxyFakeReachable(fake, strictProxyFakeWrite, strictProxyFakeUser2, false)
	if fake.removalSeen && fake.fault == "removal-privilege-stale" {
		readAccess = true
		writeAccess = true
	}
	if fake.fault == "privilege-stale-read" && readAccess {
		fake.staleRead = true
	}
	readAccess = readAccess || fake.staleRead
	grantRead := readAccess || writeAccess
	if fake.fault == "privilege-read-missing" && !writeAccess {
		grantRead = false
	}
	if grantRead {
		baseline[strictProxyPrivilegeKey(davNamespace, "read")] = true
	}
	if writeAccess && fake.fault != "privilege-write-missing" {
		baseline[strictProxyPrivilegeKey(davNamespace, "write")] = true
	}
	if writeAccess && scheduling && fake.fault != "privilege-schedule-missing" {
		baseline[strictProxyPrivilegeKey(caldavNamespace, "schedule")] = true
	}
	if fake.fault == "privilege-extra-read" && readAccess && !writeAccess {
		baseline[strictProxyPrivilegeKey(davNamespace, "write")] = true
	}
	if fake.fault == "privilege-extra-write" && writeAccess && !scheduling {
		baseline[strictProxyPrivilegeKey(caldavNamespace, "schedule")] = true
	}
	keys := make([]string, 0, len(baseline))
	for key := range baseline {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var property strings.Builder
	property.WriteString(`<D:current-user-privilege-set xmlns:D="DAV:" xmlns:C="` + caldavNamespace + `">`)
	for _, key := range keys {
		space, local, _ := strings.Cut(key, "\x00")
		prefix := "D"
		if space == caldavNamespace {
			prefix = "C"
		}
		property.WriteString(`<` + prefix + `:` + local + `/>`)
	}
	property.WriteString(`</D:current-user-privilege-set>`)
	return property.String()
}

func strictProxyPrivilegeRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"19i.3 write-reset baseline outbox returned HTTP 207",
		"19i.3 exact non-proxy/read/write privilege deltas and baseline restoration completed on calendar, Inbox, and Outbox",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictProxyPrivilegeCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		patches   int
		propfinds int
	}{
		{name: "default", patches: 10, propfinds: 51},
		{name: "public-baseline", fault: "public-baseline", patches: 10, propfinds: 51},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.3-proxy-privilege-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictProxyPrivilegeRequireCompletion(t, result.Detail)
			strictProxyFakeClean(t, fake)
			if fake.patches != test.patches {
				t.Errorf("patches = %d, want %d", fake.patches, test.patches)
			}
			if fake.patches != test.patches || fake.propfinds != test.propfinds {
				t.Errorf("request counts = patches %d propfinds %d, want %d/%d", fake.patches, fake.propfinds, test.patches, test.propfinds)
			}
		})
	}
}

func TestStrictProxyPrivilegeSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "baseline-hidden", fault: "privilege-baseline-hidden", detail: "non-proxy privilege baseline is inconclusive"},
		{name: "calendar-refused", fault: "calendar-refused", detail: "MKCALENDAR"},
		{name: "schedule-missing", fault: "schedule-missing", detail: "scheduling Inbox and Outbox"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.3-proxy-privilege-matrix")
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.fault != "schedule-missing" {
				strictProxyFakeClean(t, fake)
			}
		})
	}
}

func TestStrictProxyPrivilegeFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "read-missing", fault: "privilege-read-missing", detail: "privilege delta: missing"},
		{name: "write-missing", fault: "privilege-write-missing", detail: "privilege delta: missing"},
		{name: "schedule-missing", fault: "privilege-schedule-missing", detail: "privilege delta: missing"},
		{name: "extra-read", fault: "privilege-extra-read", detail: "unexpected"},
		{name: "extra-write", fault: "privilege-extra-write", detail: "unexpected"},
		{name: "stale-read", fault: "privilege-stale-read", detail: "read-reset baseline"},
		{name: "malformed", fault: "privilege-malformed", detail: "character data outside the XML root"},
		{name: "propstat-shape", fault: "privilege-propstat-shape", detail: "invalid current-user-privilege-set propstat shape"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.3-proxy-privilege-matrix")
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictProxyFakeClean(t, fake)
		})
	}
}

func TestStrictProxyPrivilegeExpected(t *testing.T) {
	baseline := map[string]bool{strictProxyPrivilegeKey(davNamespace, "read-free-busy"): true}
	read := strictProxyPrivilegeExpected(baseline, "read", false)
	if !read[strictProxyPrivilegeKey(davNamespace, "read")] || read[strictProxyPrivilegeKey(davNamespace, "write")] || read[strictProxyPrivilegeKey(caldavNamespace, "schedule")] {
		t.Fatalf("read expected = %v", read)
	}
	writeCalendar := strictProxyPrivilegeExpected(baseline, "write", false)
	if !writeCalendar[strictProxyPrivilegeKey(davNamespace, "write")] || writeCalendar[strictProxyPrivilegeKey(caldavNamespace, "schedule")] {
		t.Fatalf("write calendar expected = %v", writeCalendar)
	}
	writeInbox := strictProxyPrivilegeExpected(baseline, "write", true)
	if !writeInbox[strictProxyPrivilegeKey(caldavNamespace, "schedule")] {
		t.Fatalf("write Inbox expected = %v", writeInbox)
	}
	missing, unexpected := strictProxyPrivilegeDifference(map[string]bool{strictProxyPrivilegeKey(davNamespace, "write"): true}, writeInbox)
	if len(missing) != 3 || len(unexpected) != 0 {
		t.Fatalf("difference missing = %v unexpected = %v", missing, unexpected)
	}
}
