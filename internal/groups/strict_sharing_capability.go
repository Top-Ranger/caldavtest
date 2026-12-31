package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictSharingCapabilityProfile struct {
	name string
}

type strictSharingCapabilityFixture struct {
	env      *strictSharingNotificationEnvironment
	profile  strictSharingCapabilityProfile
	calendar string
	flow     *strictSharingNotificationFlow
	capable  bool
	cleaned  bool
}

type strictSharingCapabilityOwnerState struct {
	resourcetype *strictXMLNode
	modes        *strictXMLNode
	invite       *strictXMLNode
}

type strictSharingCapabilityState struct {
	owner               strictSharingCapabilityOwnerState
	home                map[string]*strictXMLNode
	ownerNotifications  map[string]strictSharingSchedulingNotificationValue
	shareeNotifications map[string]strictSharingSchedulingNotificationValue
}

func strictSharingCapabilityProfiles() []strictSharingCapabilityProfile {
	return []strictSharingCapabilityProfile{{name: "empty"}, {name: "publish-only"}, {name: "modes-absent"}, {name: "control"}}
}

func strictSharingCapabilityCapture(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture) (strictSharingCapabilityState, error) {
	state := strictSharingCapabilityState{home: map[string]*strictXMLNode{}}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+fixture.calendar)
	if err != nil {
		return state, err
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client, ownerPath, dav.PropfindBody(false,
		"<D:resourcetype/>",
		`<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`,
		`<CS:invite xmlns:CS="`+csNS+`"/>`,
	), "0")
	if err != nil {
		return state, err
	}
	response := strictXMLResponse(root, ownerPath)
	if response == nil {
		return state, fmt.Errorf("owner PROPFIND omitted %s", ownerPath)
	}
	state.owner.resourcetype = strictXMLProperty(response, davNamespace, "resourcetype", 200)
	state.owner.modes = strictXMLProperty(response, calendarserverNS, "allowed-sharing-modes", 200)
	state.owner.invite = strictXMLProperty(response, calendarserverNS, "invite", 200)
	homePath, err := strictSharingResolvePath(t.Client2, "/", fixture.env.home)
	if err != nil {
		return state, err
	}
	homeRoot, err := strictSharingPropfindRoot(ctx, t.Client2, homePath, dav.PropfindBody(false,
		"<D:resourcetype/>",
		"<D:owner/>",
		`<CS:shared-url xmlns:CS="`+csNS+`"/>`,
		`<CS:invite xmlns:CS="`+csNS+`"/>`,
		`<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`,
	), "1")
	if err != nil {
		return state, err
	}
	for _, candidate := range strictXMLChildren(homeRoot, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(candidate, davNamespace, "href")))
		if href == "" {
			return state, fmt.Errorf("sharee home returned an empty href")
		}
		path, err := strictSharingResolvePath(t.Client2, homePath, href)
		if err != nil {
			return state, err
		}
		if strictHrefPath(path) == strictHrefPath(homePath) {
			continue
		}
		if state.home[path] != nil {
			return state, fmt.Errorf("sharee home returned duplicate href %s", path)
		}
		state.home[path] = candidate
	}
	state.ownerNotifications, err = strictSharingSchedulingCaptureNotifications(ctx, t.Client, fixture.env.ownerNotifications)
	if err != nil {
		return state, err
	}
	state.shareeNotifications, err = strictSharingSchedulingCaptureNotifications(ctx, t.Client2, fixture.env.shareeNotifications)
	if err != nil {
		return state, err
	}
	return state, nil
}

func strictSharingCapabilityNotificationBaseline(state map[string]strictSharingSchedulingNotificationValue) map[string]bool {
	baseline := map[string]bool{}
	for href := range state {
		baseline[href] = true
	}
	return baseline
}

func strictSharingCapabilityClassify(t *harness.T, fixture *strictSharingCapabilityFixture, state strictSharingCapabilityState) error {
	if err := strictSharingCheckResourceType(t, "19h.10 "+fixture.profile.name+" initial owner", state.owner.resourcetype, false, false); err != nil {
		return err
	}
	if users := strictXMLChildren(state.owner.invite, calendarserverNS, "user"); len(users) != 0 {
		t.Errorf("19h.10 %s fresh calendar contains %d invite users", fixture.profile.name, len(users))
		return fmt.Errorf("fresh calendar is already shared")
	}
	shared := false
	published := false
	present := state.owner.modes != nil
	if present {
		var err error
		shared, published, err = strictSharingAllowedModes(state.owner.modes)
		if err != nil {
			t.Errorf("19h.10 %s allowed-sharing-modes: %v", fixture.profile.name, err)
			return err
		}
	}
	fixture.capable = shared
	t.Notef("19h.10 %s modes present=%v can-be-shared=%v can-be-published=%v", fixture.profile.name, present, shared, published)
	return nil
}

func strictSharingCapabilityTrackMounts(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture, before, after strictSharingCapabilityState) {
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+fixture.calendar)
	if err != nil {
		t.Errorf("19h.10 %s mount cleanup owner resolution: %v", fixture.profile.name, err)
		return
	}
	for path, response := range after.home {
		if before.home[path] != nil {
			continue
		}
		sharedURL := strictXMLProperty(response, calendarserverNS, "shared-url", 200)
		raw, err := strictSharingSingleHref(sharedURL)
		if err != nil {
			continue
		}
		resolved, err := strictSharingResolvePath(t.Client2, path, raw)
		if err != nil {
			continue
		}
		owns := strictSharingClientOriginsEqual(t) && strictHrefPath(resolved) == strictHrefPath(ownerPath)
		if !owns && !strings.Contains(raw, fixture.flow.token) {
			continue
		}
		fixture.flow.attempted = append(fixture.flow.attempted, path)
	}
}

func strictSharingCapabilityPost(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture) (*client.Response, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "POST", fixture.calendar, csShareBody(fixture.env.sharee, "Sharee", "read-write"), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, "19h.10 "+fixture.profile.name+" CS:share", response)
	return response, nil
}

func strictSharingCapabilityXMLUnorderedEqual(a, b *strictXMLNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Name != b.Name || strings.TrimSpace(a.Text) != strings.TrimSpace(b.Text) || len(a.Children) != len(b.Children) {
		return false
	}
	aAttributes := strictSharingNotificationAttributes(a)
	bAttributes := strictSharingNotificationAttributes(b)
	if len(aAttributes) != len(bAttributes) {
		return false
	}
	for name, value := range aAttributes {
		if bAttributes[name] != value {
			return false
		}
	}
	matched := make([]bool, len(b.Children))
	for _, aChild := range a.Children {
		found := false
		for index, bChild := range b.Children {
			if !matched[index] && strictSharingCapabilityXMLUnorderedEqual(aChild, bChild) {
				matched[index] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func strictSharingCapabilityHomePropertiesEqual(a, b *strictXMLNode) bool {
	for _, property := range []struct {
		space string
		local string
	}{
		{davNamespace, "resourcetype"},
		{davNamespace, "owner"},
		{calendarserverNS, "shared-url"},
		{calendarserverNS, "invite"},
		{calendarserverNS, "allowed-sharing-modes"},
	} {
		aProperty := strictXMLProperty(a, property.space, property.local, 200)
		bProperty := strictXMLProperty(b, property.space, property.local, 200)
		if property.local == "allowed-sharing-modes" {
			if !strictNotificationXMLEqual(aProperty, bProperty) {
				return false
			}
		} else if !strictSharingCapabilityXMLUnorderedEqual(aProperty, bProperty) {
			return false
		}
	}
	return true
}

func strictSharingCapabilityCompareOwner(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture, before, after strictSharingCapabilityState) error {
	label := "19h.10 " + fixture.profile.name
	if !strictSharingCapabilityXMLUnorderedEqual(before.owner.resourcetype, after.owner.resourcetype) {
		t.Errorf("%s owner resourcetype changed after disallowed sharing", label)
		return fmt.Errorf("owner resourcetype changed")
	}
	if err := strictSharingCheckResourceType(t, label+" final owner", after.owner.resourcetype, false, false); err != nil {
		return err
	}
	if !strictNotificationXMLEqual(before.owner.modes, after.owner.modes) {
		t.Errorf("%s allowed-sharing-modes changed after disallowed sharing", label)
		return fmt.Errorf("allowed-sharing-modes changed")
	}
	if !strictSharingCapabilityXMLUnorderedEqual(before.owner.invite, after.owner.invite) {
		t.Errorf("%s owner invite changed after disallowed sharing", label)
		return fmt.Errorf("owner invite changed")
	}
	_, _, found, err := csInviteUserState(ctx, t, fixture.calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if found {
		t.Errorf("%s disallowed sharing created sharee invite access", label)
		return fmt.Errorf("sharee invite access was created")
	}
	return nil
}

func strictSharingCapabilityCompareHome(t *harness.T, fixture *strictSharingCapabilityFixture, before, after strictSharingCapabilityState) error {
	if len(before.home) != len(after.home) {
		t.Errorf("19h.10 %s sharee home membership changed from %d to %d", fixture.profile.name, len(before.home), len(after.home))
		return fmt.Errorf("sharee home membership changed")
	}
	for path, oldResponse := range before.home {
		newResponse := after.home[path]
		if newResponse == nil {
			t.Errorf("19h.10 %s sharee home member %s disappeared", fixture.profile.name, path)
			return fmt.Errorf("sharee home member disappeared")
		}
		if !strictSharingCapabilityHomePropertiesEqual(oldResponse, newResponse) {
			t.Errorf("19h.10 %s sharee home member %s changed", fixture.profile.name, path)
			return fmt.Errorf("sharee home member changed")
		}
	}
	return nil
}

func strictSharingCapabilityNegative(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture, before strictSharingCapabilityState) error {
	if _, err := strictSharingCapabilityPost(ctx, t, fixture); err != nil {
		return err
	}
	after, err := strictSharingCapabilityCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	strictSharingCapabilityTrackMounts(ctx, t, fixture, before, after)
	if err := strictSharingCapabilityCompareOwner(ctx, t, fixture, before, after); err != nil {
		return err
	}
	if err := strictSharingCapabilityCompareHome(t, fixture, before, after); err != nil {
		return err
	}
	if !strictSharingSchedulingNotificationsEqual(before.ownerNotifications, after.ownerNotifications) {
		t.Errorf("19h.10 %s owner notifications changed after disallowed sharing", fixture.profile.name)
		return fmt.Errorf("owner notifications changed")
	}
	if !strictSharingSchedulingNotificationsEqual(before.shareeNotifications, after.shareeNotifications) {
		t.Errorf("19h.10 %s sharee notifications changed after disallowed sharing", fixture.profile.name)
		return fmt.Errorf("sharee notifications changed")
	}
	return nil
}

func strictSharingCapabilityPositive(ctx context.Context, t *harness.T, fixture *strictSharingCapabilityFixture, before strictSharingCapabilityState) error {
	response, err := strictSharingCapabilityPost(ctx, t, fixture)
	if err != nil {
		return err
	}
	after, err := strictSharingCapabilityCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	strictSharingCapabilityTrackMounts(ctx, t, fixture, before, after)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19h.10 %s capable CS:share returned HTTP %d, want 2xx", fixture.profile.name, response.Status)
		return fmt.Errorf("capable sharing was refused")
	}
	label := "19h.10 " + fixture.profile.name
	if err := strictSharingCheckResourceType(t, label+" capable owner", after.owner.resourcetype, true, false); err != nil {
		return err
	}
	if !strictNotificationXMLEqual(before.owner.modes, after.owner.modes) {
		t.Errorf("%s capable sharing changed allowed-sharing-modes", label)
		return fmt.Errorf("capable sharing changed allowed-sharing-modes")
	}
	status, access, found, err := csInviteUserState(ctx, t, fixture.calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if !found || access != "read-write" || status != "invite-noresponse" && status != "invite-accepted" {
		t.Errorf("%s capable invite state = status %q access %q found %v", label, status, access, found)
		return fmt.Errorf("capable sharing did not create the expected invite")
	}
	if users := strictXMLChildren(after.owner.invite, calendarserverNS, "user"); len(users) != 1 {
		t.Errorf("%s capable owner has %d invite users, want one", label, len(users))
		return fmt.Errorf("capable invite cardinality differs")
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, fixture.env.shareeNotifications, "invite-notification", status, fixture.flow.token, fixture.flow.shareeSeen, fixture.flow.shareeOwned)
	if err != nil {
		t.Errorf("%s required capable invitation: %v", label, err)
		return err
	}
	host, err := strictSharingResolvePath(t.Client2, fixture.env.shareeNotifications, invitation.hostURL)
	if err != nil {
		return err
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+fixture.calendar)
	if err != nil {
		return err
	}
	if !strictSharingClientOriginsEqual(t) || strictHrefPath(host) != strictHrefPath(ownerPath) {
		t.Errorf("%s capable notification hosturl differs", label)
		return fmt.Errorf("capable notification hosturl differs")
	}
	return nil
}

func strictSharingCapabilityProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingCapabilityProfile) (bool, error) {
	name := "strict-sharing-capability-" + profile.name
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return false, err
	}
	fixture := &strictSharingCapabilityFixture{env: env, profile: profile, calendar: calendar}
	before, err := strictSharingCapabilityCapture(ctx, t, fixture)
	if err != nil {
		return false, err
	}
	if err := strictSharingCapabilityClassify(t, fixture, before); err != nil {
		return false, err
	}
	fixture.flow = &strictSharingNotificationFlow{
		env: env, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingCapabilityNotificationBaseline(before.ownerNotifications), shareeBaseline: strictSharingCapabilityNotificationBaseline(before.shareeNotifications),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, fixture.flow); err != nil {
			t.Errorf("19h.10 %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if fixture.capable {
		err = strictSharingCapabilityPositive(ctx, t, fixture, before)
	} else {
		err = strictSharingCapabilityNegative(ctx, t, fixture, before)
	}
	if err != nil {
		return fixture.capable, err
	}
	if err := strictSharingFlowCleanup(ctx, t, fixture.flow); err != nil {
		t.Errorf("19h.10 %s cleanup: %v", profile.name, err)
		return fixture.capable, err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	return fixture.capable, nil
}

func strictSharingCapabilityRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	capable := 0
	disallowed := 0
	for _, profile := range strictSharingCapabilityProfiles() {
		isCapable, err := strictSharingCapabilityProfileRun(ctx, t, env, profile)
		if err != nil {
			return err
		}
		if isCapable {
			capable++
		} else {
			disallowed++
		}
	}
	if capable == 0 && disallowed == 0 {
		return sharingUnsupported("capability matrix has no fixtures")
	}
	if capable == 0 || disallowed == 0 {
		t.Notef("19h.10 capability matrix is uniform with %d capable and %d disallowed fixtures; the server exposed no fixture in the other class", capable, disallowed)
	}
	t.Notef("19h.10 capability matrix completed with %d capable and %d disallowed fixtures; no publication request was attempted", capable, disallowed)
	return nil
}
