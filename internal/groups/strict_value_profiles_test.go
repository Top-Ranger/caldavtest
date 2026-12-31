package groups

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func registerStrictValueFake(runner *harness.Runner, model *strictValueFake) {
	if model.profiles == nil {
		registerStrictValue(runner)
		return
	}
	profiles, err := strictValueProfiles()
	if err != nil {
		panic(err)
	}
	selected := make([]strictValueProfile, 0, len(model.profiles))
	for _, profile := range profiles {
		if _, exists := model.profiles[profile.name]; exists {
			selected = append(selected, profile)
		}
	}
	runner.Register(harness.Group{Name: "strict-itip-value-consistency-matrix", Cases: []harness.Case{{
		ID: strictValueCaseID, Group: "strict-itip-value-consistency-matrix", Kind: harness.Negative,
		Requires: []string{"calendar-access"}, RequiresFunc: strictEntryPointRequired,
		Run: func(ctx context.Context, t *harness.T) error {
			return strictValueRunProfiles(ctx, t, selected)
		},
	}}})
}

func TestStrictValueRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{})
	registerStrictValue(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-itip-value-consistency-matrix" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	registered := groups[0].Cases[0]
	if registered.ID != strictValueCaseID || registered.Group != groups[0].Name || registered.Kind != harness.Negative || !reflect.DeepEqual(registered.Requires, []string{"calendar-access"}) || registered.RequiresFunc == nil || registered.Run == nil {
		t.Fatalf("registered case = %+v", registered)
	}
	if registered.RequiresFunc(&discovery.Features{}) {
		t.Fatal("empty features satisfied the registration gate")
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true, CalendarHome: "/calendars/",
		ScheduleInboxURL: "/inbox/", ScheduleOutboxURL: "/outbox/", CalendarUserAddresses: []string{"mailto:alice@example.test"}, HasSecondUser: true,
	}
	if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
		t.Fatal("complete scheduling features did not satisfy the registration gate")
	}
}

func strictValueCheckCleanFake(t *testing.T, fake *strictSchedulingFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path := range fake.calendars {
		if path != "/calendars/original" && path != "/calendars/bob/base" {
			t.Errorf("calendar fixture leaked: %s", path)
		}
	}
	for path := range fake.plainCollections {
		t.Errorf("collection fixture leaked: %s", path)
	}
	for path, body := range fake.objects {
		if !strings.HasSuffix(path, "/baseline.ics") {
			t.Errorf("object fixture leaked: %s", path)
			continue
		}
		if !bytes.Equal(body, strictValueBaselineBody()) {
			t.Errorf("baseline object changed: %s", path)
		}
	}
	want := strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}
	if !strictDefaultCalendarSameState(fake.state, want) {
		t.Errorf("default calendar state = %+v, want %+v", fake.state, want)
	}
}

func strictValueCheckWire(t *testing.T, model *strictValueFake) {
	t.Helper()
	model.mu.Lock()
	wire := append([]strictValueWireRequest(nil), model.wire...)
	model.mu.Unlock()
	host := ""
	if len(wire) != strictValueCounters(model)["total"] {
		t.Errorf("wire/total counts = %d/%d", len(wire), strictValueCounters(model)["total"])
	}
	for _, request := range wire {
		if host == "" {
			host = request.host
		}
		if request.host != host {
			t.Errorf("request host changed from %q to %q", host, request.host)
		}
		if request.method == "POST" {
			if request.path != "/outbox" && request.path != "/outbox-bob" {
				t.Errorf("POST path = %q", request.path)
			}
			if request.contentType != "text/calendar; charset=utf-8" {
				t.Errorf("POST Content-Type = %q", request.contentType)
			}
		}
	}
}

func TestStrictValueIndependentCompliant(t *testing.T) {
	model := newStrictValueFake()
	model.general["VEVENT/REQUEST"] = true
	model.profiles = map[string]bool{"vevent-request-independent": true}
	fake, items := runStrictSchedulingFakeCase(t, strictValueCaseID, func(fake *strictSchedulingFake) {
		fake.valueMatrix = model
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v", items)
	}
	if !strings.Contains(items[0].Detail, "probes 17,") || !strings.Contains(items[0].Detail, "top-level/recipient failures 16/0") {
		t.Errorf("detail = %s", items[0].Detail)
	}
	t.Logf("counters: %v", strictValueCounters(model))
	strictValueCheckCounters(t, model, "independent")
	strictValueCheckWire(t, model)
	strictValueCheckCleanFake(t, fake)
}

func TestStrictValueOriginalSeedCollision(t *testing.T) {
	strictValueParallelHTTP(t)
	model := newStrictValueFake()
	model.general["VEVENT/REQUEST"] = true
	model.general["VEVENT/REPLY"] = true
	model.profiles = map[string]bool{"vevent-reply-context": true}
	model.fault = "original-seed-collision"
	_, items := runStrictSchedulingFakeCase(t, strictValueCaseID, func(fake *strictSchedulingFake) {
		fake.valueMatrix = model
	})
	if len(items) != 1 || items[0].Status != harness.StatusError {
		t.Fatalf("result = %+v, want %s", items, harness.StatusError)
	}
	if !strings.Contains(items[0].Detail, "original seed path") || !strings.Contains(items[0].Detail, "already exists") {
		t.Fatalf("detail = %s", items[0].Detail)
	}
	model.mu.Lock()
	wire := append([]strictValueWireRequest(nil), model.wire...)
	model.mu.Unlock()
	puts := 0
	for _, request := range wire {
		if request.method == "PUT" {
			puts++
			if request.ifNoneMatch != "*" {
				t.Errorf("original seed If-None-Match = %q, want *", request.ifNoneMatch)
			}
			if !strings.Contains(request.path, "caldavtest-run-") {
				t.Errorf("original seed path is not run-namespaced: %s", request.path)
			}
		}
		if request.method == "DELETE" && strings.Contains(request.path, "value-") {
			t.Errorf("preexisting original seed path was deleted: %s", request.path)
		}
	}
	if puts != 1 {
		t.Errorf("original seed PUT count = %d, want 1", puts)
	}
}
