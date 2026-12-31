package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictSharingMountProperties struct {
	href         string
	path         string
	resourcetype *strictXMLNode
	sharedURL    *strictXMLNode
	owner        *strictXMLNode
	invite       *strictXMLNode
	modes        *strictXMLNode
}

func strictSharingPropfindRoot(ctx context.Context, cl *client.Client, path string, body []byte, depth string) (*strictXMLNode, error) {
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", path, body, depth)
	if err != nil {
		return nil, err
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", path, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("PROPFIND %s root = {%s}%s", path, root.Name.Space, root.Name.Local)
	}
	return root, nil
}

func strictSharingCheckResourceType(t *harness.T, label string, node *strictXMLNode, owner, shared bool) error {
	if node == nil {
		t.Errorf("%s is missing DAV:resourcetype", label)
		return fmt.Errorf("%s is missing DAV:resourcetype", label)
	}
	valid := true
	for _, required := range []struct {
		space string
		local string
	}{{davNamespace, "collection"}, {caldavNamespace, "calendar"}} {
		if values := strictXMLChildren(node, required.space, required.local); len(values) != 1 {
			t.Errorf("%s has %d {%s}%s values, want one", label, len(values), required.space, required.local)
			valid = false
		}
	}
	for _, marker := range []struct {
		local string
		want  bool
	}{{"shared-owner", owner}, {"shared", shared}} {
		values := strictXMLChildren(node, calendarserverNS, marker.local)
		wantCount := 0
		if marker.want {
			wantCount = 1
		}
		if len(values) != wantCount {
			t.Errorf("%s has %d CS:%s markers, want %d", label, len(values), marker.local, wantCount)
			valid = false
		}
		for _, value := range values {
			if len(value.Children) != 0 || strings.TrimSpace(value.Text) != "" {
				t.Errorf("%s CS:%s is not empty", label, marker.local)
				valid = false
			}
		}
	}
	if owner && shared {
		t.Errorf("%s has mutually exclusive owner/shared markers", label)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s has an invalid resourcetype", label)
	}
	return nil
}

func strictSharingAllowedModes(node *strictXMLNode) (bool, bool, error) {
	if node == nil {
		return false, false, fmt.Errorf("allowed-sharing-modes is absent")
	}
	if strings.TrimSpace(node.Text) != "" {
		return false, false, fmt.Errorf("allowed-sharing-modes contains text")
	}
	shared, published := false, false
	publishedSeen := false
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
			return false, false, fmt.Errorf("allowed-sharing-modes contains an invalid child")
		}
		switch child.Name.Local {
		case "can-be-shared":
			if shared || publishedSeen {
				return false, false, fmt.Errorf("allowed-sharing-modes has duplicate or out-of-order can-be-shared")
			}
			shared = true
		case "can-be-published":
			if published {
				return false, false, fmt.Errorf("allowed-sharing-modes has duplicate can-be-published")
			}
			published = true
			publishedSeen = true
		default:
			return false, false, fmt.Errorf("allowed-sharing-modes contains unknown %s", child.Name.Local)
		}
	}
	return shared, published, nil
}

func strictSharingOwnerPropertyRoot(ctx context.Context, t *harness.T, calendar string) (*strictXMLNode, *strictXMLNode, error) {
	path, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return nil, nil, err
	}
	body := dav.PropfindBody(false, "<D:resourcetype/>", `<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`)
	root, err := strictSharingPropfindRoot(ctx, t.Client, path, body, "0")
	if err != nil {
		return nil, nil, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return nil, nil, fmt.Errorf("owner PROPFIND omitted %s", path)
	}
	return root, response, nil
}

func strictSharingOwnerAddresses(ctx context.Context, t *harness.T) ([]string, error) {
	if len(t.Feats.CalendarUserAddresses) != 0 {
		return t.Feats.CalendarUserAddresses, nil
	}
	principal, err := strictSharingResolvePath(t.Client, "/", ownPrincipal(t))
	if err != nil {
		return nil, err
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client, principal, dav.PropfindBody(false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), "0")
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, principal)
	if response == nil {
		return nil, fmt.Errorf("owner address PROPFIND omitted the principal")
	}
	property := strictXMLProperty(response, caldavNamespace, "calendar-user-address-set", 200)
	if property == nil {
		return nil, nil
	}
	var addresses []string
	for _, href := range strictXMLChildren(property, davNamespace, "href") {
		if value := strings.TrimSpace(strictXMLText(href)); value != "" {
			addresses = append(addresses, value)
		}
	}
	return addresses, nil
}

func strictSharingClientOriginsEqual(t *harness.T) bool {
	first, firstErr := url.Parse(t.Client.Root())
	second, secondErr := url.Parse(t.Client2.Root())
	return firstErr == nil && secondErr == nil && strictAvailabilityOrigin(first) == strictAvailabilityOrigin(second)
}

func strictSharingHomeBaseline(ctx context.Context, t *harness.T, home string) (map[string]bool, error) {
	homePath, err := strictSharingResolvePath(t.Client2, "/", home)
	if err != nil {
		return nil, err
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client2, homePath, dav.PropfindBody(false, "<D:resourcetype/>"), "1")
	if err != nil {
		return nil, err
	}
	baseline := map[string]bool{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("sharee home baseline returned an empty href")
		}
		candidate, err := strictSharingResolvePath(t.Client2, homePath, href)
		if err != nil {
			return nil, err
		}
		if strictHrefPath(candidate) != strictHrefPath(homePath) {
			baseline[candidate] = true
		}
	}
	return baseline, nil
}

func strictSharingDiscoverMount(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, baseline map[string]bool) (*strictSharingMountProperties, error) {
	home, err := strictSharingResolvePath(t.Client2, "/", flow.env.home)
	if err != nil {
		return nil, err
	}
	body := dav.PropfindBody(false,
		"<D:resourcetype/>",
		`<CS:shared-url xmlns:CS="`+csNS+`"/>`,
		"<D:owner/>",
		`<CS:invite xmlns:CS="`+csNS+`"/>`,
		`<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`,
	)
	root, err := strictSharingPropfindRoot(ctx, t.Client2, home, body, "1")
	if err != nil {
		return nil, err
	}
	ownerCalendar, err := strictSharingResolvePath(t.Client, "/", "/"+flow.calendar)
	if err != nil {
		return nil, err
	}
	var matches, weakMatches []strictSharingMountProperties
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("sharee home returned an empty href")
		}
		candidatePath, err := strictSharingResolvePath(t.Client2, home, href)
		if err != nil {
			return nil, err
		}
		if strictHrefPath(candidatePath) == strictHrefPath(home) {
			continue
		}
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		sharedURL := strictXMLProperty(response, calendarserverNS, "shared-url", 200)
		sharedMarker := strictXMLFirst(resourcetype, calendarserverNS, "shared") != nil
		urlMatch := false
		rawURL := ""
		if hrefs := strictXMLChildren(sharedURL, davNamespace, "href"); len(hrefs) == 1 {
			rawURL = strings.TrimSpace(strictXMLText(hrefs[0]))
			resolved, resolveErr := strictSharingResolvePath(t.Client2, candidatePath, rawURL)
			if resolveErr == nil && strictSharingClientOriginsEqual(t) && strictHrefPath(resolved) == strictHrefPath(ownerCalendar) {
				urlMatch = true
			}
		}
		strong := urlMatch || strings.Contains(rawURL, flow.token)
		weak := sharedMarker && !baseline[candidatePath]
		if !strong && !weak {
			continue
		}
		absolute, ok := sharingMountHref(t, "19h.4 sharee mount", flow.env.home, href)
		if !ok {
			return nil, fmt.Errorf("19h.4 sharee mount href is invalid")
		}
		candidate := strictSharingMountProperties{
			href: absolute, path: candidatePath, resourcetype: resourcetype, sharedURL: sharedURL,
			owner:  strictXMLProperty(response, davNamespace, "owner", 200),
			invite: strictXMLProperty(response, calendarserverNS, "invite", 200),
			modes:  strictXMLProperty(response, calendarserverNS, "allowed-sharing-modes", 200),
		}
		if strong {
			matches = append(matches, candidate)
		} else {
			weakMatches = append(weakMatches, candidate)
		}
	}
	if len(matches) == 0 {
		matches = weakMatches
	}
	if len(matches) != 1 {
		t.Errorf("19h.4 found %d mounts for %s, want one", len(matches), flow.calendar)
		return nil, fmt.Errorf("19h.4 found %d mounts", len(matches))
	}
	return &matches[0], nil
}

func strictSharingSingleHref(node *strictXMLNode) (string, error) {
	if node == nil {
		return "", fmt.Errorf("property is absent")
	}
	hrefs := strictXMLChildren(node, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return "", fmt.Errorf("property has %d hrefs, want one nonempty href", len(hrefs))
	}
	return strings.TrimSpace(strictXMLText(hrefs[0])), nil
}

func strictSharingValidateMount(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, mount *strictSharingMountProperties, addresses []string) error {
	if err := strictSharingCheckResourceType(t, "19h.4 sharee mount", mount.resourcetype, false, true); err != nil {
		return err
	}
	ownerCalendar, err := strictSharingResolvePath(t.Client, "/", "/"+flow.calendar)
	if err != nil {
		return err
	}
	sharedURL, err := strictSharingSingleHref(mount.sharedURL)
	if err != nil {
		t.Errorf("19h.4 shared-url: %v", err)
		return err
	}
	resolvedURL, err := strictSharingResolvePath(t.Client2, mount.path, sharedURL)
	if err != nil {
		t.Errorf("19h.4 shared-url: %v", err)
		return err
	}
	if !strictSharingClientOriginsEqual(t) || strictHrefPath(resolvedURL) != strictHrefPath(ownerCalendar) {
		t.Errorf("19h.4 shared-url = %q, want owner calendar %q", resolvedURL, ownerCalendar)
		return fmt.Errorf("19h.4 shared-url differs")
	}
	ownerHref, err := strictSharingSingleHref(mount.owner)
	if err != nil {
		t.Errorf("19h.4 DAV:owner: %v", err)
		return err
	}
	ownerPath, err := strictSharingResolvePath(t.Client2, mount.path, ownerHref)
	if err != nil {
		t.Errorf("19h.4 DAV:owner: %v", err)
		return err
	}
	principal, err := strictSharingResolvePath(t.Client, "/", ownPrincipal(t))
	if err != nil {
		return err
	}
	if !strictSharingClientOriginsEqual(t) || strictHrefPath(ownerPath) != strictHrefPath(principal) {
		t.Errorf("19h.4 DAV:owner = %q, want %q", ownerPath, principal)
		return fmt.Errorf("19h.4 DAV:owner differs")
	}
	if mount.invite == nil {
		t.Errorf("19h.4 sharee mount is missing CS:invite")
		return fmt.Errorf("19h.4 sharee mount is missing CS:invite")
	}
	organizers := strictXMLChildren(mount.invite, calendarserverNS, "organizer")
	if len(organizers) == 0 {
		t.Notef("SHOULD: sharee CS:invite omitted CS:organizer")
	} else if len(organizers) != 1 {
		t.Errorf("19h.4 sharee invite has %d organizers, want at most one", len(organizers))
		return fmt.Errorf("19h.4 sharee invite has duplicate organizers")
	} else {
		organizer, err := strictSharingSingleHref(organizers[0])
		if err != nil {
			t.Errorf("19h.4 CS:organizer: %v", err)
			return err
		}
		if len(addresses) == 0 {
			t.Notef("SHOULD: CS:organizer is present but no owner calendar-user address is available for comparison")
		} else {
			matched := false
			for _, address := range addresses {
				if organizer == strings.TrimSpace(address) {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("19h.4 CS:organizer = %q, want an owner calendar-user address", organizer)
				return fmt.Errorf("19h.4 CS:organizer differs")
			}
		}
	}
	users := map[string]bool{}
	for _, user := range strictXMLChildren(mount.invite, calendarserverNS, "user") {
		href, err := strictSharingSingleHref(user)
		if err != nil {
			t.Errorf("19h.4 sharee CS:user: %v", err)
			return err
		}
		if users[href] {
			t.Errorf("19h.4 sharee invite contains duplicate CS:user %q", href)
			return fmt.Errorf("19h.4 sharee invite contains duplicate CS:user")
		}
		users[href] = true
	}
	t.Notef("19h.4 sharee invite privacy profile returned %d CS:user values", len(users))
	if mount.modes == nil {
		t.Notef("19h.4 sharee mount does not advertise allowed-sharing-modes; resharing is not assumed")
	} else if shared, published, err := strictSharingAllowedModes(mount.modes); err != nil {
		t.Errorf("19h.4 sharee allowed-sharing-modes: %v", err)
		return err
	} else {
		t.Notef("19h.4 sharee allowed modes: can-be-shared=%v can-be-published=%v", shared, published)
	}
	return nil
}

func strictSharingPropertyMatrixRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	addresses, err := strictSharingOwnerAddresses(ctx, t)
	if err != nil {
		return err
	}
	if len(addresses) == 0 {
		t.Notef("SHOULD: owner calendar-user address is unavailable for CS:organizer comparison")
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharing-property-matrix", "VEVENT")
	if err != nil {
		return err
	}
	_, initialResponse, err := strictSharingOwnerPropertyRoot(ctx, t, calendar)
	if err != nil {
		return err
	}
	if err := strictSharingCheckResourceType(t, "19h.4 initial owner", strictXMLProperty(initialResponse, davNamespace, "resourcetype", 200), false, false); err != nil {
		return err
	}
	initialModes := strictXMLProperty(initialResponse, calendarserverNS, "allowed-sharing-modes", 200)
	shared, published, err := strictSharingAllowedModes(initialModes)
	if err != nil {
		if initialModes == nil {
			return sharingUnsupported("calendar does not advertise allowed-sharing-modes")
		}
		t.Errorf("19h.4 initial allowed-sharing-modes: %v", err)
		return err
	}
	if !shared {
		return sharingUnsupported("calendar does not advertise CS:can-be-shared")
	}
	t.Notef("19h.4 owner allowed modes: can-be-shared=%v can-be-published=%v", shared, published)
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.shareeNotifications)
	if err != nil {
		return err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, env.home)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{
		env: env, calendar: calendar, token: t.Fixtures.Path("strict-sharing-property-matrix"),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{},
		ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.4 deferred cleanup: %v", err)
		}
	}()
	cleanup := func() error {
		err := strictSharingFlowCleanup(ctx, t, flow)
		if err == nil {
			flow.cleaned = true
		}
		return err
	}
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read-write"), "19h.4 initial CS:share"); err != nil {
		return err
	}
	_, sharedResponse, err := strictSharingOwnerPropertyRoot(ctx, t, calendar)
	if err != nil {
		return err
	}
	if err := strictSharingCheckResourceType(t, "19h.4 shared owner", strictXMLProperty(sharedResponse, davNamespace, "resourcetype", 200), true, false); err != nil {
		return err
	}
	if !strictNotificationXMLEqual(initialModes, strictXMLProperty(sharedResponse, calendarserverNS, "allowed-sharing-modes", 200)) {
		t.Errorf("19h.4 sharing changed allowed-sharing-modes")
		return fmt.Errorf("19h.4 sharing changed allowed-sharing-modes")
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.4 owner invite does not list the sharee")
		return fmt.Errorf("19h.4 owner invite is missing the sharee")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("19h.4 fixture notification: %v", err)
		return err
	}
	host, err := strictSharingResolvePath(t.Client2, env.shareeNotifications, invitation.hostURL)
	if err != nil || strictHrefPath(host) != strictHrefPath("/"+calendar) {
		t.Errorf("19h.4 fixture notification hosturl differs: %q, %v", host, err)
		return fmt.Errorf("19h.4 fixture notification hosturl differs")
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingReply(ctx, t, flow, invitation.uid, "accept"); err != nil {
			return err
		}
	} else {
		t.Notef("19h.4 server uses the instant-accepted profile")
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	if flow.mount != "" {
		acceptedPath, err := strictSharingResolvePath(t.Client2, flow.env.home, flow.mount)
		if err != nil || strictHrefPath(acceptedPath) != strictHrefPath(mount.path) {
			t.Errorf("19h.4 shared-as and discovered mount differ: %q vs %q", acceptedPath, mount.path)
			return fmt.Errorf("19h.4 shared-as and discovered mount differ")
		}
	}
	flow.mount = mount.href
	if err := strictSharingValidateMount(ctx, t, flow, mount, addresses); err != nil {
		return err
	}
	if err := strictSharingPostOwner(ctx, t, calendar, strictSharingRemoveBody(env.sharee), "19h.4 CS:remove"); err != nil {
		return err
	}
	_, unsharedResponse, err := strictSharingOwnerPropertyRoot(ctx, t, calendar)
	if err != nil {
		return err
	}
	if err := strictSharingCheckResourceType(t, "19h.4 unshared owner", strictXMLProperty(unsharedResponse, davNamespace, "resourcetype", 200), false, false); err != nil {
		return err
	}
	if !strictNotificationXMLEqual(initialModes, strictXMLProperty(unsharedResponse, calendarserverNS, "allowed-sharing-modes", 200)) {
		t.Errorf("19h.4 unsharing changed allowed-sharing-modes")
		return fmt.Errorf("19h.4 unsharing changed allowed-sharing-modes")
	}
	if err := cleanup(); err != nil {
		t.Errorf("19h.4 cleanup: %v", err)
		return err
	}
	return nil
}
