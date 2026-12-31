package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

type strictSyncProfile struct {
	name string
	kind string
}

func strictSyncProfiles(f *discovery.Features) []strictSyncProfile {
	var profiles []strictSyncProfile
	if calRequired(f) {
		profiles = append(profiles, strictSyncProfile{name: "calendar", kind: "calendar"})
	}
	if abRequired(f) {
		profiles = append(profiles, strictSyncProfile{name: "addressbook", kind: "addressbook"})
	}
	if f.PlainHome != "" {
		profiles = append(profiles, strictSyncProfile{name: "plain", kind: "plain"})
	}
	return profiles
}

func strictCreateSyncCollection(ctx context.Context, t *harness.T, profile strictSyncProfile, suffix string) (string, error) {
	name := "sync-" + profile.name + "-" + suffix
	switch profile.kind {
	case "calendar":
		col := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, name), "/")
		if err := t.Fixtures.MKCALENDAR(ctx, col, name, "VEVENT"); err != nil {
			return "", err
		}
		return col, nil
	case "addressbook":
		col := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, name), "/")
		resp, err := t.Fixtures.Request(ctx, "MKCOL", col, dav.MkcolAddressbookBody(name), nil)
		if err != nil {
			return "", err
		}
		if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 {
			return "", fmt.Errorf("addressbook sync fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		if resp.Status != 201 {
			return "", fmt.Errorf("addressbook sync fixture returned HTTP %d", resp.Status)
		}
		t.Fixtures.Track(col)
		return col, nil
	case "plain":
		col := davCol(t, name)
		if err := t.Fixtures.MKCOL(ctx, col); err != nil {
			return "", err
		}
		return col, nil
	default:
		return "", fmt.Errorf("unknown sync profile %q", profile.kind)
	}
}

func strictValidSyncToken(token string) bool {
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return false
	}
	u, err := url.Parse(token)
	if err != nil || !u.IsAbs() || len(token) <= len(u.Scheme)+1 {
		return false
	}
	if u.Opaque == "" && u.Host == "" && u.Path == "" {
		return false
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Host == "" {
		return false
	}
	return true
}

func strictSyncToken(ctx context.Context, t *harness.T, label, path string) (string, bool, error) {
	ms, resp, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:supported-report-set/>", "<D:sync-token/>")
	if err != nil {
		return "", false, err
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", false, fmt.Errorf("%s: parse PROPFIND XML: %w", label, err)
	}
	xmlResponse := strictXMLResponse(root, path)
	if xmlResponse == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return "", false, nil
	}
	reports := strictXMLProperty(xmlResponse, davNamespace, "supported-report-set", 200)
	supported := reports != nil && strictXMLDescendant(reports, davNamespace, "sync-collection") != nil
	if !supported {
		return "", false, nil
	}
	r := strictResponse(t, ms, path, label)
	ps := strictPropstat(r, davNamespace, "sync-token", 200)
	if ps == nil {
		t.Errorf("%s: sync-collection is advertised but DAV:sync-token has no successful propstat", label)
		return "", true, nil
	}
	token, _ := strictPropText(ps, davNamespace, "sync-token")
	if !strictValidSyncToken(token) {
		t.Errorf("%s: DAV:sync-token %q is not a nonempty absolute URI without whitespace", label, token)
		return "", true, nil
	}
	return token, true, nil
}

func strictRunSyncProfiles(ctx context.Context, t *harness.T, suffix string, run func(context.Context, *harness.T, strictSyncProfile, string) error) error {
	completed := false
	for _, profile := range strictSyncProfiles(t.Feats) {
		col, err := strictCreateSyncCollection(ctx, t, profile, suffix)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("%s sync profile: %v", profile.name, err)
				continue
			}
			return err
		}
		_, supported, err := strictSyncToken(ctx, t, profile.name+" sync discovery", col)
		if err != nil {
			return err
		}
		if !supported {
			t.Notef("%s collection does not advertise sync-collection; profile skipped", profile.name)
			continue
		}
		if err := run(ctx, t, profile, col); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("%s sync profile: %v", profile.name, err)
				continue
			}
			return err
		}
		completed = true
	}
	if !completed {
		return fmt.Errorf("no sync-supporting collection profile: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func strictSyncTokenAllprop(ctx context.Context, t *harness.T, label, path string) error {
	ms, _, err := t.Fixtures.Propfind(ctx, path, "0", true)
	if err != nil {
		return err
	}
	r := strictResponse(t, ms, path, label+" allprop")
	if strictPropstat(r, davNamespace, "sync-token") != nil {
		t.Notef("SHOULD NOT: %s allprop included DAV:sync-token", label)
	}
	return nil
}

type strictSyncMember struct {
	path     string
	property string
	value    string
	payload  []byte
}

func strictPutSyncMember(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) (strictSyncMember, error) {
	member := strictSyncMember{}
	switch profile.kind {
	case "calendar":
		member.path = col + "/event.ics"
		member.property = "SUMMARY"
		member.value = "Valid event"
		member.payload = testdata.MustGet("ical/valid/event.ics")
		if err := t.Fixtures.PUT(ctx, member.path, "text/calendar; charset=utf-8", member.payload); err != nil {
			return member, err
		}
	case "addressbook":
		member.path = col + "/card.vcf"
		member.property = "FN"
		member.value = "Alice Example"
		member.payload = testdata.MustGet("vcard/valid/vcard30-alice.vcf")
		if err := t.Fixtures.PUT(ctx, member.path, "text/vcard; charset=utf-8; version=3.0", member.payload); err != nil {
			return member, err
		}
	case "plain":
		member.path = col + "/file.txt"
		member.value = "sync member"
		member.payload = []byte(member.value)
		if err := putText(ctx, t, member.path, member.value); err != nil {
			return member, err
		}
	default:
		return member, fmt.Errorf("unknown sync member profile %q", profile.kind)
	}
	return member, nil
}

func strictExpectSyncMember(ctx context.Context, t *harness.T, label string, member strictSyncMember, path string) error {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label, resp, 200) {
		return nil
	}
	if member.property == "" {
		if !bytes.Equal(resp.Body, member.payload) {
			t.Errorf("%s: body = %q, want %q", label, resp.Body, member.payload)
		}
	} else {
		strictExpectContentLine(t, label, resp.Body, member.property, member.value)
	}
	return nil
}

func strictSyncIfHeader(col, token string) string {
	tag := "/" + strings.Trim(strings.TrimSpace(col), "/") + "/"
	return "<" + tag + "> (<" + token + ">)"
}

func strictSyncIfMember(profile strictSyncProfile, col, name, value string) strictSyncMember {
	member := strictSyncMember{value: value}
	switch profile.kind {
	case "calendar":
		member.path = col + "/" + name + ".ics"
		member.property = "SUMMARY"
		member.payload = icalEvent(name+"@caldavtest.local", "20260202T090000Z", "20260202T100000Z", value)
	case "addressbook":
		member.path = col + "/" + name + ".vcf"
		member.property = "FN"
		member.payload = bytes.Replace(testdata.MustGet("vcard/valid/vcard30-alice.vcf"), []byte("card-1@caldavtest.local"), []byte(name+"@caldavtest.local"), 1)
		member.payload = bytes.Replace(member.payload, []byte("FN:Alice Example"), []byte("FN:"+value), 1)
	case "plain":
		member.path = col + "/" + name + ".txt"
		member.payload = []byte(value)
	}
	return member
}

func strictSyncIfContentType(profile strictSyncProfile) string {
	switch profile.kind {
	case "calendar":
		return "text/calendar; charset=utf-8"
	case "addressbook":
		return "text/vcard; charset=utf-8; version=3.0"
	default:
		return "text/plain; charset=utf-8"
	}
}

func strictPutSyncIfMember(ctx context.Context, t *harness.T, profile strictSyncProfile, member strictSyncMember) error {
	if profile.kind == "plain" {
		return putText(ctx, t, member.path, string(member.payload))
	}
	return t.Fixtures.PUT(ctx, member.path, strictSyncIfContentType(profile), member.payload)
}

func strictSyncReportLevel(ctx context.Context, t *harness.T, path, token, level string) (*dav.Multistatus, *client.Response, error) {
	body := dav.SyncCollectionBody(token, 0)
	body = bytes.Replace(body, []byte(`<D:sync-level>1</D:sync-level>`), []byte(`<D:sync-level>`+level+`</D:sync-level>`), 1)
	return syncReport(ctx, t, path, body)
}

func strictExpectInitialSyncResponses(t *harness.T, label string, ms *dav.Multistatus, want ...string) {
	if ms == nil {
		t.Errorf("%s: missing multistatus", label)
		return
	}
	hrefs := make([]string, 0, len(ms.Responses))
	for i := range ms.Responses {
		r := &ms.Responses[i]
		hrefs = append(hrefs, r.Href)
		if code, err := dav.StatusCode(r.Status); err == nil && code == 404 {
			t.Errorf("%s: initial synchronization returned removed member %s", label, r.Href)
		}
		if strings.TrimSpace(r.Status) != "" {
			t.Errorf("%s: member %s has unexpected response-level status %q", label, r.Href, r.Status)
		}
		if len(r.Propstats) == 0 {
			t.Errorf("%s: changed member %s has no propstat", label, r.Href)
		}
	}
	normalizedWant := make([]string, len(want))
	for i, path := range want {
		normalizedWant[i] = "/" + strings.TrimPrefix(path, "/")
	}
	if !strictHrefSetEqual(hrefs, normalizedWant) {
		t.Errorf("%s: member hrefs = %v, want %v", label, hrefs, normalizedWant)
	}
}

func strictExpectRemovedSyncResponses(t *harness.T, label string, ms *dav.Multistatus, want ...string) {
	if ms == nil {
		t.Errorf("%s: missing multistatus", label)
		return
	}
	hrefs := make([]string, 0, len(ms.Responses))
	for i := range ms.Responses {
		r := &ms.Responses[i]
		hrefs = append(hrefs, r.Href)
		code, err := dav.StatusCode(r.Status)
		if err != nil || code != 404 {
			t.Errorf("%s: removed member %s has response status %q, want 404", label, r.Href, r.Status)
		}
		if len(r.Propstats) != 0 {
			t.Errorf("%s: removed member %s unexpectedly has propstats", label, r.Href)
		}
	}
	normalizedWant := make([]string, len(want))
	for i, path := range want {
		normalizedWant[i] = "/" + strings.TrimPrefix(path, "/")
	}
	if !strictHrefSetEqual(hrefs, normalizedWant) {
		t.Errorf("%s: removed hrefs = %v, want only %v", label, hrefs, normalizedWant)
	}
}

func strictExpectSubsequentSyncResponses(t *harness.T, label string, ms *dav.Multistatus, changed, removed []string) {
	if ms == nil {
		t.Errorf("%s: missing multistatus", label)
		return
	}
	expected := map[string]string{}
	want := make([]string, 0, len(changed)+len(removed))
	for _, path := range changed {
		canonical := strictHrefPath("/" + strings.TrimPrefix(path, "/"))
		expected[canonical] = "changed"
		want = append(want, canonical)
	}
	for _, path := range removed {
		canonical := strictHrefPath("/" + strings.TrimPrefix(path, "/"))
		expected[canonical] = "removed"
		want = append(want, canonical)
	}
	hrefs := make([]string, 0, len(ms.Responses))
	seen := map[string]bool{}
	for i := range ms.Responses {
		r := &ms.Responses[i]
		canonical := strictHrefPath(r.Href)
		hrefs = append(hrefs, r.Href)
		if seen[canonical] {
			t.Errorf("%s: duplicate response for %s", label, canonical)
		}
		seen[canonical] = true
		switch expected[canonical] {
		case "changed":
			if strings.TrimSpace(r.Status) != "" {
				t.Errorf("%s: changed member %s has response-level status %q", label, canonical, r.Status)
			}
			if len(r.Propstats) == 0 {
				t.Errorf("%s: changed member %s has no propstat", label, canonical)
			}
		case "removed":
			code, err := dav.StatusCode(r.Status)
			if err != nil || code != 404 {
				t.Errorf("%s: removed member %s has response status %q, want 404", label, canonical, r.Status)
			}
			if len(r.Propstats) != 0 {
				t.Errorf("%s: removed member %s unexpectedly has propstats", label, canonical)
			}
		default:
			t.Errorf("%s: unexpected member response %s", label, canonical)
		}
	}
	if !strictHrefSetEqual(hrefs, want) {
		t.Errorf("%s: response hrefs = %v, want %v", label, hrefs, want)
	}
}

func strictSyncLimitDisregarded(ms *dav.Multistatus, requestPath string, expected []string) bool {
	if ms == nil || len(ms.Responses) == 0 {
		return false
	}
	requestCanonical := strictHrefPath("/" + strings.TrimPrefix(strings.TrimSpace(requestPath), "/"))
	expectedSet := map[string]bool{}
	for _, path := range expected {
		expectedSet[strictHrefPath("/"+strings.TrimPrefix(path, "/"))] = true
	}
	seen := map[string]bool{}
	for _, response := range ms.Responses {
		canonical := strictHrefPath(response.Href)
		if canonical == requestCanonical {
			return false
		}
		if code, err := dav.StatusCode(response.Status); err == nil && code == 507 {
			return false
		}
		if !expectedSet[canonical] {
			return false
		}
		seen[canonical] = true
	}
	return len(seen) == len(expectedSet)
}

func strictExpectSyncLimitTruncation(t *harness.T, label string, ms *dav.Multistatus, body []byte, requestPath, requestToken string, limit int, expected []string) {
	strictSyncResponseShapes(t, label, body, true)
	if ms == nil {
		t.Errorf("%s: missing truncation multistatus", label)
		return
	}
	expectedSet := map[string]bool{}
	for _, path := range expected {
		expectedSet[strictHrefPath("/"+strings.TrimPrefix(path, "/"))] = true
	}
	requestCanonical := strictHrefPath("/" + strings.TrimPrefix(strings.TrimSpace(requestPath), "/"))
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed truncation XML: %v", label, err)
		return
	}
	var requestResponses []*strictXMLNode
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if strictHrefPath(href) == requestCanonical {
			requestResponses = append(requestResponses, response)
		}
	}
	if len(requestResponses) != 1 {
		t.Errorf("%s: request-URI has %d responses, want one 507 truncation response", label, len(requestResponses))
	} else {
		response := requestResponses[0]
		statuses := strictXMLChildren(response, davNamespace, "status")
		if len(statuses) != 1 {
			t.Errorf("%s: request-URI truncation has %d statuses, want one 507", label, len(statuses))
		} else if code, statusErr := dav.StatusCode(strictXMLText(statuses[0])); statusErr != nil || code != 507 {
			t.Errorf("%s: request-URI status = %q, want 507", label, strictXMLText(statuses[0]))
		}
		errors := strictXMLChildren(response, davNamespace, "error")
		if len(errors) != 1 || strictXMLFirst(errors[0], davNamespace, "number-of-matches-within-limits") == nil {
			t.Notef("SHOULD: %s request-URI 507 omitted DAV:number-of-matches-within-limits", label)
		}
	}
	members := 0
	for _, response := range ms.Responses {
		canonical := strictHrefPath(response.Href)
		if canonical == requestCanonical {
			continue
		}
		if code, statusErr := dav.StatusCode(response.Status); statusErr == nil && code == 507 {
			t.Errorf("%s: truncation status 507 is on member %s instead of the request-URI", label, response.Href)
			continue
		}
		members++
		if !expectedSet[canonical] {
			t.Errorf("%s: unexpected partial-result member %s", label, response.Href)
		}
		if strings.TrimSpace(response.Status) != "" {
			t.Errorf("%s: partial changed member %s has response-level status %q", label, response.Href, response.Status)
		}
	}
	if members > limit {
		t.Errorf("%s: truncated result contains %d member responses, limit is %d", label, members, limit)
	}
	if members >= len(expected) {
		t.Errorf("%s: all %d changes were presented with truncation, result is complete", label, members)
	}
	if members == 0 {
		t.Notef("SHOULD: %s truncation included no partial member results", label)
	}
	newToken := strings.TrimSpace(ms.SyncToken)
	if !strictValidSyncToken(newToken) {
		t.Errorf("%s: invalid partial-result sync-token %q", label, ms.SyncToken)
	}
	if newToken == requestToken {
		t.Errorf("%s: partial-result sync-token did not advance", label)
	}
}

func strictSplitSyncTraversalResponse(t *harness.T, label string, ms *dav.Multistatus, body []byte, child, reason string) (bool, *dav.Multistatus) {
	filtered := &dav.Multistatus{}
	canonicalChild := strictHrefPath("/" + strings.TrimPrefix(strings.TrimSpace(child), "/"))
	if ms != nil {
		filtered.SyncToken = ms.SyncToken
		for _, response := range ms.Responses {
			if strictHrefPath(response.Href) != canonicalChild {
				filtered.Responses = append(filtered.Responses, response)
			}
		}
	}
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed traversal multistatus: %v", label, err)
		return true, filtered
	}
	var matches []*strictXMLNode
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if strictHrefPath(href) == canonicalChild {
			matches = append(matches, response)
		}
	}
	if len(matches) == 0 {
		return false, filtered
	}
	if len(matches) != 1 {
		t.Errorf("%s: child %s has %d responses, want exactly one", label, child, len(matches))
	}
	response := matches[0]
	statuses := strictXMLChildren(response, davNamespace, "status")
	if len(statuses) == 0 {
		return false, filtered
	}
	if len(statuses) == 1 {
		code, statusErr := dav.StatusCode(strictXMLText(statuses[0]))
		if statusErr != nil || code != 403 {
			return false, filtered
		}
	}
	if len(statuses) != 1 {
		t.Errorf("%s: child %s has %d response-level statuses, want one 403", label, child, len(statuses))
	} else if code, statusErr := dav.StatusCode(strictXMLText(statuses[0])); statusErr != nil || code != 403 {
		t.Errorf("%s: child %s status = %q, want 403", label, child, strictXMLText(statuses[0]))
	}
	if propstats := strictXMLChildren(response, davNamespace, "propstat"); len(propstats) != 0 {
		t.Errorf("%s: refused child %s unexpectedly has %d propstats", label, child, len(propstats))
	}
	errors := strictXMLChildren(response, davNamespace, "error")
	if len(errors) != 1 || strictXMLFirst(errors[0], davNamespace, reason) == nil {
		t.Errorf("%s: refused child %s must have one DAV:error containing DAV:%s", label, child, reason)
	}
	return true, filtered
}

func registerStrictSync(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-sync",
		Cases: []harness.Case{
			{
				ID: "19d.34a-proppatch-sync-token-protected", Group: "strict-sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "protected", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						for _, probe := range []struct {
							name string
							body []byte
						}{
							{name: "set", body: dav.PropPatchSetBody(`<D:sync-token xmlns:D="DAV:">urn:caldavtest:forged</D:sync-token>`)},
							{name: "remove", body: dav.PropPatchRemoveBody(`<D:sync-token xmlns:D="DAV:"/>`)},
						} {
							before, _, err := strictSyncToken(ctx, t, profile.name+" before protected "+probe.name, col)
							if err != nil {
								return err
							}
							resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, probe.body, nil)
							if err != nil {
								return err
							}
							label := profile.name + " protected sync-token " + probe.name
							r := strictProtectedPropupdateResponse(t, label, col, resp)
							if r != nil {
								strictExpectNo200Propstats(t, label, r)
								strictExpectFailedPropstat(t, label, r, davNamespace, "sync-token", 403)
							}
							strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
							after, _, err := strictSyncToken(ctx, t, label+" rollback", col)
							if err != nil {
								return err
							}
							if after != before {
								t.Errorf("%s: sync-token changed from %q to %q", label, before, after)
							}
						}
						if !strictSetDeadProperty(ctx, t, col, "before", "old") {
							return nil
						}
						before, _, err := strictSyncToken(ctx, t, profile.name+" before atomic protected patch", col)
						if err != nil {
							return err
						}
						body := []byte(`<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:set><D:prop><X:before>new</X:before></D:prop></D:set><D:set><D:prop><D:sync-token>urn:caldavtest:forged</D:sync-token></D:prop></D:set><D:set><D:prop><X:after>dependent</X:after></D:prop></D:set></D:propertyupdate>`)
						resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, body, nil)
						if err != nil {
							return err
						}
						label := profile.name + " atomic protected sync-token PROPPATCH"
						r := strictProtectedPropupdateResponse(t, label, col, resp)
						if r != nil {
							strictExpectNo200Propstats(t, label, r)
							strictExpectFailedPropstat(t, label, r, davNamespace, "sync-token", 403)
							strictExpectPropstat(t, label+" original dead property", r, testNamespace, "before", 424)
							strictExpectPropstat(t, label+" dependent dead property", r, testNamespace, "after", 424)
						}
						strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
						after, _, err := strictSyncToken(ctx, t, label+" token rollback", col)
						if err != nil {
							return err
						}
						if after != before {
							t.Errorf("%s: sync-token changed from %q to %q", label, before, after)
						}
						ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, `<X:before xmlns:X="urn:caldavtest:test"/>`, `<X:after xmlns:X="urn:caldavtest:test"/>`)
						if err != nil {
							return err
						}
						propertyResponse := strictResponse(t, ms, col, label+" property rollback")
						beforeProperty := strictPropstat(propertyResponse, testNamespace, "before", 200)
						value, _ := strictPropText(beforeProperty, testNamespace, "before")
						if beforeProperty == nil || value != "old" {
							t.Errorf("%s: original dead property = %q, want old", label, value)
						}
						strictExpectPropstat(t, label+" dependent property rollback", propertyResponse, testNamespace, "after", 404)
						return nil
					})
				},
			},
			{
				ID: "19d.34-sync-token-allprop-copy-move", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "copy-move", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						for _, method := range []string{"COPY", "MOVE"} {
							source := col
							if method == "MOVE" {
								var err error
								source, err = strictCreateSyncCollection(ctx, t, profile, "copy-move-move")
								if err != nil {
									return err
								}
								_, supported, err := strictSyncToken(ctx, t, profile.name+" MOVE source discovery", source)
								if err != nil {
									return err
								}
								if !supported {
									t.Notef("%s MOVE source does not advertise sync-collection; variant skipped", profile.name)
									continue
								}
							}
							member, err := strictPutSyncMember(ctx, t, profile, source)
							if err != nil {
								return err
							}
							label := profile.name + " " + method + " sync-token"
							if err := strictSyncTokenAllprop(ctx, t, label+" source collection", source); err != nil {
								return err
							}
							_, memberSupported, err := strictSyncToken(ctx, t, label+" source member discovery", member.path)
							if err != nil {
								return err
							}
							if memberSupported {
								if err := strictSyncTokenAllprop(ctx, t, label+" source member", member.path); err != nil {
									return err
								}
							}
							sourceToken, supported, err := strictSyncToken(ctx, t, label+" source", source)
							if err != nil {
								return err
							}
							if !supported || sourceToken == "" {
								continue
							}
							destination := source + "-" + strings.ToLower(method) + "-destination"
							t.Fixtures.Track(destination)
							resp, err := t.Fixtures.Request(ctx, method, source, nil, map[string]string{
								"Destination": t.Client.Root() + "/" + destination,
								"Depth":       "infinity",
								"Overwrite":   "F",
							})
							if err != nil {
								return err
							}
							if !strictExpectStatus(t, label, resp, 201) {
								continue
							}
							if method == "COPY" {
								afterSource, _, err := strictSyncToken(ctx, t, label+" source preservation", source)
								if err != nil {
									return err
								}
								if afterSource != sourceToken {
									t.Errorf("%s: COPY changed source token from %q to %q", label, sourceToken, afterSource)
								}
							} else {
								strictExpectMissing(ctx, t, label+" source removal", source)
							}
							destinationMember := strictSyncMember{path: destination + strings.TrimPrefix(member.path, source), property: member.property, value: member.value, payload: member.payload}
							if err := strictExpectSyncMember(ctx, t, label+" destination member", destinationMember, destinationMember.path); err != nil {
								return err
							}
							destinationToken, supported, err := strictSyncToken(ctx, t, label+" destination", destination)
							if err != nil {
								return err
							}
							if !supported || destinationToken == "" {
								t.Errorf("%s: destination does not expose a valid sync-token", label)
								continue
							}
							if err := strictSyncTokenAllprop(ctx, t, label+" destination collection", destination); err != nil {
								return err
							}
							if destinationToken == sourceToken {
								t.Notef("%s: destination and source use the same opaque token %q; foreign-token rejection is not distinguishable", label, sourceToken)
							} else {
								_, foreignResp, err := syncReport(ctx, t, destination, dav.SyncCollectionBody(sourceToken, 0))
								if err != nil {
									return err
								}
								strictExpectError(t, label+" foreign source token", foreignResp, 0, davNamespace, "valid-sync-token")
							}
							ms, currentResp, err := syncReport(ctx, t, destination, dav.SyncCollectionBody(destinationToken, 0))
							if err != nil {
								return err
							}
							if !strictExpectStatus(t, label+" current destination token", currentResp, 207) {
								continue
							}
							strictSyncResponseShapes(t, label+" current destination token", currentResp.Body, false)
							if ms == nil {
								continue
							}
							if len(ms.Responses) != 0 {
								t.Errorf("%s: current destination token reported %d changes, want none", label, len(ms.Responses))
							}
							newToken := strings.TrimSpace(ms.SyncToken)
							if !strictValidSyncToken(newToken) {
								t.Errorf("%s: current sync report returned invalid new token %q", label, ms.SyncToken)
							}
						}
						return nil
					})
				},
			},
			{
				ID: "19d.21-current-sync-token-if-header", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "if-current", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						putCurrent := func(member strictSyncMember, expected ...int) error {
							label := profile.name + " current sync-token PUT " + member.path
							token, supported, err := strictSyncToken(ctx, t, label+" before", col)
							if err != nil {
								return err
							}
							if !supported || token == "" {
								return nil
							}
							t.Fixtures.Track(member.path)
							resp, err := t.Fixtures.Request(ctx, "PUT", member.path, member.payload, map[string]string{
								"Content-Type": strictSyncIfContentType(profile),
								"If":           strictSyncIfHeader(col, token),
							})
							if err != nil {
								return err
							}
							if !strictExpectStatus(t, label, resp, expected...) {
								return nil
							}
							if err := strictExpectSyncMember(ctx, t, label+" stored member", member, member.path); err != nil {
								return err
							}
							after, _, err := strictSyncToken(ctx, t, label+" after", col)
							if err != nil {
								return err
							}
							if after == token {
								t.Errorf("%s: collection sync-token did not advance from %q", label, token)
							}
							return nil
						}
						created := strictSyncIfMember(profile, col, "created", "created value")
						if err := putCurrent(created, 201); err != nil {
							return err
						}
						updated := strictSyncIfMember(profile, col, "created", "updated value")
						if err := putCurrent(updated, 200, 204); err != nil {
							return err
						}
						if profile.kind != "plain" {
							t.Notef("%s MKCOL variant skipped because nested plain collections are not valid in this profile", profile.name)
							return nil
						}
						child := col + "/child"
						token, supported, err := strictSyncToken(ctx, t, profile.name+" current sync-token MKCOL before", col)
						if err != nil {
							return err
						}
						if !supported || token == "" {
							return nil
						}
						t.Fixtures.Track(child)
						resp, err := t.Fixtures.Request(ctx, "MKCOL", child, nil, map[string]string{"If": strictSyncIfHeader(col, token)})
						if err != nil {
							return err
						}
						label := profile.name + " current sync-token MKCOL"
						if !strictExpectStatus(t, label, resp, 201) {
							return nil
						}
						ms, _, err := t.Fixtures.Propfind(ctx, child, "0", false, "<D:resourcetype/>")
						if err != nil {
							return err
						}
						r := strictResponse(t, ms, child, label+" collection verification")
						if r == nil || r.Prop() == nil || !r.Prop().HasResourcetype("collection") {
							t.Errorf("%s: child was not created as a DAV:collection", label)
						}
						after, _, err := strictSyncToken(ctx, t, label+" after", col)
						if err != nil {
							return err
						}
						if after == token {
							t.Errorf("%s: collection sync-token did not advance from %q", label, token)
						}
						return nil
					})
				},
			},
			{
				ID: "19d.21a-stale-sync-token-if-header", Group: "strict-sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "if-stale", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						original := strictSyncIfMember(profile, col, "original", "original value")
						if err := strictPutSyncIfMember(ctx, t, profile, original); err != nil {
							return err
						}
						stale, supported, err := strictSyncToken(ctx, t, profile.name+" stale token capture", col)
						if err != nil {
							return err
						}
						if !supported || stale == "" {
							return nil
						}
						advance := strictSyncIfMember(profile, col, "advance", "advance value")
						if err := strictPutSyncIfMember(ctx, t, profile, advance); err != nil {
							return err
						}
						current, _, err := strictSyncToken(ctx, t, profile.name+" current token after advance", col)
						if err != nil {
							return err
						}
						if current == stale {
							t.Errorf("%s: collection token did not advance from %q; stale variants are inconclusive", profile.name, stale)
							return nil
						}
						expectUnchanged := func(label string) error {
							after, _, err := strictSyncToken(ctx, t, label+" token rollback", col)
							if err != nil {
								return err
							}
							if after != current {
								t.Errorf("%s: rejected request changed collection token from %q to %q", label, current, after)
							}
							return nil
						}
						created := strictSyncIfMember(profile, col, "stale-created", "must not exist")
						t.Fixtures.Track(created.path)
						resp, err := t.Fixtures.Request(ctx, "PUT", created.path, created.payload, map[string]string{
							"Content-Type": strictSyncIfContentType(profile),
							"If":           strictSyncIfHeader(col, stale),
						})
						if err != nil {
							return err
						}
						label := profile.name + " stale sync-token PUT create"
						strictExpectStatus(t, label, resp, 412)
						strictExpectMissing(ctx, t, label+" non-creation", created.path)
						if err := expectUnchanged(label); err != nil {
							return err
						}
						replacement := strictSyncIfMember(profile, col, "original", "replacement value")
						t.Fixtures.Track(replacement.path)
						resp, err = t.Fixtures.Request(ctx, "PUT", replacement.path, replacement.payload, map[string]string{
							"Content-Type": strictSyncIfContentType(profile),
							"If":           strictSyncIfHeader(col, stale),
						})
						if err != nil {
							return err
						}
						label = profile.name + " stale sync-token PUT overwrite"
						strictExpectStatus(t, label, resp, 412)
						if err := strictExpectSyncMember(ctx, t, label+" original content", original, original.path); err != nil {
							return err
						}
						if err := expectUnchanged(label); err != nil {
							return err
						}
						if profile.kind != "plain" {
							t.Notef("%s stale MKCOL variant skipped because nested plain collections are not valid in this profile", profile.name)
							return nil
						}
						child := col + "/stale-child"
						t.Fixtures.Track(child)
						resp, err = t.Fixtures.Request(ctx, "MKCOL", child, nil, map[string]string{"If": strictSyncIfHeader(col, stale)})
						if err != nil {
							return err
						}
						label = profile.name + " stale sync-token MKCOL"
						strictExpectStatus(t, label, resp, 412)
						strictExpectMissing(ctx, t, label+" non-creation", child)
						return expectUnchanged(label)
					})
				},
			},
			{
				ID: "19d.23-initial-full-synchronization", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "initial-full", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						member, err := strictPutSyncMember(ctx, t, profile, col)
						if err != nil {
							return err
						}
						levelOne := []string{member.path}
						infinite := append([]string{}, levelOne...)
						runInfinite := true
						if profile.kind == "plain" {
							child := col + "/child"
							if err := t.Fixtures.MKCOL(ctx, child); err != nil {
								return err
							}
							nested := strictSyncIfMember(profile, child, "nested", "nested value")
							if err := strictPutSyncIfMember(ctx, t, profile, nested); err != nil {
								return err
							}
							levelOne = append(levelOne, child)
							_, supported, err := strictSyncToken(ctx, t, profile.name+" initial full child discovery", child)
							if err != nil {
								return err
							}
							if supported {
								infinite = append(infinite, child, nested.path)
							} else {
								runInfinite = false
								t.Notef("%s infinite initial sync skipped because the child collection does not support sync; unsupported-child behavior belongs to 19d.18a", profile.name)
							}
						}
						for _, probe := range []struct {
							level string
							want  []string
						}{{level: "1", want: levelOne}, {level: "infinite", want: infinite}} {
							if probe.level == "infinite" && !runInfinite {
								continue
							}
							label := profile.name + " initial full sync-level " + probe.level
							ms, resp, err := strictSyncReportLevel(ctx, t, col, "", probe.level)
							if err != nil {
								return err
							}
							if !strictExpectStatus(t, label, resp, 207) {
								continue
							}
							strictSyncResponseShapes(t, label, resp.Body, false)
							strictExpectInitialSyncResponses(t, label, ms, probe.want...)
							if ms != nil && !strictValidSyncToken(strings.TrimSpace(ms.SyncToken)) {
								t.Errorf("%s: invalid new sync-token %q", label, ms.SyncToken)
							}
						}
						return nil
					})
				},
			},
			{
				ID: "19d.25-infinite-sync-collection-deletion", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "delete-subtree", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						if profile.kind != "plain" {
							return fmt.Errorf("%s nested-collection deletion profile is not applicable: %w", profile.name, fixtures.ErrUnsupported)
						}
						root, err := strictPutSyncMember(ctx, t, profile, col)
						if err != nil {
							return err
						}
						child := col + "/child"
						if err := t.Fixtures.MKCOL(ctx, child); err != nil {
							return err
						}
						nested := strictSyncIfMember(profile, child, "nested", "nested value")
						if err := strictPutSyncIfMember(ctx, t, profile, nested); err != nil {
							return err
						}
						baseline, resp, err := strictSyncReportLevel(ctx, t, col, "", "infinite")
						if err != nil {
							return err
						}
						label := profile.name + " infinite sync collection deletion"
						if !strictExpectStatus(t, label+" baseline", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" baseline", resp.Body, false)
						strictExpectInitialSyncResponses(t, label+" baseline", baseline, root.path, child, nested.path)
						if baseline == nil {
							return nil
						}
						token := strings.TrimSpace(baseline.SyncToken)
						if !strictValidSyncToken(token) {
							t.Errorf("%s: invalid baseline token %q", label, baseline.SyncToken)
							return nil
						}
						resp, err = t.Fixtures.Request(ctx, "DELETE", child, nil, nil)
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" DELETE child", resp, 200, 204) {
							return nil
						}
						strictExpectMissing(ctx, t, label+" child removal", child)
						strictExpectMissing(ctx, t, label+" descendant removal", nested.path)
						if err := strictExpectSyncMember(ctx, t, label+" root preservation", root, root.path); err != nil {
							return err
						}
						ms, resp, err := strictSyncReportLevel(ctx, t, col, token, "infinite")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" subsequent report", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" subsequent report", resp.Body, false)
						strictExpectRemovedSyncResponses(t, label+" subsequent report", ms, child)
						if ms != nil {
							newToken := strings.TrimSpace(ms.SyncToken)
							if !strictValidSyncToken(newToken) {
								t.Errorf("%s: invalid new token %q", label, ms.SyncToken)
							}
							if newToken == token {
								t.Errorf("%s: sync-token did not advance after subtree deletion", label)
							}
						}
						return nil
					})
				},
			},
			{
				ID: "19d.24-subsequent-sync-coalescing", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "coalescing", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						put := func(member strictSyncMember) error {
							return strictPutSyncIfMember(ctx, t, profile, member)
						}
						remove := func(path string) error {
							resp, err := t.Fixtures.Request(ctx, "DELETE", path, nil, nil)
							if err != nil {
								return err
							}
							strictExpectStatus(t, profile.name+" coalescing DELETE "+path, resp, 200, 204)
							return nil
						}
						remapped := strictSyncIfMember(profile, col, "remapped", "before")
						modified := strictSyncIfMember(profile, col, "modified", "before")
						unchanged := strictSyncIfMember(profile, col, "unchanged", "same")
						removedOnly := strictSyncIfMember(profile, col, "removed-only", "gone")
						initial := []strictSyncMember{remapped, modified, unchanged, removedOnly}
						for _, member := range initial {
							if err := put(member); err != nil {
								return err
							}
						}
						label := profile.name + " subsequent sync coalescing"
						baseline, resp, err := strictSyncReportLevel(ctx, t, col, "", "1")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" baseline", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" baseline", resp.Body, false)
						strictExpectInitialSyncResponses(t, label+" baseline", baseline, remapped.path, modified.path, unchanged.path, removedOnly.path)
						if baseline == nil {
							return nil
						}
						token := strings.TrimSpace(baseline.SyncToken)
						if !strictValidSyncToken(token) {
							t.Errorf("%s: invalid baseline token %q", label, baseline.SyncToken)
							return nil
						}
						addedRemoved := strictSyncIfMember(profile, col, "added-removed", "temporary")
						if err := put(addedRemoved); err != nil {
							return err
						}
						if err := remove(addedRemoved.path); err != nil {
							return err
						}
						if err := remove(removedOnly.path); err != nil {
							return err
						}
						if err := remove(remapped.path); err != nil {
							return err
						}
						remappedUpdated := strictSyncIfMember(profile, col, "remapped", "after")
						if err := put(remappedUpdated); err != nil {
							return err
						}
						modifiedUpdated := strictSyncIfMember(profile, col, "modified", "after")
						if err := put(modifiedUpdated); err != nil {
							return err
						}
						ms, resp, err := strictSyncReportLevel(ctx, t, col, token, "1")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" subsequent", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" subsequent", resp.Body, false)
						strictExpectSubsequentSyncResponses(t, label+" subsequent", ms,
							[]string{remapped.path, modified.path},
							[]string{addedRemoved.path, removedOnly.path},
						)
						for _, member := range []strictSyncMember{remappedUpdated, modifiedUpdated, unchanged} {
							if err := strictExpectSyncMember(ctx, t, label+" stored "+member.path, member, member.path); err != nil {
								return err
							}
						}
						if ms != nil {
							newToken := strings.TrimSpace(ms.SyncToken)
							if !strictValidSyncToken(newToken) {
								t.Errorf("%s: invalid new token %q", label, ms.SyncToken)
							}
							if newToken == token {
								t.Errorf("%s: sync-token did not advance after coalesced changes", label)
							}
						}
						if profile.kind != "plain" || !t.Feats.HasBind {
							t.Notef("%s mapped-alias variant skipped because BIND is not advertised for this profile", profile.name)
							return nil
						}
						shared := strictSyncIfMember(profile, col, "shared", "before")
						if err := put(shared); err != nil {
							return err
						}
						alias := col + "/alias.txt"
						t.Fixtures.Track(alias)
						bindBody := []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>alias.txt</D:segment><D:href>/` + shared.path + `</D:href></D:bind>`)
						resp, err = t.Fixtures.Request(ctx, "BIND", col, bindBody, nil)
						if err != nil {
							return err
						}
						if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
							t.Notef("%s mapped-alias variant skipped because BIND returned HTTP %d on the fixture collection", profile.name, resp.Status)
							return nil
						}
						if !strictExpectStatus(t, label+" BIND alias", resp, 200, 201) {
							return nil
						}
						if err := strictExpectSyncMember(ctx, t, label+" alias before", shared, alias); err != nil {
							return err
						}
						aliasToken, supported, err := strictSyncToken(ctx, t, label+" alias baseline", col)
						if err != nil {
							return err
						}
						if !supported || aliasToken == "" {
							return nil
						}
						sharedUpdated := strictSyncIfMember(profile, col, "shared", "after")
						if err := put(sharedUpdated); err != nil {
							return err
						}
						ms, resp, err = strictSyncReportLevel(ctx, t, col, aliasToken, "1")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" mapped aliases", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" mapped aliases", resp.Body, false)
						strictExpectSubsequentSyncResponses(t, label+" mapped aliases", ms, []string{shared.path, alias}, nil)
						for _, path := range []string{shared.path, alias} {
							if err := strictExpectSyncMember(ctx, t, label+" updated alias "+path, sharedUpdated, path); err != nil {
								return err
							}
						}
						if ms != nil {
							newToken := strings.TrimSpace(ms.SyncToken)
							if !strictValidSyncToken(newToken) {
								t.Errorf("%s: invalid alias report token %q", label, ms.SyncToken)
							}
							if newToken == aliasToken {
								t.Errorf("%s: sync-token did not advance after mapped-resource change", label)
							}
						}
						return nil
					})
				},
			},
			{
				ID: "19d.18-infinite-sync-nested-changes", Group: "strict-sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "infinite", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						label := profile.name + " infinite sync"
						put := func(member strictSyncMember) error {
							return strictPutSyncIfMember(ctx, t, profile, member)
						}
						root := strictSyncIfMember(profile, col, "root", "before")
						if err := put(root); err != nil {
							return err
						}
						if profile.kind != "plain" {
							ms, resp, err := strictSyncReportLevel(ctx, t, col, "", "infinite")
							if err != nil {
								return err
							}
							if !strictExpectStatus(t, label+" initial report", resp, 207) {
								return nil
							}
							strictSyncResponseShapes(t, label+" initial report", resp.Body, false)
							strictExpectInitialSyncResponses(t, label+" initial report", ms, root.path)
							if ms != nil && !strictValidSyncToken(strings.TrimSpace(ms.SyncToken)) {
								t.Errorf("%s: invalid initial report token %q", label, ms.SyncToken)
							}
							t.Notef("%s has no supporting nested-collection fixture; verified flat infinite reporting", profile.name)
							return nil
						}
						child := col + "/child"
						if err := t.Fixtures.MKCOL(ctx, child); err != nil {
							return err
						}
						nestedBefore := strictSyncIfMember(profile, child, "nested-before", "before")
						if err := put(nestedBefore); err != nil {
							return err
						}
						baseline, resp, err := strictSyncReportLevel(ctx, t, col, "", "1")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" level-one baseline", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" level-one baseline", resp.Body, false)
						strictExpectInitialSyncResponses(t, label+" level-one baseline", baseline, root.path, child)
						baselineToken := ""
						if baseline != nil {
							baselineToken = strings.TrimSpace(baseline.SyncToken)
						}
						if !strictValidSyncToken(baselineToken) {
							t.Errorf("%s: invalid level-one baseline token %q", label, baselineToken)
							return nil
						}
						rootAfter := strictSyncIfMember(profile, col, "root", "after")
						if err := put(rootAfter); err != nil {
							return err
						}
						nestedAfter := strictSyncIfMember(profile, child, "nested-before", "after")
						if err := put(nestedAfter); err != nil {
							return err
						}
						nestedNew := strictSyncIfMember(profile, child, "nested-new", "new")
						if err := put(nestedNew); err != nil {
							return err
						}
						ms, resp, err := strictSyncReportLevel(ctx, t, col, baselineToken, "infinite")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" cross-level subsequent report", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" cross-level subsequent report", resp.Body, false)
						strictExpectSubsequentSyncResponses(t, label+" cross-level subsequent report", ms, []string{root.path, nestedBefore.path, nestedNew.path}, nil)
						if ms != nil {
							newToken := strings.TrimSpace(ms.SyncToken)
							if !strictValidSyncToken(newToken) {
								t.Errorf("%s: invalid subsequent report token %q", label, ms.SyncToken)
							}
							if newToken == baselineToken {
								t.Errorf("%s: token did not advance after root and nested changes", label)
							}
						}
						initial, resp, err := strictSyncReportLevel(ctx, t, col, "", "infinite")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, label+" full initial report", resp, 207) {
							return nil
						}
						strictSyncResponseShapes(t, label+" full initial report", resp.Body, false)
						strictExpectInitialSyncResponses(t, label+" full initial report", initial, root.path, child, nestedBefore.path, nestedNew.path)
						if initial != nil && !strictValidSyncToken(strings.TrimSpace(initial.SyncToken)) {
							t.Errorf("%s: invalid full initial report token %q", label, initial.SyncToken)
						}
						return nil
					})
				},
			},
			{
				ID: "19d.18a-infinite-sync-unsupported-child", Group: "strict-sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					negative := false
					err := strictRunSyncProfiles(ctx, t, "traversal", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						if profile.kind != "plain" {
							return fmt.Errorf("%s has no nested plain-collection fixture: %w", profile.name, fixtures.ErrUnsupported)
						}
						runVariant := func(parent string, subsequent bool) (bool, error) {
							variant := "initial"
							if subsequent {
								variant = "subsequent"
							}
							label := profile.name + " " + variant + " unsupported child"
							put := func(member strictSyncMember) error {
								return strictPutSyncIfMember(ctx, t, profile, member)
							}
							rootBefore := strictSyncIfMember(profile, parent, "root-before", "before")
							if err := put(rootBefore); err != nil {
								return false, err
							}
							baselineToken := ""
							if subsequent {
								token, supported, err := strictSyncToken(ctx, t, label+" baseline", parent)
								if err != nil {
									return false, err
								}
								if !supported || token == "" {
									t.Notef("%s: subsequent parent does not support sync; variant skipped", label)
									return false, nil
								}
								baselineToken = token
							}
							child := parent + "/unsupported"
							if err := t.Fixtures.MKCOL(ctx, child); err != nil {
								if errors.Is(err, fixtures.ErrUnsupported) {
									t.Notef("%s: nested collection fixture refused: %v", label, err)
									return false, nil
								}
								return false, err
							}
							nested := strictSyncIfMember(profile, child, "nested", "nested")
							if err := put(nested); err != nil {
								return false, err
							}
							_, childSupported, err := strictSyncToken(ctx, t, label+" child discovery", child)
							if err != nil {
								return false, err
							}
							reason := "supported-report"
							if childSupported {
								reason = "sync-traversal-supported"
								direct, resp, err := strictSyncReportLevel(ctx, t, child, "", "1")
								if err != nil {
									return false, err
								}
								if !strictExpectStatus(t, label+" direct child control", resp, 207) {
									return false, nil
								}
								strictSyncResponseShapes(t, label+" direct child control", resp.Body, false)
								strictExpectInitialSyncResponses(t, label+" direct child control", direct, nested.path)
								if direct != nil && !strictValidSyncToken(strings.TrimSpace(direct.SyncToken)) {
									t.Errorf("%s: invalid direct child token %q", label, direct.SyncToken)
								}
							}
							rootAfter := rootBefore
							if subsequent {
								rootAfter = strictSyncIfMember(profile, parent, "root-after", "after")
								if err := put(rootAfter); err != nil {
									return false, err
								}
							}
							ms, resp, err := strictSyncReportLevel(ctx, t, parent, baselineToken, "infinite")
							if err != nil {
								return false, err
							}
							if !strictExpectStatus(t, label+" parent report", resp, 207) {
								return false, nil
							}
							strictSyncResponseShapes(t, label+" parent report", resp.Body, false)
							refused, others := strictSplitSyncTraversalResponse(t, label+" parent report", ms, resp.Body, child, reason)
							if ms != nil {
								newToken := strings.TrimSpace(ms.SyncToken)
								if !strictValidSyncToken(newToken) {
									t.Errorf("%s: invalid parent report token %q", label, ms.SyncToken)
								}
								if subsequent && newToken == baselineToken {
									t.Errorf("%s: parent token did not advance", label)
								}
							}
							if refused {
								if subsequent {
									strictExpectSubsequentSyncResponses(t, label+" remaining results", others, []string{rootAfter.path}, nil)
								} else {
									strictExpectInitialSyncResponses(t, label+" remaining results", others, rootBefore.path)
								}
								t.Notef("%s: refused with DAV:%s; descendant results suppressed and other hrefs preserved", label, reason)
								return true, nil
							}
							if !childSupported {
								t.Errorf("%s: child without sync support was traversed instead of returned as 403 DAV:supported-report", label)
								return false, nil
							}
							if subsequent {
								strictExpectSubsequentSyncResponses(t, label+" honored traversal", ms, []string{child, nested.path, rootAfter.path}, nil)
							} else {
								strictExpectInitialSyncResponses(t, label+" honored traversal", ms, rootBefore.path, child, nested.path)
							}
							t.Notef("%s: parent honored traversal; negative refusal variant not applicable", label)
							return false, nil
						}
						refused, err := runVariant(col, false)
						negative = negative || refused
						if err != nil {
							return err
						}
						second := col + "-subsequent"
						if err := t.Fixtures.MKCOL(ctx, second); err != nil {
							if errors.Is(err, fixtures.ErrUnsupported) {
								t.Notef("%s subsequent parent fixture refused: %v", profile.name, err)
								return nil
							}
							return err
						}
						refused, err = runVariant(second, true)
						negative = negative || refused
						return err
					})
					if err != nil {
						return err
					}
					if !negative {
						return fmt.Errorf("no unsupported-child refusal was applicable; honored traversals were validated: %w", fixtures.ErrUnsupported)
					}
					return nil
				},
			},
			{
				ID: "19d.20a-sync-limit-cannot-apply", Group: "strict-sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					refusals := 0
					honored := 0
					disregarded := 0
					err := strictRunSyncProfiles(ctx, t, "limit", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						put := func(member strictSyncMember) error {
							return strictPutSyncIfMember(ctx, t, profile, member)
						}
						probe := func(token string, limit int, expected []string, label string) error {
							ms, resp, err := syncReport(ctx, t, col, dav.SyncCollectionBody(token, limit))
							if err != nil {
								return err
							}
							if resp.Status == 207 {
								strictNoteStatus(t, label, resp)
								if strictSyncLimitDisregarded(ms, col, expected) {
									disregarded++
									t.Notef("%s: server returned the complete result set, disregarding the limit as RFC 5323 5.17 allows; negative failure variant not applicable", label)
									return nil
								}
								strictExpectSyncLimitTruncation(t, label, ms, resp.Body, col, token, limit, expected)
								honored++
								t.Notef("%s: server honored the limit with partial results; negative failure variant not applicable", label)
								return nil
							}
							if strictExpectError(t, label, resp, 0, davNamespace, "number-of-matches-within-limits") {
								refusals++
							}
							return nil
						}
						initial := make([]string, 0, 3)
						for i := 0; i < 3; i++ {
							member := strictSyncIfMember(profile, col, fmt.Sprintf("initial-%d", i), fmt.Sprintf("initial %d", i))
							if err := put(member); err != nil {
								return err
							}
							initial = append(initial, member.path)
						}
						for _, limit := range []int{1, 2} {
							label := fmt.Sprintf("%s initial token limit %d", profile.name, limit)
							if err := probe("", limit, initial, label); err != nil {
								return err
							}
						}
						baselineToken, supported, err := strictSyncToken(ctx, t, profile.name+" limit baseline", col)
						if err != nil {
							return err
						}
						if !supported || baselineToken == "" {
							t.Errorf("%s: sync support or baseline token disappeared before subsequent limit probes", profile.name)
							return nil
						}
						subsequent := make([]string, 0, 3)
						for i := 0; i < 3; i++ {
							member := strictSyncIfMember(profile, col, fmt.Sprintf("subsequent-%d", i), fmt.Sprintf("subsequent %d", i))
							if err := put(member); err != nil {
								return err
							}
							subsequent = append(subsequent, member.path)
						}
						for _, limit := range []int{1, 2} {
							label := fmt.Sprintf("%s subsequent token limit %d", profile.name, limit)
							if err := probe(baselineToken, limit, subsequent, label); err != nil {
								return err
							}
						}
						return nil
					})
					if err != nil {
						return err
					}
					if refusals == 0 {
						return fmt.Errorf("all overflowing limit requests were answered without refusal (%d honored with validated truncation, %d disregarded under RFC 5323 5.17); negative fixture not applicable: %w", honored, disregarded, fixtures.ErrUnsupported)
					}
					t.Notef("limit matrix completed with %d precondition failures, %d honored truncation responses and %d disregarded limits", refusals, honored, disregarded)
					return nil
				},
			},
		},
	})
}
