package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

var errStrictSharingNotificationNotFound = errors.New("notification not found")

type strictSharingNotificationEnvironment struct {
	sharee              string
	home                string
	ownerNotifications  string
	shareeNotifications string
}

type strictSharingNotificationDocument struct {
	typeName  string
	typeChild *strictXMLNode
	status    string
	uid       string
	hostURL   string
	inReplyTo string
}

type strictSharingNotificationResource struct {
	href     string
	property *strictXMLNode
}

type strictSharingNotificationFlow struct {
	env            *strictSharingNotificationEnvironment
	calendar       string
	token          string
	ownerBaseline  map[string]bool
	shareeBaseline map[string]bool
	ownerSeen      map[string]string
	shareeSeen     map[string]string
	ownerOwned     map[string]bool
	shareeOwned    map[string]bool
	attempted      []string
	mount          string
	cleaned        bool
}

func strictSharingBasePath(cl *client.Client) (string, error) {
	if cl == nil {
		return "", fmt.Errorf("client is unavailable")
	}
	path, err := strictSharingResolvePath(cl, "/", cl.Base())
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path, nil
}

func strictSharingResolvePath(cl *client.Client, base, href string) (string, error) {
	if cl == nil {
		return "", fmt.Errorf("client is unavailable")
	}
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	baseURL, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return "", err
	}
	if !baseURL.IsAbs() {
		baseURL = root.ResolveReference(baseURL)
	}
	reference, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", err
	}
	target := baseURL.ResolveReference(reference)
	if target.Scheme != "http" && target.Scheme != "https" || target.Host == "" || strictAvailabilityOrigin(target) != strictAvailabilityOrigin(root) {
		return "", fmt.Errorf("URL crosses the authenticated origin")
	}
	if target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		return "", fmt.Errorf("URL contains unsupported components")
	}
	_, escaped, err := strictAvailabilityURLPath(target)
	if err != nil {
		return "", err
	}
	if escaped == "" {
		escaped = "/"
	}
	return escaped, nil
}

func strictSharingCollectionPath(cl *client.Client, collection, href string) (string, error) {
	collectionPath, err := strictSharingResolvePath(cl, "/", collection)
	if err != nil {
		return "", err
	}
	candidate, err := strictSharingResolvePath(cl, collection, href)
	if err != nil {
		return "", err
	}
	collectionClean := strings.TrimSuffix(strictHrefPath(collectionPath), "/")
	candidateClean := strictHrefPath(candidate)
	if candidateClean == collectionClean || !strings.HasPrefix(candidateClean, collectionClean+"/") {
		return "", fmt.Errorf("notification href %q is outside collection %q", href, collection)
	}
	return candidate, nil
}

func strictSharingRequest(ctx context.Context, cl *client.Client, method, path string, body []byte, depth string) (*client.Response, error) {
	headers := map[string]string{}
	if body != nil {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	if depth != "" {
		headers["Depth"] = depth
	}
	return cl.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
}

func strictSharingNotificationURL(ctx context.Context, cl *client.Client, principal string) (string, error) {
	principalPath, err := strictSharingResolvePath(cl, "/", principal)
	if err != nil {
		return "", err
	}
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", principalPath, dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return "", err
	}
	if response.Status != http.StatusMultiStatus {
		return "", fmt.Errorf("notification-URL PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return "", err
	}
	responseNode := strictXMLResponse(root, principalPath)
	if responseNode == nil {
		return "", fmt.Errorf("notification-URL response omitted the principal")
	}
	property := strictXMLProperty(responseNode, calendarserverNS, "notification-URL", 200)
	if property == nil {
		if strictXMLProperty(responseNode, calendarserverNS, "notification-URL", 404) != nil {
			return "", nil
		}
		return "", fmt.Errorf("notification-URL property has no successful propstat")
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return "", fmt.Errorf("notification-URL contains %d hrefs, want one nonempty href", len(hrefs))
	}
	return strictSharingResolvePath(cl, principalPath, strictXMLText(hrefs[0]))
}

func strictSharingNotificationResources(ctx context.Context, cl *client.Client, collection string) ([]strictSharingNotificationResource, error) {
	collectionPath, err := strictSharingResolvePath(cl, "/", collection)
	if err != nil {
		return nil, err
	}
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", collectionPath, dav.PropfindBody(false, `<CS:notificationtype xmlns:CS="`+csNS+`"/>`), "1")
	if err != nil {
		return nil, err
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("notification collection PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("notification collection root = {%s}%s", root.Name.Space, root.Name.Local)
	}
	var resources []strictSharingNotificationResource
	seenHrefs := map[string]bool{}
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(responseNode, davNamespace, "href"))
		if href == "" {
			return nil, fmt.Errorf("notification collection returned an empty response href")
		}
		candidate, err := strictSharingResolvePath(cl, collectionPath, href)
		if err != nil {
			return nil, err
		}
		if strictHrefPath(candidate) == strictHrefPath(collectionPath) {
			continue
		}
		candidate, err = strictSharingCollectionPath(cl, collectionPath, candidate)
		if err != nil {
			return nil, err
		}
		if seenHrefs[candidate] {
			return nil, fmt.Errorf("notification collection returned duplicate href %s", candidate)
		}
		seenHrefs[candidate] = true
		resources = append(resources, strictSharingNotificationResource{href: candidate, property: strictXMLProperty(responseNode, calendarserverNS, "notificationtype", 200)})
	}
	return resources, nil
}

func strictSharingNotificationBaseline(resources []strictSharingNotificationResource) map[string]bool {
	baseline := map[string]bool{}
	for _, resource := range resources {
		baseline[resource.href] = true
	}
	return baseline
}

func strictSharingNotificationAttributes(node *strictXMLNode) map[string]string {
	attributes := map[string]string{}
	if node == nil {
		return attributes
	}
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		attributes[attribute.Name.Space+"\x00"+attribute.Name.Local] = attribute.Value
	}
	return attributes
}

func strictSharingNotificationStatus(component *strictXMLNode, allowed map[string]bool) (string, error) {
	status := ""
	for _, child := range component.Children {
		if child.Name.Space != calendarserverNS || !strings.HasPrefix(child.Name.Local, "invite-") {
			continue
		}
		if status != "" {
			return "", fmt.Errorf("%s contains multiple invite statuses", component.Name.Local)
		}
		if !allowed[child.Name.Local] {
			return "", fmt.Errorf("%s contains forbidden status %s", component.Name.Local, child.Name.Local)
		}
		if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
			return "", fmt.Errorf("%s status is not empty", child.Name.Local)
		}
		status = child.Name.Local
	}
	if status == "" {
		return "", fmt.Errorf("%s has no invite status", component.Name.Local)
	}
	return status, nil
}

func strictSharingParseNotification(body []byte) (*strictSharingNotificationDocument, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return nil, err
	}
	if root.Name.Space != calendarserverNS || root.Name.Local != "notification" {
		return nil, fmt.Errorf("notification root = {%s}%s", root.Name.Space, root.Name.Local)
	}
	if len(root.Children) != 2 {
		return nil, fmt.Errorf("notification has %d children, want dtstamp and one type", len(root.Children))
	}
	stamp := root.Children[0]
	if stamp.Name.Space != calendarserverNS || stamp.Name.Local != "dtstamp" || len(stamp.Children) != 0 {
		return nil, fmt.Errorf("notification first child is not CS:dtstamp")
	}
	value := strings.TrimSpace(stamp.Text)
	if err := strictNotificationStatusTimestamp(value); err != nil {
		return nil, fmt.Errorf("notification dtstamp %q is invalid", value)
	}
	typeChild := root.Children[1]
	if typeChild.Name.Space != calendarserverNS || typeChild.Name.Local == "" || typeChild.Name.Local == "dtstamp" {
		return nil, fmt.Errorf("notification type child is invalid")
	}
	document := &strictSharingNotificationDocument{typeName: typeChild.Name.Local, typeChild: typeChild}
	switch document.typeName {
	case "invite-notification":
		document.status, err = strictSharingNotificationStatus(typeChild, map[string]bool{"invite-noresponse": true, "invite-deleted": true, "invite-accepted": true, "invite-declined": true})
		uids := strictXMLChildren(typeChild, calendarserverNS, "uid")
		if len(uids) != 1 || strings.TrimSpace(strictXMLText(uids[0])) == "" {
			return nil, fmt.Errorf("invite-notification has %d UID values, want one", len(uids))
		}
		document.uid = strings.TrimSpace(strictXMLText(uids[0]))
		hosts := strictXMLChildren(typeChild, calendarserverNS, "hosturl")
		if len(hosts) != 1 {
			return nil, fmt.Errorf("invite-notification has %d hosturl values, want one", len(hosts))
		}
		hrefs := strictXMLChildren(hosts[0], davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return nil, fmt.Errorf("invite-notification hosturl has %d hrefs, want one", len(hrefs))
		}
		document.hostURL = strings.TrimSpace(strictXMLText(hrefs[0]))
	case "invite-reply":
		document.status, err = strictSharingNotificationStatus(typeChild, map[string]bool{"invite-accepted": true, "invite-declined": true})
		replies := strictXMLChildren(typeChild, calendarserverNS, "in-reply-to")
		if len(replies) != 1 || strings.TrimSpace(strictXMLText(replies[0])) == "" {
			return nil, fmt.Errorf("invite-reply has %d in-reply-to values, want one", len(replies))
		}
		document.inReplyTo = strings.TrimSpace(strictXMLText(replies[0]))
	}
	if err != nil {
		return nil, err
	}
	return document, nil
}

func strictSharingCompareNotificationType(document *strictSharingNotificationDocument, property *strictXMLNode) error {
	if property == nil || property.Name.Space != calendarserverNS || property.Name.Local != "notificationtype" {
		return fmt.Errorf("notificationtype property is missing")
	}
	if len(property.Children) != 1 || strings.TrimSpace(property.Text) != "" {
		return fmt.Errorf("notificationtype has %d children, want one empty type child", len(property.Children))
	}
	child := property.Children[0]
	if child.Name != document.typeChild.Name {
		return fmt.Errorf("notificationtype child = {%s}%s, want {%s}%s", child.Name.Space, child.Name.Local, document.typeChild.Name.Space, document.typeChild.Name.Local)
	}
	if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return fmt.Errorf("notificationtype child %s is not empty", child.Name.Local)
	}
	want := strictSharingNotificationAttributes(document.typeChild)
	got := strictSharingNotificationAttributes(child)
	if len(got) != len(want) {
		return fmt.Errorf("notificationtype attribute count = %d, want %d", len(got), len(want))
	}
	for name, value := range want {
		if got[name] != value {
			return fmt.Errorf("notificationtype attribute %q = %q, want %q", name, got[name], value)
		}
	}
	return nil
}

func strictSharingPropertyType(property *strictXMLNode) string {
	if property == nil || len(property.Children) != 1 {
		return ""
	}
	child := property.Children[0]
	if child.Name.Space != calendarserverNS {
		return ""
	}
	return child.Name.Local
}

func strictSharingFindNotification(ctx context.Context, cl *client.Client, collection, expectedType, expectedStatus, token string, seen map[string]string, owned map[string]bool) (*strictSharingNotificationDocument, string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		resources, err := strictSharingNotificationResources(ctx, cl, collection)
		if err != nil {
			return nil, "", err
		}
		var document *strictSharingNotificationDocument
		href := ""
		matchedBody := ""
		for _, resource := range resources {
			propertyType := strictSharingPropertyType(resource.property)
			if propertyType != "" && propertyType != expectedType {
				continue
			}
			response, err := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
			if err != nil {
				return nil, "", err
			}
			if response.Status != http.StatusOK {
				continue
			}
			bodyText := string(response.Body)
			if !strings.Contains(bodyText, token) {
				continue
			}
			owned[resource.href] = true
			if seen[resource.href] == bodyText {
				continue
			}
			candidate, err := strictSharingParseNotification(response.Body)
			if err != nil {
				return nil, "", fmt.Errorf("%s: %w", resource.href, err)
			}
			if candidate.typeName != expectedType || candidate.status != expectedStatus {
				continue
			}
			if err := strictSharingCompareNotificationType(candidate, resource.property); err != nil {
				return nil, "", fmt.Errorf("%s: %w", resource.href, err)
			}
			if document != nil {
				return nil, "", fmt.Errorf("multiple notifications match type %s status %s", expectedType, expectedStatus)
			}
			document = candidate
			href = resource.href
			matchedBody = bodyText
		}
		if document != nil {
			seen[href] = matchedBody
			return document, href, nil
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return nil, "", ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	return nil, "", fmt.Errorf("%w: type %s status %s matching %q", errStrictSharingNotificationNotFound, expectedType, expectedStatus, token)
}

func strictSharingNotificationEnvironmentDiscover(ctx context.Context, t *harness.T) (*strictSharingNotificationEnvironment, error) {
	ownerNotifications, err := strictSharingNotificationURL(ctx, t.Client, ownPrincipal(t))
	if err != nil {
		return nil, err
	}
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil {
		return nil, err
	}
	if principal == "" {
		return nil, sharingUnsupported("second-user principal is unavailable")
	}
	shareeNotifications, err := strictSharingNotificationURL(ctx, t.Client2, principal)
	if err != nil {
		return nil, err
	}
	sharee, home, err := strictAvailabilitySecondDiscovery(ctx, t)
	if err != nil {
		return nil, err
	}
	if ownerNotifications == "" || shareeNotifications == "" || sharee == "" || home == "" {
		return nil, sharingUnsupported("sharing notifications, second-user address, or calendar home is unavailable")
	}
	if _, err := strictSharingResolvePath(t.Client2, "/", home); err != nil {
		return nil, err
	}
	return &strictSharingNotificationEnvironment{sharee: sharee, home: home, ownerNotifications: ownerNotifications, shareeNotifications: shareeNotifications}, nil
}

func strictSharingCalendarAllowed(ctx context.Context, t *harness.T, calendar string) error {
	_, response, err := t.Fixtures.Propfind(ctx, calendar, "0", false, `<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`)
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		return fmt.Errorf("allowed-sharing-modes PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	responseNode := strictXMLResponse(root, "/"+calendar)
	if responseNode == nil {
		return fmt.Errorf("allowed-sharing-modes response omitted the calendar")
	}
	property := strictXMLProperty(responseNode, calendarserverNS, "allowed-sharing-modes", 200)
	if property == nil || strictXMLFirst(property, calendarserverNS, "can-be-shared") == nil {
		return sharingUnsupported("calendar does not advertise CS:can-be-shared")
	}
	return nil
}

func strictSharingPostOwner(ctx context.Context, t *harness.T, calendar string, body []byte, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "POST", calendar, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want 2xx", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictSharingRemoveBody(sharee string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><CS:share xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:remove><D:href>` + xmlEsc(sharee) + `</D:href></CS:remove></CS:share>`)
}

func strictSharingReply(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, uid, action string) error {
	home, err := strictSharingResolvePath(t.Client2, "/", flow.env.home)
	if err != nil {
		return err
	}
	response, err := strictSharingRequest(ctx, t.Client2, "POST", home, csInviteReplyBody(flow.env.sharee, uid, "/"+flow.calendar, action), "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.2 invite-reply "+action, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19h.2 invite-reply %s returned HTTP %d", action, response.Status)
		return fmt.Errorf("19h.2 invite-reply %s returned HTTP %d", action, response.Status)
	}
	if action == "decline" {
		return nil
	}
	sharedAs := csSharedAsHref(t, response)
	if sharedAs == "" {
		return fmt.Errorf("19h.2 accept returned no shared-as href")
	}
	mount, ok := sharingMountHref(t, "19h.2 shared-as", flow.env.home, sharedAs)
	if !ok {
		return fmt.Errorf("19h.2 shared-as href is invalid")
	}
	flow.mount = mount
	return nil
}

func strictSharingInspectSharee(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, status string) (*strictSharingNotificationDocument, error) {
	document, _, err := strictSharingFindNotification(ctx, t.Client2, flow.env.shareeNotifications, "invite-notification", status, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("19h.2 %s sharee notification: %v", status, err)
		return nil, err
	}
	host, err := strictSharingResolvePath(t.Client2, flow.env.shareeNotifications, document.hostURL)
	if err != nil {
		t.Errorf("19h.2 %s hosturl: %v", status, err)
		return nil, err
	}
	if strictHrefPath(host) != strictHrefPath("/"+flow.calendar) {
		t.Errorf("19h.2 %s hosturl = %q, want %q", status, host, "/"+flow.calendar)
		return nil, fmt.Errorf("19h.2 %s hosturl differs", status)
	}
	return document, nil
}

func strictSharingInspectOwnerReply(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, status, uid string) error {
	document, _, err := strictSharingFindNotification(ctx, t.Client, flow.env.ownerNotifications, "invite-reply", status, uid, flow.ownerSeen, flow.ownerOwned)
	if errors.Is(err, errStrictSharingNotificationNotFound) {
		t.Notef("SHOULD: owner %s invite-reply notification was not emitted", status)
		return nil
	}
	if err != nil {
		t.Errorf("19h.2 owner %s reply: %v", status, err)
		return err
	}
	if document.inReplyTo != uid {
		t.Errorf("19h.2 owner reply in-reply-to = %q, want %q", document.inReplyTo, uid)
		return fmt.Errorf("19h.2 owner reply correlation differs")
	}
	return nil
}

func strictSharingDeleteVerified(ctx context.Context, cl *client.Client, path, label string) error {
	response, err := strictSharingRequest(ctx, cl, "DELETE", path, nil, "")
	if err != nil {
		return err
	}
	if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
		return fmt.Errorf("%s DELETE returned HTTP %d", label, response.Status)
	}
	check, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	if check.Status == http.StatusNotFound {
		return nil
	}
	probe, probeErr := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if probeErr == nil && probe.Status == http.StatusNotFound {
		return nil
	}
	probeStatus := 0
	if probe != nil {
		probeStatus = probe.Status
	}
	return fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d (%v)", label, check.Status, probeStatus, probeErr)
}

func strictSharingCleanupNotifications(ctx context.Context, cl *client.Client, collection string, baseline, owned map[string]bool, token, label string) error {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return err
	}
	var first error
	for _, resource := range resources {
		if baseline[resource.href] {
			continue
		}
		if !owned[resource.href] {
			response, err := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			if response.Status == http.StatusNotFound {
				continue
			}
			if response.Status != http.StatusOK {
				if first == nil {
					first = fmt.Errorf("%s notification %s GET returned HTTP %d", label, resource.href, response.Status)
				}
				continue
			}
			if !strings.Contains(string(response.Body), token) {
				continue
			}
		}
		if err := strictSharingDeleteVerified(ctx, cl, resource.href, label+" notification "+resource.href); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func strictSharingFlowCleanup(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	remainingAttempts := flow.attempted[:0]
	for _, path := range flow.attempted {
		if err := strictNotificationAbsent(ctx, t.Client2, path); err == nil {
			continue
		}
		if err := strictSharingDeleteVerified(ctx, t.Client2, path, "19h.3 attempted notification creation"); err != nil {
			record(err)
			remainingAttempts = append(remainingAttempts, path)
		}
	}
	flow.attempted = remainingAttempts
	if flow.mount != "" {
		mount, err := strictSharingResolvePath(t.Client2, flow.env.home, flow.mount)
		if err == nil {
			err = strictSharingDeleteVerified(ctx, t.Client2, mount, "19h.2 sharee mount")
		}
		record(err)
		if err == nil {
			flow.mount = ""
		}
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "DELETE", flow.calendar, nil, nil)
	if err != nil {
		record(err)
	} else if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
		record(fmt.Errorf("19h.2 owner calendar DELETE returned HTTP %d", response.Status))
	} else {
		check, checkErr := t.Fixtures.GET(ctx, flow.calendar)
		if checkErr != nil {
			record(checkErr)
		} else if check.Status != http.StatusNotFound {
			_, probe, probeErr := t.Fixtures.Propfind(ctx, flow.calendar, "0", false, "<D:resourcetype/>")
			if probeErr != nil && (probe == nil || probe.Status != http.StatusNotFound) {
				record(probeErr)
			} else if probe != nil && probe.Status != http.StatusNotFound {
				record(fmt.Errorf("19h.2 owner calendar remains: GET %d PROPFIND %d", check.Status, probe.Status))
			}
		}
	}
	record(strictSharingCleanupNotifications(ctx, t.Client2, flow.env.shareeNotifications, flow.shareeBaseline, flow.shareeOwned, flow.token, "19h.2 sharee"))
	record(strictSharingCleanupNotifications(ctx, t.Client, flow.env.ownerNotifications, flow.ownerBaseline, flow.ownerOwned, flow.token, "19h.2 owner"))
	return first
}

func strictSharingNotificationFlowRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, name string) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharing-notification-"+name, "VEVENT")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.shareeNotifications)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{
		env: env, calendar: calendar, token: t.Fixtures.Path("strict-sharing-notification-" + name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{},
		ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := harness.CleanupContext(ctx, 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.2 deferred cleanup: %v", err)
		}
	}()
	cleanup := func() error {
		err := strictSharingFlowCleanup(ctx, t, flow)
		if err == nil {
			flow.cleaned = true
		}
		return err
	}
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read-write"), "19h.2 initial CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.2 owner invite does not list the sharee")
		return fmt.Errorf("19h.2 owner invite is missing the sharee")
	}
	switch initialStatus {
	case "invite-noresponse", "invite-accepted", "invite-declined":
	default:
		t.Errorf("19h.2 initial invite status = %q", initialStatus)
		return fmt.Errorf("19h.2 initial invite status = %q", initialStatus)
	}
	invitation, err := strictSharingInspectSharee(ctx, t, flow, initialStatus)
	if err != nil {
		return err
	}
	switch name {
	case "initial":
	case "deleted":
		if err := strictSharingPostOwner(ctx, t, calendar, strictSharingRemoveBody(env.sharee), "19h.2 CS:remove"); err != nil {
			return err
		}
		if _, err := strictSharingInspectSharee(ctx, t, flow, "invite-deleted"); err != nil {
			return err
		}
	case "accepted", "declined":
		action := "accept"
		status := "invite-accepted"
		if name == "declined" {
			action = "decline"
			status = "invite-declined"
		}
		if initialStatus == "invite-noresponse" {
			if err := strictSharingReply(ctx, t, flow, invitation.uid, action); err != nil {
				return err
			}
			if err := strictSharingInspectOwnerReply(ctx, t, flow, status, invitation.uid); err != nil {
				return err
			}
		} else if initialStatus != status {
			t.Notef("19h.2 %s profile is inapplicable to an initially %s invite", name, initialStatus)
			break
		} else {
			t.Notef("19h.2 server uses the instant-%s profile; reply is inapplicable", initialStatus)
		}
		if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read"), "19h.2 CS:share update"); err != nil {
			return err
		}
		if _, err := strictSharingInspectSharee(ctx, t, flow, status); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown notification flow %q", name)
	}
	if err := cleanup(); err != nil {
		t.Errorf("19h.2 %s cleanup: %v", name, err)
		return err
	}
	return nil
}

func strictSharingNotificationRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, name := range []string{"initial", "deleted", "accepted", "declined"} {
		if err := strictSharingNotificationFlowRun(ctx, t, env, name); err != nil {
			return err
		}
	}
	return nil
}
