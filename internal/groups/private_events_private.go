package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivateEventsPrivatePrivilege struct {
	targets []string
	space   string
	local   string
}

type strictPrivateEventsPrivateOperation struct {
	name         string
	method       string
	path         string
	body         []byte
	headers      map[string]string
	alternatives []strictPrivateEventsPrivatePrivilege
	allow207     bool
}

func strictPrivateEventsPrivateAppendGrant(acl *strictXMLNode, grant string) ([]byte, []string, error) {
	expected, err := strictPrivateEventsPublicACECanonicals(acl)
	if err != nil {
		return nil, nil, err
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, ace := range acl.Children {
		if strictXMLFirst(ace, davNamespace, "protected") != nil || strictXMLFirst(ace, davNamespace, "inherited") != nil {
			continue
		}
		rendered, renderErr := strictPrivateEventsPublicRenderXML(ace)
		if renderErr != nil {
			return nil, nil, renderErr
		}
		body.WriteString(rendered)
	}
	body.WriteString(grant)
	body.WriteString(`</D:acl>`)
	wrapper, err := strictParseXML([]byte(`<D:wrapper xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + grant + `</D:wrapper>`))
	if err != nil {
		return nil, nil, err
	}
	ace := strictXMLFirst(wrapper, davNamespace, "ace")
	if ace == nil {
		return nil, nil, fmt.Errorf("constructed free-busy grant has the wrong shape")
	}
	expected = append(expected, strictPrivateEventsPublicCanonical(ace))
	sort.Strings(expected)
	return []byte(body.String()), expected, nil
}

func strictPrivateEventsPrivateSetup(ctx context.Context, t *harness.T) (strictPrivateEventsNonPublicFixture, error) {
	fixture, err := strictPrivateEventsNonPublicSetupLabel(ctx, t, "19j.4", "strict-private-events-private")
	if err != nil {
		return fixture, err
	}
	current, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, fixture.collection, "19j.4 current ACL before free-busy grant", "<D:acl/>")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, current, davNamespace, "acl", "19j.4 current DAV:acl")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	grant := `<D:ace><D:principal><D:href>` + xmlEsc(fixture.secondPrincipal) + `</D:href></D:principal><D:grant><D:privilege><C:read-free-busy/></D:privilege></D:grant></D:ace>`
	body, expected, err := strictPrivateEventsPrivateAppendGrant(acl, grant)
	if err != nil {
		t.Errorf("19j.4 could not construct free-busy grant: %v", err)
		return fixture, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(fixture.collection, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return fixture, err
	}
	t.Notef("19j.4 free-busy ACL grant returned HTTP %d", response.Status)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fixture, fmt.Errorf("19j.4 free-busy ACL fixture returned HTTP %d: %w", response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fixture, strictPrivateEventsFailure(t, "19j.4 free-busy ACL grant returned HTTP %d", response.Status)
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.collection, "19j.4 free-busy ACL read-back", expected); err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, fixture.collection, "19j.4 second-user free-busy baseline privileges")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsPublicEffective(privileges)
	if !read || !write {
		return fixture, strictPrivateEventsFailure(t, "19j.4 free-busy setup lost effective read and write privileges")
	}
	fixture.expectedACL = expected
	fixture.privileges = privileges
	return fixture, nil
}

func strictPrivateEventsPrivateMatchNeed(t *harness.T, container *strictXMLNode, alternatives []strictPrivateEventsPrivatePrivilege) bool {
	need := strictXMLDescendant(container, davNamespace, "need-privileges")
	if need == nil {
		t.Errorf("DAV:error omitted DAV:need-privileges")
		return false
	}
	for _, resource := range strictXMLChildren(need, davNamespace, "resource") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(resource, davNamespace, "href")))
		resolved, err := strictSharingResolvePath(t.Client2, "/", href)
		if err != nil {
			t.Errorf("need-privileges href %q is invalid: %v", href, err)
			continue
		}
		privilege := strictXMLFirst(resource, davNamespace, "privilege")
		for _, alternative := range alternatives {
			for _, target := range alternative.targets {
				if strictHrefPath(resolved) == strictHrefPath(target) && strictXMLFirst(privilege, alternative.space, alternative.local) != nil {
					return true
				}
			}
		}
	}
	t.Errorf("DAV:need-privileges does not identify an accepted target and lacking privilege")
	return false
}

func strictPrivateEventsPrivateNoLeak(t *harness.T, label, uid string, body []byte) bool {
	upper := strings.ToUpper(string(body))
	valid := true
	for _, marker := range []string{uid, "BEGIN:VCALENDAR", "BEGIN:VEVENT", "BEGIN:VALARM", "X-OWNER-MARKER", "X-ALARM-MARKER"} {
		if strings.Contains(upper, strings.ToUpper(marker)) {
			t.Errorf("%s leaked PRIVATE marker %q", label, marker)
			valid = false
		}
	}
	if root, err := strictParseXML(body); err == nil {
		for _, node := range strictXMLChildren(root, caldavNamespace, "calendar-data") {
			if strings.TrimSpace(strictXMLText(node)) != "" {
				t.Errorf("%s returned nonempty CALDAV:calendar-data", label)
				valid = false
			}
		}
		if data := strictXMLDescendant(root, caldavNamespace, "calendar-data"); data != nil && strings.TrimSpace(strictXMLText(data)) != "" {
			t.Errorf("%s returned nonempty nested CALDAV:calendar-data", label)
			valid = false
		}
	}
	return valid
}

func strictPrivateEventsPrivateDenial(t *harness.T, label, uid string, responseStatus int, body, requestBody []byte, alternatives []strictPrivateEventsPrivatePrivilege, allow207 bool) error {
	valid := strictPrivateEventsPrivateNoLeak(t, label, uid, body)
	if responseStatus == http.StatusNotFound {
		if valid {
			t.Notef("%s recorded existence-hiding HTTP 404 without PRIVATE data", label)
			return nil
		}
		return fmt.Errorf("%s leaked data in a 404 response", label)
	}
	if responseStatus == http.StatusForbidden {
		root, err := strictParseXML(body)
		if err != nil {
			t.Errorf("%s returned malformed error XML: %v", label, err)
			valid = false
		} else if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
			t.Errorf("%s 403 root is not DAV:error", label)
			valid = false
		} else {
			if strictXMLFirst(root, davNamespace, "need-privileges") == nil {
				t.Errorf("%s 403 omitted direct DAV:need-privileges", label)
				valid = false
			}
			if !strictPrivateEventsPrivateMatchNeed(t, root, alternatives) {
				valid = false
			}
		}
		if valid {
			t.Notef("%s recorded HTTP 403 with exact DAV:need-privileges and no PRIVATE data", label)
			return nil
		}
		return fmt.Errorf("%s returned an inapplicable 403 denial", label)
	}
	if allow207 && responseStatus == http.StatusMultiStatus {
		root, err := strictParseXML(body)
		if err != nil {
			t.Errorf("%s returned malformed multistatus XML: %v", label, err)
			return err
		}
		if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
			t.Errorf("%s 207 root is not DAV:multistatus", label)
			valid = false
		}
		requestRoot, requestErr := strictParseXML(requestBody)
		requested := map[string]int{}
		if requestErr != nil {
			t.Errorf("%s could not parse the PROPPATCH request: %v", label, requestErr)
			valid = false
		} else {
			for _, instruction := range requestRoot.Children {
				if instruction.Name.Space != davNamespace || instruction.Name.Local != "set" && instruction.Name.Local != "remove" {
					continue
				}
				prop := strictXMLFirst(instruction, davNamespace, "prop")
				if prop != nil {
					for _, property := range prop.Children {
						requested[property.Name.Space+"\x00"+property.Name.Local]++
					}
				}
			}
		}
		responses := strictXMLChildren(root, davNamespace, "response")
		if len(responses) != 1 {
			t.Errorf("%s returned %d responses, want exactly one", label, len(responses))
			valid = false
		} else {
			href := strings.TrimSpace(strictXMLText(strictXMLFirst(responses[0], davNamespace, "href")))
			resolved, resolveErr := strictSharingResolvePath(t.Client2, "/", href)
			matchedTarget := false
			if resolveErr == nil {
				for _, alternative := range alternatives {
					for _, target := range alternative.targets {
						if strictHrefPath(resolved) == strictHrefPath(target) {
							matchedTarget = true
						}
					}
				}
			}
			if resolveErr != nil || !matchedTarget {
				t.Errorf("%s 207 response target %q is not an accepted denied resource", label, href)
				valid = false
			}
			propstats := strictXMLChildren(responses[0], davNamespace, "propstat")
			if len(propstats) == 0 {
				t.Errorf("%s omitted propstats", label)
				valid = false
			}
			matched := false
			seen := map[string]int{}
			for _, propstat := range propstats {
				prop := strictXMLFirst(propstat, davNamespace, "prop")
				if prop == nil || len(prop.Children) == 0 {
					t.Errorf("%s returned an empty or missing propstat property set", label)
					valid = false
				}
				if prop != nil {
					for _, property := range prop.Children {
						key := property.Name.Space + "\x00" + property.Name.Local
						seen[key]++
						if requested[key] == 0 {
							t.Errorf("%s returned a propstat for unrequested property %s %s", label, property.Name.Space, property.Name.Local)
							valid = false
						}
					}
				}
				code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
				if statusErr != nil || code < 400 || code > 499 {
					t.Errorf("%s returned partial PROPPATCH success status %d", label, code)
					valid = false
				}
				if code == http.StatusForbidden && strictPrivateEventsPrivateMatchNeed(t, propstat, alternatives) {
					matched = true
				}
			}
			for key, count := range requested {
				if seen[key] != count {
					t.Errorf("%s returned requested property %q %d times, want %d", label, key, seen[key], count)
					valid = false
				}
			}
			if !matched {
				t.Errorf("%s 207 omitted a 403 propstat with exact DAV:need-privileges", label)
				valid = false
			}
		}
		if valid {
			t.Notef("%s recorded 207 with only failing propstats and exact DAV:need-privileges", label)
			return nil
		}
		return fmt.Errorf("%s returned an inapplicable PROPPATCH denial", label)
	}
	t.Errorf("%s returned HTTP %d, want 403 with DAV:need-privileges or existence-hiding 404", label, responseStatus)
	return fmt.Errorf("%s returned HTTP %d", label, responseStatus)
}

func strictPrivateEventsPrivateOwnerState(ctx context.Context, t *harness.T, fixture strictPrivateEventsNonPublicFixture, objectAbsolute string, body []byte, marker, label string) error {
	valid := true
	if err := strictPrivateEventsOwnerRead(ctx, t, objectAbsolute, body, "PRIVATE", label+" owner GET"); err != nil {
		valid = false
	}
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, objectAbsolute, label+" owner PROPFIND", "<D:resourcetype/>", `<X:private-marker xmlns:X="urn:caldavtest:test"/>`)
	if err != nil {
		t.Errorf("%s owner PROPFIND failed: %v", label, err)
		valid = false
	} else {
		resourcetype, resErr := strictPrivateEventsPublicProperty(t, response, davNamespace, "resourcetype", label+" owner resourcetype")
		markerNode, markerErr := strictPrivateEventsPublicProperty(t, response, testNamespace, "private-marker", label+" owner marker")
		if resErr != nil || markerErr != nil || resourcetype == nil || markerNode == nil || strings.TrimSpace(strictXMLText(markerNode)) != marker {
			t.Errorf("%s owner PROPFIND did not preserve resourcetype and marker %q", label, marker)
			valid = false
		}
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, label+" collection state", fixture.expectedACL, fixture.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s owner state verification failed", label)
	}
	return nil
}

func strictPrivateEventsPrivateMarkerBody(value string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:set><D:prop><X:private-marker>` + xmlEsc(value) + `</X:private-marker></D:prop></D:set></D:propertyupdate>`)
}

func strictPrivateEventsPrivateSetMarker(ctx context.Context, t *harness.T, objectAbsolute string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(objectAbsolute, "/"), strictPrivateEventsPrivateMarkerBody("baseline"), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19j.4 owner marker setup", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19j.4 owner marker setup returned HTTP %d", response.Status)
		return fmt.Errorf("owner marker setup failed")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19j.4 owner marker setup returned malformed XML: %v", err)
		return err
	}
	responseNode := strictXMLResponse(root, objectAbsolute)
	marker := strictXMLProperty(responseNode, testNamespace, "private-marker", 200)
	if responseNode == nil || marker == nil || strings.TrimSpace(strictXMLText(marker)) != "baseline" {
		t.Errorf("19j.4 owner marker setup did not read back baseline")
		return fmt.Errorf("owner marker setup read-back failed")
	}
	return nil
}

func strictPrivateEventsPrivateReportBody(kind, objectAbsolute string) []byte {
	switch kind {
	case "multiget":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data/></D:prop><D:href>` + xmlEsc(objectAbsolute) + `</D:href></C:calendar-multiget>`)
	case "query":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data/></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
	default:
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:free-busy-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:time-range start="20260101T000000Z" end="20270101T000000Z"/></C:free-busy-query>`)
	}
}

func strictPrivateEventsPrivateFreeBusyControl(ctx context.Context, t *harness.T, fixture strictPrivateEventsNonPublicFixture, uid string) error {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "REPORT", fixture.collection, strictPrivateEventsPrivateReportBody("freebusy", ""), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19j.4 PUBLIC free-busy control", response)
	if response.Status != http.StatusMultiStatus || !strings.Contains(string(response.Body), "BEGIN:VFREEBUSY") || !strings.Contains(string(response.Body), uid) {
		t.Errorf("19j.4 PUBLIC free-busy control returned HTTP %d without the control VFREEBUSY data", response.Status)
		return fmt.Errorf("PUBLIC free-busy control failed")
	}
	return nil
}

func strictPrivateEventsPrivateOwnerPut(ctx context.Context, t *harness.T, fixture strictPrivateEventsNonPublicFixture, path string, body []byte, access, label string) error {
	response, err := t.Fixtures.Request(ctx, http.MethodPut, strings.TrimPrefix(path, "/"), body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("%s returned HTTP %d", label, response.Status)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusPreconditionFailed {
		return fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	valid := true
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d", label, response.Status)
		valid = false
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, path, body, access, label+" owner read-back"); err != nil {
		valid = false
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, label+" state", fixture.expectedACL, fixture.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s failed", label)
	}
	return nil
}

func strictPrivateEventsPrivateRun(ctx context.Context, t *harness.T) error {
	fixture, err := strictPrivateEventsPrivateSetup(ctx, t)
	if err != nil {
		return err
	}
	controlPath := "/" + fixture.calendar + "/public-control.ics"
	if err := strictNotificationAbsent(ctx, t.Client, controlPath); err != nil {
		return err
	}
	controlUID := t.Fixtures.Path("private-events-freebusy-control") + "@caldavtest.local"
	controlBody := strictPrivateEventsDocument(controlUID, "PUBLIC")
	t.Fixtures.Track(strings.TrimPrefix(controlPath, "/"))
	if err := strictPrivateEventsPrivateOwnerPut(ctx, t, fixture, controlPath, controlBody, "PUBLIC", "19j.4 PUBLIC control create"); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicSecondRead(ctx, t, controlPath, controlBody, "19j.4 PUBLIC control GET"); err != nil {
		return err
	}
	if err := strictPrivateEventsPrivateFreeBusyControl(ctx, t, fixture, controlUID); err != nil {
		return err
	}
	deleted, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodDelete, strings.TrimPrefix(controlPath, "/"), nil, nil)
	if err != nil {
		return err
	}
	t.Notef("19j.4 PUBLIC control DELETE returned HTTP %d", deleted.Status)
	if deleted.Status < 200 || deleted.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.4 PUBLIC control DELETE returned HTTP %d", deleted.Status)
	}
	if err := strictNotificationAbsent(ctx, t.Client, controlPath); err != nil {
		return strictPrivateEventsFailure(t, "19j.4 PUBLIC control remains accessible: %v", err)
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, "19j.4 after PUBLIC control DELETE", fixture.expectedACL, fixture.privileges); err != nil {
		return err
	}
	objectAbsolute := "/" + fixture.calendar + "/access-baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, objectAbsolute); err != nil {
		return err
	}
	uid := t.Fixtures.Path("private-events-private-baseline") + "@caldavtest.local"
	body := strictPrivateEventsDocument(uid, "PRIVATE")
	t.Fixtures.Track(strings.TrimPrefix(objectAbsolute, "/"))
	if err := strictPrivateEventsPrivateOwnerPut(ctx, t, fixture, objectAbsolute, body, "PRIVATE", "19j.4 owner PRIVATE create"); err != nil {
		return err
	}
	if err := strictPrivateEventsPrivateSetMarker(ctx, t, objectAbsolute); err != nil {
		return err
	}
	readObject := []strictPrivateEventsPrivatePrivilege{{targets: []string{objectAbsolute}, space: davNamespace, local: "read"}}
	readReport := []strictPrivateEventsPrivatePrivilege{{targets: []string{fixture.collection, objectAbsolute}, space: davNamespace, local: "read"}}
	freeBusy := append(append([]strictPrivateEventsPrivatePrivilege{}, readReport...), strictPrivateEventsPrivatePrivilege{targets: []string{fixture.collection, objectAbsolute}, space: caldavNamespace, local: "read-free-busy"})
	writeObject := []strictPrivateEventsPrivatePrivilege{{targets: []string{objectAbsolute}, space: davNamespace, local: "write"}}
	deletePrivileges := append(append([]strictPrivateEventsPrivatePrivilege{}, writeObject...), strictPrivateEventsPrivatePrivilege{targets: []string{objectAbsolute}, space: davNamespace, local: "unbind"})
	deletePrivileges = append(deletePrivileges, strictPrivateEventsPrivatePrivilege{targets: []string{fixture.collection}, space: davNamespace, local: "unbind"})
	publicBody, err := strictPrivateEventsAccessValueDocument(body, uid, "PUBLIC")
	if err != nil {
		return err
	}
	operations := []strictPrivateEventsPrivateOperation{
		{name: "GET", method: http.MethodGet, path: objectAbsolute, alternatives: readObject},
		{name: "OPTIONS", method: http.MethodOptions, path: objectAbsolute, alternatives: readObject},
		{name: "PROPFIND", method: "PROPFIND", path: objectAbsolute, body: dav.PropfindBody(false, "<D:resourcetype/>", "<C:calendar-data xmlns:C=\"urn:ietf:params:xml:ns:caldav\"/>"), headers: map[string]string{"Depth": "0"}, alternatives: readObject},
		{name: "REPORT-multiget", method: "REPORT", path: fixture.collection, body: strictPrivateEventsPrivateReportBody("multiget", objectAbsolute), headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, alternatives: readReport},
		{name: "REPORT-query", method: "REPORT", path: fixture.collection, body: strictPrivateEventsPrivateReportBody("query", objectAbsolute), headers: map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"}, alternatives: readReport},
		{name: "REPORT-freebusy", method: "REPORT", path: fixture.collection, body: strictPrivateEventsPrivateReportBody("freebusy", objectAbsolute), headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, alternatives: freeBusy},
		{name: "PUT", method: http.MethodPut, path: objectAbsolute, body: publicBody, headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, alternatives: writeObject},
		{name: "PROPPATCH", method: "PROPPATCH", path: objectAbsolute, body: strictPrivateEventsPrivateMarkerBody("attacker"), headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, alternatives: writeObject, allow207: true},
		{name: "DELETE", method: http.MethodDelete, path: objectAbsolute, alternatives: deletePrivileges},
	}
	for _, operation := range operations {
		label := "19j.4 non-owner PRIVATE " + operation.name
		response, err := strictPrivateEventsPublicSecondRequest(ctx, t, operation.method, operation.path, operation.body, operation.headers)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label, response)
		valid := true
		if err := strictPrivateEventsPrivateDenial(t, label, uid, response.Status, response.Body, operation.body, operation.alternatives, operation.allow207); err != nil {
			valid = false
		}
		if err := strictPrivateEventsPrivateOwnerState(ctx, t, fixture, objectAbsolute, body, "baseline", label); err != nil {
			valid = false
		}
		if !valid {
			return fmt.Errorf("%s denial or owner-state verification failed", label)
		}
	}
	updated := []byte(strings.Replace(string(body), "\r\nEND:VEVENT", "\r\nX-OWNER-FULL-ACCESS:after-denials\r\nEND:VEVENT", 1))
	if !strings.Contains(string(updated), "X-OWNER-FULL-ACCESS:after-denials") {
		return fmt.Errorf("19j.4 could not construct owner update marker")
	}
	updatedResponse, err := t.Fixtures.Request(ctx, http.MethodPut, strings.TrimPrefix(objectAbsolute, "/"), updated, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.4 owner PRIVATE update returned HTTP %d", updatedResponse.Status)
	valid := true
	if updatedResponse.Status < 200 || updatedResponse.Status >= 300 {
		t.Errorf("19j.4 owner PRIVATE update returned HTTP %d", updatedResponse.Status)
		valid = false
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, objectAbsolute, updated, "PRIVATE", "19j.4 owner PRIVATE update read-back"); err != nil {
		valid = false
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, "19j.4 after owner PRIVATE update", fixture.expectedACL, fixture.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("19j.4 owner PRIVATE update failed")
	}
	body = updated
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodGet, objectAbsolute, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19j.4 repeated non-owner PRIVATE GET", response)
	valid = true
	if err := strictPrivateEventsPrivateDenial(t, "19j.4 repeated non-owner PRIVATE GET", uid, response.Status, response.Body, nil, readObject, false); err != nil {
		valid = false
	}
	if err := strictPrivateEventsPrivateOwnerState(ctx, t, fixture, objectAbsolute, body, "baseline", "19j.4 repeated non-owner PRIVATE GET"); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("19j.4 repeated PRIVATE denial failed")
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.collection)
	if err != nil {
		return err
	}
	if len(members) != 1 || !members[objectAbsolute] {
		t.Errorf("19j.4 final membership = %v, want only %s", members, objectAbsolute)
		return fmt.Errorf("19j.4 final membership differs")
	}
	t.Notef("19j.4 completed nine PRIVATE denial methods plus repeated GET with exact privilege errors, no data leaks, preserved owner state, and successful owner update")
	return nil
}

func strictPrivateEventsPrivateCase() harness.Case {
	return harness.Case{
		ID: "19j.4-private-non-owner-denial", Group: "private-events", Kind: harness.Negative,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsPrivateRun,
	}
}
