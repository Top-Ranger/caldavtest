package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictProxyPrivilegeResource struct {
	name       string
	path       string
	scheduling bool
}

type strictProxyPrivilegeUnavailableError struct {
	resource string
	status   int
}

func (e *strictProxyPrivilegeUnavailableError) Error() string {
	return fmt.Sprintf("current-user-privilege-set unavailable on %s with HTTP %d", e.resource, e.status)
}

func strictProxyPrivilegeKey(space, local string) string {
	return space + "\x00" + local
}

func strictProxyPrivilegeRead(ctx context.Context, t *harness.T, resource, label string) (map[string]bool, error) {
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: resource, Body: dav.PropfindBody(false, "<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
		return nil, &strictProxyPrivilegeUnavailableError{resource: resource, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	responseNode := strictXMLResponse(root, resource)
	if responseNode == nil {
		return nil, fmt.Errorf("%s omitted %s", label, resource)
	}
	success := strictXMLProperty(responseNode, davNamespace, "current-user-privilege-set", 200)
	missing := strictXMLProperty(responseNode, davNamespace, "current-user-privilege-set", 404)
	if success == nil && missing == nil || success != nil && missing != nil {
		return nil, fmt.Errorf("%s has an invalid current-user-privilege-set propstat shape", label)
	}
	if missing != nil {
		return nil, &strictProxyPrivilegeUnavailableError{resource: resource, status: response.Status}
	}
	property := success
	privileges := map[string]bool{}
	for _, child := range property.Children {
		if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
			return nil, fmt.Errorf("%s privilege {%s}%s is not empty", label, child.Name.Space, child.Name.Local)
		}
		key := strictProxyPrivilegeKey(child.Name.Space, child.Name.Local)
		if privileges[key] {
			t.Notef("19i.3 robustness: %s returned duplicate privilege {%s}%s", label, child.Name.Space, child.Name.Local)
		}
		privileges[key] = true
	}
	return privileges, nil
}

func strictProxyPrivilegeCapture(ctx context.Context, t *harness.T, resources []strictProxyPrivilegeResource, label string) (map[string]map[string]bool, error) {
	snapshot := map[string]map[string]bool{}
	for _, resource := range resources {
		privileges, err := strictProxyPrivilegeRead(ctx, t, resource.path, label+" "+resource.name)
		if err != nil {
			return nil, err
		}
		snapshot[resource.name] = privileges
	}
	return snapshot, nil
}

func strictProxyPrivilegeExpected(baseline map[string]bool, profile string, scheduling bool) map[string]bool {
	expected := map[string]bool{}
	for key := range baseline {
		expected[key] = true
	}
	if profile == "read" || profile == "write" {
		expected[strictProxyPrivilegeKey(davNamespace, "read")] = true
	}
	if profile == "write" {
		expected[strictProxyPrivilegeKey(davNamespace, "write")] = true
		if scheduling {
			expected[strictProxyPrivilegeKey(caldavNamespace, "schedule")] = true
		}
	}
	return expected
}

func strictProxyPrivilegeDifference(actual, expected map[string]bool) (missing, unexpected []string) {
	for key := range expected {
		if !actual[key] {
			missing = append(missing, key)
		}
	}
	for key := range actual {
		if !expected[key] {
			unexpected = append(unexpected, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(unexpected)
	return missing, unexpected
}

func strictProxyPrivilegeRequire(ctx context.Context, t *harness.T, resources []strictProxyPrivilegeResource, baseline map[string]map[string]bool, profile, label string) error {
	actual, err := strictProxyPrivilegeCapture(ctx, t, resources, label)
	if err != nil {
		var unavailable *strictProxyPrivilegeUnavailableError
		if errors.As(err, &unavailable) {
			t.Errorf("%s required privilege visibility: %v", label, unavailable)
		}
		return strictProxyMembershipError(t, err)
	}
	for _, resource := range resources {
		expected := baseline[resource.name]
		if profile != "baseline" {
			expected = strictProxyPrivilegeExpected(expected, profile, resource.scheduling)
		}
		missing, unexpected := strictProxyPrivilegeDifference(actual[resource.name], expected)
		if len(missing) != 0 || len(unexpected) != 0 {
			t.Errorf("%s %s privilege delta: missing %v unexpected %v; actual %v expected %v", label, resource.name, missing, unexpected, actual[resource.name], expected)
			return fmt.Errorf("privilege matrix differs on %s", resource.name)
		}
	}
	return nil
}

func strictProxyPrivilegeRun(ctx context.Context, t *harness.T) error {
	if t.Feats.ScheduleInboxURL == "" || t.Feats.ScheduleOutboxURL == "" {
		return sharingUnsupported("owner scheduling Inbox and Outbox are unavailable")
	}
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
		t.Errorf("19i.3 proxy read/write child principals are unavailable")
		return fmt.Errorf("proxy children missing")
	}
	membership := &strictProxyMembershipFixture{owner: ownPrincipal(t), user2: user2, read: read, write: write}
	if err := strictProxyMembershipCapture(ctx, t, membership); err != nil {
		return err
	}
	defer func() {
		if membership.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := strictProxyMembershipCleanup(cleanupCtx, t, membership, "19i.3 deferred cleanup"); err != nil {
			t.Errorf("19i.3 deferred cleanup: %v", err)
		}
	}()
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.3 baseline"); err != nil {
		return err
	}
	calendar := mkCal(ctx, t, "strict-proxy-privilege-matrix", "VEVENT")
	resources := []strictProxyPrivilegeResource{{name: "calendar", path: "/" + calendar}, {name: "inbox", path: t.Feats.ScheduleInboxURL, scheduling: true}, {name: "outbox", path: t.Feats.ScheduleOutboxURL, scheduling: true}}
	baseline, err := strictProxyPrivilegeCapture(ctx, t, resources, "19i.3 non-proxy baseline")
	if err != nil {
		var unavailable *strictProxyPrivilegeUnavailableError
		if errors.As(err, &unavailable) {
			return harness.NotApplicablef("19i.3 non-proxy privilege baseline is inconclusive: %v", unavailable)
		}
		return strictProxyMembershipError(t, err)
	}
	if err := strictProxyMembershipApply(ctx, t, read, append(strictProxyMembershipIsolated(membership, read), user2), "19i.3 read-proxy add"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, resources, baseline, "read", "19i.3 read-proxy"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.3 read-reset"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, resources, baseline, "baseline", "19i.3 read-reset baseline"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, write, append(strictProxyMembershipIsolated(membership, write), user2), "19i.3 write-proxy add"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, resources, baseline, "write", "19i.3 write-proxy"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.3 write-reset"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, resources, baseline, "baseline", "19i.3 write-reset baseline"); err != nil {
		return err
	}
	if err := strictProxyMembershipCleanup(ctx, t, membership, "19i.3 cleanup"); err != nil {
		return err
	}
	membership.cleaned = true
	t.Notef("19i.3 exact non-proxy/read/write privilege deltas and baseline restoration completed on calendar, Inbox, and Outbox")
	return nil
}
