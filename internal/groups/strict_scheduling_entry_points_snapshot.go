package groups

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictEntryPointEndpoint struct {
	client *client.Client
	homes  []string
	inbox  string
	outbox string
	track  func(string)
}

type strictEntryPointEndpoints struct {
	first  *strictEntryPointEndpoint
	second *strictEntryPointEndpoint
}

type strictEntryPointEndpointSnapshot struct {
	calendars       map[string][]byte
	inbox           map[string][]byte
	outbox          map[string][]byte
	calendarMembers map[string]string
	inboxMembers    map[string]string
	outboxMembers   map[string]string
	defaultCalendar string
}

type strictEntryPointState struct {
	first  strictEntryPointEndpointSnapshot
	second strictEntryPointEndpointSnapshot
}

type strictEntryPointEndpointDiff struct {
	calendar       strictForceSendChanges
	inbox          strictForceSendChanges
	outbox         strictForceSendChanges
	membersChanged bool
	defaultChanged bool
}

type strictEntryPointStateDiff struct {
	first  strictEntryPointEndpointDiff
	second strictEntryPointEndpointDiff
}

func strictEntryPointResolveHref(cl *client.Client, base *url.URL, raw string) (string, error) {
	if base == nil {
		return "", fmt.Errorf("scheduling href %q has no base URL", strictParentSafeHref(raw))
	}
	reference, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid scheduling href %q: %v", strictParentSafeHref(raw), err)
	}
	resolved := base.ResolveReference(reference)
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.Host == "" || resolved.User != nil || resolved.RawQuery != "" || resolved.Fragment != "" || resolved.ForceQuery {
		return "", fmt.Errorf("unsafe scheduling href %q", strictParentSafeHref(raw))
	}
	if !strictParentSameOrigin(resolved, root) {
		return "", fmt.Errorf("cross-origin scheduling href %q was not dereferenced: %w", strictParentSafeHref(raw), fixtures.ErrUnsupported)
	}
	if resolved.Path == "" {
		return "", fmt.Errorf("empty scheduling href %q", strictParentSafeHref(raw))
	}
	return strictDefaultCalendarRequestPath(resolved.EscapedPath()), nil
}

func strictEntryPointFeatureHref(cl *client.Client, raw string) (string, error) {
	base, err := url.Parse(cl.Base())
	if err != nil {
		return "", err
	}
	return strictEntryPointResolveHref(cl, base, raw)
}

func strictEntryPointResponseHref(cl *client.Client, resp *client.Response, node *strictXMLNode) (string, error) {
	if node == nil {
		return "", fmt.Errorf("scheduling response has no DAV:href")
	}
	return strictEntryPointResolveHref(cl, resp.URL, strictXMLText(node))
}

func strictEntryPointPropfind(ctx context.Context, cl *client.Client, path, depth string, properties ...string) (*client.Response, *strictXMLNode, error) {
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(path),
		Body: dav.PropfindBody(false, properties...), Headers: map[string]string{"Depth": depth},
	})
	if err != nil {
		return nil, nil, err
	}
	if resp.Status != 207 {
		return nil, nil, fmt.Errorf("PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("PROPFIND %s returned malformed XML: %v", path, err)
	}
	return resp, root, nil
}

func strictEntryPointSingleResponse(root *strictXMLNode, path string) (*strictXMLNode, error) {
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return nil, fmt.Errorf("PROPFIND %s returned %d responses, want one", path, len(responses))
	}
	return responses[0], nil
}

func strictEntryPointPropertyHref(cl *client.Client, resp *client.Response, response *strictXMLNode, space, local string, required bool) (string, error) {
	property := strictXMLProperty(response, space, local, 200)
	if property == nil {
		if !required && strictXMLProperty(response, space, local, 404) != nil {
			return "", nil
		}
		return "", fmt.Errorf("PROPFIND response missing {%s}%s", space, local)
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) == 0 && !required {
		return "", nil
	}
	if len(hrefs) != 1 {
		return "", fmt.Errorf("{%s}%s has %d hrefs, want one", space, local, len(hrefs))
	}
	return strictEntryPointResponseHref(cl, resp, hrefs[0])
}

func strictEntryPointDiscoverSecond(ctx context.Context, t *harness.T) (*strictEntryPointEndpoint, string, error) {
	resp, root, err := strictEntryPointPropfind(ctx, t.Client2, "/", "0", "<D:current-user-principal/>")
	if err != nil {
		return nil, "", err
	}
	response, err := strictEntryPointSingleResponse(root, "/")
	if err != nil {
		return nil, "", err
	}
	principal, err := strictEntryPointPropertyHref(t.Client2, resp, response, davNamespace, "current-user-principal", true)
	if err != nil {
		return nil, "", err
	}
	endpoint := &strictEntryPointEndpoint{client: t.Client2}
	discover := func(local string, required bool) (string, error) {
		resp, root, err := strictEntryPointPropfind(ctx, t.Client2, principal, "0", `<C:`+local+` xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
		if err != nil {
			return "", err
		}
		response, err := strictEntryPointSingleResponse(root, principal)
		if err != nil {
			return "", err
		}
		if local == "calendar-user-address-set" || local == "calendar-home-set" {
			property := strictXMLProperty(response, caldavNamespace, local, 200)
			if property == nil {
				return "", fmt.Errorf("second-user principal missing %s", local)
			}
			hrefs := strictXMLChildren(property, davNamespace, "href")
			if len(hrefs) == 0 {
				return "", nil
			}
			if local == "calendar-user-address-set" {
				return strings.TrimSpace(strictXMLText(hrefs[0])), nil
			}
			paths := make([]string, 0, len(hrefs))
			for _, href := range hrefs {
				path, err := strictEntryPointResponseHref(t.Client2, resp, href)
				if err != nil {
					return "", err
				}
				paths = append(paths, path)
			}
			endpoint.homes = paths
			return paths[0], nil
		}
		return strictEntryPointPropertyHref(t.Client2, resp, response, caldavNamespace, local, required)
	}
	organizer, err := discover("calendar-user-address-set", true)
	if err != nil {
		return nil, "", err
	}
	if organizer == "" {
		return nil, "", fmt.Errorf("second-user calendar address is required: %w", fixtures.ErrUnsupported)
	}
	home, err := discover("calendar-home-set", true)
	if err != nil {
		return nil, "", err
	}
	if home == "" {
		return nil, "", fmt.Errorf("second-user calendar home is required: %w", fixtures.ErrUnsupported)
	}
	endpoint.inbox, err = discover("schedule-inbox-URL", true)
	if err != nil {
		return nil, "", err
	}
	if endpoint.inbox == "" {
		return nil, "", fmt.Errorf("second-user scheduling inbox is required: %w", fixtures.ErrUnsupported)
	}
	return endpoint, organizer, nil
}

func strictEntryPointDiscover(ctx context.Context, t *harness.T) (*strictEntryPointEndpoints, string, string, error) {
	if t.Client2 == nil || len(t.Feats.CalendarUserAddresses) == 0 {
		return nil, "", "", fmt.Errorf("two scheduling users are required: %w", fixtures.ErrUnsupported)
	}
	first := &strictEntryPointEndpoint{client: t.Client}
	homes := append([]string{}, t.Feats.CalendarHomeSet...)
	if len(homes) == 0 && t.Feats.CalendarHome != "" {
		homes = append(homes, t.Feats.CalendarHome)
	}
	for _, home := range homes {
		path, err := strictEntryPointFeatureHref(t.Client, home)
		if err != nil {
			return nil, "", "", err
		}
		first.homes = append(first.homes, path)
	}
	if len(first.homes) == 0 {
		return nil, "", "", fmt.Errorf("first-user calendar home is required: %w", fixtures.ErrUnsupported)
	}
	var err error
	first.inbox, err = strictEntryPointFeatureHref(t.Client, t.Feats.ScheduleInboxURL)
	if err != nil {
		return nil, "", "", err
	}
	first.outbox, err = strictEntryPointFeatureHref(t.Client, t.Feats.ScheduleOutboxURL)
	if err != nil {
		return nil, "", "", err
	}
	second, organizer, err := strictEntryPointDiscoverSecond(ctx, t)
	if err != nil {
		return nil, "", "", err
	}
	return &strictEntryPointEndpoints{first: first, second: second}, organizer, t.Feats.CalendarUserAddresses[0], nil
}

func strictEntryPointKind(response *strictXMLNode) string {
	resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
	if resourcetype == nil || strictXMLFirst(resourcetype, davNamespace, "collection") == nil {
		return "object"
	}
	if strictXMLFirst(resourcetype, caldavNamespace, "calendar") != nil {
		return "calendar"
	}
	return "collection"
}

func strictEntryPointImmediate(parent, candidate string) bool {
	prefix := strings.TrimSuffix(parent, "/") + "/"
	remainder := strings.TrimPrefix(candidate, prefix)
	return candidate != parent && strings.HasPrefix(candidate, prefix) && remainder != "" && !strings.Contains(remainder, "/")
}

func strictEntryPointReadCollection(ctx context.Context, cl *client.Client, path string, readObjects bool) (string, map[string]string, map[string][]byte, error) {
	resp, root, err := strictEntryPointPropfind(ctx, cl, path, "1", "<D:resourcetype/>")
	if err != nil {
		return "", nil, nil, err
	}
	self := strictDefaultCalendarHref(path)
	selfKind := ""
	members := map[string]string{}
	objects := map[string][]byte{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLFirst(response, davNamespace, "href")
		memberPath, err := strictEntryPointResponseHref(cl, resp, href)
		if err != nil {
			return "", nil, nil, err
		}
		canonical := strictDefaultCalendarHref(memberPath)
		kind := strictEntryPointKind(response)
		if canonical == self {
			selfKind = kind
			continue
		}
		if !strictEntryPointImmediate(self, canonical) {
			return "", nil, nil, fmt.Errorf("PROPFIND %s returned out-of-scope member %s", path, strictParentSafeHref(canonical))
		}
		members[canonical] = kind
		if !readObjects || kind != "object" {
			continue
		}
		stored, err := cl.Do(ctx, client.Request{Method: "GET", Path: memberPath})
		if err != nil {
			return "", nil, nil, err
		}
		if stored.Status != 200 {
			return "", nil, nil, fmt.Errorf("GET %s returned HTTP %d", memberPath, stored.Status)
		}
		objects[canonical] = stored.Body
	}
	if selfKind == "" {
		return "", nil, nil, fmt.Errorf("PROPFIND %s omitted the requested collection", path)
	}
	return selfKind, members, objects, nil
}

func strictEntryPointDefaultCalendar(ctx context.Context, cl *client.Client, inbox string) (string, error) {
	resp, root, err := strictEntryPointPropfind(ctx, cl, inbox, "0", `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return "", err
	}
	response, err := strictEntryPointSingleResponse(root, inbox)
	if err != nil {
		return "", err
	}
	path, err := strictEntryPointPropertyHref(cl, resp, response, caldavNamespace, "schedule-default-calendar-URL", false)
	if err != nil || path == "" {
		return "", err
	}
	return strictDefaultCalendarHref(path), nil
}

func strictEntryPointMergeMembers(destination, source map[string]string) {
	for href, kind := range source {
		destination[href] = kind
	}
}

func strictEntryPointSnapshotEndpoint(ctx context.Context, endpoint *strictEntryPointEndpoint) (strictEntryPointEndpointSnapshot, error) {
	state := strictEntryPointEndpointSnapshot{
		calendars: map[string][]byte{}, inbox: map[string][]byte{}, outbox: map[string][]byte{},
		calendarMembers: map[string]string{}, inboxMembers: map[string]string{}, outboxMembers: map[string]string{},
	}
	var err error
	state.defaultCalendar, err = strictEntryPointDefaultCalendar(ctx, endpoint.client, endpoint.inbox)
	if err != nil {
		return state, err
	}
	collections := map[string]bool{}
	for _, home := range endpoint.homes {
		_, members, _, err := strictEntryPointReadCollection(ctx, endpoint.client, home, false)
		if err != nil {
			return state, err
		}
		strictEntryPointMergeMembers(state.calendarMembers, members)
		for href, kind := range members {
			if kind == "calendar" {
				collections[href] = true
			}
		}
	}
	if state.defaultCalendar != "" {
		collections[state.defaultCalendar] = true
	}
	for collection := range collections {
		kind, members, objects, err := strictEntryPointReadCollection(ctx, endpoint.client, collection, true)
		if err != nil {
			return state, err
		}
		if kind != "calendar" {
			return state, fmt.Errorf("calendar collection %s has type %s", collection, kind)
		}
		strictEntryPointMergeMembers(state.calendarMembers, members)
		for href, body := range objects {
			state.calendars[href] = body
		}
	}
	_, members, objects, err := strictEntryPointReadCollection(ctx, endpoint.client, endpoint.inbox, true)
	if err != nil {
		return state, err
	}
	strictEntryPointMergeMembers(state.inboxMembers, members)
	for href, body := range objects {
		state.inbox[href] = body
	}
	if endpoint.outbox != "" {
		_, members, objects, err := strictEntryPointReadCollection(ctx, endpoint.client, endpoint.outbox, true)
		if err != nil {
			return state, err
		}
		strictEntryPointMergeMembers(state.outboxMembers, members)
		for href, body := range objects {
			state.outbox[href] = body
		}
	}
	return state, nil
}

func strictEntryPointSnapshot(ctx context.Context, endpoints *strictEntryPointEndpoints) (strictEntryPointState, error) {
	first, err := strictEntryPointSnapshotEndpoint(ctx, endpoints.first)
	if err != nil {
		return strictEntryPointState{}, err
	}
	second, err := strictEntryPointSnapshotEndpoint(ctx, endpoints.second)
	if err != nil {
		return strictEntryPointState{}, err
	}
	return strictEntryPointState{first: first, second: second}, nil
}

func strictEntryPointObjectDiff(t *harness.T, endpoint *strictEntryPointEndpoint, before, after map[string][]byte) strictForceSendChanges {
	var changes strictForceSendChanges
	for href, afterBody := range after {
		beforeBody, exists := before[href]
		if !exists {
			if endpoint.track != nil {
				endpoint.track(href)
			}
			changes.added = append(changes.added, href)
			continue
		}
		if !ical.EqualUnordered(beforeBody, afterBody) {
			changes.changed = append(changes.changed, href)
		}
	}
	for href := range before {
		if _, exists := after[href]; !exists {
			changes.removed = append(changes.removed, href)
		}
	}
	sort.Strings(changes.added)
	sort.Strings(changes.changed)
	sort.Strings(changes.removed)
	return changes
}

func strictEntryPointMembersDiff(endpoint *strictEntryPointEndpoint, before, after map[string]string) bool {
	filter := func(members map[string]string) map[string]string {
		filtered := map[string]string{}
		for href, kind := range members {
			if kind != "object" {
				filtered[href] = kind
			}
		}
		return filtered
	}
	beforeCollections := filter(before)
	afterCollections := filter(after)
	changed := !reflect.DeepEqual(beforeCollections, afterCollections)
	if !changed {
		return false
	}
	keys := map[string]bool{}
	for href := range beforeCollections {
		keys[href] = true
	}
	for href := range afterCollections {
		keys[href] = true
	}
	ordered := make([]string, 0, len(keys))
	for href := range keys {
		ordered = append(ordered, href)
	}
	sort.Strings(ordered)
	for _, href := range ordered {
		if _, exists := beforeCollections[href]; !exists {
			if endpoint.track != nil {
				endpoint.track(href)
			}
		}
	}
	return true
}

func strictEntryPointDiffEndpoint(t *harness.T, endpoint *strictEntryPointEndpoint, before, after strictEntryPointEndpointSnapshot) strictEntryPointEndpointDiff {
	return strictEntryPointEndpointDiff{
		calendar:       strictEntryPointObjectDiff(t, endpoint, before.calendars, after.calendars),
		inbox:          strictEntryPointObjectDiff(t, endpoint, before.inbox, after.inbox),
		outbox:         strictEntryPointObjectDiff(t, endpoint, before.outbox, after.outbox),
		membersChanged: strictEntryPointMembersDiff(endpoint, before.calendarMembers, after.calendarMembers) || strictEntryPointMembersDiff(endpoint, before.inboxMembers, after.inboxMembers) || strictEntryPointMembersDiff(endpoint, before.outboxMembers, after.outboxMembers),
		defaultChanged: before.defaultCalendar != after.defaultCalendar,
	}
}

func strictEntryPointDiff(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, before, after strictEntryPointState) strictEntryPointStateDiff {
	return strictEntryPointStateDiff{
		first:  strictEntryPointDiffEndpoint(t, endpoints.first, before.first, after.first),
		second: strictEntryPointDiffEndpoint(t, endpoints.second, before.second, after.second),
	}
}

func strictEntryPointEndpointClean(diff strictEntryPointEndpointDiff) bool {
	return len(diff.calendar.added) == 0 && len(diff.calendar.changed) == 0 && len(diff.calendar.removed) == 0 &&
		len(diff.inbox.added) == 0 && len(diff.inbox.changed) == 0 && len(diff.inbox.removed) == 0 &&
		len(diff.outbox.added) == 0 && len(diff.outbox.changed) == 0 && len(diff.outbox.removed) == 0 &&
		!diff.membersChanged && !diff.defaultChanged
}

func strictEntryPointClean(diff strictEntryPointStateDiff) bool {
	return strictEntryPointEndpointClean(diff.first) && strictEntryPointEndpointClean(diff.second)
}

func strictEntryPointExpectEndpointUnchanged(t *harness.T, label string, diff strictEntryPointEndpointDiff) bool {
	valid := true
	for _, check := range []struct {
		label   string
		changes strictForceSendChanges
	}{{"calendar", diff.calendar}, {"inbox", diff.inbox}, {"outbox", diff.outbox}} {
		if !strictImplicitFailureNoChanges(t, label+" "+check.label, check.changes) {
			valid = false
		}
	}
	if diff.membersChanged {
		t.Errorf("%s: collection membership changed", label)
		valid = false
	}
	if diff.defaultChanged {
		t.Errorf("%s: default calendar changed", label)
		valid = false
	}
	return valid
}

func strictEntryPointExpectUnchanged(t *harness.T, label string, diff strictEntryPointStateDiff) bool {
	first := strictEntryPointExpectEndpointUnchanged(t, label+" first user", diff.first)
	second := strictEntryPointExpectEndpointUnchanged(t, label+" second user", diff.second)
	return first && second
}

func strictEntryPointExpectMembership(t *harness.T, label string, diff strictEntryPointStateDiff) bool {
	valid := true
	for _, check := range []struct {
		label string
		diff  strictEntryPointEndpointDiff
	}{{"first user", diff.first}, {"second user", diff.second}} {
		if check.diff.membersChanged {
			t.Errorf("%s %s: collection membership changed", label, check.label)
			valid = false
		}
		if check.diff.defaultChanged {
			t.Errorf("%s %s: default calendar changed", label, check.label)
			valid = false
		}
	}
	return valid
}

func strictEntryPointEffectHref(t *harness.T, label string, changes strictForceSendChanges, effect strictSchedulingMatrixEffect) (string, bool) {
	valid := true
	switch effect {
	case strictSchedulingMatrixNoEffect:
		valid = strictImplicitFailureNoChanges(t, label, changes)
	case strictSchedulingMatrixAdded:
		valid = len(changes.added) == 1 && len(changes.changed) == 0 && len(changes.removed) == 0
	case strictSchedulingMatrixChanged:
		valid = len(changes.added) == 0 && len(changes.changed) == 1 && len(changes.removed) == 0
	case strictSchedulingMatrixRemoved:
		valid = len(changes.added) == 0 && len(changes.changed) == 0 && len(changes.removed) == 1
	}
	if !valid {
		t.Errorf("%s: changes = added %q changed %q removed %q, want effect %d", label, changes.added, changes.changed, changes.removed, effect)
		return "", false
	}
	if effect == strictSchedulingMatrixNoEffect {
		return "", true
	}
	if effect == strictSchedulingMatrixAdded {
		return changes.added[0], true
	}
	if effect == strictSchedulingMatrixChanged {
		return changes.changed[0], true
	}
	return changes.removed[0], true
}

func strictEntryPointAdditionHref(t *harness.T, label string, changes strictForceSendChanges, want int) (string, bool) {
	if len(changes.added) != want || len(changes.changed) != 0 || len(changes.removed) != 0 {
		t.Errorf("%s: changes = added %q changed %q removed %q, want %d additions", label, changes.added, changes.changed, changes.removed, want)
		return "", false
	}
	if want == 0 {
		return "", true
	}
	return changes.added[0], true
}

func strictEntryPointCaptureAround(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, operation func() (*client.Response, error)) (*client.Response, strictEntryPointState, strictEntryPointStateDiff, error) {
	before, err := strictEntryPointSnapshot(ctx, endpoints)
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	resp, err := operation()
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	after, err := strictEntryPointSnapshot(ctx, endpoints)
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	return resp, after, strictEntryPointDiff(ctx, t, endpoints, before, after), nil
}

func strictEntryPointRequired(f *discovery.Features) bool {
	return strictSchedulingMatrixRequired(f)
}
