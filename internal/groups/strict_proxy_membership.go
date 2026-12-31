package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictProxyPropertyValue struct {
	present    bool
	hrefs      []string
	duplicates int
}

type strictProxyMembershipFixture struct {
	owner           string
	user2           string
	read            string
	write           string
	baselineMembers map[string][]string
	baselineReverse map[string]strictProxyPropertyValue
	cleaned         bool
}

func strictProxyMembershipMultiset(hrefs []string) map[string]int {
	counts := map[string]int{}
	for _, href := range hrefs {
		counts[strictHrefPath(href)]++
	}
	return counts
}

func strictProxyMembershipEqual(a, b []string) bool {
	left := strictProxyMembershipMultiset(a)
	right := strictProxyMembershipMultiset(b)
	if len(left) != len(right) {
		return false
	}
	for href, count := range left {
		if right[href] != count {
			return false
		}
	}
	return true
}

func strictProxyPropertyRead(ctx context.Context, t *harness.T, cl *client.Client, principal, space, local, label string, singleAttempt ...bool) (strictProxyPropertyValue, error) {
	value := strictProxyPropertyValue{}
	prefix := "D"
	if space == calendarserverNS {
		prefix = "CS"
	}
	property := `<` + prefix + `:` + local + ` xmlns:` + prefix + `="` + space + `"/>`
	request := client.Request{Method: "PROPFIND", Path: principal, Body: dav.PropfindBody(false, property), Headers: map[string]string{"Depth": "0"}}
	var response *client.Response
	var err error
	if len(singleAttempt) != 0 && singleAttempt[0] {
		response, err = cl.DoOnce(ctx, request)
	} else {
		response, err = cl.Do(ctx, request)
	}
	if err != nil {
		return value, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return value, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return value, err
	}
	responseNode := strictXMLResponse(root, principal)
	if responseNode == nil {
		return value, fmt.Errorf("%s omitted %s", label, principal)
	}
	success := strictXMLProperty(responseNode, space, local, 200)
	missing := strictXMLProperty(responseNode, space, local, 404)
	if success == nil && missing == nil || success != nil && missing != nil {
		return value, fmt.Errorf("%s has an invalid %s propstat shape", label, local)
	}
	if missing != nil {
		return value, nil
	}
	value.present = true
	seen := map[string]bool{}
	for _, href := range strictXMLChildren(success, davNamespace, "href") {
		raw := strings.TrimSpace(strictXMLText(href))
		if raw == "" {
			return value, fmt.Errorf("%s contains an empty href", label)
		}
		canonical := strictHrefPath(raw)
		if seen[canonical] {
			value.duplicates++
		}
		seen[canonical] = true
		value.hrefs = append(value.hrefs, raw)
	}
	return value, nil
}

func strictProxyMembershipError(t *harness.T, err error) error {
	t.Errorf("19i.1: %v", err)
	return err
}

func strictProxyMembers(ctx context.Context, t *harness.T, group, label string) ([]string, error) {
	value, err := strictProxyPropertyRead(ctx, t, t.Client, group, davNamespace, "group-member-set", label)
	if err != nil {
		return nil, err
	}
	if !value.present {
		return nil, fmt.Errorf("%s omitted DAV:group-member-set", label)
	}
	if value.duplicates != 0 {
		t.Notef("19i.1 robustness duplicate policy: %s returned %d duplicate member hrefs", label, value.duplicates)
	}
	return value.hrefs, nil
}

func strictProxyReverse(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, local, label string, singleAttempt ...bool) (strictProxyPropertyValue, error) {
	return strictProxyPropertyRead(ctx, t, t.Client2, fixture.user2, calendarserverNS, local, label, singleAttempt...)
}

func strictProxyMembershipWrite(ctx context.Context, t *harness.T, group string, members []string, label string) (*client.Response, error) {
	var hrefs strings.Builder
	for _, member := range members {
		hrefs.WriteString(`<D:href>` + xmlEsc(member) + `</D:href>`)
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><D:group-member-set>` + hrefs.String() + `</D:group-member-set></D:prop></D:set></D:propertyupdate>`)
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPPATCH", Path: group, Body: body})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictProxyMembershipWriteAccepted(response *client.Response, group string) (bool, error) {
	if response.Status != http.StatusMultiStatus {
		return false, nil
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return false, err
	}
	accepted := false
	for _, responseNode := range multistatus.Responses {
		if !strictSameHref(responseNode.Href, group) {
			continue
		}
		for _, propstat := range responseNode.Propstats {
			code, err := dav.StatusCode(propstat.Status)
			if err == nil && code >= 200 && code < 300 && strings.Contains(propstat.Prop.InnerXML, "group-member-set") {
				if accepted {
					return false, fmt.Errorf("group-member-set PROPPATCH returned multiple successful target propstats")
				}
				accepted = true
			}
		}
	}
	return accepted, nil
}

func strictProxyMembershipApply(ctx context.Context, t *harness.T, group string, members []string, label string) error {
	before, err := strictProxyMembers(ctx, t, group, label+" preflight")
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	response, err := strictProxyMembershipWrite(ctx, t, group, members, label)
	if err != nil {
		return err
	}
	accepted, err := strictProxyMembershipWriteAccepted(response, group)
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	if !accepted {
		after, readErr := strictProxyMembers(ctx, t, group, label+" refused read-back")
		if readErr != nil {
			return strictProxyMembershipError(t, readErr)
		}
		if !strictProxyMembershipEqual(before, after) {
			t.Errorf("%s was refused with HTTP %d but mutated members", label, response.Status)
			return fmt.Errorf("refused group membership write mutated state")
		}
		t.Errorf("%s was refused with HTTP %d", label, response.Status)
		return fmt.Errorf("group membership write refused")
	}
	after, err := strictProxyMembers(ctx, t, group, label+" read-back")
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	if !strictProxyMembershipEqual(after, members) {
		t.Errorf("%s read-back members = %v, want %v", label, after, members)
		return fmt.Errorf("group membership read-back differs")
	}
	return nil
}

func strictProxyMembershipRequireReverse(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, local string, want bool, label string) error {
	value, err := strictProxyReverse(ctx, t, fixture, local, label)
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	found := value.present && strictHrefSetContains(value.hrefs, fixture.owner)
	if found != want {
		t.Errorf("%s %s owner presence = %v, want %v; hrefs = %v", label, local, found, want, value.hrefs)
		return fmt.Errorf("reverse proxy membership differs")
	}
	if value.duplicates != 0 {
		t.Notef("19i.1 robustness duplicate policy: %s returned %d duplicate %s hrefs", label, value.duplicates, local)
	}
	return nil
}

func strictProxyMembershipRequireGroup(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, group, label string) error {
	value, err := strictProxyPropertyRead(ctx, t, t.Client2, fixture.user2, davNamespace, "group-membership", label)
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	if !value.present || !strictHrefSetContains(value.hrefs, group) {
		t.Errorf("%s does not contain direct group %s", label, group)
		return fmt.Errorf("direct group membership missing")
	}
	return nil
}

func strictProxyMembershipCapture(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture) error {
	fixture.baselineMembers = map[string][]string{}
	for _, group := range []string{fixture.read, fixture.write} {
		members, err := strictProxyMembers(ctx, t, group, "19i.1 baseline "+group)
		if err != nil {
			return strictProxyMembershipError(t, err)
		}
		fixture.baselineMembers[group] = members
	}
	fixture.baselineReverse = map[string]strictProxyPropertyValue{}
	for _, property := range []struct {
		space string
		local string
	}{{calendarserverNS, "calendar-proxy-read-for"}, {calendarserverNS, "calendar-proxy-write-for"}, {davNamespace, "group-membership"}} {
		value, err := strictProxyPropertyRead(ctx, t, t.Client2, fixture.user2, property.space, property.local, "19i.1 baseline "+property.local)
		if err != nil {
			return strictProxyMembershipError(t, err)
		}
		fixture.baselineReverse[property.local] = value
	}
	return nil
}

func strictProxyMembershipIsolated(fixture *strictProxyMembershipFixture, group string) []string {
	var members []string
	for _, member := range fixture.baselineMembers[group] {
		if strictSameHref(member, fixture.user2) || strictSameHref(member, fixture.read) || strictSameHref(member, fixture.write) {
			continue
		}
		members = append(members, member)
	}
	return members
}

func strictProxyMembershipReset(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) error {
	if err := strictProxyMembershipApply(ctx, t, fixture.read, strictProxyMembershipIsolated(fixture, fixture.read), label+" isolate read"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.write, strictProxyMembershipIsolated(fixture, fixture.write), label+" isolate write"); err != nil {
		return err
	}
	for _, local := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
		value, err := strictProxyReverse(ctx, t, fixture, local, label+" isolated "+local)
		if err != nil {
			return strictProxyMembershipError(t, err)
		}
		if value.present && strictHrefSetContains(value.hrefs, fixture.owner) {
			return harness.NotApplicablef("19i.1 preexisting indirect membership makes %s inconclusive", label)
		}
	}
	return nil
}

func strictProxyMembershipVerifyBaseline(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) error {
	for _, property := range []struct {
		space string
		local string
	}{{calendarserverNS, "calendar-proxy-read-for"}, {calendarserverNS, "calendar-proxy-write-for"}, {davNamespace, "group-membership"}} {
		before := fixture.baselineReverse[property.local]
		after, err := strictProxyPropertyRead(ctx, t, t.Client2, fixture.user2, property.space, property.local, label+" "+property.local)
		if err != nil {
			return strictProxyMembershipError(t, err)
		}
		if before.present != after.present || !strictProxyMembershipEqual(before.hrefs, after.hrefs) {
			t.Errorf("%s changed baseline %s: before %+v after %+v", label, property.local, before, after)
			return fmt.Errorf("reverse baseline differs")
		}
	}
	return nil
}

func strictProxyMembershipCleanup(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) error {
	if err := strictProxyMembershipApply(ctx, t, fixture.read, fixture.baselineMembers[fixture.read], label+" restore read"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.write, fixture.baselineMembers[fixture.write], label+" restore write"); err != nil {
		return err
	}
	return strictProxyMembershipVerifyBaseline(ctx, t, fixture, label)
}

func strictProxyMembershipRobustWrite(ctx context.Context, t *harness.T, group string, members []string, label string) (bool, error) {
	before, err := strictProxyMembers(ctx, t, group, label+" preflight")
	if err != nil {
		return false, strictProxyMembershipError(t, err)
	}
	response, err := strictProxyMembershipWrite(ctx, t, group, members, label)
	if err != nil {
		return false, err
	}
	accepted, err := strictProxyMembershipWriteAccepted(response, group)
	if err != nil {
		return false, strictProxyMembershipError(t, err)
	}
	after, err := strictProxyMembers(ctx, t, group, label+" read-back")
	if err != nil {
		return false, strictProxyMembershipError(t, err)
	}
	if !accepted {
		if !strictProxyMembershipEqual(before, after) {
			t.Errorf("%s refused with HTTP %d but mutated members", label, response.Status)
			return false, fmt.Errorf("refused robustness write mutated state")
		}
		t.Notef("19i.1 robustness policy: %s refused HTTP %d without mutation", label, response.Status)
		return false, nil
	}
	return strictProxyMembershipEqual(after, members), nil
}

func strictProxyMembershipDuplicateProbe(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture) error {
	members := append(strictProxyMembershipIsolated(fixture, fixture.read), fixture.user2, fixture.user2)
	matched, err := strictProxyMembershipRobustWrite(ctx, t, fixture.read, members, "19i.1 robustness duplicate write")
	if err != nil {
		return err
	}
	after, err := strictProxyMembers(ctx, t, fixture.read, "19i.1 robustness duplicate members")
	if err != nil {
		return strictProxyMembershipError(t, err)
	}
	reverse, err := strictProxyReverse(ctx, t, fixture, "calendar-proxy-read-for", "19i.1 robustness duplicate reverse")
	if err != nil {
		t.Notef("19i.1 robustness duplicate policy: reverse PROPFIND failed: %v", err)
		return nil
	}
	t.Notef("19i.1 robustness duplicate policy: exact-readback=%v member-hrefs=%d reverse-hrefs=%d reverse-duplicates=%d owner-present=%v", matched, len(after), len(reverse.hrefs), reverse.duplicates, reverse.present && strictHrefSetContains(reverse.hrefs, fixture.owner))
	return nil
}

func strictProxyMembershipCycleProbe(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture) error {
	readMembers := append(strictProxyMembershipIsolated(fixture, fixture.read), fixture.user2)
	if matched, err := strictProxyMembershipRobustWrite(ctx, t, fixture.read, readMembers, "19i.1 robustness cycle direct"); err != nil {
		return err
	} else if !matched {
		t.Notef("19i.1 robustness cycle policy: direct setup was refused or normalized; cycle probe not applicable")
		return nil
	}
	readMembers = append(readMembers, fixture.write)
	if matched, err := strictProxyMembershipRobustWrite(ctx, t, fixture.read, readMembers, "19i.1 robustness cycle read-edge"); err != nil {
		return err
	} else if !matched {
		t.Notef("19i.1 robustness cycle policy: read edge was refused or normalized; cycle probe not applicable")
		return nil
	}
	writeMembers := append(strictProxyMembershipIsolated(fixture, fixture.write), fixture.read)
	if matched, err := strictProxyMembershipRobustWrite(ctx, t, fixture.write, writeMembers, "19i.1 robustness cycle write-edge"); err != nil {
		return err
	} else if !matched {
		t.Notef("19i.1 robustness cycle policy: write edge was refused or normalized; cycle probe not applicable")
		return nil
	}
	cycleCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, local := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
		value, err := strictProxyReverse(cycleCtx, t, fixture, local, "19i.1 robustness cycle "+local, true)
		if err != nil {
			t.Notef("19i.1 robustness cycle policy: %s did not complete cleanly: %v", local, err)
			continue
		}
		t.Notef("19i.1 robustness cycle policy: %s terminated with hrefs=%d duplicates=%d owner-present=%v", local, len(value.hrefs), value.duplicates, value.present && strictHrefSetContains(value.hrefs, fixture.owner))
	}
	return nil
}

func strictProxyMembershipRun(ctx context.Context, t *harness.T) error {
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
		t.Errorf("19i.1 proxy read/write child principals are unavailable")
		return fmt.Errorf("proxy children missing")
	}
	fixture := &strictProxyMembershipFixture{owner: ownPrincipal(t), user2: user2, read: read, write: write}
	if strictSameHref(fixture.owner, fixture.user2) || strictSameHref(fixture.read, fixture.write) {
		t.Errorf("19i.1 owner, user2, and proxy groups must be distinct")
		return fmt.Errorf("proxy principals are not distinct")
	}
	if err := strictProxyMembershipCapture(ctx, t, fixture); err != nil {
		return err
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := strictProxyMembershipCleanup(cleanupCtx, t, fixture, "19i.1 deferred cleanup"); err != nil {
			t.Errorf("19i.1 deferred cleanup: %v", err)
		}
	}()
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 direct-read"); err != nil {
		return err
	}
	readMembers := append(strictProxyMembershipIsolated(fixture, fixture.read), fixture.user2)
	if err := strictProxyMembershipApply(ctx, t, fixture.read, readMembers, "19i.1 direct-read add"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-read-for", true, "19i.1 direct-read reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-write-for", false, "19i.1 direct-read negative"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireGroup(ctx, t, fixture, fixture.read, "19i.1 direct-read group-membership"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 direct-write"); err != nil {
		return err
	}
	writeMembers := append(strictProxyMembershipIsolated(fixture, fixture.write), fixture.user2)
	if err := strictProxyMembershipApply(ctx, t, fixture.write, writeMembers, "19i.1 direct-write add"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-write-for", true, "19i.1 direct-write reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-read-for", false, "19i.1 direct-write negative"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireGroup(ctx, t, fixture, fixture.write, "19i.1 direct-write group-membership"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 indirect-read"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.write, append(strictProxyMembershipIsolated(fixture, fixture.write), fixture.user2), "19i.1 indirect-read direct-control"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-write-for", true, "19i.1 indirect-read direct-control-reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-read-for", false, "19i.1 indirect-read before-nesting"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.read, append(strictProxyMembershipIsolated(fixture, fixture.read), fixture.write), "19i.1 indirect-read nest"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-read-for", true, "19i.1 indirect-read reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireGroup(ctx, t, fixture, fixture.write, "19i.1 indirect-read direct-group"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 indirect-write"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.read, append(strictProxyMembershipIsolated(fixture, fixture.read), fixture.user2), "19i.1 indirect-write direct-control"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-read-for", true, "19i.1 indirect-write direct-control-reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-write-for", false, "19i.1 indirect-write before-nesting"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, fixture.write, append(strictProxyMembershipIsolated(fixture, fixture.write), fixture.read), "19i.1 indirect-write nest"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, fixture, "calendar-proxy-write-for", true, "19i.1 indirect-write reverse"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireGroup(ctx, t, fixture, fixture.read, "19i.1 indirect-write direct-group"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 robustness"); err != nil {
		return err
	}
	if err := strictProxyMembershipDuplicateProbe(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, fixture, "19i.1 cycle"); err != nil {
		return err
	}
	if err := strictProxyMembershipCycleProbe(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictProxyMembershipCleanup(ctx, t, fixture, "19i.1 cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	t.Notef("19i.1 direct/indirect membership and baseline-preserving verified cleanup completed; duplicate and cycle policies recorded separately as robustness observations")
	return nil
}
