package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictMalformedCalendarReferenceText(value string) error {
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case ',', ';', '\r', '\n':
			return fmt.Errorf("unescaped delimiter or newline")
		case '\\':
			i++
			if i >= len(value) {
				return fmt.Errorf("trailing backslash")
			}
			switch value[i] {
			case '\\', ';', ',', 'n', 'N':
			default:
				return fmt.Errorf("invalid escape")
			}
		}
	}
	return nil
}

func strictMalformedCalendarReference(body []byte) []string {
	if len(body) > 0 && (body[0] == ' ' || body[0] == '\t') {
		return []string{"fold/orphan"}
	}
	for i, value := range body {
		if value == '\n' && (i == 0 || body[i-1] != '\r') {
			return []string{"line/endings"}
		}
	}
	for _, line := range ical.Unfold(string(body)) {
		if line != "" && !utf8.ValidString(line) {
			return []string{"utf8/logical"}
		}
	}
	lines := ical.Unfold(string(body))
	if len(lines) < 3 || !strings.EqualFold(lines[0], "BEGIN:VCALENDAR") || !strings.EqualFold(lines[len(lines)-2], "END:VCALENDAR") {
		return []string{"structure"}
	}
	summaries := strictExtensionProperties(body, "VEVENT", "SUMMARY")
	if len(summaries) != 1 {
		return []string{"structure"}
	}
	if err := strictMalformedCalendarReferenceText(summaries[0].Value); err != nil {
		return []string{"text/escape"}
	}
	attachments := strictExtensionProperties(body, "VEVENT", "ATTACH")
	if len(attachments) != 1 {
		return []string{"structure"}
	}
	if _, err := base64.StdEncoding.DecodeString(attachments[0].Value); err != nil {
		return []string{"base64"}
	}
	return nil
}

func strictMalformedCalendarReferencePrecondition(body []byte) string {
	if len(strictMalformedCalendarReference(body)) != 0 {
		return "valid-calendar-data"
	}
	return ""
}

func strictMalformedCalendarAccept(category string) func([]byte) string {
	return func(body []byte) string {
		for _, violation := range strictMalformedCalendarReference(body) {
			if violation != category {
				return "valid-calendar-data"
			}
		}
		return ""
	}
}

func strictMalformedCalendarPhysicalSplit(body []byte) bool {
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if !utf8.Valid(line) {
			return true
		}
	}
	return false
}

func TestStrictMalformedCalendarProbeReference(t *testing.T) {
	uid := func(name string) string { return "urn:caldavtest:malformed:" + name }
	probes := strictMalformedCalendarProbes(uid)
	if len(probes) != 13 {
		t.Fatalf("probe count = %d, want 13", len(probes))
	}
	seen := map[string]bool{}
	for _, probe := range probes {
		if seen[probe.probe.name] {
			t.Errorf("duplicate probe %q", probe.probe.name)
		}
		seen[probe.probe.name] = true
		if bytes.Equal(probe.probe.body, probe.probe.baseline) {
			t.Errorf("%s invalid body equals baseline", probe.probe.name)
		}
		if violations := strictMalformedCalendarReference(probe.probe.body); len(violations) != 1 || violations[0] != probe.category {
			t.Errorf("%s violations = %v, want %q", probe.probe.name, violations, probe.category)
		}
		if violations := strictMalformedCalendarReference(probe.probe.baseline); len(violations) != 0 {
			t.Errorf("%s baseline violations = %v", probe.probe.name, violations)
		}
	}
	for _, fixture := range strictPayloadCalendarFixtures(uid) {
		if violations := strictMalformedCalendarReference(fixture.body); len(violations) != 0 {
			t.Errorf("%s valid control violations = %v", fixture.name, violations)
		}
		if fixture.name == "split-utf8" && !strictMalformedCalendarPhysicalSplit(fixture.body) {
			t.Error("split control does not exercise physical UTF-8 splitting")
		}
	}
}

func runStrictMalformedCalendarFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
	fake.componentMode = "absent"
	fake.validate = strictMalformedCalendarReferencePrecondition
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, Allow: map[string]bool{"MKCALENDAR": true},
		HasCalendar: true, CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictMalformedCalendar(runner)
	runner.RunSelected(context.Background(), []string{"19e.13a-calendar-malformed-payload"})
	return fake, results.Snapshot()
}

func TestStrictMalformedCalendarEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403", want: harness.StatusPass, wantPuts: 41},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 41},
		{name: "folded and reordered responses", setup: func(fake *strictCalendarDataFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 41},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "target GET returned HTTP 200"},
		{name: "stored invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "target GET returned HTTP 200"},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "valid-calendar-data"},
		{name: "wrong status fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "want [403 409]"},
		{name: "valid control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control"},
		{name: "selective orphan acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = strictMalformedCalendarAccept("fold/orphan")
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "orphan-space"},
		{name: "selective logical UTF-8 acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = strictMalformedCalendarAccept("utf8/logical")
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "utf8-standalone"},
		{name: "selective TEXT escape acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = strictMalformedCalendarAccept("text/escape")
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "escape-trailing"},
		{name: "selective base64 acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = strictMalformedCalendarAccept("base64")
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "base64-alphabet"},
		{name: "selective bare LF acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = strictMalformedCalendarAccept("line/endings")
		}, want: harness.StatusFail, wantPuts: 41, wantDetail: "bare-lf"},
		{name: "restorable split control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				if strictMalformedCalendarPhysicalSplit(body) {
					return "valid-calendar-data"
				}
				return strictMalformedCalendarReferencePrecondition(body)
			}
		}, want: harness.StatusFail, wantPuts: 2, wantDetail: "valid control split-utf8"},
		{name: "overbroad continuation rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				for _, line := range bytes.Split(body, []byte("\r\n")) {
					if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
						return "valid-calendar-data"
					}
				}
				return strictMalformedCalendarReferencePrecondition(body)
			}
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control folded-semantic"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictMalformedCalendarFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("malformed calendar result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts {
				t.Errorf("PUTs = %d, want %d", fake.puts, profile.wantPuts)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("malformed calendar fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
