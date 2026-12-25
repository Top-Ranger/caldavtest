package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivateEventsTransitionCollection struct {
	calendar    string
	collection  string
	owner       string
	expectedACL []string
	privileges  strictPrivateEventsPublicPrivileges
}

type strictPrivateEventsTransitionScheduleCollection struct {
	path     string
	client   *client.Client
	messages map[string][]byte
}

type strictPrivateEventsTransitionSchedule struct {
	collections []strictPrivateEventsTransitionScheduleCollection
	uid         string
	cleaned     bool
}

type strictPrivateEventsTransitionFixture struct {
	source          strictPrivateEventsTransitionCollection
	destination     strictPrivateEventsTransitionCollection
	secondPrincipal string
	schedule        *strictPrivateEventsTransitionSchedule
	objects         []*strictPrivateEventsConfidentialObject
	absent          map[string]bool
}

type strictPrivateEventsTransitionTransfer struct {
	method            string
	name              string
	sourceAccess      string
	destinationAccess string
}

func strictPrivateEventsTransitionRequired(f *discovery.Features) bool {
	return strictPrivateEventsPublicRequired(f) && f.ScheduleInboxURL != "" && f.ScheduleOutboxURL != "" && len(f.CalendarUserAddresses) > 0
}

func strictPrivateEventsTransitionOwner(ctx context.Context, t *harness.T, collection strictPrivateEventsNonPublicFixture, label string) (strictPrivateEventsTransitionCollection, error) {
	result := strictPrivateEventsTransitionCollection{calendar: collection.calendar, collection: collection.collection, expectedACL: collection.expectedACL, privileges: collection.privileges}
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, collection.collection, label+" DAV:owner", "<D:owner/>")
	if err != nil {
		return result, strictPrivateEventsPublicSetupError(err)
	}
	owner, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "owner", label+" DAV:owner")
	if err != nil {
		return result, strictPrivateEventsPublicSetupError(err)
	}
	hrefs := strictXMLHrefs(owner)
	if len(hrefs) != 1 {
		return result, strictPrivateEventsFailure(t, "%s DAV:owner href count = %d, want 1", label, len(hrefs))
	}
	resolved, err := strictSharingResolvePath(t.Client, collection.collection, hrefs[0])
	if err != nil {
		return result, err
	}
	current, err := strictSharingResolvePath(t.Client, "/", t.Feats.CurrentPrincipal)
	if err != nil {
		return result, err
	}
	if resolved != current {
		return result, strictPrivateEventsFailure(t, "%s DAV:owner = %s, current principal = %s", label, resolved, current)
	}
	result.owner = strictPrivateEventsPublicCanonical(owner)
	return result, nil
}

func strictPrivateEventsTransitionVerifyCollection(ctx context.Context, t *harness.T, collection strictPrivateEventsTransitionCollection, label string) error {
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, collection.collection, label+" owner and ACL", "<D:owner/>", "<D:acl/>")
	if err != nil {
		return err
	}
	owner, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "owner", label+" DAV:owner")
	if err != nil {
		return err
	}
	if strictPrivateEventsPublicCanonical(owner) != collection.owner {
		t.Errorf("%s changed DAV:owner", label)
	}
	acl, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "acl", label+" DAV:acl")
	if err != nil {
		return err
	}
	actualACL, err := strictPrivateEventsPublicACECanonicals(acl)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actualACL, collection.expectedACL) {
		t.Errorf("%s changed the collection ACL baseline", label)
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, collection.collection, label+" second-user privileges")
	if err != nil {
		return err
	}
	read, write := strictPrivateEventsMethodEffective(privileges)
	if !read || !write {
		t.Errorf("%s effective read = %t and write = %t, want normal read/write access", label, read, write)
	}
	if !reflect.DeepEqual(privileges.canonical, collection.privileges.canonical) {
		t.Errorf("%s changed the collection privilege baseline", label)
	}
	if strictPrivateEventsPublicCanonical(owner) != collection.owner || !reflect.DeepEqual(actualACL, collection.expectedACL) || !read || !write || !reflect.DeepEqual(privileges.canonical, collection.privileges.canonical) {
		return fmt.Errorf("%s changed the collection baseline", label)
	}
	return nil
}

func strictPrivateEventsTransitionVerifyCollections(ctx context.Context, t *harness.T, fixture *strictPrivateEventsTransitionFixture, label string) error {
	if err := strictPrivateEventsTransitionVerifyCollection(ctx, t, fixture.source, label+" source"); err != nil {
		return err
	}
	return strictPrivateEventsTransitionVerifyCollection(ctx, t, fixture.destination, label+" destination")
}

func strictPrivateEventsTransitionFiltered(body []byte, access string) ([]byte, error) {
	switch access {
	case "PUBLIC", "PRIVATE":
		return body, nil
	case "CONFIDENTIAL":
		return strictPrivateEventsConfidentialFiltered(body)
	case "RESTRICTED":
		return strictPrivateEventsRestrictedFiltered(body)
	default:
		return nil, fmt.Errorf("unknown access value %q", access)
	}
}

func strictPrivateEventsTransitionStore(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, object.path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" owner PUT", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, 413, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("%s owner PUT returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status < 200 || response.Status >= 300 {
		return strictPrivateEventsFailure(t, "%s owner PUT returned HTTP %d", label, response.Status)
	}
	stored, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label+" read-back")
	if err != nil {
		return err
	}
	object.body = stored
	object.filtered, err = strictPrivateEventsTransitionFiltered(stored, object.access)
	if err != nil {
		return fmt.Errorf("%s could not derive filtered data: %w", label, err)
	}
	return nil
}

func strictPrivateEventsTransitionNewObject(ctx context.Context, t *harness.T, fixture *strictPrivateEventsTransitionFixture, collection strictPrivateEventsTransitionCollection, name, uid, access string) (*strictPrivateEventsConfidentialObject, error) {
	absolute := strings.TrimSuffix(collection.collection, "/") + "/" + name + ".ics"
	if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
		return nil, err
	}
	object := &strictPrivateEventsConfidentialObject{
		component: "VEVENT",
		name:      name,
		path:      strings.TrimPrefix(absolute, "/"),
		absolute:  absolute,
		uid:       uid,
		access:    access,
		secret:    "keep-owner-data",
		body:      strictPrivateEventsDocument(uid, access),
	}
	t.Fixtures.Track(object.path)
	fixture.objects = append(fixture.objects, object)
	if err := strictPrivateEventsTransitionStore(ctx, t, object, "19j.7 "+name+" "+access); err != nil {
		return nil, err
	}
	return object, nil
}

func strictPrivateEventsTransitionCheckObject(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject, label string) error {
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, object.absolute, label+" effective privileges")
	privateHidden := false
	if err != nil {
		var unavailable *strictPrivateEventsPublicUnavailable
		if object.access != "PRIVATE" || !errors.As(err, &unavailable) {
			return err
		}
		privateHidden = true
		t.Notef("%s PRIVATE effective privileges are existence-hidden with HTTP %d", label, unavailable.status)
	} else {
		read, write := strictPrivateEventsMethodEffective(privileges)
		wantRead := object.access != "PRIVATE"
		wantWrite := object.access == "PUBLIC"
		if read != wantRead || write != wantWrite {
			t.Errorf("%s effective read = %t and write = %t, want read = %t and write = %t for %s", label, read, write, wantRead, wantWrite, object.access)
			return fmt.Errorf("%s effective privileges differ", label)
		}
	}
	if object.access == "PRIVATE" {
		response, requestErr := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodGet, object.absolute, nil, nil)
		if requestErr != nil {
			return requestErr
		}
		strictNoteStatus(t, label+" non-owner PRIVATE GET", response)
		alternatives := []strictPrivateEventsPrivatePrivilege{{targets: []string{object.absolute}, space: davNamespace, local: "read"}}
		if err := strictPrivateEventsPrivateDenial(t, label+" non-owner PRIVATE GET", object.uid, response.Status, response.Body, nil, alternatives, false); err != nil {
			return err
		}
		if privateHidden {
			t.Notef("%s accepted hidden PRIVATE privileges only with operational GET denial", label)
		}
		return nil
	}
	return strictPrivateEventsConfidentialGet(ctx, t, object, label+" non-owner GET")
}

func strictPrivateEventsTransitionTransferDo(ctx context.Context, t *harness.T, method string, source, destination *strictPrivateEventsConfidentialObject) error {
	destinationURL := strings.TrimSuffix(t.Client.Root(), "/") + "/" + strings.TrimPrefix(destination.absolute, "/")
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, source.path, nil, map[string]string{"Destination": destinationURL, "Overwrite": "T"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19j.7 "+method+" "+source.name+" overwrite", response)
	if response.Status != http.StatusNoContent {
		t.Errorf("19j.7 %s existing-destination overwrite returned HTTP %d, want 204", method, response.Status)
		return fmt.Errorf("19j.7 %s overwrite status differs", method)
	}
	return nil
}

func strictPrivateEventsTransitionRunTransfer(ctx context.Context, t *harness.T, fixture *strictPrivateEventsTransitionFixture, spec strictPrivateEventsTransitionTransfer) error {
	uid := t.Fixtures.Path("transition-"+strings.ToLower(spec.method)+"-"+spec.name) + "@caldavtest.local"
	source, err := strictPrivateEventsTransitionNewObject(ctx, t, fixture, fixture.source, spec.name+"-"+strings.ToLower(spec.method)+"-source", uid, spec.sourceAccess)
	if err != nil {
		return err
	}
	destination, err := strictPrivateEventsTransitionNewObject(ctx, t, fixture, fixture.destination, spec.name+"-"+strings.ToLower(spec.method)+"-destination", uid, spec.destinationAccess)
	if err != nil {
		return err
	}
	label := "19j.7 " + spec.method + " " + spec.name
	if err := strictPrivateEventsTransitionCheckObject(ctx, t, destination, label+" initial destination"); err != nil {
		return err
	}
	if err := strictPrivateEventsTransitionVerifyCollections(ctx, t, fixture, label+" before overwrite"); err != nil {
		return err
	}
	if err := strictPrivateEventsTransitionTransferDo(ctx, t, spec.method, source, destination); err != nil {
		return err
	}
	destination.body = source.body
	destination.access = source.access
	stored, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, destination, label+" destination read-back")
	if err != nil {
		return err
	}
	destination.body = stored
	destination.filtered, err = strictPrivateEventsTransitionFiltered(stored, destination.access)
	if err != nil {
		return err
	}
	if spec.method == "COPY" {
		if _, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, source, label+" source preservation"); err != nil {
			return err
		}
	} else {
		if err := strictNotificationAbsent(ctx, t.Client, source.absolute); err != nil {
			t.Errorf("%s MOVE source remains accessible: %v", label, err)
			return err
		}
		fixture.absent[source.absolute] = true
	}
	if err := strictPrivateEventsTransitionCheckObject(ctx, t, destination, label+" overwritten destination"); err != nil {
		return err
	}
	return strictPrivateEventsTransitionVerifyCollections(ctx, t, fixture, label+" after overwrite")
}

func strictPrivateEventsTransitionOwnerAttempt(ctx context.Context, t *harness.T, fixture *strictPrivateEventsTransitionFixture, body []byte, label string) error {
	collection := fixture.destination
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "PROPPATCH", collection.calendar, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	valid := true
	if response.Status == http.StatusMultiStatus {
		root, parseErr := strictParseXML(response.Body)
		if parseErr != nil {
			t.Errorf("%s returned malformed XML: %v", label, parseErr)
			valid = false
		} else {
			responses := strictXMLChildren(root, davNamespace, "response")
			if len(responses) != 1 || strictXMLResponse(root, collection.collection) == nil {
				t.Errorf("%s did not return exactly one target response", label)
				valid = false
			}
			ownerResponses := 0
			for _, responseNode := range responses {
				for _, propstat := range strictXMLChildren(responseNode, davNamespace, "propstat") {
					prop := strictXMLFirst(propstat, davNamespace, "prop")
					if prop == nil {
						t.Errorf("%s returned a propstat without DAV:prop", label)
						valid = false
						continue
					}
					for _, property := range prop.Children {
						if property.Name.Space != davNamespace || property.Name.Local != "owner" {
							t.Errorf("%s returned unrequested property {%s}%s", label, property.Name.Space, property.Name.Local)
							valid = false
							continue
						}
						ownerResponses++
						status, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
						if statusErr != nil || status < 400 || status > 499 {
							t.Errorf("%s DAV:owner propstat status = %q, want a recorded 4xx denial", label, strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
							valid = false
						}
					}
				}
			}
			if ownerResponses != 1 {
				t.Errorf("%s DAV:owner propstat count = %d, want 1", label, ownerResponses)
				valid = false
			}
		}
	} else {
		switch response.Status {
		case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusNotImplemented:
			t.Notef("%s recorded high-level HTTP %d denial", label, response.Status)
		default:
			t.Errorf("%s returned HTTP %d, want an applicable denial", label, response.Status)
			valid = false
		}
	}
	if err := strictPrivateEventsTransitionVerifyCollection(ctx, t, collection, label+" read-back"); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s owner protection failed", label)
	}
	return nil
}

func strictPrivateEventsTransitionScheduleCapture(ctx context.Context, cl *client.Client, path string) (strictPrivateEventsTransitionScheduleCollection, error) {
	result := strictPrivateEventsTransitionScheduleCollection{path: path, client: cl, messages: map[string][]byte{}}
	collection, err := strictSharingResolvePath(cl, "/", path)
	if err != nil {
		return result, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: collection, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1"}, NoRedirect: true})
	if err != nil {
		return result, err
	}
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return result, &strictPrivateEventsPublicUnavailable{label: "scheduling collection " + collection, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		return result, fmt.Errorf("scheduling baseline PROPFIND %s returned HTTP %d", collection, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return result, fmt.Errorf("scheduling baseline PROPFIND %s returned malformed XML: %w", collection, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return result, fmt.Errorf("scheduling baseline PROPFIND %s root is not DAV:multistatus", collection)
	}
	members := map[string]bool{}
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(responseNode, davNamespace, "href")))
		if href == "" {
			return result, fmt.Errorf("scheduling collection %s returned an empty href", collection)
		}
		candidate, err := strictSharingResolvePath(cl, collection, href)
		if err != nil {
			return result, err
		}
		if strictHrefPath(candidate) == strictHrefPath(collection) {
			continue
		}
		if members[candidate] {
			return result, fmt.Errorf("scheduling collection %s returned duplicate href %s", collection, candidate)
		}
		members[candidate] = true
	}
	paths := make([]string, 0, len(members))
	for href := range members {
		paths = append(paths, href)
	}
	sort.Strings(paths)
	for _, href := range paths {
		response, err := cl.Do(ctx, client.Request{Method: http.MethodGet, Path: href, NoRedirect: true})
		if err != nil {
			return result, err
		}
		if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
			return result, &strictPrivateEventsPublicUnavailable{label: "scheduling message " + href, status: response.Status}
		}
		if response.Status != http.StatusOK {
			return result, fmt.Errorf("scheduling baseline GET %s returned HTTP %d", href, response.Status)
		}
		result.messages[href] = append([]byte(nil), response.Body...)
	}
	return result, nil
}

func strictPrivateEventsTransitionScheduleEqual(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for href, body := range a {
		other, ok := b[href]
		if !ok || !reflect.DeepEqual(body, other) {
			return false
		}
	}
	return true
}

func strictPrivateEventsTransitionScheduleVerify(ctx context.Context, t *harness.T, schedule *strictPrivateEventsTransitionSchedule, label string) error {
	valid := true
	for i := range schedule.collections {
		baseline := schedule.collections[i]
		current, err := strictPrivateEventsTransitionScheduleCapture(ctx, baseline.client, baseline.path)
		if err != nil {
			t.Errorf("%s scheduling read-back on %s: %v", label, baseline.path, err)
			valid = false
			continue
		}
		if !strictPrivateEventsTransitionScheduleEqual(current.messages, baseline.messages) {
			t.Errorf("%s changed scheduling membership or message bodies on %s", label, baseline.path)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s scheduling state differs", label)
	}
	return nil
}

func strictPrivateEventsTransitionScheduleCleanup(ctx context.Context, t *harness.T, schedule *strictPrivateEventsTransitionSchedule, label string) error {
	var first error
	for i := range schedule.collections {
		baseline := schedule.collections[i]
		current, err := strictPrivateEventsTransitionScheduleCapture(ctx, baseline.client, baseline.path)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		paths := make([]string, 0, len(current.messages))
		for href := range current.messages {
			paths = append(paths, href)
		}
		sort.Strings(paths)
		for _, href := range paths {
			if _, ok := baseline.messages[href]; ok {
				continue
			}
			if !strings.Contains(string(current.messages[href]), schedule.uid) {
				continue
			}
			if err := strictSharingDeleteVerified(ctx, baseline.client, href, label+" residual "+href); err != nil && first == nil {
				first = err
			}
		}
		verified, err := strictPrivateEventsTransitionScheduleCapture(ctx, baseline.client, baseline.path)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if !strictPrivateEventsTransitionScheduleEqual(verified.messages, baseline.messages) {
			t.Errorf("%s did not restore the scheduling baseline on %s", label, baseline.path)
			if first == nil {
				first = fmt.Errorf("%s scheduling baseline differs on %s", label, baseline.path)
			}
		}
	}
	return first
}

func strictPrivateEventsTransitionScheduleSetup(ctx context.Context, t *harness.T, attendee string) (*strictPrivateEventsTransitionSchedule, error) {
	secondInbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return nil, err
	}
	if attendee == "" || secondInbox == "" {
		return nil, sharingUnsupported("second-user calendar address or scheduling Inbox is unavailable")
	}
	outbox, err := strictSharingResolvePath(t.Client, "/", t.Feats.ScheduleOutboxURL)
	if err != nil {
		return nil, err
	}
	inbox, err := strictSharingResolvePath(t.Client, "/", t.Feats.ScheduleInboxURL)
	if err != nil {
		return nil, err
	}
	secondInbox, err = strictSharingResolvePath(t.Client2, "/", secondInbox)
	if err != nil {
		return nil, err
	}
	schedule := &strictPrivateEventsTransitionSchedule{uid: t.Fixtures.Path("transition-scheduling") + "@caldavtest.local"}
	for _, target := range []struct {
		path string
		cl   *client.Client
	}{{outbox, t.Client}, {inbox, t.Client}, {secondInbox, t.Client2}} {
		captured, err := strictPrivateEventsTransitionScheduleCapture(ctx, target.cl, target.path)
		if err != nil {
			var unavailable *strictPrivateEventsPublicUnavailable
			if errors.As(err, &unavailable) {
				return nil, fmt.Errorf("19j.7 scheduling baseline %s: %v: %w", target.path, err, fixtures.ErrUnsupported)
			}
			t.Errorf("19j.7 scheduling baseline %s: %v", target.path, err)
			return nil, fmt.Errorf("19j.7 scheduling baseline %s: %w", target.path, err)
		}
		schedule.collections = append(schedule.collections, captured)
	}
	schedule.collections[0].path = outbox
	return schedule, nil
}

func strictPrivateEventsTransitionSchedulingBody(schedule *strictPrivateEventsTransitionSchedule, organizer, attendee string) ([]byte, error) {
	body := strings.ReplaceAll(string(itipRequest(schedule.uid)), "{SELF}", organizer)
	body = strings.ReplaceAll(body, "{OTHER}", attendee)
	body = strings.Replace(body, "VERSION:2.0\r\n", "VERSION:2.0\r\nX-CALENDARSERVER-ACCESS:PRIVATE\r\n", 1)
	occurrences, err := strictPrivateEventsAccessOccurrences([]byte(body))
	if err != nil {
		return nil, err
	}
	if len(occurrences) != 1 || occurrences[0].path != "VCALENDAR" || occurrences[0].value != "PRIVATE" {
		return nil, fmt.Errorf("constructed scheduling body has the wrong access property shape")
	}
	return []byte(body), nil
}

func strictPrivateEventsTransitionSchedulingPost(ctx context.Context, t *harness.T, schedule *strictPrivateEventsTransitionSchedule, attendee string) error {
	body, err := strictPrivateEventsTransitionSchedulingBody(schedule, t.Feats.CalendarUserAddresses[0], attendee)
	if err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(schedule.collections[0].path, "/"), body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19j.7 OUTBOX POST with X-CALENDARSERVER-ACCESS", response)
	valid := strictNon2xx(t, "19j.7 OUTBOX POST with X-CALENDARSERVER-ACCESS", response)
	if strictExpectPrecondition(t, "19j.7 OUTBOX POST with X-CALENDARSERVER-ACCESS", response.Body, calendarserverNS, "no-access-restrictions") == nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("19j.7 scheduling POST rejection differs")
	}
	return nil
}

func strictPrivateEventsTransitionRun(ctx context.Context, t *harness.T) error {
	t.Notef("19j.7 §4.2.7 ends with ‘response to the PUT request’ despite its POST context; the POST requirement is enforced and the contradiction is recorded")
	source, err := strictPrivateEventsNonPublicSetupLabel(ctx, t, "19j.7 source", "strict-private-events-transition-source")
	if err != nil {
		return err
	}
	destination, err := strictPrivateEventsNonPublicSetupLabel(ctx, t, "19j.7 destination", "strict-private-events-transition-destination")
	if err != nil {
		return err
	}
	fixture := &strictPrivateEventsTransitionFixture{secondPrincipal: destination.secondPrincipal, absent: map[string]bool{}}
	fixture.source, err = strictPrivateEventsTransitionOwner(ctx, t, source, "19j.7 source")
	if err != nil {
		return err
	}
	fixture.destination, err = strictPrivateEventsTransitionOwner(ctx, t, destination, "19j.7 destination")
	if err != nil {
		return err
	}
	attendee, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	fixture.schedule, err = strictPrivateEventsTransitionScheduleSetup(ctx, t, attendee)
	if err != nil {
		return err
	}
	defer func() {
		if fixture.schedule.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateEventsTransitionScheduleCleanup(cleanupCtx, t, fixture.schedule, "19j.7 deferred scheduling cleanup"); err != nil {
			t.Errorf("19j.7 deferred scheduling cleanup: %v", err)
		}
	}()
	object, err := strictPrivateEventsTransitionNewObject(ctx, t, fixture, fixture.destination, "transition", t.Fixtures.Path("transition-access")+"@caldavtest.local", "PUBLIC")
	if err != nil {
		return err
	}
	if err := strictPrivateEventsTransitionCheckObject(ctx, t, object, "19j.7 initial PUBLIC"); err != nil {
		return err
	}
	if err := strictPrivateEventsTransitionVerifyCollections(ctx, t, fixture, "19j.7 initial PUBLIC"); err != nil {
		return err
	}
	for _, access := range []string{"PRIVATE", "CONFIDENTIAL", "RESTRICTED", "PUBLIC"} {
		object.body, err = strictPrivateEventsAccessValueDocument(object.body, object.uid, access)
		if err != nil {
			return err
		}
		object.access = access
		label := "19j.7 transition to " + access
		if err := strictPrivateEventsTransitionStore(ctx, t, object, label); err != nil {
			return err
		}
		if err := strictPrivateEventsTransitionCheckObject(ctx, t, object, label); err != nil {
			return err
		}
		if err := strictPrivateEventsTransitionVerifyCollection(ctx, t, fixture.destination, label); err != nil {
			return err
		}
	}
	for _, spec := range []strictPrivateEventsTransitionTransfer{
		{method: "COPY", name: "private-over-public", sourceAccess: "PRIVATE", destinationAccess: "PUBLIC"},
		{method: "COPY", name: "public-over-private", sourceAccess: "PUBLIC", destinationAccess: "PRIVATE"},
		{method: "MOVE", name: "confidential-over-public", sourceAccess: "CONFIDENTIAL", destinationAccess: "PUBLIC"},
		{method: "MOVE", name: "public-over-restricted", sourceAccess: "PUBLIC", destinationAccess: "RESTRICTED"},
	} {
		if err := strictPrivateEventsTransitionRunTransfer(ctx, t, fixture, spec); err != nil {
			return err
		}
	}
	setOwner := dav.PropPatchSetBody(`<D:owner xmlns:D="DAV:"><D:href>` + xmlEsc(fixture.secondPrincipal) + `</D:href></D:owner>`)
	if err := strictPrivateEventsTransitionOwnerAttempt(ctx, t, fixture, setOwner, "19j.7 unauthorized DAV:owner set"); err != nil {
		return err
	}
	removeOwner := dav.PropPatchRemoveBody(`<D:owner xmlns:D="DAV:"/>`)
	if err := strictPrivateEventsTransitionOwnerAttempt(ctx, t, fixture, removeOwner, "19j.7 unauthorized DAV:owner remove"); err != nil {
		return err
	}
	postErr := strictPrivateEventsTransitionSchedulingPost(ctx, t, fixture.schedule, attendee)
	verifyErr := strictPrivateEventsTransitionScheduleVerify(ctx, t, fixture.schedule, "19j.7 after scheduling POST")
	cleanupErr := strictPrivateEventsTransitionScheduleCleanup(ctx, t, fixture.schedule, "19j.7 scheduling cleanup")
	fixture.schedule.cleaned = true
	if postErr != nil {
		return postErr
	}
	if verifyErr != nil {
		return verifyErr
	}
	if cleanupErr != nil {
		return cleanupErr
	}
	for _, stored := range fixture.objects {
		if fixture.absent[stored.absolute] {
			if err := strictNotificationAbsent(ctx, t.Client, stored.absolute); err != nil {
				return err
			}
			continue
		}
		if _, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, stored, "19j.7 final owner state "+stored.name); err != nil {
			return err
		}
		if err := strictPrivateEventsTransitionCheckObject(ctx, t, stored, "19j.7 final object "+stored.name); err != nil {
			return err
		}
	}
	if err := strictPrivateEventsTransitionVerifyCollections(ctx, t, fixture, "19j.7 final collections"); err != nil {
		return err
	}
	t.Notef("19j.7 completed access transitions, 4 COPY/MOVE destination overwrites, 2 DAV:owner denials, and scheduling POST rejection with preserved fixtures")
	return nil
}

func strictPrivateEventsTransitionCase() harness.Case {
	return harness.Case{
		ID: "19j.7-access-transfer-owner-scheduling", Group: "private-events", Kind: harness.Negative,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsTransitionRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, private-events token, or scheduling discovery not advertised",
		Run:        strictPrivateEventsTransitionRun,
	}
}
