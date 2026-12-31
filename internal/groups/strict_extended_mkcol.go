package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictExtendedMKCOLCaseID = "19b.14-extended-mkcol-properties"

type strictExtendedMKCOLProperty struct {
	space string
	local string
}

var strictExtendedMKCOLRequestedProperties = []strictExtendedMKCOLProperty{
	{space: davNamespace, local: "resourcetype"},
	{space: davNamespace, local: "displayname"},
	{space: testNamespace, local: "order"},
	{space: testNamespace, local: "dead"},
}

func strictExtendedMKCOLPropertyName(property strictExtendedMKCOLProperty) string {
	if property.space == davNamespace {
		return "DAV:" + property.local
	}
	if property.space == testNamespace {
		return "X:" + property.local
	}
	return property.space + ":" + property.local
}

func strictExtendedMKCOLPropertyCreationBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype><D:displayname>first-name</D:displayname><X:order>first</X:order><X:dead attr="v"><X:child>text</X:child></X:dead></D:prop></D:set><D:set><D:prop><D:displayname>second-name</D:displayname><X:order>second</X:order></D:prop></D:set></D:mkcol>`)
}

func strictExtendedMKCOLExpectedDead() (*strictXMLNode, error) {
	root, err := strictParseXML([]byte(`<D:wrapper xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><X:dead attr="v"><X:child>text</X:child></X:dead></D:wrapper>`))
	if err != nil {
		return nil, err
	}
	return strictXMLFirst(root, testNamespace, "dead"), nil
}

func strictExtendedMKCOLMemberSet(hrefs []string) []string {
	normalized := make([]string, 0, len(hrefs))
	for _, href := range hrefs {
		value := strictHrefPath(href)
		if !strings.HasPrefix(value, "/") {
			value = "/" + value
		}
		normalized = append(normalized, value)
	}
	return normalized
}

func strictExtendedMKCOLCheckSuccessBody(t *harness.T, body []byte) {
	if strings.TrimSpace(string(body)) == "" {
		t.Notef("extended MKCOL returned an empty success body; readback verifies every requested property")
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("malformed extended MKCOL success body: %v", err)
		return
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol-response" {
		t.Errorf("extended MKCOL success body root is not DAV:mkcol-response")
		return
	}
	seen := map[strictExtendedMKCOLProperty]bool{}
	valid := true
	for _, propstat := range strictXMLChildren(root, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		matched := false
		for _, requested := range strictExtendedMKCOLRequestedProperties {
			if strictXMLFirst(prop, requested.space, requested.local) != nil {
				seen[requested] = true
				matched = true
			}
		}
		if !matched {
			continue
		}
		status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			t.Errorf("extended MKCOL success propstat has an invalid status: %v", err)
			valid = false
			continue
		}
		if status < 200 || status >= 300 {
			t.Errorf("extended MKCOL success propstat returned HTTP %d for a requested property", status)
			valid = false
		}
	}
	for _, requested := range strictExtendedMKCOLRequestedProperties {
		if !seen[requested] {
			t.Errorf("extended MKCOL success body missing successful propstat for %s", strictExtendedMKCOLPropertyName(requested))
			valid = false
		}
	}
	if valid {
		t.Notef("validated DAV:mkcol-response success propstats for all distinct requested properties")
	}
}

func strictExtendedMKCOLReadback(ctx context.Context, t *harness.T, path string) (bool, error) {
	props := `<D:resourcetype/><D:displayname/><X:order xmlns:X="` + testNamespace + `"/><X:dead xmlns:X="` + testNamespace + `"/>`
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	if response.Status != 207 {
		t.Errorf("extended MKCOL readback PROPFIND returned HTTP %d, want 207", response.Status)
		return false, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("extended MKCOL readback returned malformed XML: %v", err)
		return false, nil
	}
	resourceResponse := strictXMLResponse(root, path)
	if resourceResponse == nil {
		t.Errorf("extended MKCOL readback omitted the exact target response %s", path)
		return false, nil
	}
	valid := true
	resourceType := strictXMLProperty(resourceResponse, davNamespace, "resourcetype", 200)
	if resourceType == nil {
		t.Errorf("extended MKCOL readback missing successful DAV:resourcetype")
		valid = false
	} else {
		collection := strictXMLFirst(resourceType, davNamespace, "collection")
		if len(resourceType.Children) != 1 || collection == nil || strings.TrimSpace(resourceType.Text) != "" || strings.TrimSpace(collection.Text) != "" {
			t.Errorf("extended MKCOL resourcetype must contain only DAV:collection without text or mixed content")
			valid = false
		}
	}
	displayname := strictXMLProperty(resourceResponse, davNamespace, "displayname", 200)
	if displayname == nil {
		t.Errorf("extended MKCOL readback missing successful DAV:displayname")
		valid = false
	} else if value := strictXMLText(displayname); value != "second-name" {
		t.Errorf("extended MKCOL DAV:displayname = %q, want %q after document-order processing", value, "second-name")
		valid = false
	}
	order := strictXMLProperty(resourceResponse, testNamespace, "order", 200)
	if order == nil {
		t.Errorf("extended MKCOL readback missing successful X:order")
		valid = false
	} else if value := strictXMLText(order); value != "second" {
		t.Errorf("extended MKCOL X:order = %q, want %q after document-order processing", value, "second")
		valid = false
	}
	dead := strictXMLProperty(resourceResponse, testNamespace, "dead", 200)
	if dead == nil {
		t.Errorf("extended MKCOL readback missing successful X:dead")
		valid = false
	} else {
		expected, err := strictExtendedMKCOLExpectedDead()
		if err != nil {
			return false, err
		}
		if strictLiveCanonical(dead) != strictLiveCanonical(expected) {
			t.Errorf("extended MKCOL X:dead XML changed during creation")
			valid = false
		}
	}
	return valid, nil
}

func runStrictExtendedMKCOL(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-14")}
	state.sentinel = state.root + "/sentinel.txt"
	defer func() {
		runErr = errors.Join(runErr, strictAlreadyCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, state.root); err != nil {
		return err
	}
	state.rootCreated = true
	if err := putText(ctx, t, state.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	state.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, state.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	state.baseline, err = strictAlreadyCapture(ctx, t, state.root, state.sentinel)
	if err != nil {
		return err
	}
	options, err := t.Fixtures.Options(ctx, state.root)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.14 OPTIONS "+state.root, options)
	if options.Status < 200 || options.Status >= 300 {
		t.Notef("reduced coverage: OPTIONS %s returned HTTP %d, so extended MKCOL support cannot be discovered", state.root, options.Status)
		return fmt.Errorf("OPTIONS %s returned HTTP %d: %w", state.root, options.Status, fixtures.ErrUnsupported)
	}
	if !strictHeaderToken(options.Headers, "DAV", "extended-mkcol") {
		t.Notef("reduced coverage: OPTIONS %s DAV header %q does not advertise extended-mkcol", state.root, options.Headers.Get("DAV"))
		return fmt.Errorf("OPTIONS %s does not advertise extended-mkcol: %w", state.root, fixtures.ErrUnsupported)
	}
	if !strictHeaderToken(options.Headers, "Allow", "MKCOL") {
		t.Notef("reduced coverage: OPTIONS %s Allow header %q omits MKCOL despite advertising extended-mkcol", state.root, options.Headers.Get("Allow"))
	}
	target := state.root + "/extended"
	preflight, err := t.Fixtures.GET(ctx, target)
	if err != nil {
		return err
	}
	if preflight.Status != 404 {
		return fmt.Errorf("fixtures: extended MKCOL target %s preflight GET returned HTTP %d, want 404", target, preflight.Status)
	}
	state.generated = append(state.generated, target)
	t.Fixtures.Track(target)
	created, err := t.Fixtures.Request(ctx, "MKCOL", target, strictExtendedMKCOLPropertyCreationBody(), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.14 extended MKCOL "+target, created)
	if created.Status != http.StatusCreated {
		switch created.Status {
		case http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusFailedDependency:
			t.Notef("reduced coverage: extended MKCOL creation returned HTTP %d; property-failure response analysis is reserved for 19b.15a", created.Status)
			return fmt.Errorf("extended MKCOL creation returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
		case http.StatusUnsupportedMediaType:
			t.Notef("reduced coverage: extended MKCOL returned HTTP 415 for the application/xml request body; standard MKCOL permits refusal of an unsupported body type")
			return fmt.Errorf("extended MKCOL application/xml body returned HTTP 415: %w", fixtures.ErrUnsupported)
		default:
			t.Errorf("extended MKCOL returned HTTP %d, want 201", created.Status)
			return nil
		}
	}
	strictExtendedMKCOLCheckSuccessBody(t, created.Body)
	readbackValid, err := strictExtendedMKCOLReadback(ctx, t, target)
	if err != nil {
		return err
	}
	members, err := strictMemberHrefs(ctx, t, state.root)
	if err != nil {
		return err
	}
	expectedMembers := append(append([]string(nil), state.baseline.Members...), target)
	membersValid := strictHrefSetEqual(strictExtendedMKCOLMemberSet(expectedMembers), strictExtendedMKCOLMemberSet(members))
	if !membersValid {
		t.Errorf("extended MKCOL collection members = %v, want original members plus only %s", members, target)
	}
	if readbackValid && membersValid {
		t.Notef("validated extended MKCOL document order for live DAV:displayname and dead X:order, exact dead XML, collection resourcetype, and namespace membership")
	}
	return nil
}
