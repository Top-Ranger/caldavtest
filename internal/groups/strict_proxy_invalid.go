package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictProxyInvalidBaseline struct {
	groups     map[string][]string
	properties strictProxyRemovalProperties
}

type strictProxyInvalidFixture struct {
	membership *strictProxyMembershipFixture
	calendar   string
	unknown    string
}

type strictProxyInvalidPropstat struct {
	code int
	node *strictXMLNode
}

func strictProxyInvalidNeedPrivileges(container *strictXMLNode, target string) error {
	errorNode := strictXMLFirst(container, davNamespace, "error")
	need := strictXMLFirst(errorNode, davNamespace, "need-privileges")
	for _, resource := range strictXMLChildren(need, davNamespace, "resource") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(resource, davNamespace, "href")))
		privilege := strictXMLFirst(resource, davNamespace, "privilege")
		if strictSameHref(href, target) && strictXMLFirst(privilege, davNamespace, "write") != nil {
			return nil
		}
	}
	return fmt.Errorf("DAV:need-privileges does not identify %s and DAV:write", target)
}

func strictProxyInvalidResponse(t *harness.T, label string, response *client.Response, target, kind string) error {
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status <= 499 {
		if kind == "unauthorized" && response.Status == http.StatusForbidden {
			if err := strictProxyDenialExpect(t, label, response, target, davNamespace, "write"); err != nil {
				return err
			}
			t.Notef("%s recorded high-level HTTP 403 with exact DAV:need-privileges", label)
			return nil
		}
		t.Notef("%s recorded high-level HTTP %d without inventing a replacement status", label, response.Status)
		return nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207 or a recorded high-level 4xx", label, response.Status)
		return fmt.Errorf("invalid PROPPATCH response status")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus XML: %v", label, err)
		return err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s response root is not DAV:multistatus", label)
		return fmt.Errorf("invalid multistatus root")
	}
	var targetResponse *strictXMLNode
	matches := 0
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(responseNode, davNamespace, "href"))
		if strictSameHref(href, target) {
			matches++
			targetResponse = responseNode
		}
	}
	if matches != 1 || targetResponse == nil {
		t.Errorf("%s returned %d target responses, want exactly one", label, matches)
		return fmt.Errorf("invalid target response cardinality")
	}
	var propstats []strictProxyInvalidPropstat
	for _, propstat := range strictXMLChildren(targetResponse, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if strictXMLFirst(prop, davNamespace, "group-member-set") == nil {
			t.Errorf("%s returned a propstat for an unrequested property", label)
			return fmt.Errorf("unexpected propstat property")
		}
		code, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			t.Errorf("%s returned an invalid propstat status: %v", label, err)
			return err
		}
		if code < 400 || code > 499 {
			t.Errorf("%s returned non-failing propstat status %d", label, code)
			return fmt.Errorf("partial PROPPATCH success")
		}
		propstats = append(propstats, strictProxyInvalidPropstat{code: code, node: propstat})
	}
	if len(propstats) == 0 {
		t.Errorf("%s omitted the group-member-set propstat", label)
		return fmt.Errorf("missing group-member-set propstat")
	}
	codes := make([]int, 0, len(propstats))
	for _, propstat := range propstats {
		codes = append(codes, propstat.code)
	}
	t.Notef("%s recorded group-member-set propstat statuses %v", label, codes)
	switch kind {
	case "invalid":
		if len(propstats) != 1 || propstats[0].code != http.StatusConflict {
			t.Errorf("%s propstats = %v, want exactly one 409 for the invalid principal URL", label, codes)
			return fmt.Errorf("invalid-value propstat differs")
		}
	case "atomic":
		conflict := false
		dependency := false
		for _, propstat := range propstats {
			conflict = conflict || propstat.code == http.StatusConflict
			dependency = dependency || propstat.code == http.StatusFailedDependency
		}
		if !conflict {
			t.Errorf("%s atomic response statuses %v omitted the invalid-value 409", label, codes)
			return fmt.Errorf("atomic invalid-value error missing")
		}
		if !dependency {
			t.Notef("%s coalesced or omitted the 424 dependency detail; exact rollback state is verified separately", label)
		}
	case "unauthorized":
		if len(propstats) != 1 || propstats[0].code != http.StatusForbidden {
			t.Errorf("%s propstats = %v, want exactly one 403 for the unauthorized update", label, codes)
			return fmt.Errorf("unauthorized propstat differs")
		}
		if err := strictProxyInvalidNeedPrivileges(propstats[0].node, target); err != nil {
			t.Errorf("%s: %v", label, err)
			return err
		}
	}
	return nil
}

func strictProxyInvalidBody(sets [][]string) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:">`)
	for _, members := range sets {
		body.WriteString(`<D:set><D:prop><D:group-member-set>`)
		for _, member := range members {
			body.WriteString(`<D:href>` + xmlEsc(member) + `</D:href>`)
		}
		body.WriteString(`</D:group-member-set></D:prop></D:set>`)
	}
	body.WriteString(`</D:propertyupdate>`)
	return []byte(body.String())
}

func strictProxyInvalidWrite(ctx context.Context, cl *client.Client, group string, sets [][]string) (*client.Response, error) {
	return cl.Do(ctx, client.Request{Method: "PROPPATCH", Path: group, Body: strictProxyInvalidBody(sets), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
}

func strictProxyInvalidCapture(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) (strictProxyInvalidBaseline, error) {
	baseline := strictProxyInvalidBaseline{groups: map[string][]string{}}
	for _, group := range []string{fixture.read, fixture.write} {
		members, err := strictProxyMembers(ctx, t, group, label+" "+group)
		if err != nil {
			return baseline, err
		}
		baseline.groups[group] = members
	}
	properties, err := strictProxyRemovalCaptureProperties(ctx, t, fixture, label+" properties")
	if err != nil {
		return baseline, err
	}
	baseline.properties = properties
	return baseline, nil
}

func strictProxyInvalidReset(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) (strictProxyInvalidBaseline, error) {
	baseline := strictProxyInvalidBaseline{}
	if err := strictProxyMembershipReset(ctx, t, fixture, label+" reset"); err != nil {
		return baseline, err
	}
	return strictProxyInvalidCapture(ctx, t, fixture, label+" baseline")
}

func strictProxyInvalidVerifyState(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, baseline strictProxyInvalidBaseline, label string) error {
	if err := strictProxyRemovalRequireGroups(ctx, t, fixture, baseline.groups, label+" groups"); err != nil {
		return err
	}
	if err := strictProxyRemovalRequireProperties(ctx, t, fixture, baseline.properties, label+" properties"); err != nil {
		return err
	}
	return nil
}

func strictProxyInvalidNonprincipal(ctx context.Context, t *harness.T, path string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19i.4a non-principal fixture resourcetype", response)
	if response.Status != http.StatusMultiStatus {
		return fmt.Errorf("non-principal fixture returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	responseNode := strictXMLResponse(root, path)
	resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200)
	if resourcetype == nil || strictXMLFirst(resourcetype, davNamespace, "collection") == nil || strictXMLFirst(resourcetype, davNamespace, "principal") != nil {
		t.Errorf("19i.4a fixture %s is not a verified non-principal collection", path)
		return fmt.Errorf("invalid non-principal fixture")
	}
	return nil
}

func strictProxyInvalidRun(ctx context.Context, t *harness.T) error {
	user2, err := user2Principal(ctx, t)
	if err != nil {
		return err
	}
	if user2 == "" {
		return sharingUnsupported("second-user principal is unavailable")
	}
	read, write, err := proxyChildren(ctx, t)
	if err != nil {
		return err
	}
	if read == "" || write == "" {
		t.Errorf("19i.4a proxy read/write child principals are unavailable")
		return fmt.Errorf("proxy children missing")
	}
	membership := &strictProxyMembershipFixture{owner: ownPrincipal(t), user2: user2, read: read, write: write}
	if strictSameHref(membership.owner, membership.user2) || strictSameHref(membership.read, membership.write) {
		t.Errorf("19i.4a owner, user2, and proxy groups must be distinct")
		return fmt.Errorf("proxy principals are not distinct")
	}
	if err := strictProxyMembershipCapture(ctx, t, membership); err != nil {
		return err
	}
	defer func() {
		if membership.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictProxyMembershipCleanup(cleanupCtx, t, membership, "19i.4a deferred cleanup"); err != nil {
			t.Errorf("19i.4a deferred cleanup: %v", err)
		}
	}()
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.4a initial reset"); err != nil {
		return err
	}
	calendar := mkCal(ctx, t, "strict-proxy-invalid-group", "VEVENT")
	fixture := &strictProxyInvalidFixture{membership: membership, calendar: "/" + calendar}
	if err := strictProxyInvalidNonprincipal(ctx, t, fixture.calendar); err != nil {
		return err
	}
	fixture.unknown = fixture.calendar + "/missing-principal"
	if err := strictNotificationAbsent(ctx, t.Client, fixture.unknown); err != nil {
		return err
	}
	t.Fixtures.Track(strings.TrimPrefix(fixture.unknown, "/"))
	profiles := []struct {
		name    string
		kind    string
		invalid string
		atomic  bool
	}{
		{name: "non-principal-calendar", kind: "invalid", invalid: fixture.calendar},
		{name: "non-principal-uri", kind: "invalid", invalid: "mailto:caldavtest-invalid@example.invalid"},
		{name: "unknown-href", kind: "invalid", invalid: fixture.unknown},
		{name: "multi-instruction-rollback", kind: "atomic", invalid: fixture.calendar, atomic: true},
	}
	completed := 0
	for _, profile := range profiles {
		label := "19i.4a " + profile.name
		baseline, err := strictProxyInvalidReset(ctx, t, membership, label)
		if err != nil {
			return err
		}
		valid := append([]string{}, baseline.groups[write]...)
		valid = append(valid, user2)
		var sets [][]string
		if profile.atomic {
			invalid := append([]string{}, baseline.groups[write]...)
			invalid = append(invalid, profile.invalid)
			sets = [][]string{valid, invalid}
		} else {
			invalid := append([]string{}, valid...)
			invalid = append(invalid, profile.invalid)
			sets = [][]string{invalid}
		}
		response, err := strictProxyInvalidWrite(ctx, t.Client, write, sets)
		if err != nil {
			return err
		}
		if err := strictProxyInvalidResponse(t, label, response, write, profile.kind); err != nil {
			return err
		}
		if err := strictProxyInvalidVerifyState(ctx, t, membership, baseline, label+" rollback"); err != nil {
			return err
		}
		if profile.name == "unknown-href" {
			if err := strictNotificationAbsent(ctx, t.Client, fixture.unknown); err != nil {
				t.Errorf("%s created the invalid href target: %v", label, err)
				return err
			}
		}
		completed++
		t.Notef("%s response and exact membership/proxy-for rollback verified", label)
	}
	label := "19i.4a unauthorized"
	baseline, err := strictProxyInvalidReset(ctx, t, membership, label)
	if err != nil {
		return err
	}
	privileges, err := strictProxyPrivilegeRead(ctx, t, write, label+" authorization baseline")
	unauthorizedDone := false
	if err != nil {
		var unavailable *strictProxyPrivilegeUnavailableError
		if !errors.As(err, &unavailable) {
			t.Errorf("%s authorization baseline: %v", label, err)
			return err
		}
		t.Notef("%s authorization baseline is inconclusive; unauthorized denial coverage is not claimed: %v", label, unavailable)
	} else if privileges[strictProxyPrivilegeKey(davNamespace, "write")] {
		t.Notef("%s is inapplicable because the second user already has DAV:write on the target group; denial coverage is not claimed", label)
	} else {
		members := append([]string{}, baseline.groups[write]...)
		members = append(members, user2)
		response, err := strictProxyInvalidWrite(ctx, t.Client2, write, [][]string{members})
		if err != nil {
			return err
		}
		if err := strictProxyInvalidResponse(t, label, response, write, "unauthorized"); err != nil {
			return err
		}
		if err := strictProxyInvalidVerifyState(ctx, t, membership, baseline, label+" rollback"); err != nil {
			return err
		}
		unauthorizedDone = true
		t.Notef("%s response and exact membership/proxy-for rollback verified", label)
	}
	if err := strictProxyMembershipCleanup(ctx, t, membership, "19i.4a cleanup"); err != nil {
		return err
	}
	membership.cleaned = true
	t.Notef("19i.4a completed %d owner invalid-value/atomicity profiles with unauthorized coverage=%v; actual statuses and applicable exact rollback were verified, then original baseline restoration completed", completed, unauthorizedDone)
	return nil
}
