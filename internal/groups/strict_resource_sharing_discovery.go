package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingPrivilegeName struct {
	space string
	local string
}

type strictResourceSharingSupportedPrivilege struct {
	name      strictResourceSharingPrivilegeName
	abstract  bool
	protected bool
}

type strictResourceSharingUnavailable struct {
	label  string
	status int
}

func (e *strictResourceSharingUnavailable) Error() string {
	return fmt.Sprintf("%s unavailable with HTTP %d", e.label, e.status)
}

type strictResourceSharingDiscoveryFixture struct {
	calendar           string
	object             string
	home               string
	secondHome         string
	homeBaseline       map[string]bool
	secondHomeBaseline map[string]bool
	cleaned            bool
}

type strictResourceSharingOwnerState struct {
	supported   *strictXMLNode
	current     *strictXMLNode
	shareAccess *strictXMLNode
	accessFound bool
	owner       *strictXMLNode
	acl         *strictXMLNode
}

func strictResourceSharingDiscoveryRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingOptions(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (bool, bool, error) {
	resolved, err := strictSharingResolvePath(cl, "/", path)
	if err != nil {
		return false, false, err
	}
	response, err := cl.Do(ctx, client.Request{Method: http.MethodOptions, Path: resolved, NoRedirect: true})
	if err != nil {
		return false, false, err
	}
	strictNoteStatus(t, label+" OPTIONS", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed {
		return false, false, nil
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s OPTIONS returned HTTP %d, want 200 or 204", label, response.Status)
		return false, false, fmt.Errorf("%s OPTIONS status differs", label)
	}
	return strictHeaderToken(response.Headers, "DAV", "resource-sharing"), true, nil
}

func strictResourceSharingPropfind(ctx context.Context, t *harness.T, cl *client.Client, path, label string, properties ...string) (*strictXMLNode, error) {
	resolved, err := strictSharingResolvePath(cl, "/", path)
	if err != nil {
		return nil, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, properties...), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" PROPFIND", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
		return nil, &strictResourceSharingUnavailable{label: label, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s PROPFIND returned HTTP %d, want 207", label, response.Status)
		return nil, fmt.Errorf("%s PROPFIND status differs", label)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s PROPFIND returned malformed XML: %v", label, err)
		return nil, err
	}
	responseNode := strictXMLResponse(root, resolved)
	if responseNode == nil {
		t.Errorf("%s PROPFIND omitted %s", label, resolved)
		return nil, fmt.Errorf("%s PROPFIND omitted the resource", label)
	}
	return responseNode, nil
}

func strictResourceSharingProperty(t *harness.T, response *strictXMLNode, space, local, label string, required bool) (*strictXMLNode, bool, error) {
	var success *strictXMLNode
	var missing *strictXMLNode
	successCount := 0
	missingCount := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		code, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return nil, false, err
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, candidate := range strictXMLChildren(prop, space, local) {
			switch code {
			case http.StatusOK:
				success = candidate
				successCount++
			case http.StatusNotFound:
				missing = candidate
				missingCount++
			default:
				t.Errorf("%s {%s}%s returned unexpected propstat HTTP %d", label, space, local, code)
				return nil, false, fmt.Errorf("%s property propstat differs", label)
			}
		}
	}
	if successCount > 1 || missingCount > 1 || successCount+missingCount != 1 || success != nil && missing != nil {
		t.Errorf("%s {%s}%s has an invalid propstat shape: 200=%d 404=%d", label, space, local, successCount, missingCount)
		return nil, false, fmt.Errorf("%s property propstat shape differs", label)
	}
	if successCount == 1 {
		return success, true, nil
	}
	if required {
		t.Errorf("%s omitted required {%s}%s", label, space, local)
		return nil, false, fmt.Errorf("%s required property is missing", label)
	}
	return missing, false, nil
}

func strictResourceSharingPrivilegeWrapper(t *harness.T, wrapper *strictXMLNode, label string) (strictResourceSharingPrivilegeName, error) {
	if wrapper == nil || wrapper.Name.Space != davNamespace || wrapper.Name.Local != "privilege" || len(wrapper.Children) != 1 || strings.TrimSpace(wrapper.Text) != "" {
		t.Errorf("%s has an invalid DAV:privilege wrapper", label)
		return strictResourceSharingPrivilegeName{}, fmt.Errorf("%s invalid privilege wrapper", label)
	}
	privilege := wrapper.Children[0]
	if len(privilege.Children) != 0 || strings.TrimSpace(privilege.Text) != "" {
		t.Errorf("%s privilege {%s}%s is not empty", label, privilege.Name.Space, privilege.Name.Local)
		return strictResourceSharingPrivilegeName{}, fmt.Errorf("%s privilege is not empty", label)
	}
	return strictResourceSharingPrivilegeName{space: privilege.Name.Space, local: privilege.Name.Local}, nil
}

func strictResourceSharingSupportedPrivileges(t *harness.T, label string, property *strictXMLNode) ([]strictResourceSharingSupportedPrivilege, error) {
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "supported-privilege-set" {
		t.Errorf("%s has an invalid DAV:supported-privilege-set root", label)
		return nil, fmt.Errorf("%s invalid supported-privilege-set", label)
	}
	entries := []strictResourceSharingSupportedPrivilege{}
	seen := map[strictResourceSharingPrivilegeName]bool{}
	var walk func(*strictXMLNode) error
	walk = func(parent *strictXMLNode) error {
		for _, child := range strictXMLChildren(parent, davNamespace, "supported-privilege") {
			name, err := strictResourceSharingPrivilegeWrapper(t, strictXMLFirst(child, davNamespace, "privilege"), label)
			if err != nil {
				return err
			}
			if seen[name] {
				t.Errorf("%s duplicate supported privilege {%s}%s", label, name.space, name.local)
				return fmt.Errorf("%s duplicate supported privilege", label)
			}
			seen[name] = true
			if len(strictXMLChildren(child, davNamespace, "abstract")) > 1 || len(strictXMLChildren(child, davNamespace, "protected")) > 1 {
				t.Errorf("%s supported privilege {%s}%s has duplicate abstract/protected markers", label, name.space, name.local)
				return fmt.Errorf("%s duplicate privilege markers", label)
			}
			for _, description := range strictXMLChildren(child, davNamespace, "description") {
				if strictXMLAttr(description, "http://www.w3.org/XML/1998/namespace", "lang") == "" {
					t.Errorf("%s supported privilege {%s}%s description lacks xml:lang", label, name.space, name.local)
					return fmt.Errorf("%s description lacks xml:lang", label)
				}
			}
			entries = append(entries, strictResourceSharingSupportedPrivilege{name: name, abstract: len(strictXMLChildren(child, davNamespace, "abstract")) == 1, protected: len(strictXMLChildren(child, davNamespace, "protected")) == 1})
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(property); err != nil {
		return nil, err
	}
	return entries, nil
}

func strictResourceSharingCurrentPrivileges(t *harness.T, label string, property *strictXMLNode) (map[strictResourceSharingPrivilegeName]int, error) {
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "current-user-privilege-set" {
		t.Errorf("%s has an invalid DAV:current-user-privilege-set root", label)
		return nil, fmt.Errorf("%s invalid current-user-privilege-set", label)
	}
	counts := map[strictResourceSharingPrivilegeName]int{}
	for _, child := range property.Children {
		name, err := strictResourceSharingPrivilegeWrapper(t, child, label)
		if err != nil {
			return nil, err
		}
		counts[name]++
		if counts[name] > 1 {
			t.Errorf("%s duplicate current-user privilege {%s}%s", label, name.space, name.local)
			return nil, fmt.Errorf("%s duplicate current-user privilege", label)
		}
	}
	return counts, nil
}

func strictResourceSharingRequireSupportedShare(t *harness.T, label string, property *strictXMLNode) (strictResourceSharingSupportedPrivilege, error) {
	entries, err := strictResourceSharingSupportedPrivileges(t, label, property)
	if err != nil {
		return strictResourceSharingSupportedPrivilege{}, err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	var found *strictResourceSharingSupportedPrivilege
	for index := range entries {
		if entries[index].name != share {
			continue
		}
		found = &entries[index]
	}
	if found == nil {
		t.Errorf("%s supported-privilege-set omits DAV:share on a resource advertising resource-sharing", label)
		return strictResourceSharingSupportedPrivilege{}, fmt.Errorf("%s supported DAV:share is missing", label)
	}
	return *found, nil
}

func strictResourceSharingInitialAccess(t *harness.T, label string, property *strictXMLNode, present bool) error {
	if !present {
		t.Notef("%s share-access is omitted; DAV:not-shared is implied", label)
		return nil
	}
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "share-access" || len(property.Children) != 1 || strings.TrimSpace(property.Text) != "" {
		t.Errorf("%s initial share-access has an invalid shape", label)
		return fmt.Errorf("%s invalid initial share-access", label)
	}
	value := property.Children[0]
	if value.Name.Space != davNamespace || value.Name.Local != "not-shared" || len(value.Children) != 0 || strings.TrimSpace(value.Text) != "" {
		t.Errorf("%s initial share-access = {%s}%s, want only DAV:not-shared", label, value.Name.Space, value.Name.Local)
		return fmt.Errorf("%s initial resource is not unshared", label)
	}
	t.Notef("%s initial share-access is explicitly DAV:not-shared on the accessed instance", label)
	return nil
}

func strictResourceSharingOwnerProperties(ctx context.Context, t *harness.T, path, label string, includeACL bool) (strictResourceSharingOwnerState, error) {
	state := strictResourceSharingOwnerState{}
	properties := []string{"<D:supported-privilege-set/>", "<D:current-user-privilege-set/>", "<D:share-access/>"}
	if includeACL {
		properties = append(properties, "<D:owner/>", "<D:acl/>")
	}
	response, err := strictResourceSharingPropfind(ctx, t, t.Client, path, label, properties...)
	if err != nil {
		return state, err
	}
	state.supported, _, err = strictResourceSharingProperty(t, response, davNamespace, "supported-privilege-set", label+" supported-privilege-set", true)
	if err != nil {
		return state, err
	}
	state.current, _, err = strictResourceSharingProperty(t, response, davNamespace, "current-user-privilege-set", label+" current-user-privilege-set", true)
	if err != nil {
		return state, err
	}
	state.shareAccess, state.accessFound, err = strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" share-access", false)
	if err != nil {
		return state, err
	}
	if includeACL {
		state.owner, _, err = strictResourceSharingProperty(t, response, davNamespace, "owner", label+" owner", true)
		if err != nil {
			return state, err
		}
		state.acl, _, err = strictResourceSharingProperty(t, response, davNamespace, "acl", label+" acl", true)
		if err != nil {
			return state, err
		}
	}
	return state, nil
}

func strictResourceSharingVerifyOwnerState(t *harness.T, label string, state strictResourceSharingOwnerState) error {
	supported, err := strictResourceSharingRequireSupportedShare(t, label, state.supported)
	if err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, state.current)
	if err != nil {
		return err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if current[share] == 0 {
		return sharingUnsupported(label + " owner does not have DAV:share on the fresh fixture")
	}
	if supported.abstract {
		t.Notef("%s DAV:share is abstract and also appears in current-user-privilege-set; the draft-specific requirement is recorded alongside RFC 3744's non-abstract current-set rule", label)
	}
	if supported.protected {
		t.Notef("%s DAV:share is marked protected; no supported-set marker is required by the draft", label)
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return nil
}

func strictResourceSharingSecondProperties(ctx context.Context, t *harness.T, path, label string) error {
	response, err := strictResourceSharingPropfind(ctx, t, t.Client2, path, label, "<D:supported-privilege-set/>", "<D:current-user-privilege-set/>", "<D:share-access/>")
	if err != nil {
		var unavailable *strictResourceSharingUnavailable
		if errors.As(err, &unavailable) {
			t.Notef("%s non-owner discovery is inconclusive: %v", label, unavailable)
			return nil
		}
		return err
	}
	supportedProperty, _, err := strictResourceSharingProperty(t, response, davNamespace, "supported-privilege-set", label+" non-owner supported-privilege-set", true)
	if err != nil {
		return err
	}
	if _, err := strictResourceSharingRequireSupportedShare(t, label+" non-owner", supportedProperty); err != nil {
		return err
	}
	currentProperty, _, err := strictResourceSharingProperty(t, response, davNamespace, "current-user-privilege-set", label+" non-owner current-user-privilege-set", true)
	if err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label+" non-owner", currentProperty)
	if err != nil {
		return err
	}
	shareAccess, present, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" non-owner share-access", false)
	if err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label+" non-owner", shareAccess, present); err != nil {
		return err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if current[share] == 0 {
		t.Notef("%s read-only non-owner current-user-privilege-set omits DAV:share", label)
	} else {
		t.Notef("%s non-owner current-user-privilege-set contains DAV:share; capability is recorded and the read-only absence profile is inconclusive", label)
	}
	return nil
}

func strictResourceSharingSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.1 discovery setup: %v", err)
	return err
}

func strictResourceSharingDiscoveryCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingDiscoveryFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	if fixture.object != "" {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.object, label+" object "+fixture.object))
	}
	if fixture.calendar != "" {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.calendar, label+" calendar "+fixture.calendar))
	}
	if fixture.home != "" && fixture.homeBaseline != nil {
		current, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, fixture.home)
		record(err)
		if err == nil && !reflect.DeepEqual(current, fixture.homeBaseline) {
			t.Notef("%s owner calendar home differs from its original baseline", label)
			record(fmt.Errorf("%s owner home baseline differs", label))
		}
	}
	if fixture.secondHome != "" && fixture.secondHomeBaseline != nil {
		current, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, fixture.secondHome)
		record(err)
		if err == nil && !reflect.DeepEqual(current, fixture.secondHomeBaseline) {
			t.Notef("%s second-user calendar home differs from its original baseline", label)
			record(fmt.Errorf("%s second-user home baseline differs", label))
		}
	}
	return first
}

func strictResourceSharingDiscoveryRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	if t.Feats.CurrentPrincipal == "" {
		return sharingUnsupported("current principal is unavailable")
	}
	secondPrincipal, err := user2Principal(ctx, t)
	if err != nil {
		return strictResourceSharingSetupError(t, err)
	}
	if secondPrincipal == "" {
		return sharingUnsupported("second-user principal is unavailable")
	}
	secondPrincipal, err = strictSharingResolvePath(t.Client2, "/", secondPrincipal)
	if err != nil {
		return err
	}
	currentPrincipal, err := strictSharingResolvePath(t.Client, "/", t.Feats.CurrentPrincipal)
	if err != nil {
		return err
	}
	if strictHrefPath(secondPrincipal) == strictHrefPath(currentPrincipal) {
		t.Errorf("19l.1 second user and fixture owner are the same principal")
		return fmt.Errorf("19l.1 principals are not distinct")
	}
	secondHome, err := strictShareePrincipalProperty(ctx, t.Client2, secondPrincipal, caldavNamespace, "calendar-home-set", `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return strictResourceSharingSetupError(t, err)
	}
	fixture := &strictResourceSharingDiscoveryFixture{}
	if secondHome != "" {
		fixture.secondHome, err = strictSharingResolvePath(t.Client2, "/", secondHome)
		if err != nil {
			return err
		}
		fixture.secondHomeBaseline, err = strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, fixture.secondHome)
		if err != nil {
			var unavailable *strictPrivateEventsPublicUnavailable
			if errors.As(err, &unavailable) {
				t.Notef("19l.1 second-user home baseline is unavailable: %v", err)
				fixture.secondHome = ""
				fixture.secondHomeBaseline = nil
			} else {
				return strictResourceSharingSetupError(t, err)
			}
		}
	} else {
		t.Notef("19l.1 second-user calendar home is unavailable; home baseline comparison is reduced")
	}
	fixture.home, err = strictSharingResolvePath(t.Client, "/", t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	fixture.homeBaseline, err = strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, fixture.home)
	if err != nil {
		return strictResourceSharingSetupError(t, err)
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingDiscoveryCleanup(cleanupCtx, t, fixture, "19l.1 deferred cleanup"); err != nil {
			t.Notef("19l.1 deferred cleanup: %v", err)
		}
	}()
	if supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, fixture.home, "19l.1 calendar home"); err != nil {
		return err
	} else if !available || !supported {
		t.Notef("19l.1 calendar home does not advertise resource-sharing; no home capability is inferred")
	}
	fixture.calendar = strings.TrimPrefix(t.Fixtures.HomePath(fixture.home, "strict-resource-sharing-discovery"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, fixture.calendar, "strict-resource-sharing-discovery", "VEVENT"); err != nil {
		return err
	}
	collection := "/" + fixture.calendar
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, collection, "19l.1 collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	owner, err := strictResourceSharingOwnerProperties(ctx, t, collection, "19l.1 owner collection", t.Feats.HasACL)
	if err != nil {
		return strictResourceSharingSetupError(t, err)
	}
	if err := strictResourceSharingVerifyOwnerState(t, "19l.1 owner collection", owner); err != nil {
		return err
	}
	if owner.owner == nil {
		t.Notef("19l.1 DAV:owner is unavailable without DAV:acl; owner-principal comparison is reduced")
	} else {
		ownerHrefs := strictXMLHrefs(owner.owner)
		if len(ownerHrefs) != 1 || strings.TrimSpace(ownerHrefs[0]) == "" {
			t.Errorf("19l.1 fixture DAV:owner href count = %d, want one nonempty href", len(ownerHrefs))
			return fmt.Errorf("19l.1 fixture owner is invalid")
		}
		ownerPrincipal, err := strictSharingResolvePath(t.Client, collection, ownerHrefs[0])
		if err != nil {
			return err
		}
		if strictHrefPath(ownerPrincipal) != strictHrefPath(currentPrincipal) {
			t.Errorf("19l.1 fixture owner = %s, current principal = %s", ownerPrincipal, currentPrincipal)
			return fmt.Errorf("19l.1 fixture owner differs")
		}
	}
	fixture.object = collection + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, fixture.object); err != nil {
		return err
	}
	body := icalEvent(t.Fixtures.Path("resource-sharing-discovery")+"@caldavtest.local", "20260202T090000Z", "20260202T100000Z", "Resource sharing discovery")
	t.Fixtures.Track(strings.TrimPrefix(fixture.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(fixture.object, "/"), body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.1 object baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.1 object baseline returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.1 object baseline PUT returned HTTP %d, want 201", created.Status)
		return fmt.Errorf("19l.1 object baseline status differs")
	}
	stored, err := t.Fixtures.GET(ctx, strings.TrimPrefix(fixture.object, "/"))
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.1 object baseline GET", stored)
	if stored.Status != http.StatusOK {
		t.Errorf("19l.1 object baseline GET returned HTTP %d, want 200", stored.Status)
		return fmt.Errorf("19l.1 object baseline GET status differs")
	}
	wantCanonical, err := strictPrivateEventsCanonical(body)
	if err != nil {
		return err
	}
	gotCanonical, err := strictPrivateEventsCanonical(stored.Body)
	if err != nil {
		t.Errorf("19l.1 object baseline returned invalid iCalendar: %v", err)
		return err
	}
	if gotCanonical != wantCanonical {
		t.Errorf("19l.1 object baseline differs from the fixture")
		return fmt.Errorf("19l.1 object baseline data differs")
	}
	objectSupported := false
	if supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, fixture.object, "19l.1 object"); err != nil {
		return err
	} else if available && supported {
		objectSupported = true
		objectOwner, err := strictResourceSharingOwnerProperties(ctx, t, fixture.object, "19l.1 owner object", false)
		if err != nil {
			return strictResourceSharingSetupError(t, err)
		}
		if err := strictResourceSharingVerifyOwnerState(t, "19l.1 owner object", objectOwner); err != nil {
			return err
		}
	} else {
		t.Notef("19l.1 object does not advertise resource-sharing; object profile is reduced")
	}
	if t.Feats.HasACL {
		grant := `<D:ace><D:principal><D:href>` + xmlEsc(secondPrincipal) + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`
		aclBody, expectedACL, err := strictPrivateEventsAppendGrant(owner.acl, grant)
		if err != nil {
			t.Errorf("19l.1 could not construct the read-only ACL grant: %v", err)
			return err
		}
		aclResponse, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", fixture.calendar, aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19l.1 read-only ACL grant", aclResponse)
		switch aclResponse.Status {
		case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
			return fmt.Errorf("19l.1 read-only ACL fixture returned HTTP %d: %w", aclResponse.Status, fixtures.ErrUnsupported)
		}
		if aclResponse.Status != http.StatusOK && aclResponse.Status != http.StatusNoContent {
			t.Errorf("19l.1 read-only ACL grant returned HTTP %d, want 200 or 204", aclResponse.Status)
			return fmt.Errorf("19l.1 ACL status differs")
		}
		if err := strictPrivateEventsPublicExpectACL(ctx, t, collection, "19l.1 ACL read-back", expectedACL); err != nil {
			return err
		}
	} else {
		t.Notef("19l.1 DAV:acl is not advertised; ACL grant and ACL read-back are reduced")
	}
	read, err := t.Client2.Do(ctx, client.Request{Method: http.MethodGet, Path: fixture.object, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.1 second-user read control", read)
	if read.Status == http.StatusForbidden || read.Status == http.StatusNotFound {
		t.Notef("19l.1 second-user read control is unavailable with HTTP %d; non-owner profiles are reduced", read.Status)
	} else {
		if read.Status != http.StatusOK {
			t.Errorf("19l.1 second-user read control returned HTTP %d, want 200", read.Status)
			return fmt.Errorf("19l.1 second-user read control failed")
		}
		if err := strictResourceSharingSecondProperties(ctx, t, collection, "19l.1 non-owner collection"); err != nil {
			return err
		}
		if objectSupported {
			if err := strictResourceSharingSecondProperties(ctx, t, fixture.object, "19l.1 non-owner object"); err != nil {
				return err
			}
		}
	}
	if err := strictResourceSharingDiscoveryCleanup(ctx, t, fixture, "19l.1 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	resources := 1
	if objectSupported {
		resources++
	}
	t.Notef("19l.1 completed token, share-privilege, and initial sharing-state discovery on %d resources with baseline-preserving cleanup", resources)
	return nil
}
