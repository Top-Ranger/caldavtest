package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictPrivateEventsRestrictedSetup(ctx context.Context, t *harness.T) (*strictPrivateEventsConfidentialFixture, error) {
	fixture := &strictPrivateEventsConfidentialFixture{}
	if t.Client2 == nil {
		return fixture, fmt.Errorf("19j.6 second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	fixture.calendar = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-private-events-restricted"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, fixture.calendar, "strict-private-events-restricted", "VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"); err != nil {
		return fixture, err
	}
	fixture.collection = "/" + fixture.calendar
	secondPrincipal, err := strictPrivateEventsPublicSecondPrincipal(ctx, t, "19j.6")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	initial, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, fixture.collection, "19j.6 owner and ACL baseline", "<D:owner/>", "<D:acl/>")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	owner, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "owner", "19j.6 DAV:owner")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "acl", "19j.6 DAV:acl baseline")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	ownerHrefs := strictXMLHrefs(owner)
	if len(ownerHrefs) != 1 {
		return fixture, strictPrivateEventsFailure(t, "19j.6 DAV:owner href count = %d, want 1", len(ownerHrefs))
	}
	ownerPrincipal, err := strictSharingResolvePath(t.Client, fixture.collection, ownerHrefs[0])
	if err != nil {
		return fixture, err
	}
	currentPrincipal, err := strictSharingResolvePath(t.Client, "/", t.Feats.CurrentPrincipal)
	if err != nil {
		return fixture, err
	}
	if ownerPrincipal != currentPrincipal {
		return fixture, strictPrivateEventsFailure(t, "19j.6 fixture owner = %s, current principal = %s", ownerPrincipal, currentPrincipal)
	}
	if secondPrincipal == ownerPrincipal {
		return fixture, strictPrivateEventsFailure(t, "19j.6 second user is the fixture owner")
	}
	grant := `<D:ace><D:principal><D:href>` + xmlEsc(secondPrincipal) + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`
	aclBody, expectedACL, err := strictPrivateEventsAppendGrant(acl, grant)
	if err != nil {
		t.Errorf("19j.6 could not construct the read-only ACL grant: %v", err)
		return fixture, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", fixture.calendar, aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return fixture, err
	}
	t.Notef("19j.6 read-only ACL grant returned HTTP %d", response.Status)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fixture, fmt.Errorf("19j.6 read-only ACL fixture returned HTTP %d: %w", response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fixture, strictPrivateEventsFailure(t, "19j.6 read-only ACL grant returned HTTP %d", response.Status)
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.collection, "19j.6 read-only ACL read-back", expectedACL); err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, fixture.collection, "19j.6 second-user read-only baseline")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsPublicEffective(privileges)
	if !read {
		return fixture, strictPrivateEventsFailure(t, "19j.6 read-only grant did not provide effective read access")
	}
	if write {
		return fixture, fmt.Errorf("19j.6 read-only baseline is inconclusive because effective write access is present: %w", fixtures.ErrUnsupported)
	}
	fixture.expectedACL = expectedACL
	fixture.privileges = privileges
	components, present, err := strictCalendarComponents(ctx, t, fixture.calendar)
	if err != nil {
		return fixture, strictPrivateEventsFailure(t, "19j.6 supported-component discovery failed: %v", err)
	}
	fixture.supported = map[string]bool{"VEVENT": true, "VTODO": true, "VJOURNAL": true, "VFREEBUSY": true}
	if present {
		fixture.supported = components
		if !components["VEVENT"] {
			return fixture, strictPrivateEventsFailure(t, "19j.6 calendar does not advertise required VEVENT support")
		}
	}
	return fixture, nil
}

func strictPrivateEventsRestrictedStore(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, component, access string) (*strictPrivateEventsConfidentialObject, error) {
	name := strings.ToLower(component)
	if access == "PUBLIC" {
		name = "public-control"
	}
	path := fixture.calendar + "/" + name + ".ics"
	absolute := "/" + path
	if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
		return nil, err
	}
	uid := t.Fixtures.Path("restricted-"+name) + "@caldavtest.local"
	secret := t.Fixtures.Path("restricted-" + name + "-secret")
	body := strictPrivateEventsConfidentialDocument(component, uid, access, secret)
	if access == "RESTRICTED" {
		body = strictPrivateEventsRestrictedDocument(component, uid, secret)
	}
	object := &strictPrivateEventsConfidentialObject{
		component: component,
		name:      name,
		path:      path,
		absolute:  absolute,
		uid:       uid,
		access:    access,
		secret:    secret,
		body:      body,
	}
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	label := "19j.6 owner " + access + " " + name + " create"
	t.Notef("%s returned HTTP %d", label, response.Status)
	if response.Status == http.StatusBadRequest || response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusPreconditionFailed || response.Status == 413 || response.Status == http.StatusUnsupportedMediaType || response.Status == http.StatusNotImplemented {
		return nil, fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	stored, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label+" read-back")
	if err != nil {
		return nil, err
	}
	object.body = stored
	object.filtered = stored
	if access == "RESTRICTED" {
		object.filtered, err = strictPrivateEventsRestrictedFiltered(stored)
		if err != nil {
			return nil, fmt.Errorf("19j.6 could not derive the expected filtered fixture: %w", err)
		}
	}
	return object, nil
}

func strictPrivateEventsRestrictedDeleteControl(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodDelete, object.path, nil, nil)
	if err != nil {
		return err
	}
	t.Notef("19j.6 PUBLIC control DELETE returned HTTP %d", response.Status)
	if response.Status < 200 || response.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.6 PUBLIC control DELETE returned HTTP %d", response.Status)
	}
	if err := strictNotificationAbsent(ctx, t.Client, object.absolute); err != nil {
		return strictPrivateEventsFailure(t, "19j.6 PUBLIC control remains accessible: %v", err)
	}
	return nil
}

func strictPrivateEventsRestrictedFreeBusy(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture) error {
	body := dav.FreeBusyQueryBody("20260101T000000Z", "20270101T000000Z")
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "REPORT", fixture.collection, body, map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	label := "19j.6 non-owner RESTRICTED free-busy-query"
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d, want 200", label, response.Status)
	}
	valid := true
	for _, object := range fixture.objects {
		if object.secret != "" && strings.Contains(string(response.Body), object.secret) {
			t.Errorf("%s leaked restricted marker %q", label, object.secret)
			valid = false
		}
	}
	if err := strictPrivateEventsRestrictedValidateFiltered(response.Body, false); err != nil {
		t.Errorf("%s returned data outside the RESTRICTED allowlist: %v", label, err)
		valid = false
	}
	root, err := strictPrivateEventsParse(response.Body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned invalid hierarchical iCalendar data: %v", label, err)
	}
	freeBusyComponents := 0
	freeBusy := false
	var walk func(*strictPrivateEventsComponent)
	walk = func(component *strictPrivateEventsComponent) {
		if component.name == "VFREEBUSY" {
			freeBusyComponents++
			for _, line := range component.properties {
				name, _, _, ok := strictPrivateEventsProperty(line)
				if ok && name == "FREEBUSY" {
					freeBusy = true
				}
			}
		}
		for _, child := range component.children {
			walk(child)
		}
	}
	walk(root)
	if freeBusyComponents != 1 {
		t.Errorf("%s returned %d VFREEBUSY components, want exactly 1", label, freeBusyComponents)
		valid = false
	}
	if !freeBusy {
		t.Errorf("%s returned no VFREEBUSY FREEBUSY property for the matching opaque fixtures", label)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s validation failed", label)
	}
	return nil
}

func strictPrivateEventsRestrictedRun(ctx context.Context, t *harness.T) error {
	fixture, err := strictPrivateEventsRestrictedSetup(ctx, t)
	if err != nil {
		return err
	}
	query := func(label, filter string, want []*strictPrivateEventsConfidentialObject) error {
		return strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.6 "+label, filter, want)
	}
	control, err := strictPrivateEventsRestrictedStore(ctx, t, fixture, "VEVENT", "PUBLIC")
	if err != nil {
		return err
	}
	fixture.objects = []*strictPrivateEventsConfidentialObject{control}
	if err := strictPrivateEventsConfidentialGet(ctx, t, control, "19j.6 non-owner PUBLIC control GET"); err != nil {
		return err
	}
	if err := query("non-owner PUBLIC control SUMMARY query", strictPrivateEventsConfidentialPropertyFilter("VEVENT", "SUMMARY", "", control.secret), fixture.objects); err != nil {
		return err
	}
	if err := query("non-owner PUBLIC control parameter query", strictPrivateEventsConfidentialPropertyFilter("VEVENT", "SUMMARY", "LANGUAGE", "en"), fixture.objects); err != nil {
		return err
	}
	controlAlarm := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:comp-filter name="VALARM"/></C:comp-filter></C:comp-filter>`
	if err := query("non-owner PUBLIC control VALARM query", controlAlarm, fixture.objects); err != nil {
		return err
	}
	controlMethod := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="METHOD"><C:text-match collation="i;octet">PUBLISH</C:text-match></C:prop-filter></C:comp-filter>`
	if err := query("non-owner PUBLIC control METHOD query", controlMethod, fixture.objects); err != nil {
		return err
	}
	if err := strictPrivateEventsRestrictedDeleteControl(ctx, t, control); err != nil {
		return err
	}
	fixture.objects = nil
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !fixture.supported[component] {
			t.Notef("19j.6 %s variants skipped: component is not advertised", component)
			continue
		}
		object, storeErr := strictPrivateEventsRestrictedStore(ctx, t, fixture, component, "RESTRICTED")
		if storeErr != nil {
			if errors.Is(storeErr, fixtures.ErrUnsupported) {
				t.Notef("19j.6 %s variants skipped: %v", component, storeErr)
				continue
			}
			return storeErr
		}
		fixture.objects = append(fixture.objects, object)
	}
	if len(fixture.objects) == 0 {
		return fmt.Errorf("19j.6 no RESTRICTED component fixtures supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateEventsConfidentialVerifyState(ctx, t, fixture, "19j.6 after RESTRICTED fixture creation"); err != nil {
		return err
	}
	for _, object := range fixture.objects {
		if err := strictPrivateEventsConfidentialGet(ctx, t, object, "19j.6 non-owner RESTRICTED "+object.component+" GET"); err != nil {
			return err
		}
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.6 owner state after non-owner GET"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialReportRun(ctx, t, fixture, strictPrivateEventsConfidentialReport{
		applyFilter: true,
		method:      "REPORT",
		path:        fixture.collection,
		depth:       "0",
		label:       "19j.6 non-owner RESTRICTED calendar-multiget",
		body:        strictPrivateEventsConfidentialMultigetBody(fixture.objects),
		want:        fixture.objects,
	}); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.6 owner state after non-owner multiget"); err != nil {
		return err
	}
	if err := query("non-owner RESTRICTED all-components query", `<C:comp-filter name="VCALENDAR"/>`, fixture.objects); err != nil {
		return err
	}
	rootAllowed := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="PRODID"><C:text-match collation="i;octet">` + strictPrivateEventsRestrictedProdid + `</C:text-match></C:prop-filter></C:comp-filter>`
	if err := query("allowed VCALENDAR PRODID query", rootAllowed, fixture.objects); err != nil {
		return err
	}
	rootForbidden := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="METHOD"><C:text-match collation="i;octet">PUBLISH</C:text-match></C:prop-filter></C:comp-filter>`
	if err := query("forbidden VCALENDAR METHOD query", rootForbidden, nil); err != nil {
		return err
	}
	for _, object := range fixture.objects {
		one := []*strictPrivateEventsConfidentialObject{object}
		componentFilter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="` + object.component + `"/></C:comp-filter>`
		if err := query("allowed "+object.component+" component query", componentFilter, one); err != nil {
			return err
		}
		if err := query("allowed "+object.component+" UID query", strictPrivateEventsConfidentialPropertyFilter(object.component, "UID", "", object.uid), one); err != nil {
			return err
		}
		parameterProperty := "DTSTART"
		parameterName := "TZID"
		parameterValue := "America/New_York"
		forbiddenProperty := "DESCRIPTION"
		forbiddenParameterProperty := "DESCRIPTION"
		switch object.component {
		case "VJOURNAL":
			parameterName = "VALUE"
			parameterValue = "DATE"
			forbiddenParameterProperty = "LOCATION"
		case "VFREEBUSY":
			parameterProperty = "FREEBUSY"
			parameterName = "FBTYPE"
			parameterValue = "BUSY"
			forbiddenProperty = "COMMENT"
			forbiddenParameterProperty = "SUMMARY"
		}
		if err := query("allowed "+object.component+" parameter query", strictPrivateEventsConfidentialPropertyFilter(object.component, parameterProperty, parameterName, parameterValue), one); err != nil {
			return err
		}
		summaryValue := strictPrivateEventsRestrictedSummary(object.component)
		summaryWant := one
		summaryLabel := "allowed"
		if object.component == "VFREEBUSY" {
			summaryValue = object.secret
			summaryWant = nil
			summaryLabel = "forbidden"
		}
		if err := query(summaryLabel+" "+object.component+" SUMMARY query", strictPrivateEventsConfidentialPropertyFilter(object.component, "SUMMARY", "", summaryValue), summaryWant); err != nil {
			return err
		}
		if object.component != "VFREEBUSY" {
			if err := query("allowed "+object.component+" SUMMARY parameter query", strictPrivateEventsConfidentialPropertyFilter(object.component, "SUMMARY", "LANGUAGE", "en"), one); err != nil {
				return err
			}
		}
		locationValue := object.secret
		locationWant := []*strictPrivateEventsConfidentialObject(nil)
		locationLabel := "forbidden"
		if object.component == "VEVENT" || object.component == "VTODO" {
			locationValue = strictPrivateEventsRestrictedLocation(object.component)
			locationWant = one
			locationLabel = "allowed"
		}
		if err := query(locationLabel+" "+object.component+" LOCATION query", strictPrivateEventsConfidentialPropertyFilter(object.component, "LOCATION", "", locationValue), locationWant); err != nil {
			return err
		}
		if object.component == "VFREEBUSY" {
			if err := query("forbidden VFREEBUSY LOCATION parameter query", strictPrivateEventsConfidentialPropertyFilter(object.component, "LOCATION", "LANGUAGE", "en"), nil); err != nil {
				return err
			}
		}
		if locationLabel == "allowed" {
			if err := query("allowed "+object.component+" LOCATION parameter query", strictPrivateEventsConfidentialPropertyFilter(object.component, "LOCATION", "LANGUAGE", "en"), one); err != nil {
				return err
			}
		}
		if err := query("forbidden "+object.component+" property query", strictPrivateEventsConfidentialPropertyFilter(object.component, forbiddenProperty, "", object.secret), nil); err != nil {
			return err
		}
		if err := query("forbidden "+object.component+" parameter query", strictPrivateEventsConfidentialPropertyFilter(object.component, forbiddenParameterProperty, "LANGUAGE", "en"), nil); err != nil {
			return err
		}
	}
	forbiddenComponent := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:comp-filter name="VALARM"/></C:comp-filter></C:comp-filter>`
	if err := query("forbidden VALARM component query", forbiddenComponent, nil); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.6 owner state after non-owner queries"); err != nil {
		return err
	}
	if err := strictPrivateEventsRestrictedFreeBusy(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.6 owner state after free-busy-query"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialReportRun(ctx, t, fixture, strictPrivateEventsConfidentialReport{
		owner:  true,
		method: "REPORT",
		path:   fixture.collection,
		depth:  "0",
		label:  "19j.6 owner RESTRICTED full-data multiget",
		body:   strictPrivateEventsConfidentialMultigetBody(fixture.objects),
		want:   fixture.objects,
	}); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialVerifyState(ctx, t, fixture, "19j.6 final collection state"); err != nil {
		return err
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.collection)
	if err != nil {
		return err
	}
	valid := true
	if len(members) != len(fixture.objects) {
		t.Errorf("19j.6 final membership count = %d, want %d", len(members), len(fixture.objects))
		valid = false
	}
	for _, object := range fixture.objects {
		if !members[object.absolute] {
			t.Errorf("19j.6 final membership omitted %s", object.absolute)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("19j.6 final membership differs")
	}
	t.Notef("19j.6 completed RESTRICTED filtering for %d component fixtures across GET, multiget, calendar-query, and free-busy-query with allowed and forbidden matching controls", len(fixture.objects))
	return nil
}

func strictPrivateEventsRestrictedCase() harness.Case {
	return harness.Case{
		ID: "19j.6-restricted-filtering", Group: "private-events", Kind: harness.Positive,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsRestrictedRun,
	}
}
