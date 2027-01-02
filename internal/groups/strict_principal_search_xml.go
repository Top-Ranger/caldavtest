package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictPrincipalSearchProperty struct {
	space  string
	local  string
	prefix string
}

type strictPrincipalSearchValue struct {
	status     int
	present    bool
	node       *strictXMLNode
	segments   []string
	raw        string
	namespaces map[string]string
}

type strictPrincipalSearchFixture struct {
	property  strictPrincipalSearchProperty
	principal string
	client    *client.Client
	baseline  strictPrincipalSearchValue
	match     string
	restored  bool
}

type strictPrincipalSearchCollection struct {
	path       string
	properties []strictPrincipalSearchProperty
}

type strictPrincipalSearchCriterion struct {
	properties []strictPrincipalSearchProperty
	match      string
}

type strictPrincipalSearchResult struct {
	responses map[string]*strictXMLNode
}

type strictPrincipalSearchRun struct {
	fixtures []*strictPrincipalSearchFixture
	cleaned  bool
}

func strictPrincipalSearchFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictPrincipalSearchKey(space, local string) string {
	return space + "\x00" + local
}

func strictPrincipalSearchPropertyKey(property strictPrincipalSearchProperty) string {
	return strictPrincipalSearchKey(property.space, property.local)
}

func strictPrincipalSearchEmptyProperty(property strictPrincipalSearchProperty) string {
	return `<` + property.prefix + `:` + property.local + ` xmlns:` + property.prefix + `="` + xmlEsc(property.space) + `"/>`
}

func strictPrincipalSearchValueProperty(property strictPrincipalSearchProperty, inner string) string {
	return `<` + property.prefix + `:` + property.local + ` xmlns:` + property.prefix + `="` + xmlEsc(property.space) + `">` + inner + `</` + property.prefix + `:` + property.local + `>`
}

func strictPrincipalSearchResolveAgainst(cl *client.Client, base *url.URL, href string) (string, error) {
	reference, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", err
	}
	resolved := base.ResolveReference(reference)
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	if resolved.Scheme != root.Scheme || resolved.Host != root.Host || resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.User != nil || resolved.Fragment != "" || resolved.RawQuery != "" || resolved.ForceQuery {
		return "", fmt.Errorf("cross-origin or non-HTTP principal search href %q", href)
	}
	if resolved.Path == "" {
		return "", fmt.Errorf("empty principal search href %q", href)
	}
	return resolved.EscapedPath(), nil
}

func strictPrincipalSearchResolve(cl *client.Client, href string) (string, error) {
	base, err := url.Parse(cl.Base())
	if err != nil {
		return "", err
	}
	return strictPrincipalSearchResolveAgainst(cl, base, href)
}

func strictPrincipalSearchResolveResponse(cl *client.Client, response *client.Response, href string) (string, error) {
	if response != nil && response.URL != nil {
		return strictPrincipalSearchResolveAgainst(cl, response.URL, href)
	}
	return strictPrincipalSearchResolve(cl, href)
}

func strictSingleTargetResponse(cl *client.Client, response *client.Response, label string) (*strictXMLNode, string, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, "", fmt.Errorf("%s returned malformed XML: %w", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, "", fmt.Errorf("%s response root is not DAV:multistatus", label)
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return nil, "", fmt.Errorf("%s returned %d responses, want exactly one", label, len(responses))
	}
	hrefs := strictXMLChildren(responses[0], davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return nil, "", fmt.Errorf("%s target requires one nonempty DAV:href", label)
	}
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, strictXMLText(hrefs[0]))
	if err != nil {
		return nil, "", err
	}
	return responses[0], resolved, nil
}

func strictPrincipalSearchResolveResource(cl *client.Client, resource, href string) (string, error) {
	base, err := url.Parse(cl.Base())
	if err != nil {
		return "", err
	}
	reference, err := url.Parse(resource)
	if err != nil {
		return "", err
	}
	return strictPrincipalSearchResolveAgainst(cl, base.ResolveReference(reference), href)
}

func strictPrincipalSearchNamespaces(body []byte) map[string]string {
	namespaces := map[string]string{}
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return namespaces
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attribute := range start.Attr {
			if attribute.Name.Space == "xmlns" {
				namespaces[attribute.Name.Local] = attribute.Value
			} else if attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
				namespaces[""] = attribute.Value
			}
		}
		return namespaces
	}
}

func strictPrincipalSearchPropPatch(raw string, namespaces map[string]string, remove bool) []byte {
	keys := make([]string, 0, len(namespaces))
	for prefix := range namespaces {
		keys = append(keys, prefix)
	}
	sort.Strings(keys)
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:"`)
	for _, prefix := range keys {
		if prefix == "D" && namespaces[prefix] == davNamespace {
			continue
		}
		if prefix == "" {
			body.WriteString(` xmlns="` + xmlEsc(namespaces[prefix]) + `"`)
		} else {
			body.WriteString(` xmlns:` + prefix + `="` + xmlEsc(namespaces[prefix]) + `"`)
		}
	}
	body.WriteString(`>`)
	if remove {
		body.WriteString(`<D:remove><D:prop>`)
	} else {
		body.WriteString(`<D:set><D:prop>`)
	}
	body.WriteString(raw)
	if remove {
		body.WriteString(`</D:prop></D:remove>`)
	} else {
		body.WriteString(`</D:prop></D:set>`)
	}
	body.WriteString(`</D:propertyupdate>`)
	return []byte(body.String())
}

func strictPrincipalSearchWalkSegments(decoder *xml.Decoder) ([]string, error) {
	var segments []string
	var text strings.Builder
	flush := func() {
		if text.Len() != 0 {
			segments = append(segments, text.String())
			text.Reset()
		}
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			flush()
			children, err := strictPrincipalSearchWalkSegments(decoder)
			if err != nil {
				return nil, err
			}
			segments = append(segments, children...)
		case xml.CharData:
			text.WriteString(string(value))
		case xml.EndElement:
			flush()
			return segments, nil
		}
	}
}

func strictPrincipalSearchSegments(raw string) ([]string, error) {
	decoder := xml.NewDecoder(strings.NewReader(raw))
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			return strictPrincipalSearchWalkSegments(decoder)
		case xml.CharData:
			if strings.TrimSpace(string(value)) != "" {
				return nil, fmt.Errorf("character data outside the property root")
			}
		}
	}
}

func strictPrincipalSearchNonemptySegments(segments []string) []string {
	var output []string
	for _, segment := range segments {
		if strings.TrimSpace(segment) != "" {
			output = append(output, segment)
		}
	}
	return output
}

func strictPrincipalSearchSegmentsEqual(a, b []string) bool {
	a = strictPrincipalSearchNonemptySegments(a)
	b = strictPrincipalSearchNonemptySegments(b)
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func strictPrincipalSearchValueEqual(a, b strictPrincipalSearchValue) bool {
	return a.status == b.status && a.present == b.present && strictNotificationXMLEqual(a.node, b.node) && strictPrincipalSearchSegmentsEqual(a.segments, b.segments)
}

func strictPrincipalSearchSimpleValue(value strictPrincipalSearchValue, match string) bool {
	segments := strictPrincipalSearchNonemptySegments(value.segments)
	return value.present && len(segments) == 1 && segments[0] == match && value.node != nil && len(value.node.Children) == 0
}

func strictPrincipalSearchMixedValue(value strictPrincipalSearchValue, matches []string) bool {
	return value.present && strictPrincipalSearchSegmentsEqual(value.segments, matches) && value.node != nil && len(value.node.Children) == 1
}

func strictPrincipalSearchPropertyStatus(body []byte, principal string, property strictPrincipalSearchProperty) (int, *strictXMLNode, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return 0, nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return 0, nil, fmt.Errorf("response root is not DAV:multistatus")
	}
	var target *strictXMLNode
	matches := 0
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if strictSameHref(href, principal) {
			matches++
			target = response
		}
	}
	if matches != 1 || target == nil {
		return 0, nil, fmt.Errorf("target response count = %d, want 1", matches)
	}
	code := 0
	var propertyNode *strictXMLNode
	propstats := 0
	for _, propstat := range strictXMLChildren(target, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		node := strictXMLFirst(prop, property.space, property.local)
		if node == nil {
			continue
		}
		propstats++
		propertyNode = node
		code, err = dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return 0, nil, err
		}
	}
	if propstats != 1 {
		return 0, nil, fmt.Errorf("property propstat count = %d, want 1", propstats)
	}
	return code, propertyNode, nil
}

func strictPrincipalSearchReadProperty(ctx context.Context, t *harness.T, cl *client.Client, principal string, property strictPrincipalSearchProperty, label string) (strictPrincipalSearchValue, error) {
	value := strictPrincipalSearchValue{}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: principal, Body: dav.PropfindBody(false, strictPrincipalSearchEmptyProperty(property)), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return value, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return value, strictPrincipalSearchFail(t, label, fmt.Errorf("returned HTTP %d", response.Status))
	}
	code, node, err := strictPrincipalSearchPropertyStatus(response.Body, principal, property)
	if err != nil {
		return value, strictPrincipalSearchFail(t, label, err)
	}
	value.status = code
	value.present = code == http.StatusOK
	value.node = node
	value.namespaces = strictPrincipalSearchNamespaces(response.Body)
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return value, strictPrincipalSearchFail(t, label, err)
	}
	responseNode := strictResponse(t, multistatus, principal, label)
	propstat := strictPropstat(responseNode, property.space, property.local, code)
	if propstat == nil {
		return value, strictPrincipalSearchFail(t, label, fmt.Errorf("omitted raw property value"))
	}
	value.raw = propstat.Prop.InnerXML
	value.segments, err = strictPrincipalSearchSegments(value.raw)
	if err != nil {
		return value, strictPrincipalSearchFail(t, label, err)
	}
	return value, nil
}

func strictPrincipalSearchWriteProperty(ctx context.Context, t *harness.T, cl *client.Client, principal string, property strictPrincipalSearchProperty, raw string, namespaces map[string]string, remove bool, label string) (bool, strictPrincipalSearchValue, error) {
	before, err := strictPrincipalSearchReadProperty(ctx, t, cl, principal, property, label+" preflight")
	if err != nil {
		return false, strictPrincipalSearchValue{}, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPPATCH", Path: principal, Body: strictPrincipalSearchPropPatch(raw, namespaces, remove), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return false, strictPrincipalSearchValue{}, err
	}
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status <= 499 {
		after, readErr := strictPrincipalSearchReadProperty(ctx, t, cl, principal, property, label+" refused read-back")
		if readErr != nil {
			return false, after, readErr
		}
		if !strictPrincipalSearchValueEqual(before, after) {
			return false, after, strictPrincipalSearchFail(t, label, fmt.Errorf("refused with HTTP %d but mutated the property", response.Status))
		}
		return false, after, nil
	}
	if response.Status != http.StatusMultiStatus {
		return false, strictPrincipalSearchValue{}, strictPrincipalSearchFail(t, label, fmt.Errorf("returned HTTP %d, want 207 or a refused 4xx", response.Status))
	}
	code, _, err := strictPrincipalSearchPropertyStatus(response.Body, principal, property)
	if err != nil {
		return false, strictPrincipalSearchValue{}, strictPrincipalSearchFail(t, label, err)
	}
	after, err := strictPrincipalSearchReadProperty(ctx, t, cl, principal, property, label+" read-back")
	if err != nil {
		return false, after, err
	}
	if code == http.StatusOK {
		return true, after, nil
	}
	if code >= 200 && code < 300 {
		return false, after, strictPrincipalSearchFail(t, label, fmt.Errorf("returned unexpected successful propstat %d", code))
	}
	if code >= 400 && code <= 499 {
		if !strictPrincipalSearchValueEqual(before, after) {
			return false, after, strictPrincipalSearchFail(t, label, fmt.Errorf("returned failing propstat %d but mutated the property", code))
		}
		return false, after, nil
	}
	return false, after, strictPrincipalSearchFail(t, label, fmt.Errorf("returned failing propstat %d", code))
}

func strictPrincipalSearchRestoreFixture(ctx context.Context, t *harness.T, fixture *strictPrincipalSearchFixture, label string) error {
	if fixture.restored {
		return nil
	}
	raw := fixture.baseline.raw
	remove := !fixture.baseline.present
	if remove {
		raw = strictPrincipalSearchEmptyProperty(fixture.property)
	}
	accepted, after, err := strictPrincipalSearchWriteProperty(ctx, t, fixture.client, fixture.principal, fixture.property, raw, fixture.baseline.namespaces, remove, label)
	if err != nil {
		return err
	}
	if !accepted {
		t.Errorf("%s was refused", label)
		return fmt.Errorf("fixture restoration refused")
	}
	if !strictPrincipalSearchValueEqual(after, fixture.baseline) {
		t.Errorf("%s read-back differs from the original value", label)
		return fmt.Errorf("fixture restoration differs")
	}
	fixture.restored = true
	return nil
}

func strictPrincipalSearchRestoreAll(ctx context.Context, t *harness.T, run *strictPrincipalSearchRun, label string) error {
	var first error
	for index := len(run.fixtures) - 1; index >= 0; index-- {
		if err := strictPrincipalSearchRestoreFixture(ctx, t, run.fixtures[index], label); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func strictPrincipalSearchProbeFixture(ctx context.Context, t *harness.T, cl *client.Client, principal string, property strictPrincipalSearchProperty, token, label string) (*strictPrincipalSearchFixture, error) {
	baseline, err := strictPrincipalSearchReadProperty(ctx, t, cl, principal, property, label+" baseline")
	if err != nil {
		return nil, err
	}
	if baseline.status != http.StatusOK && baseline.status != http.StatusNotFound {
		t.Notef("%s baseline propstat %d makes the fixture inapplicable", label, baseline.status)
		return nil, nil
	}
	fixture := &strictPrincipalSearchFixture{property: property, principal: principal, client: cl, baseline: baseline, match: token}
	accepted, after, err := strictPrincipalSearchWriteProperty(ctx, t, cl, principal, property, strictPrincipalSearchValueProperty(property, xmlEsc(token)), nil, false, label+" writability probe")
	if err != nil {
		cleanupCtx, cancel := harness.CleanupContext(ctx, 10*time.Second)
		defer cancel()
		if restoreErr := strictPrincipalSearchRestoreFixture(cleanupCtx, t, fixture, label+" probe error restoration"); restoreErr != nil {
			t.Errorf("%s probe error restoration: %v", label, restoreErr)
		}
		return nil, err
	}
	if !accepted {
		t.Notef("%s writable fixture probe was refused without mutation", label)
		return nil, nil
	}
	if !strictPrincipalSearchSimpleValue(after, token) {
		t.Notef("%s normalized the probe value; the full-value fixture is inapplicable and original state is being restored", label)
		if err := strictPrincipalSearchRestoreFixture(ctx, t, fixture, label+" unsuitable probe restore"); err != nil {
			return nil, err
		}
		return nil, nil
	}
	return fixture, nil
}

func strictPrincipalSearchSetSimple(ctx context.Context, t *harness.T, fixture *strictPrincipalSearchFixture, token, label string) (bool, error) {
	accepted, after, err := strictPrincipalSearchWriteProperty(ctx, t, fixture.client, fixture.principal, fixture.property, strictPrincipalSearchValueProperty(fixture.property, xmlEsc(token)), nil, false, label)
	if err != nil {
		return false, err
	}
	if !accepted {
		t.Notef("%s became unavailable without mutation; dependent profile is skipped", label)
		return false, nil
	}
	if !strictPrincipalSearchSimpleValue(after, token) {
		t.Errorf("%s read-back does not contain the exact full-value fixture", label)
		return false, fmt.Errorf("simple fixture read-back differs")
	}
	fixture.match = token
	return true, nil
}

func strictPrincipalSearchSetMixed(ctx context.Context, t *harness.T, fixture *strictPrincipalSearchFixture, matches []string, label string) (bool, error) {
	inner := xmlEsc(matches[0]) + `<` + fixture.property.prefix + `:child>` + xmlEsc(matches[1]) + `</` + fixture.property.prefix + `:child>` + xmlEsc(matches[2])
	accepted, after, err := strictPrincipalSearchWriteProperty(ctx, t, fixture.client, fixture.principal, fixture.property, strictPrincipalSearchValueProperty(fixture.property, inner), nil, false, label)
	if err != nil {
		return false, err
	}
	if !accepted {
		return false, nil
	}
	if !strictPrincipalSearchMixedValue(after, matches) {
		t.Notef("%s normalized or rejected the mixed-content shape; that fixture is inapplicable", label)
		return false, nil
	}
	return true, nil
}

func strictPrincipalSearchDiscoverCollection(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (strictPrincipalSearchCollection, error) {
	collection := strictPrincipalSearchCollection{path: path}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-search-property-set xmlns:D="DAV:"/>`)
	response, err := cl.Do(ctx, client.Request{Method: "REPORT", Path: path, Body: body, Headers: map[string]string{"Depth": "0", "Accept-Language": "en", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return collection, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return collection, fmt.Errorf("%s returned HTTP %d, want 200", label, response.Status)
	}
	strictExpectPrincipalSearchPropertySet(t, label, response)
	root, err := strictParseXML(response.Body)
	if err != nil {
		return collection, err
	}
	seen := map[string]bool{}
	for _, entry := range strictXMLChildren(root, davNamespace, "principal-search-property") {
		prop := strictXMLFirst(entry, davNamespace, "prop")
		if prop == nil || len(prop.Children) != 1 {
			return collection, fmt.Errorf("%s returned an invalid searchable property entry", label)
		}
		node := prop.Children[0]
		property := strictPrincipalSearchProperty{space: node.Name.Space, local: node.Name.Local, prefix: fmt.Sprintf("P%d", len(collection.properties))}
		if property.space == davNamespace {
			property.prefix = "D"
		}
		key := strictPrincipalSearchPropertyKey(property)
		if !seen[key] {
			seen[key] = true
			collection.properties = append(collection.properties, property)
		}
	}
	return collection, nil
}

func strictPrincipalSearchBody(criteria []strictPrincipalSearchCriterion, returnProperties []strictPrincipalSearchProperty, applyTo bool) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:principal-property-search xmlns:D="DAV:">`)
	for _, criterion := range criteria {
		body.WriteString(`<D:property-search><D:prop>`)
		for _, property := range criterion.properties {
			body.WriteString(strictPrincipalSearchEmptyProperty(property))
		}
		body.WriteString(`</D:prop><D:match>` + xmlEsc(criterion.match) + `</D:match></D:property-search>`)
	}
	if len(returnProperties) != 0 {
		body.WriteString(`<D:prop>`)
		for _, property := range returnProperties {
			body.WriteString(strictPrincipalSearchEmptyProperty(property))
		}
		body.WriteString(`</D:prop>`)
	}
	if applyTo {
		body.WriteString(`<D:apply-to-principal-collection-set/>`)
	}
	body.WriteString(`</D:principal-property-search>`)
	return []byte(body.String())
}

func strictPrincipalSearchReport(ctx context.Context, t *harness.T, cl *client.Client, collection, label string, criteria []strictPrincipalSearchCriterion, returnProperties []strictPrincipalSearchProperty, applyTo bool) (strictPrincipalSearchResult, error) {
	result := strictPrincipalSearchResult{responses: map[string]*strictXMLNode{}}
	path, err := strictPrincipalSearchResolve(cl, collection)
	if err != nil {
		return result, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "REPORT", Path: path, Body: strictPrincipalSearchBody(criteria, returnProperties, applyTo), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return result, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return result, strictPrincipalSearchFail(t, label, fmt.Errorf("returned HTTP %d, want 207", response.Status))
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return result, strictPrincipalSearchFail(t, label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return result, strictPrincipalSearchFail(t, label, fmt.Errorf("response root is not DAV:multistatus"))
	}
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(responseNode, davNamespace, "href"))
		resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
		if err != nil {
			return result, strictPrincipalSearchFail(t, label, err)
		}
		key := strictHrefPath(resolved)
		if result.responses[key] != nil {
			return result, strictPrincipalSearchFail(t, label, fmt.Errorf("returned duplicate response href %s", href))
		}
		result.responses[key] = responseNode
	}
	return result, nil
}

func strictPrincipalSearchUnion(results ...strictPrincipalSearchResult) strictPrincipalSearchResult {
	union := strictPrincipalSearchResult{responses: map[string]*strictXMLNode{}}
	for _, result := range results {
		for href, response := range result.responses {
			union.responses[href] = response
		}
	}
	return union
}

func strictPrincipalSearchSameHrefs(a, b strictPrincipalSearchResult) bool {
	if len(a.responses) != len(b.responses) {
		return false
	}
	for href := range a.responses {
		if b.responses[href] == nil {
			return false
		}
	}
	return true
}

func strictPrincipalSearchValidateReturns(t *harness.T, result strictPrincipalSearchResult, properties []strictPrincipalSearchProperty, own string, fixture *strictPrincipalSearchFixture, label string) error {
	for href, response := range result.responses {
		for _, property := range properties {
			matches := 0
			code := 0
			var propertyNode *strictXMLNode
			for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
				prop := strictXMLFirst(propstat, davNamespace, "prop")
				node := strictXMLFirst(prop, property.space, property.local)
				if node == nil {
					continue
				}
				matches++
				propertyNode = node
				var err error
				code, err = dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
				if err != nil {
					return err
				}
			}
			if matches != 1 {
				t.Errorf("%s response %s returned %d propstats for {%s}%s, want 1", label, href, matches, property.space, property.local)
				return fmt.Errorf("requested return property omitted")
			}
			if code >= 500 || code < 200 {
				t.Errorf("%s response %s returned invalid propstat %d for {%s}%s", label, href, code, property.space, property.local)
				return fmt.Errorf("invalid return propstat")
			}
			if href == own && fixture != nil && strictPrincipalSearchPropertyKey(property) == strictPrincipalSearchPropertyKey(fixture.property) {
				if code != http.StatusOK || propertyNode == nil || len(propertyNode.Children) != 0 || strictXMLText(propertyNode) != fixture.match {
					t.Errorf("%s own response did not return the exact fixture property with 200", label)
					return fmt.Errorf("fixture return property differs")
				}
			}
		}
	}
	return nil
}

func strictPrincipalSearchRestoreDeferred(ctx context.Context, t *harness.T, run *strictPrincipalSearchRun) {
	if run.cleaned {
		return
	}
	ctx, cancel := harness.CleanupContext(ctx, 20*time.Second)
	defer cancel()
	if err := strictPrincipalSearchRestoreAll(ctx, t, run, "19i.5 deferred fixture restoration"); err != nil {
		t.Errorf("19i.5 deferred fixture restoration: %v", err)
	}
}
