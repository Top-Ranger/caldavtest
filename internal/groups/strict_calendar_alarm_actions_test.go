package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictAlarmActionFake struct {
	*strictCalendarDataFake
	transform func([]byte) []byte
}

func strictAlarmActionReferenceAlarms(body []byte) []*strictFakeCalendarNode {
	root := strictFakeCalendarParse(body)
	var alarms []*strictFakeCalendarNode
	var walk func(*strictFakeCalendarNode)
	walk = func(node *strictFakeCalendarNode) {
		if node == nil {
			return
		}
		if node.Name == "VALARM" {
			alarms = append(alarms, node)
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(root)
	return alarms
}

func strictAlarmActionReferenceNodeActions(node *strictFakeCalendarNode) []string {
	var actions []string
	for _, property := range node.Properties {
		if property.Name == "ACTION" {
			actions = append(actions, property.Value)
		}
	}
	return actions
}

func strictAlarmActionReferenceActions(body []byte) []string {
	var actions []string
	for _, alarm := range strictAlarmActionReferenceAlarms(body) {
		actions = append(actions, strictAlarmActionReferenceNodeActions(alarm)...)
	}
	return actions
}

func strictAlarmActionReferenceBinary(body []byte) ([][]byte, error) {
	var values [][]byte
	for _, alarm := range strictAlarmActionReferenceAlarms(body) {
		for _, property := range alarm.Properties {
			if property.Name != "ATTACH" || !strings.EqualFold(property.Parameters["VALUE"], "BINARY") {
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(property.Value)
			if err != nil {
				return nil, err
			}
			values = append(values, decoded)
		}
	}
	return values, nil
}

func strictAlarmActionReferenceReject(action string) func([]byte) string {
	return func(body []byte) string {
		for _, candidate := range strictAlarmActionReferenceActions(body) {
			if candidate == action {
				return "valid-calendar-data"
			}
		}
		return ""
	}
}

func strictAlarmActionReferenceDrop(body []byte, action string) []byte {
	var filter func(*strictFakeCalendarNode) *strictFakeCalendarNode
	filter = func(node *strictFakeCalendarNode) *strictFakeCalendarNode {
		if node == nil {
			return nil
		}
		clone := &strictFakeCalendarNode{Name: node.Name, Properties: append([]strictExtensionContentProperty(nil), node.Properties...)}
		for _, child := range node.Children {
			if child.Name == "VALARM" {
				drop := false
				for _, candidate := range strictAlarmActionReferenceNodeActions(child) {
					if candidate == action {
						drop = true
					}
				}
				if drop {
					continue
				}
			}
			clone.Children = append(clone.Children, filter(child))
		}
		return clone
	}
	return []byte(strictFakeCalendarSerialize(filter(strictFakeCalendarParse(body)), false))
}

func strictAlarmActionReferenceRewriteAction(body []byte, from, to string) []byte {
	root := strictFakeCalendarParse(body)
	var walk func(*strictFakeCalendarNode)
	walk = func(node *strictFakeCalendarNode) {
		if node == nil {
			return
		}
		for i := range node.Properties {
			if node.Properties[i].Name == "ACTION" && node.Properties[i].Value == from {
				node.Properties[i].Value = to
				node.Properties[i].Raw = "ACTION:" + to
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(root)
	return []byte(strictFakeCalendarSerialize(root, false))
}

func strictAlarmActionReferenceRewriteBinary(body []byte) []byte {
	root := strictFakeCalendarParse(body)
	var walk func(*strictFakeCalendarNode)
	walk = func(node *strictFakeCalendarNode) {
		if node == nil {
			return
		}
		for i := range node.Properties {
			property := &node.Properties[i]
			if property.Name != "ATTACH" || !strings.EqualFold(property.Parameters["VALUE"], "BINARY") {
				continue
			}
			parts := strictICalSplitUnquoted(property.Raw, ':')
			property.Value = "AAAAAAAAAAA="
			property.Raw = parts[0] + ":" + property.Value
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(root)
	return []byte(strictFakeCalendarSerialize(root, false))
}

func (f *strictAlarmActionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || f.transform == nil {
		f.strictCalendarDataFake.ServeHTTP(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	body, ok := f.objects[path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	body = f.transform(body)
	if f.responseVariations {
		serialized := strictFakeCalendarSerialize(strictFakeCalendarParse(body), true)
		body = []byte(strictFakeCalendarFold(strings.TrimSuffix(serialized, "\r\n")))
	}
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func TestStrictAlarmActionFixtureReference(t *testing.T) {
	uid := func(name string) string { return "urn:caldavtest:alarm-action:" + name }
	fixtures := strictAlarmActionFixtures(uid)
	if len(fixtures) != 4 {
		t.Fatalf("fixture count = %d, want 4", len(fixtures))
	}
	expected := map[string][]string{
		"known-display":      {"DISPLAY"},
		"sound-audio":        {"AUDIO"},
		"unknown-x-name":     {"DISPLAY", "X-CALDAVTEST-UNKNOWN"},
		"unknown-iana-token": {"DISPLAY", "CALDAVTEST-UNKNOWN"},
	}
	for _, fixture := range fixtures {
		violations, fallback := strictAlarmReference(fixture.body)
		if len(violations) != 0 || fallback {
			t.Errorf("%s alarm violations = %v fallback = %v, want none", fixture.name, violations, fallback)
		}
		actions := strictAlarmActionReferenceActions(fixture.body)
		want := expected[fixture.name]
		if strings.Join(actions, ",") != strings.Join(want, ",") {
			t.Errorf("%s actions = %v, want %v", fixture.name, actions, want)
		}
		if fixture.action != "" && strictAlarmActionCount(fixture.body, fixture.action) != 1 {
			t.Errorf("%s does not contain exactly one target action", fixture.name)
		}
		binary, err := strictAlarmActionReferenceBinary(fixture.body)
		if err != nil {
			t.Errorf("%s binary: %v", fixture.name, err)
		}
		if fixture.name == "sound-audio" {
			if len(binary) != 1 || !bytes.Equal(binary[0], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}) {
				t.Errorf("sound AUDIO binary = %v, want one eight-octet PCMU silence value", binary)
			}
		} else if len(binary) != 0 {
			t.Errorf("%s unexpected binary attachments = %v", fixture.name, binary)
		}
	}
	for _, action := range []string{"X-CALDAVTEST-UNKNOWN", "CALDAVTEST-UNKNOWN", "PROCEDURE"} {
		baselineSpec := strictAlarmParentSpec("VEVENT", "DISPLAY")
		baselineSpec.alarms = append(baselineSpec.alarms, strictAlarmNode("DISPLAY"))
		baseline := strictRequiredSerialize(strictAlarmBuild(uid("isolation"), baselineSpec))
		actual := strictRequiredSerialize(strictAlarmBuild(uid("isolation"), strictAlarmActionSpec(action)))
		violations, fallback := strictAlarmReference(actual)
		if len(violations) != 0 || fallback {
			t.Errorf("%s alarm violations = %v fallback = %v, want none apart from action tension", action, violations, fallback)
		}
		normalized := bytes.Replace(actual, []byte("ACTION:"+action+"\r\n"), []byte("ACTION:DISPLAY\r\n"), 1)
		if !bytes.Equal(normalized, baseline) {
			t.Errorf("%s fixture changes more than the target ACTION", action)
		}
		if got := strictAlarmActionReferenceActions(actual); strings.Join(got, ",") != "DISPLAY,"+action {
			t.Errorf("%s reference actions = %v", action, got)
		}
	}
}

func TestStrictAlarmActionSemanticEquality(t *testing.T) {
	uid := func(name string) string { return "urn:caldavtest:alarm-action:" + name }
	fixtures := strictAlarmActionFixtures(uid)
	audio := fixtures[1].body
	reordered := []byte(strictFakeCalendarFold(strings.TrimSuffix(strictFakeCalendarSerialize(strictFakeCalendarParse(audio), true), "\r\n")))
	if equal, err := strictAlarmActionEqual(audio, reordered); err != nil || !equal {
		t.Fatalf("folded/reordered audio equal = %v, err = %v", equal, err)
	}
	reorderedParameters := bytes.Replace(audio, []byte("ATTACH;FMTTYPE=audio/basic;ENCODING=BASE64;VALUE=BINARY:"), []byte("ATTACH;VALUE=BINARY;FMTTYPE=audio/basic;ENCODING=BASE64:"), 1)
	if equal, err := strictAlarmActionEqual(audio, reorderedParameters); err != nil || !equal {
		t.Fatalf("reordered ATTACH parameters equal = %v, err = %v", equal, err)
	}
	changedParameter := bytes.Replace(audio, []byte("FMTTYPE=audio/basic"), []byte("FMTTYPE=audio/other"), 1)
	if equal, err := strictAlarmActionEqual(audio, changedParameter); err != nil || equal {
		t.Fatalf("changed ATTACH parameter equal = %v, err = %v, want false", equal, err)
	}
	rewritten := strictAlarmActionReferenceRewriteBinary(audio)
	if equal, err := strictAlarmActionEqual(audio, rewritten); err != nil || equal {
		t.Fatalf("rewritten binary equal = %v, err = %v, want false", equal, err)
	}
	invalid := bytes.Replace(audio, []byte(strictAlarmActionSound), []byte("%%%"), 1)
	if _, err := strictAlarmActionEqual(audio, invalid); err == nil {
		t.Fatal("invalid stored base64 was accepted")
	}
	unknown := fixtures[2]
	dropped := strictAlarmActionReferenceDrop(unknown.body, unknown.action)
	if equal, err := strictAlarmActionEqual(unknown.body, dropped); err != nil || equal {
		t.Fatalf("dropped unknown alarm equal = %v, err = %v, want false", equal, err)
	}
	if count := strictAlarmActionCount(dropped, unknown.action); count != 0 {
		t.Fatalf("dropped unknown action count = %d", count)
	}
}

func runStrictAlarmActionFakeCase(t *testing.T, setups ...func(*strictAlarmActionFake)) (*strictAlarmActionFake, []harness.Result) {
	t.Helper()
	fake := &strictAlarmActionFake{strictCalendarDataFake: newStrictCalendarDataFake()}
	fake.componentMode = "absent"
	fake.validate = func([]byte) string { return "" }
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
	registerStrictAlarmActions(runner)
	runner.RunSelected(context.Background(), []string{"19e.11a-calendar-alarm-actions"})
	return fake, results.Snapshot()
}

func TestStrictAlarmActionEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictAlarmActionFake)
		want        harness.Status
		wantPuts    int
		wantDetails []string
	}{
		{name: "compliant with PROCEDURE accepted", want: harness.StatusPass, wantPuts: 5, wantDetails: []string{"unknown x-name action preserved", "unknown iana-token action preserved", "user-agent behavior not observable", "PROCEDURE accepted"}},
		{name: "folded and reordered responses", setup: func(fake *strictAlarmActionFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 5, wantDetails: []string{"decoded binary preserved", "PROCEDURE accepted"}},
		{name: "PROCEDURE rejected 403", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("PROCEDURE")
		}, want: harness.StatusPass, wantPuts: 5, wantDetails: []string{"PROCEDURE rejected", "tension recorded"}},
		{name: "PROCEDURE rejected 409", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("PROCEDURE")
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 5, wantDetails: []string{"PROCEDURE rejected", "HTTP 409"}},
		{name: "sound AUDIO rejection fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("AUDIO")
		}, want: harness.StatusFail, wantPuts: 2, wantDetails: []string{"sound-audio PUT returned HTTP 403"}},
		{name: "unknown x-name rejection fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("X-CALDAVTEST-UNKNOWN")
		}, want: harness.StatusFail, wantPuts: 3, wantDetails: []string{"unknown-x-name PUT returned HTTP 403"}},
		{name: "unknown iana-token rejection fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("CALDAVTEST-UNKNOWN")
		}, want: harness.StatusFail, wantPuts: 4, wantDetails: []string{"unknown-iana-token PUT returned HTTP 403"}},
		{name: "dropped unknown alarm fails", setup: func(fake *strictAlarmActionFake) {
			fake.transform = func(body []byte) []byte { return strictAlarmActionReferenceDrop(body, "X-CALDAVTEST-UNKNOWN") }
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"unknown-x-name: stored object changed semantically"}},
		{name: "rewritten unknown action fails", setup: func(fake *strictAlarmActionFake) {
			fake.transform = func(body []byte) []byte {
				return strictAlarmActionReferenceRewriteAction(body, "CALDAVTEST-UNKNOWN", "DISPLAY")
			}
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"unknown-iana-token: stored object changed semantically"}},
		{name: "rewritten sound binary fails", setup: func(fake *strictAlarmActionFake) {
			fake.transform = strictAlarmActionReferenceRewriteBinary
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"sound-audio: stored object changed semantically"}},
		{name: "PROCEDURE wrong precondition fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("PROCEDURE")
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"valid-calendar-data"}},
		{name: "PROCEDURE wrong status fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("PROCEDURE")
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"want 200/201/204 or 403/409"}},
		{name: "stored PROCEDURE rejection fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("PROCEDURE")
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 5, wantDetails: []string{"procedure rejected GET returned HTTP 200"}},
		{name: "known control rejection fails", setup: func(fake *strictAlarmActionFake) {
			fake.validate = strictAlarmActionReferenceReject("DISPLAY")
		}, want: harness.StatusFail, wantPuts: 1, wantDetails: []string{"known-display PUT returned HTTP 403"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictAlarmActionFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictAlarmActionFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("alarm action result = %+v, want %s", items, profile.want)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("result detail %q does not contain %q", items[0].Detail, detail)
				}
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
				t.Errorf("alarm action fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
