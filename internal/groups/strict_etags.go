package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
	"caldavtest/internal/testdata"
)

type strictETagProfile struct {
	name         string
	kind         string
	component    string
	objectName   string
	contentType  string
	property     string
	initialValue string
	updatedValue string
	initial      []byte
	updated      []byte
	stale        []byte
	weak         []byte
}

func strictParseETag(value string) (string, bool, bool) {
	value = strings.TrimSpace(value)
	strong := true
	if strings.HasPrefix(value, "W/") {
		strong = false
		value = value[2:]
	}
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", false, false
	}
	for i := 1; i < len(value)-1; i++ {
		c := value[i]
		if c < 0x21 || c == 0x22 || c == 0x7f {
			return "", false, false
		}
	}
	return value, strong, true
}

func strictExpectStrongETag(t *harness.T, label, value string) (string, bool) {
	opaque, strong, valid := strictParseETag(value)
	if !valid {
		t.Errorf("%s: malformed ETag %q", label, value)
		return "", false
	}
	if !strong {
		t.Errorf("%s: weak ETag %q, want a strong validator", label, value)
		return "", false
	}
	return opaque, true
}

func strictETagVariant(payload []byte, property, oldValue, newValue string) ([]byte, bool) {
	oldLine := []byte(property + ":" + oldValue)
	if !bytes.Contains(payload, oldLine) {
		return nil, false
	}
	updated := bytes.Replace(payload, oldLine, []byte(property+":"+newValue), 1)
	newLine := []byte(property + ":" + newValue)
	if !bytes.Contains(updated, newLine) {
		return nil, false
	}
	foldedValue := strings.Replace(newValue, " ", "\r\n  ", 1)
	folded := bytes.Replace(updated, newLine, []byte(property+":"+foldedValue), 1)
	return folded, true
}

func strictHasContentLine(payload []byte, property, value string) bool {
	for _, line := range ical.Unfold(string(payload)) {
		line = strings.TrimSpace(line)
		name, lineValue, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		name = strings.SplitN(name, ";", 2)[0]
		if dot := strings.LastIndex(name, "."); dot >= 0 {
			name = name[dot+1:]
		}
		if strings.EqualFold(name, property) && strings.TrimSpace(lineValue) == value {
			return true
		}
	}
	return false
}

func strictExpectContentLine(t *harness.T, label string, payload []byte, property, value string) {
	if !strictHasContentLine(payload, property, value) {
		t.Errorf("%s: missing unfolded %s value %q", label, property, value)
	}
}

func strictPropfindETag(ctx context.Context, t *harness.T, label, obj string) (string, bool) {
	ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false, "<D:getetag/>")
	if err != nil {
		t.Errorf("%s: PROPFIND getetag: %v", label, err)
		return "", false
	}
	r := strictResponse(t, ms, obj, label)
	ps := strictPropstat(r, davNamespace, "getetag", 200)
	if ps == nil {
		t.Errorf("%s: missing successful DAV:getetag propstat", label)
		return "", false
	}
	value, _ := strictPropText(ps, davNamespace, "getetag")
	return strictExpectStrongETag(t, label+" DAV:getetag", value)
}

func strictCheckPUTResponseETag(t *harness.T, label string, putResp, storedResp *client.Response, submitted []byte) {
	values := putResp.Headers.Values("ETag")
	if len(values) > 1 {
		t.Errorf("%s: multiple ETag header lines %q", label, values)
		return
	}
	storedOpaque, storedStrong, storedValid := strictParseETag(storedResp.Headers.Get("ETag"))
	if !storedValid || !storedStrong {
		t.Errorf("%s: stored GET ETag %q is not strong and valid", label, storedResp.Headers.Get("ETag"))
		return
	}
	value := strings.TrimSpace(putResp.Headers.Get("ETag"))
	octetEqual := bytes.Equal(submitted, storedResp.Body)
	if value == "" {
		if octetEqual {
			t.Notef("SHOULD: %s omitted a strong ETag after octet-equivalent storage", label)
		}
		return
	}
	opaque, strong, valid := strictParseETag(value)
	if !valid {
		t.Errorf("%s: malformed PUT ETag %q", label, value)
		return
	}
	if opaque != storedOpaque {
		t.Errorf("%s: PUT ETag %q does not identify the stored representation tagged %q", label, value, storedResp.Headers.Get("ETag"))
	}
	if octetEqual && !strong {
		t.Notef("SHOULD: %s returned a weak ETag after octet-equivalent storage", label)
	}
	if !octetEqual && strong {
		t.Errorf("%s: strong PUT ETag %q returned although storage changed the submitted octets", label, value)
	}
}

func strictRunETagProfile(ctx context.Context, t *harness.T, profile strictETagProfile) error {
	var col string
	switch profile.kind {
	case "calendar":
		col = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "etag-"+profile.name), "/")
		if err := t.Fixtures.MKCALENDAR(ctx, col, profile.name, profile.component); err != nil {
			return err
		}
	case "addressbook":
		col = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "etag-"+profile.name), "/")
		resp, err := t.Fixtures.Request(ctx, "MKCOL", col, dav.MkcolAddressbookBody(profile.name), nil)
		if err != nil {
			return err
		}
		if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 {
			return fmt.Errorf("addressbook fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		if resp.Status != 201 {
			return fmt.Errorf("addressbook fixture returned HTTP %d", resp.Status)
		}
		t.Fixtures.Track(col)
	default:
		return fmt.Errorf("unknown ETag profile kind %q", profile.kind)
	}
	obj := col + "/" + profile.objectName
	t.Fixtures.Track(obj)
	put := func(label string, payload []byte, validator string) *client.Response {
		headers := map[string]string{"Content-Type": profile.contentType}
		if validator != "" {
			headers["If-Match"] = validator
		}
		resp, err := t.Fixtures.Request(ctx, "PUT", obj, payload, headers)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return nil
		}
		return resp
	}
	get := func(label string) *client.Response {
		resp, err := t.Fixtures.GET(ctx, obj)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return nil
		}
		strictExpectStatus(t, label, resp, 200)
		return resp
	}
	initialPut := put(profile.name+" initial PUT", profile.initial, "")
	if initialPut == nil || !strictExpectStatus(t, profile.name+" initial PUT", initialPut, 201) {
		return nil
	}
	initialGet := get(profile.name + " initial GET")
	if initialGet == nil || initialGet.Status != 200 {
		return nil
	}
	initialTag, ok := strictExpectStrongETag(t, profile.name+" initial GET ETag", initialGet.Headers.Get("ETag"))
	if !ok {
		return nil
	}
	strictExpectContentLine(t, profile.name+" initial storage", initialGet.Body, profile.property, profile.initialValue)
	strictCheckPUTResponseETag(t, profile.name+" initial PUT response", initialPut, initialGet, profile.initial)
	propTag, ok := strictPropfindETag(ctx, t, profile.name+" initial PROPFIND", obj)
	if ok && propTag != initialTag {
		t.Errorf("%s: DAV:getetag %q does not match GET ETag %q", profile.name, propTag, initialGet.Headers.Get("ETag"))
	}
	updatedPut := put(profile.name+" current-tag PUT", profile.updated, initialTag)
	if updatedPut == nil || !strictExpectStatus(t, profile.name+" current-tag PUT", updatedPut, 200, 204) {
		return nil
	}
	updatedGet := get(profile.name + " updated GET")
	if updatedGet == nil || updatedGet.Status != 200 {
		return nil
	}
	updatedTag, ok := strictExpectStrongETag(t, profile.name+" updated GET ETag", updatedGet.Headers.Get("ETag"))
	if !ok {
		return nil
	}
	if updatedTag == initialTag {
		t.Errorf("%s: ETag %q did not change after a representation-changing write", profile.name, updatedTag)
	}
	strictExpectContentLine(t, profile.name+" updated storage", updatedGet.Body, profile.property, profile.updatedValue)
	strictCheckPUTResponseETag(t, profile.name+" updated PUT response", updatedPut, updatedGet, profile.updated)
	propTag, ok = strictPropfindETag(ctx, t, profile.name+" updated PROPFIND", obj)
	if ok && propTag != updatedTag {
		t.Errorf("%s: updated DAV:getetag %q does not match GET ETag %q", profile.name, propTag, updatedGet.Headers.Get("ETag"))
	}
	for _, probe := range []struct {
		label     string
		validator string
		payload   []byte
	}{
		{label: "stale-tag PUT", validator: initialTag, payload: profile.stale},
		{label: "weak-tag PUT", validator: "W/" + updatedTag, payload: profile.weak},
	} {
		resp := put(profile.name+" "+probe.label, probe.payload, probe.validator)
		if resp == nil {
			continue
		}
		strictExpectStatus(t, profile.name+" "+probe.label, resp, 412)
		after := get(profile.name + " " + probe.label + " rollback GET")
		if after != nil && after.Status == 200 {
			if !bytes.Equal(after.Body, updatedGet.Body) {
				t.Errorf("%s: %s changed the stored representation", profile.name, probe.label)
			}
			afterTag, valid := strictExpectStrongETag(t, profile.name+" "+probe.label+" rollback ETag", after.Headers.Get("ETag"))
			if valid && afterTag != updatedTag {
				t.Errorf("%s: %s changed ETag from %q to %q", profile.name, probe.label, updatedTag, afterTag)
			}
		}
	}
	return nil
}

func strictETagProfiles() ([]strictETagProfile, error) {
	fixtures := []struct {
		name         string
		kind         string
		component    string
		objectName   string
		contentType  string
		property     string
		initialValue string
		updatedValue string
		payload      []byte
	}{
		{name: "vevent", kind: "calendar", component: "VEVENT", objectName: "event.ics", contentType: "text/calendar; charset=utf-8", property: "SUMMARY", initialValue: "Valid event", updatedValue: "Updated event", payload: testdata.MustGet("ical/valid/event.ics")},
		{name: "vtodo", kind: "calendar", component: "VTODO", objectName: "todo.ics", contentType: "text/calendar; charset=utf-8", property: "SUMMARY", initialValue: "Valid todo", updatedValue: "Updated todo", payload: testdata.MustGet("ical/valid/todo.ics")},
		{name: "vcard3", kind: "addressbook", objectName: "card3.vcf", contentType: "text/vcard; charset=utf-8; version=3.0", property: "FN", initialValue: "Alice Example", updatedValue: "Alicia Example", payload: testdata.MustGet("vcard/valid/vcard30-alice.vcf")},
		{name: "vcard4", kind: "addressbook", objectName: "card4.vcf", contentType: "text/vcard; charset=utf-8; version=4.0", property: "FN", initialValue: "Alice Example", updatedValue: "Alicia Example", payload: testdata.MustGet("vcard/valid/vcard40.vcf")},
	}
	profiles := make([]strictETagProfile, 0, len(fixtures))
	for _, fixture := range fixtures {
		initial, ok := strictETagVariant(fixture.payload, fixture.property, fixture.initialValue, fixture.initialValue)
		if !ok {
			return nil, fmt.Errorf("cannot build initial %s variant", fixture.name)
		}
		updated, ok := strictETagVariant(fixture.payload, fixture.property, fixture.initialValue, fixture.updatedValue)
		if !ok {
			return nil, fmt.Errorf("cannot build updated %s variant", fixture.name)
		}
		stale, ok := strictETagVariant(fixture.payload, fixture.property, fixture.initialValue, "Stale write")
		if !ok {
			return nil, fmt.Errorf("cannot build stale %s variant", fixture.name)
		}
		weak, ok := strictETagVariant(fixture.payload, fixture.property, fixture.initialValue, "Weak write")
		if !ok {
			return nil, fmt.Errorf("cannot build weak %s variant", fixture.name)
		}
		profiles = append(profiles, strictETagProfile{
			name: fixture.name, kind: fixture.kind, component: fixture.component, objectName: fixture.objectName,
			contentType: fixture.contentType, property: fixture.property, initialValue: fixture.initialValue,
			updatedValue: fixture.updatedValue, initial: initial, updated: updated, stale: stale, weak: weak,
		})
	}
	return profiles, nil
}

func registerStrictETags(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-etags",
		Cases: []harness.Case{
			{
				ID: "19d.30-strong-calendar-address-entity-tags", Group: "strict-etags", Kind: harness.Positive,
				RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) || abRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					profiles, err := strictETagProfiles()
					if err != nil {
						return err
					}
					completed := false
					for _, profile := range profiles {
						if profile.kind == "calendar" && !calRequired(t.Feats) || profile.kind == "addressbook" && !abRequired(t.Feats) {
							continue
						}
						if err := strictRunETagProfile(ctx, t, profile); err != nil {
							if errors.Is(err, fixtures.ErrUnsupported) {
								t.Notef("%s: %v", profile.name, err)
								continue
							}
							return err
						}
						completed = true
					}
					if !completed {
						return fmt.Errorf("no supported calendar or addressbook ETag profile: %w", fixtures.ErrUnsupported)
					}
					return nil
				},
			},
		},
	})
}
