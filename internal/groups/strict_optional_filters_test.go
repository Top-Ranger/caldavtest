package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictOptionalComponentFixtureIsSingleComponent(t *testing.T) {
	body := string(strictOptionalComponentBody())
	if strings.Contains(body, "BEGIN:VEVENT") {
		t.Fatal("component filter fixture improperly contains a VEVENT")
	}
	if !strings.Contains(body, "BEGIN:"+strictOptionalComponent) {
		t.Fatal("component filter fixture lacks its X-component")
	}
}

func TestStrictOptionalNonstandardFiltersEndToEnd(t *testing.T) {
	rejectAll := func(fake *strictFiltersFake) {
		fake.rejectOptional = map[string]bool{"component": true, "property": true, "parameter": true}
	}
	for _, probe := range []struct {
		name        string
		setup       func(*strictFiltersFake)
		want        harness.Status
		wantReports int
		wantNote    string
	}{
		{name: "supported filters require exact matches", want: harness.StatusPass, wantReports: 6, wantNote: "supports the optional"},
		{name: "supported response href variations", setup: func(fake *strictFiltersFake) {
			fake.absoluteHrefs = true
			fake.cdata = true
		}, want: harness.StatusPass, wantReports: 6, wantNote: "supports the optional"},
		{name: "explicit X-component initialization is not required", setup: func(fake *strictFiltersFake) {
			fake.optionalMode = "reject-component-set"
		}, want: harness.StatusPass, wantReports: 6},
		{name: "rejected filters", setup: rejectAll, want: harness.StatusPass, wantReports: 6},
		{name: "rejected filters with 409", setup: func(fake *strictFiltersFake) {
			rejectAll(fake)
			fake.optionalStatus = 409
		}, want: harness.StatusPass, wantReports: 6},
		{name: "mixed support profile", setup: func(fake *strictFiltersFake) {
			fake.rejectOptional = map[string]bool{"component": true}
		}, want: harness.StatusPass, wantReports: 6, wantNote: "supports the optional"},
		{name: "omitted identification is should level", setup: func(fake *strictFiltersFake) {
			rejectAll(fake)
			fake.optionalMode = "omit-name"
		}, want: harness.StatusPass, wantReports: 6, wantNote: "SHOULD"},
		{name: "wrong identification is should level", setup: func(fake *strictFiltersFake) {
			rejectAll(fake)
			fake.optionalMode = "wrong-name"
		}, want: harness.StatusPass, wantReports: 6, wantNote: "SHOULD"},
		{name: "wrong precondition fails", setup: func(fake *strictFiltersFake) {
			rejectAll(fake)
			fake.optionalMode = "wrong-precondition"
		}, want: harness.StatusFail, wantReports: 6},
		{name: "ignored filter returns unfiltered results", setup: func(fake *strictFiltersFake) {
			fake.optionalMode = "ignore"
		}, want: harness.StatusFail, wantReports: 6},
		{name: "empty optional result fails", setup: func(fake *strictFiltersFake) {
			fake.optionalMode = "empty"
		}, want: harness.StatusFail, wantReports: 6},
		{name: "required extension storage failure is not skipped", setup: func(fake *strictFiltersFake) {
			fake.rejectExtensionPUT = true
		}, want: harness.StatusError},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictFiltersFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictFiltersFakeCase(t, "19d.10-optional-nonstandard-filters", setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Fatalf("optional filter result = %+v, want %s containing %q", items, probe.want, probe.wantNote)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("optional-filter fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
