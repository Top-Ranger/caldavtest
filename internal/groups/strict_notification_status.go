package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictNotificationStatusValue struct {
	body     *strictXMLNode
	property *strictXMLNode
	typeName string
}

type strictNotificationStatusScan struct {
	values     map[string]strictNotificationStatusValue
	recognized map[string]int
}

func strictNotificationStatusTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, "20060102T150405Z0700", "20060102T150405-0700"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("notification dtstamp %q is neither RFC 3339 nor compact date-time", value)
}

func strictNotificationStatusTimestamp(value string) error {
	_, err := strictNotificationStatusTime(value)
	return err
}

func strictNotificationStatusParse(body []byte) (*strictSharingNotificationDocument, error) {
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
	if err := strictNotificationStatusTimestamp(stamp.Text); err != nil {
		return nil, err
	}
	typeChild := root.Children[1]
	if typeChild.Name.Space != calendarserverNS || typeChild.Name.Local == "" || typeChild.Name.Local == "dtstamp" {
		return nil, fmt.Errorf("notification type child is invalid")
	}
	return &strictSharingNotificationDocument{typeName: typeChild.Name.Local, typeChild: typeChild}, nil
}

func strictNotificationStatusAttribute(node *strictXMLNode, local string) (string, bool) {
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "" && attribute.Name.Local == local {
			return attribute.Value, true
		}
	}
	return "", false
}

func strictNotificationStatusAttributes(node *strictXMLNode, allowed map[string]bool) error {
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		key := attribute.Name.Space + "\x00" + attribute.Name.Local
		if !allowed[key] {
			return fmt.Errorf("%s contains unexpected attribute {%s}%s", node.Name.Local, attribute.Name.Space, attribute.Name.Local)
		}
	}
	return nil
}

func strictNotificationStatusWebpage(node *strictXMLNode) error {
	if node == nil || len(node.Children) != 0 || len(strictSharingNotificationAttributes(node)) != 0 {
		return fmt.Errorf("DAV:href must be one text value without child elements or attributes")
	}
	value := strings.TrimSpace(strictXMLText(node))
	if _, ok := strictHTTPURL(value); !ok {
		return fmt.Errorf("notification href %q is not an absolute HTTP(S) webpage URI", value)
	}
	return nil
}

func strictNotificationStatusSystem(node *strictXMLNode) error {
	if strings.TrimSpace(node.Text) != "" {
		return fmt.Errorf("systemstatus contains character data outside its children")
	}
	if err := strictNotificationStatusAttributes(node, map[string]bool{"\x00type": true}); err != nil {
		return err
	}
	status := "low"
	if value, present := strictNotificationStatusAttribute(node, "type"); present {
		status = value
	}
	if status != "low" && status != "medium" && status != "high" {
		return fmt.Errorf("systemstatus type %q is not low, medium, or high", status)
	}
	hrefs := strictXMLChildren(node, davNamespace, "href")
	descriptions := strictXMLChildren(node, calendarserverNS, "description")
	if len(hrefs) > 1 || len(descriptions) > 1 || len(hrefs)+len(descriptions) == 0 {
		return fmt.Errorf("systemstatus requires at most one href and description, with at least one present")
	}
	if len(hrefs) == 1 {
		if err := strictNotificationStatusWebpage(hrefs[0]); err != nil {
			return err
		}
	}
	if len(descriptions) == 1 {
		description := descriptions[0]
		if len(description.Children) != 0 {
			return fmt.Errorf("systemstatus description must contain CDATA, not child elements")
		}
		if err := strictNotificationStatusAttributes(description, map[string]bool{"http://www.w3.org/XML/1998/namespace\x00lang": true}); err != nil {
			return err
		}
		for _, attribute := range description.Attr {
			if attribute.Name.Space == "http://www.w3.org/XML/1998/namespace" && attribute.Name.Local == "lang" && strings.TrimSpace(attribute.Value) == "" {
				return fmt.Errorf("systemstatus description xml:lang is empty")
			}
		}
	}
	last := -1
	for _, child := range node.Children {
		rank := -1
		if child.Name.Space == davNamespace && child.Name.Local == "href" {
			rank = 0
		} else if child.Name.Space == calendarserverNS && child.Name.Local == "description" {
			rank = 1
		}
		if rank < 0 || rank < last {
			return fmt.Errorf("systemstatus contains unexpected or out-of-order {%s}%s", child.Name.Space, child.Name.Local)
		}
		last = rank
	}
	return nil
}

func strictNotificationStatusNonnegative(node *strictXMLNode) error {
	if len(node.Children) != 0 || len(strictSharingNotificationAttributes(node)) != 0 {
		return fmt.Errorf("%s must be one integer value", node.Name.Local)
	}
	value := strings.TrimSpace(strictXMLText(node))
	if value == "" {
		return fmt.Errorf("%s is empty, want a nonnegative integer", node.Name.Local)
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return fmt.Errorf("%s value %q is not a nonnegative integer", node.Name.Local, value)
		}
	}
	return nil
}

func strictNotificationStatusQuota(node *strictXMLNode) error {
	if strings.TrimSpace(node.Text) != "" {
		return fmt.Errorf("quota status contains character data outside its children")
	}
	if err := strictNotificationStatusAttributes(node, map[string]bool{}); err != nil {
		return err
	}
	quotas := strictXMLChildren(node, calendarserverNS, "quota")
	if len(quotas) == 0 {
		return fmt.Errorf("quota status contains no CS:quota")
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS || child.Name.Local != "quota" {
			return fmt.Errorf("quota status contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
	}
	for _, quota := range quotas {
		if strings.TrimSpace(quota.Text) != "" {
			return fmt.Errorf("quota contains character data outside its children")
		}
		if err := strictNotificationStatusAttributes(quota, map[string]bool{"\x00type": true}); err != nil {
			return err
		}
		status := "exceeded"
		if value, present := strictNotificationStatusAttribute(quota, "type"); present {
			status = value
		}
		if status != "warning" && status != "exceeded" {
			return fmt.Errorf("quota type %q is not warning or exceeded", status)
		}
		types := strictXMLChildren(quota, calendarserverNS, "quota-type")
		percents := strictXMLChildren(quota, calendarserverNS, "quota-percent-used")
		counts := strictXMLChildren(quota, calendarserverNS, "quota-count")
		hrefs := strictXMLChildren(quota, davNamespace, "href")
		if len(types) != 1 || len(percents) > 1 || len(counts) > 1 || len(hrefs) > 1 {
			return fmt.Errorf("quota requires one quota-type and at most one percent, count, and href")
		}
		for _, percent := range percents {
			if err := strictNotificationStatusNonnegative(percent); err != nil {
				return err
			}
		}
		for _, count := range counts {
			if err := strictNotificationStatusNonnegative(count); err != nil {
				return err
			}
		}
		if len(hrefs) == 1 {
			if err := strictNotificationStatusWebpage(hrefs[0]); err != nil {
				return err
			}
		}
		last := -1
		for _, child := range quota.Children {
			rank := -1
			if child.Name.Space == calendarserverNS {
				switch child.Name.Local {
				case "quota-type":
					rank = 0
				case "quota-percent-used":
					rank = 1
				case "quota-count":
					rank = 2
				}
			} else if child.Name.Space == davNamespace && child.Name.Local == "href" {
				rank = 3
			}
			if rank < 0 || rank < last {
				return fmt.Errorf("quota contains unexpected or out-of-order {%s}%s", child.Name.Space, child.Name.Local)
			}
			last = rank
		}
	}
	return nil
}

func strictNotificationStatusInvite(document *strictSharingNotificationDocument) error {
	switch document.typeName {
	case "invite-notification":
		status, err := strictSharingNotificationStatus(document.typeChild, map[string]bool{"invite-noresponse": true, "invite-deleted": true, "invite-accepted": true, "invite-declined": true})
		if err != nil {
			return err
		}
		document.status = status
		uids := strictXMLChildren(document.typeChild, calendarserverNS, "uid")
		if len(uids) != 1 || strings.TrimSpace(strictXMLText(uids[0])) == "" {
			return fmt.Errorf("invite-notification has %d UID values, want one", len(uids))
		}
		document.uid = strings.TrimSpace(strictXMLText(uids[0]))
		hosts := strictXMLChildren(document.typeChild, calendarserverNS, "hosturl")
		if len(hosts) != 1 {
			return fmt.Errorf("invite-notification has %d hosturl values, want one", len(hosts))
		}
		hrefs := strictXMLChildren(hosts[0], davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return fmt.Errorf("invite-notification hosturl has %d hrefs, want one", len(hrefs))
		}
		document.hostURL = strings.TrimSpace(strictXMLText(hrefs[0]))
	case "invite-reply":
		status, err := strictSharingNotificationStatus(document.typeChild, map[string]bool{"invite-accepted": true, "invite-declined": true})
		if err != nil {
			return err
		}
		document.status = status
		replies := strictXMLChildren(document.typeChild, calendarserverNS, "in-reply-to")
		if len(replies) != 1 || strings.TrimSpace(strictXMLText(replies[0])) == "" {
			return fmt.Errorf("invite-reply has %d in-reply-to values, want one", len(replies))
		}
		document.inReplyTo = strings.TrimSpace(strictXMLText(replies[0]))
	}
	return nil
}

func strictNotificationStatusKnown(space, local string) bool {
	if space != calendarserverNS {
		return false
	}
	switch local {
	case "systemstatus", "quota-status", "quotastatus", "invite-notification", "invite-reply", "resource-change":
		return true
	}
	return false
}

func strictNotificationStatusPropertyType(property *strictXMLNode) (string, string, error) {
	if property == nil || property.Name.Space != calendarserverNS || property.Name.Local != "notificationtype" {
		return "", "", fmt.Errorf("notificationtype property is missing")
	}
	if len(property.Children) != 1 || strings.TrimSpace(property.Text) != "" {
		return "", "", fmt.Errorf("notificationtype has %d children, want one", len(property.Children))
	}
	child := property.Children[0]
	if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return "", "", fmt.Errorf("notificationtype child %s is not empty", child.Name.Local)
	}
	return child.Name.Space, child.Name.Local, nil
}

func strictNotificationStatusScanCollection(ctx context.Context, t *harness.T, cl *client.Client, collection, label string, hrefs map[string]bool, exclude bool) (*strictNotificationStatusScan, error) {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return nil, err
	}
	scan := &strictNotificationStatusScan{values: map[string]strictNotificationStatusValue{}, recognized: map[string]int{}}
	for _, resource := range resources {
		if hrefs != nil && hrefs[resource.href] == exclude {
			continue
		}
		space, local, err := strictNotificationStatusPropertyType(resource.property)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", label, resource.href, err)
		}
		value := strictNotificationStatusValue{property: resource.property, typeName: local}
		if !strictNotificationStatusKnown(space, local) {
			scan.values[resource.href] = value
			continue
		}
		response, err := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("%s %s GET returned HTTP %d", label, resource.href, response.Status)
		}
		document, err := strictNotificationStatusParse(response.Body)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", label, resource.href, err)
		}
		if err := strictSharingCompareNotificationType(document, resource.property); err != nil {
			return nil, fmt.Errorf("%s %s notificationtype: %w", label, resource.href, err)
		}
		switch local {
		case "systemstatus":
			err = strictNotificationStatusSystem(document.typeChild)
		case "quota-status", "quotastatus":
			err = strictNotificationStatusQuota(document.typeChild)
		case "invite-notification", "invite-reply":
			err = strictNotificationStatusInvite(document)
		}
		if err != nil {
			return nil, fmt.Errorf("%s %s %s: %w", label, resource.href, local, err)
		}
		body, err := strictParseXML(response.Body)
		if err != nil {
			return nil, err
		}
		value.body = body
		key := local
		if local == "quota-status" || local == "quotastatus" {
			key = "quota"
		}
		scan.recognized[key]++
		scan.values[resource.href] = value
	}
	return scan, nil
}

func strictNotificationStatusVerifyPreserved(ctx context.Context, cl *client.Client, collection, label string, expected *strictNotificationStatusScan) error {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return err
	}
	current := map[string]strictSharingNotificationResource{}
	for _, resource := range resources {
		current[resource.href] = resource
	}
	hrefs := make([]string, 0, len(expected.values))
	for href := range expected.values {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	for _, href := range hrefs {
		value := expected.values[href]
		resource, ok := current[href]
		if !ok {
			return fmt.Errorf("%s discarded unrelated notification %s", label, href)
		}
		if !strictNotificationXMLEqual(value.property, resource.property) {
			return fmt.Errorf("%s changed unrelated notificationtype %s", label, href)
		}
		if value.body == nil {
			continue
		}
		response, err := strictSharingRequest(ctx, cl, "GET", href, nil, "")
		if err != nil {
			return err
		}
		if response.Status != http.StatusOK {
			return fmt.Errorf("%s unrelated notification %s GET returned HTTP %d", label, href, response.Status)
		}
		body, err := strictParseXML(response.Body)
		if err != nil {
			return fmt.Errorf("%s unrelated notification %s: %w", label, href, err)
		}
		if !strictNotificationXMLEqual(value.body, body) {
			return fmt.Errorf("%s changed unrelated valid notification %s", label, href)
		}
	}
	return nil
}

func strictNotificationStatusMerge(scans ...*strictNotificationStatusScan) (map[string]int, int) {
	recognized := map[string]int{}
	ignored := 0
	for _, scan := range scans {
		for _, value := range scan.values {
			if value.body == nil {
				ignored++
				continue
			}
			name := value.typeName
			if name == "quota-status" || name == "quotastatus" {
				name = "quota"
			}
			recognized[name]++
		}
	}
	return recognized, ignored
}

func strictNotificationStatusError(t *harness.T, err error) error {
	t.Errorf("19h.12a: %v", err)
	return err
}

func strictNotificationStatusRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.ownerNotifications)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.shareeNotifications)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	ownerHrefs := strictSharingNotificationBaseline(ownerResources)
	shareeHrefs := strictSharingNotificationBaseline(shareeResources)
	fixture := &strictSharingNotifyFixture{env: env, batch: "19h.12a", profile: strictSharingNotifyProfile{name: "status-control", access: "read", actorOwner: true}}
	defer func() {
		if fixture.cleaned || fixture.flow == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, fixture.flow); err != nil {
			t.Errorf("19h.12a deferred cleanup: %v", err)
		}
	}()
	ownerBaseline, err := strictNotificationStatusScanCollection(ctx, t, t.Client, env.ownerNotifications, "19h.12a owner baseline", ownerHrefs, false)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	shareeBaseline, err := strictNotificationStatusScanCollection(ctx, t, t.Client2, env.shareeNotifications, "19h.12a sharee baseline", shareeHrefs, false)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	t.Notef("19h.12a specification note: section 5.2.1 names quotastatus while its DTD and examples use quota-status; both forms are recognized and require exact notificationtype agreement")
	if err := strictSharingNotifySetup(ctx, t, fixture); err != nil {
		return err
	}
	ownerNew, err := strictNotificationStatusScanCollection(ctx, t, t.Client, env.ownerNotifications, "19h.12a owner new", fixture.flow.ownerBaseline, true)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	shareeNew, err := strictNotificationStatusScanCollection(ctx, t, t.Client2, env.shareeNotifications, "19h.12a sharee new", fixture.flow.shareeBaseline, true)
	if err != nil {
		return strictNotificationStatusError(t, err)
	}
	if shareeNew.recognized["invite-notification"] == 0 {
		t.Errorf("19h.12a known-type control invitation was not processed after unknown-type filtering")
		return fmt.Errorf("known notification control missing")
	}
	recognized, ignored := strictNotificationStatusMerge(ownerBaseline, shareeBaseline, ownerNew, shareeNew)
	t.Notef("19h.12a processed %d systemstatus, %d quota, %d invite-notification, %d invite-reply, and %d resource-change documents; ignored %d unknown-type notifications during scanning without body reads; unrelated baseline notifications are preserved", recognized["systemstatus"], recognized["quota"], recognized["invite-notification"], recognized["invite-reply"], recognized["resource-change"], ignored)
	if recognized["systemstatus"] == 0 {
		t.Notef("19h.12a no systemstatus notification was present on the configured server; controlled loopback fixtures cover that profile")
	}
	if recognized["quota"] == 0 {
		t.Notef("19h.12a no quota notification was present on the configured server; controlled loopback fixtures cover that profile")
	}
	if ignored == 0 {
		t.Notef("19h.12a no unknown-type notification was present on the configured server; controlled loopback fixtures cover ignore-without-discard behavior")
	}
	if err := strictNotificationStatusVerifyPreserved(ctx, t.Client, env.ownerNotifications, "19h.12a owner pre-cleanup", ownerBaseline); err != nil {
		t.Errorf("%v", err)
		return err
	}
	if err := strictNotificationStatusVerifyPreserved(ctx, t.Client2, env.shareeNotifications, "19h.12a sharee pre-cleanup", shareeBaseline); err != nil {
		t.Errorf("%v", err)
		return err
	}
	if err := strictSharingFlowCleanup(ctx, t, fixture.flow); err != nil {
		t.Errorf("19h.12a cleanup: %v", err)
		return err
	}
	if err := strictNotificationStatusVerifyPreserved(ctx, t.Client, env.ownerNotifications, "19h.12a owner post-cleanup", ownerBaseline); err != nil {
		t.Errorf("%v", err)
		return err
	}
	if err := strictNotificationStatusVerifyPreserved(ctx, t.Client2, env.shareeNotifications, "19h.12a sharee post-cleanup", shareeBaseline); err != nil {
		t.Errorf("%v", err)
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	t.Notef("19h.12a known-type control and baseline preservation verified before and after cleanup")
	return nil
}
