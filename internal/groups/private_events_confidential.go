package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictPrivateEventsConfidentialSetup(ctx context.Context, t *harness.T) (*strictPrivateEventsConfidentialFixture, error) {
	fixture := &strictPrivateEventsConfidentialFixture{}
	if t.Client2 == nil {
		return fixture, fmt.Errorf("19j.5 second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	fixture.calendar = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-private-events-confidential"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, fixture.calendar, "strict-private-events-confidential", "VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"); err != nil {
		return fixture, err
	}
	fixture.collection = "/" + fixture.calendar
	secondPrincipal, err := strictPrivateEventsPublicSecondPrincipal(ctx, t, "19j.5")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	initial, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, fixture.collection, "19j.5 owner and ACL baseline", "<D:owner/>", "<D:acl/>")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	owner, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "owner", "19j.5 DAV:owner")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "acl", "19j.5 DAV:acl baseline")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	ownerHrefs := strictXMLHrefs(owner)
	if len(ownerHrefs) != 1 {
		return fixture, strictPrivateEventsFailure(t, "19j.5 DAV:owner href count = %d, want 1", len(ownerHrefs))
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
		return fixture, strictPrivateEventsFailure(t, "19j.5 fixture owner = %s, current principal = %s", ownerPrincipal, currentPrincipal)
	}
	if secondPrincipal == ownerPrincipal {
		return fixture, strictPrivateEventsFailure(t, "19j.5 second user is the fixture owner")
	}
	grant := `<D:ace><D:principal><D:href>` + xmlEsc(secondPrincipal) + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`
	aclBody, expectedACL, err := strictPrivateEventsAppendGrant(acl, grant)
	if err != nil {
		t.Errorf("19j.5 could not construct the read-only ACL grant: %v", err)
		return fixture, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", fixture.calendar, aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return fixture, err
	}
	t.Notef("19j.5 read-only ACL grant returned HTTP %d", response.Status)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fixture, fmt.Errorf("19j.5 read-only ACL fixture returned HTTP %d: %w", response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fixture, strictPrivateEventsFailure(t, "19j.5 read-only ACL grant returned HTTP %d", response.Status)
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.collection, "19j.5 read-only ACL read-back", expectedACL); err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, fixture.collection, "19j.5 second-user read-only baseline")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsPublicEffective(privileges)
	if !read {
		return fixture, strictPrivateEventsFailure(t, "19j.5 read-only grant did not provide effective read access")
	}
	if write {
		return fixture, fmt.Errorf("19j.5 read-only baseline is inconclusive because effective write access is present: %w", fixtures.ErrUnsupported)
	}
	fixture.expectedACL = expectedACL
	fixture.privileges = privileges
	components, present, err := strictCalendarComponents(ctx, t, fixture.calendar)
	if err != nil {
		return fixture, strictPrivateEventsFailure(t, "19j.5 supported-component discovery failed: %v", err)
	}
	fixture.supported = map[string]bool{"VEVENT": true, "VTODO": true, "VJOURNAL": true, "VFREEBUSY": true}
	if present {
		fixture.supported = components
		if !components["VEVENT"] {
			return fixture, strictPrivateEventsFailure(t, "19j.5 calendar does not advertise required VEVENT support")
		}
	}
	return fixture, nil
}

func strictPrivateEventsConfidentialVerifyState(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, label string) error {
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.collection, label+" ACL", fixture.expectedACL); err != nil {
		return err
	}
	actual, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, fixture.collection, label+" privileges")
	if err != nil {
		return err
	}
	read, write := strictPrivateEventsPublicEffective(actual)
	if !read || write {
		t.Errorf("%s effective read = %t and write = %t, want read-only access", label, read, write)
	}
	if !reflect.DeepEqual(actual.canonical, fixture.privileges.canonical) {
		t.Errorf("%s changed the read-only effective privilege baseline", label)
	}
	if !read || write || !reflect.DeepEqual(actual.canonical, fixture.privileges.canonical) {
		return fmt.Errorf("%s changed normal ACL privileges", label)
	}
	return nil
}

func strictPrivateEventsConfidentialStore(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, component, access string) (*strictPrivateEventsConfidentialObject, error) {
	name := strings.ToLower(component)
	if access == "PUBLIC" {
		name = "public-control"
	}
	path := fixture.calendar + "/" + name + ".ics"
	absolute := "/" + path
	if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
		return nil, err
	}
	uid := t.Fixtures.Path("confidential-"+name) + "@caldavtest.local"
	secret := t.Fixtures.Path("confidential-" + name + "-secret")
	object := &strictPrivateEventsConfidentialObject{
		component: component,
		name:      name,
		path:      path,
		absolute:  absolute,
		uid:       uid,
		access:    access,
		secret:    secret,
		body:      strictPrivateEventsConfidentialDocument(component, uid, access, secret),
	}
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	label := "19j.5 owner " + access + " " + name + " create"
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
	if access == "CONFIDENTIAL" {
		object.filtered, err = strictPrivateEventsConfidentialFiltered(stored)
		if err != nil {
			return nil, fmt.Errorf("19j.5 could not derive the expected filtered fixture: %w", err)
		}
	}
	return object, nil
}

func strictPrivateEventsConfidentialDeleteControl(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodDelete, object.path, nil, nil)
	if err != nil {
		return err
	}
	t.Notef("19j.5 PUBLIC control DELETE returned HTTP %d", response.Status)
	if response.Status < 200 || response.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.5 PUBLIC control DELETE returned HTTP %d", response.Status)
	}
	if err := strictNotificationAbsent(ctx, t.Client, object.absolute); err != nil {
		return strictPrivateEventsFailure(t, "19j.5 PUBLIC control remains accessible: %v", err)
	}
	return nil
}

func strictPrivateEventsConfidentialOwnerObjects(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, label string) error {
	for _, object := range fixture.objects {
		if _, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label+" "+object.name); err != nil {
			return err
		}
	}
	return nil
}

func strictPrivateEventsConfidentialQuery(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, label, filter string, want []*strictPrivateEventsConfidentialObject) error {
	return strictPrivateEventsConfidentialReportRun(ctx, t, fixture, strictPrivateEventsConfidentialReport{
		applyFilter: true,
		method:      "REPORT",
		path:        fixture.collection,
		depth:       "1",
		label:       label,
		body:        dav.CalendarQueryBody(filter),
		want:        want,
	})
}

func strictPrivateEventsConfidentialPropertyFilter(component, property, parameter, value string) string {
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="` + component + `"><C:prop-filter name="` + property + `">`
	if parameter != "" {
		filter += `<C:param-filter name="` + parameter + `"><C:text-match collation="i;octet">` + xmlEsc(value) + `</C:text-match></C:param-filter>`
	} else {
		filter += `<C:text-match collation="i;octet">` + xmlEsc(value) + `</C:text-match>`
	}
	return filter + `</C:prop-filter></C:comp-filter></C:comp-filter>`
}

func strictPrivateEventsConfidentialRun(ctx context.Context, t *harness.T) error {
	fixture, err := strictPrivateEventsConfidentialSetup(ctx, t)
	if err != nil {
		return err
	}
	control, err := strictPrivateEventsConfidentialStore(ctx, t, fixture, "VEVENT", "PUBLIC")
	if err != nil {
		return err
	}
	fixture.objects = []*strictPrivateEventsConfidentialObject{control}
	if err := strictPrivateEventsConfidentialGet(ctx, t, control, "19j.5 non-owner PUBLIC control GET"); err != nil {
		return err
	}
	controlFilter := strictPrivateEventsConfidentialPropertyFilter("VEVENT", "SUMMARY", "", control.secret)
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 non-owner PUBLIC control SUMMARY query", controlFilter, fixture.objects); err != nil {
		return err
	}
	controlParameter := strictPrivateEventsConfidentialPropertyFilter("VEVENT", "SUMMARY", "LANGUAGE", "en")
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 non-owner PUBLIC control parameter query", controlParameter, fixture.objects); err != nil {
		return err
	}
	controlAlarm := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:comp-filter name="VALARM"/></C:comp-filter></C:comp-filter>`
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 non-owner PUBLIC control VALARM query", controlAlarm, fixture.objects); err != nil {
		return err
	}
	controlMethod := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="METHOD"><C:text-match collation="i;octet">PUBLISH</C:text-match></C:prop-filter></C:comp-filter>`
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 non-owner PUBLIC control METHOD query", controlMethod, fixture.objects); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialDeleteControl(ctx, t, control); err != nil {
		return err
	}
	fixture.objects = nil
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !fixture.supported[component] {
			t.Notef("19j.5 %s variants skipped: component is not advertised", component)
			continue
		}
		object, storeErr := strictPrivateEventsConfidentialStore(ctx, t, fixture, component, "CONFIDENTIAL")
		if storeErr != nil {
			if errors.Is(storeErr, fixtures.ErrUnsupported) {
				t.Notef("19j.5 %s variants skipped: %v", component, storeErr)
				continue
			}
			return storeErr
		}
		fixture.objects = append(fixture.objects, object)
	}
	if len(fixture.objects) == 0 {
		return fmt.Errorf("19j.5 no CONFIDENTIAL component fixtures supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateEventsConfidentialVerifyState(ctx, t, fixture, "19j.5 after CONFIDENTIAL fixture creation"); err != nil {
		return err
	}
	for _, object := range fixture.objects {
		if err := strictPrivateEventsConfidentialGet(ctx, t, object, "19j.5 non-owner CONFIDENTIAL "+object.component+" GET"); err != nil {
			return err
		}
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.5 owner state after non-owner GET"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialReportRun(ctx, t, fixture, strictPrivateEventsConfidentialReport{
		applyFilter: true,
		method:      "REPORT",
		path:        fixture.collection,
		depth:       "0",
		label:       "19j.5 non-owner CONFIDENTIAL calendar-multiget",
		body:        strictPrivateEventsConfidentialMultigetBody(fixture.objects),
		want:        fixture.objects,
	}); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.5 owner state after non-owner multiget"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 non-owner CONFIDENTIAL all-components query", `<C:comp-filter name="VCALENDAR"/>`, fixture.objects); err != nil {
		return err
	}
	rootAllowed := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="PRODID"><C:text-match collation="i;octet">-//caldavtest//strict confidential filtering//EN</C:text-match></C:prop-filter></C:comp-filter>`
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 allowed VCALENDAR PRODID query", rootAllowed, fixture.objects); err != nil {
		return err
	}
	rootForbidden := `<C:comp-filter name="VCALENDAR"><C:prop-filter name="METHOD"><C:text-match collation="i;octet">PUBLISH</C:text-match></C:prop-filter></C:comp-filter>`
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 forbidden VCALENDAR METHOD query", rootForbidden, nil); err != nil {
		return err
	}
	for _, object := range fixture.objects {
		componentFilter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="` + object.component + `"/></C:comp-filter>`
		if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 allowed "+object.component+" component query", componentFilter, []*strictPrivateEventsConfidentialObject{object}); err != nil {
			return err
		}
		uidFilter := strictPrivateEventsConfidentialPropertyFilter(object.component, "UID", "", object.uid)
		if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 allowed "+object.component+" UID query", uidFilter, []*strictPrivateEventsConfidentialObject{object}); err != nil {
			return err
		}
		forbiddenProperty := "SUMMARY"
		parameterProperty := "DTSTART"
		parameterName := "TZID"
		parameterValue := "America/New_York"
		switch object.component {
		case "VJOURNAL":
			parameterName = "VALUE"
			parameterValue = "DATE"
		case "VFREEBUSY":
			forbiddenProperty = "COMMENT"
			parameterProperty = "FREEBUSY"
			parameterName = "FBTYPE"
			parameterValue = "BUSY"
		}
		parameterFilter := strictPrivateEventsConfidentialPropertyFilter(object.component, parameterProperty, parameterName, parameterValue)
		if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 allowed "+object.component+" parameter query", parameterFilter, []*strictPrivateEventsConfidentialObject{object}); err != nil {
			return err
		}
		forbiddenFilter := strictPrivateEventsConfidentialPropertyFilter(object.component, forbiddenProperty, "", object.secret)
		if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 forbidden "+object.component+" property query", forbiddenFilter, nil); err != nil {
			return err
		}
		forbiddenParameter := strictPrivateEventsConfidentialPropertyFilter(object.component, forbiddenProperty, "LANGUAGE", "en")
		if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 forbidden "+object.component+" parameter query", forbiddenParameter, nil); err != nil {
			return err
		}
	}
	forbiddenComponent := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:comp-filter name="VALARM"/></C:comp-filter></C:comp-filter>`
	if err := strictPrivateEventsConfidentialQuery(ctx, t, fixture, "19j.5 forbidden VALARM component query", forbiddenComponent, nil); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.5 owner state after non-owner queries"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialFreeBusy(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialOwnerObjects(ctx, t, fixture, "19j.5 owner state after free-busy-query"); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialReportRun(ctx, t, fixture, strictPrivateEventsConfidentialReport{
		owner:  true,
		method: "REPORT",
		path:   fixture.collection,
		depth:  "0",
		label:  "19j.5 owner CONFIDENTIAL full-data multiget",
		body:   strictPrivateEventsConfidentialMultigetBody(fixture.objects),
		want:   fixture.objects,
	}); err != nil {
		return err
	}
	if err := strictPrivateEventsConfidentialVerifyState(ctx, t, fixture, "19j.5 final collection state"); err != nil {
		return err
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.collection)
	if err != nil {
		return err
	}
	if len(members) != len(fixture.objects) {
		t.Errorf("19j.5 final membership count = %d, want %d", len(members), len(fixture.objects))
	}
	for _, object := range fixture.objects {
		if !members[object.absolute] {
			t.Errorf("19j.5 final membership omitted %s", object.absolute)
		}
	}
	if len(members) != len(fixture.objects) {
		return fmt.Errorf("19j.5 final membership differs")
	}
	t.Notef("19j.5 completed CONFIDENTIAL filtering for %d component fixtures across GET, multiget, calendar-query, and free-busy-query with allowed and forbidden matching controls", len(fixture.objects))
	return nil
}

func strictPrivateEventsConfidentialCase() harness.Case {
	return harness.Case{
		ID: "19j.5-confidential-filtering", Group: "private-events", Kind: harness.Positive,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsConfidentialRun,
	}
}
