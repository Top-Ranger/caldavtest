package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictCardReportCard struct {
	Path string
	FN   string
}

type strictCardMultigetExpectation struct {
	Path       string
	FN         string
	Success    bool
	ErrorCodes []int
}

func strictCardReportCreateAddressbook(ctx context.Context, t *harness.T, name string) (string, error) {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, name), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody(name), nil)
	if err != nil {
		return "", err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return "", fmt.Errorf("address book report fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return "", fmt.Errorf("address book report MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	return addressbook, nil
}

func strictCardReportVersion(ctx context.Context, t *harness.T, addressbook string) (string, error) {
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return "", err
	}
	return versions[0], nil
}

func strictCardReportPutCard(ctx context.Context, t *harness.T, addressbook, version, name, fn string) (strictCardReportCard, error) {
	random := t.Fixtures.RNG().Uint64()
	uid := fmt.Sprintf("strict-card-report-%s-%x@caldavtest.local", name, random)
	if version == "4.0" {
		uid = fmt.Sprintf("urn:caldavtest:card-report:%s-%x", name, random)
	}
	path := fixtures.JoinPath(addressbook, name+".vcf")
	contentType := strictExtensionVCard3MediaType
	if version == "4.0" {
		contentType = strictExtensionVCard4MediaType
	}
	stored, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictCollationCardBody(version, uid, fn), "CardDAV report fixture "+name)
	if err != nil {
		return strictCardReportCard{}, err
	}
	properties := strictExtensionProperties(stored, "VCARD", "FN")
	if len(properties) != 1 || properties[0].Value != fn {
		t.Errorf("CardDAV report fixture %s: stored FN = %+v, want %q", name, properties, fn)
	}
	return strictCardReportCard{Path: path, FN: fn}, nil
}

func strictCardMultigetBody(hrefs []string) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>`)
	for _, href := range hrefs {
		body.WriteString(`<D:href>` + xmlEsc(href) + `</D:href>`)
	}
	body.WriteString(`</C:addressbook-multiget>`)
	return []byte(body.String())
}

func strictCardReportDataNodes(node *strictXMLNode) []*strictXMLNode {
	if node == nil {
		return nil
	}
	var nodes []*strictXMLNode
	if node.Name.Space == carddavNamespace && node.Name.Local == "address-data" {
		nodes = append(nodes, node)
	}
	for _, child := range node.Children {
		nodes = append(nodes, strictCardReportDataNodes(child)...)
	}
	return nodes
}

func strictCardMultigetValidate(t *harness.T, label string, resp *client.Response, expectations []strictCardMultigetExpectation) bool {
	if !strictExpectStatus(t, label, resp, 207) {
		return false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return false
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
		return false
	}
	responses := map[string]*strictXMLNode{}
	valid := true
	responseCount := 0
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		responseCount++
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if href == "" {
			t.Errorf("%s: response omitted DAV:href", label)
			valid = false
			continue
		}
		path := strictHrefPath(href)
		if responses[path] != nil {
			t.Errorf("%s: duplicate response href %q", label, href)
			valid = false
			continue
		}
		responses[path] = response
	}
	if responseCount != len(expectations) || len(responses) != len(expectations) {
		t.Errorf("%s: response count = %d unique %d, want %d", label, responseCount, len(responses), len(expectations))
		valid = false
	}
	for _, expectation := range expectations {
		path := strictHrefPath(expectation.Path)
		response := responses[path]
		if response == nil {
			t.Errorf("%s: response for %s is missing", label, expectation.Path)
			valid = false
			continue
		}
		dataNodes := strictCardReportDataNodes(response)
		statusText := strictXMLText(strictXMLFirst(response, davNamespace, "status"))
		statusCode := 0
		var statusErr error
		if statusText != "" {
			statusCode, statusErr = dav.StatusCode(statusText)
			if statusErr != nil {
				t.Errorf("%s: %s has invalid response status %q", label, expectation.Path, statusText)
				valid = false
			}
		}
		if expectation.Success {
			if statusText != "" && (statusErr != nil || statusCode < 200 || statusCode >= 300) {
				t.Errorf("%s: accessible %s has response status %q", label, expectation.Path, statusText)
				valid = false
			}
			if len(dataNodes) != 1 || strictXMLProperty(response, carddavNamespace, "address-data", 200) == nil {
				t.Errorf("%s: accessible %s does not have exactly one successful address-data", label, expectation.Path)
				valid = false
				continue
			}
			properties := strictExtensionProperties([]byte(strictXMLText(dataNodes[0])), "VCARD", "FN")
			if len(properties) != 1 || properties[0].Value != expectation.FN {
				t.Errorf("%s: accessible %s FN = %+v, want %q", label, expectation.Path, properties, expectation.FN)
				valid = false
			}
			continue
		}
		if statusText == "" || statusErr != nil {
			t.Errorf("%s: failed href %s lacks a valid response-level DAV:status", label, expectation.Path)
			valid = false
		} else {
			allowed := false
			for _, code := range expectation.ErrorCodes {
				if statusCode == code {
					allowed = true
					break
				}
			}
			if !allowed {
				t.Errorf("%s: failed href %s status = %d, want %v", label, expectation.Path, statusCode, expectation.ErrorCodes)
				valid = false
			} else {
				t.Notef("%s: %s returned per-href HTTP %d", label, expectation.Path, statusCode)
			}
		}
		if len(dataNodes) != 0 {
			t.Errorf("%s: failed href %s leaked %d address-data elements", label, expectation.Path, len(dataNodes))
			valid = false
		}
	}
	return valid
}

func strictCardReportSendMultiget(ctx context.Context, t *harness.T, collection string, hrefs []string, secondUser bool, label string, expectations []strictCardMultigetExpectation) error {
	body := strictCardMultigetBody(hrefs)
	if secondUser {
		resp, err := t.Client2.Do(ctx, client.Request{Method: "REPORT", Path: "/" + strings.TrimPrefix(collection, "/"), Body: body, Headers: map[string]string{"Depth": "0"}})
		if err != nil {
			return err
		}
		strictCardMultigetValidate(t, label, resp, expectations)
		return nil
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", collection, body, map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	strictCardMultigetValidate(t, label, resp, expectations)
	return nil
}

func strictCardReportACL(ctx context.Context, t *harness.T, path, principal, access string) (bool, error) {
	body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + xmlEsc(principal) + `</D:href></D:principal><D:` + access + `><D:privilege><D:read/></D:privilege></D:` + access + `></D:ace></D:acl>`)
	resp, err := t.Fixtures.Request(ctx, "ACL", path, body, nil)
	if err != nil {
		return false, err
	}
	return resp.Status == 200 || resp.Status == 204, nil
}

func strictCardReportInaccessible(ctx context.Context, t *harness.T, target, version string, accessible strictCardReportCard) error {
	denied, err := strictCardReportPutCard(ctx, t, target, version, "denied", "Denied Card")
	if err != nil {
		return err
	}
	principal := userBPrincipal(ctx, t)
	if principal == "" {
		t.Notef("inaccessible multiget variant skipped: second-user principal is unavailable")
		return nil
	}
	granted, err := strictCardReportACL(ctx, t, target, principal, "grant")
	if err != nil {
		return err
	}
	deniedACL, err := strictCardReportACL(ctx, t, denied.Path, principal, "deny")
	if err != nil {
		return err
	}
	if !granted || !deniedACL {
		t.Notef("inaccessible multiget variant skipped: ACL fixture was not accepted")
		return nil
	}
	accessibleGET, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: accessible.Path})
	if err != nil {
		return err
	}
	if accessibleGET.Status != 200 {
		t.Notef("inaccessible multiget variant skipped: second-user accessible control returned HTTP %d", accessibleGET.Status)
		return nil
	}
	deniedGET, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: denied.Path})
	if err != nil {
		return err
	}
	if deniedGET.Status != 403 && deniedGET.Status != 404 {
		t.Notef("inaccessible multiget variant skipped: second-user denied control returned HTTP %d", deniedGET.Status)
		return nil
	}
	return strictCardReportSendMultiget(ctx, t, target, []string{accessible.Path, denied.Path}, true, "CardDAV multiget inaccessible member", []strictCardMultigetExpectation{
		{Path: accessible.Path, FN: accessible.FN, Success: true},
		{Path: denied.Path, ErrorCodes: []int{403, 404}},
	})
}

func strictRunCardMultiget(ctx context.Context, t *harness.T) error {
	target, err := strictCardReportCreateAddressbook(ctx, t, "strict-multiget-target")
	if err != nil {
		return err
	}
	targetVersion, err := strictCardReportVersion(ctx, t, target)
	if err != nil {
		return err
	}
	other, err := strictCardReportCreateAddressbook(ctx, t, "strict-multiget-other")
	if err != nil {
		return err
	}
	otherVersion, err := strictCardReportVersion(ctx, t, other)
	if err != nil {
		return err
	}
	first, err := strictCardReportPutCard(ctx, t, target, targetVersion, "first", "First Card")
	if err != nil {
		return err
	}
	second, err := strictCardReportPutCard(ctx, t, target, targetVersion, "second", "Second Card")
	if err != nil {
		return err
	}
	outside, err := strictCardReportPutCard(ctx, t, other, otherVersion, "outside", "Outside Card")
	if err != nil {
		return err
	}
	if err := strictCardReportSendMultiget(ctx, t, target, []string{first.Path, second.Path}, false, "CardDAV multiget accessible control", []strictCardMultigetExpectation{
		{Path: first.Path, FN: first.FN, Success: true},
		{Path: second.Path, FN: second.FN, Success: true},
	}); err != nil {
		return err
	}
	missing := fixtures.JoinPath(target, "missing.vcf")
	if err := strictCardReportSendMultiget(ctx, t, target, []string{first.Path, missing}, false, "CardDAV multiget missing member", []strictCardMultigetExpectation{
		{Path: first.Path, FN: first.FN, Success: true},
		{Path: missing, ErrorCodes: []int{404}},
	}); err != nil {
		return err
	}
	if err := strictCardReportSendMultiget(ctx, t, target, []string{first.Path, outside.Path}, false, "CardDAV multiget outside collection", []strictCardMultigetExpectation{
		{Path: first.Path, FN: first.FN, Success: true},
		{Path: outside.Path, ErrorCodes: []int{403, 404}},
	}); err != nil {
		return err
	}
	absoluteOutside := strings.TrimRight(t.Client.Root(), "/") + outside.Path
	if err := strictCardReportSendMultiget(ctx, t, target, []string{absoluteOutside}, false, "CardDAV multiget absolute outside href", []strictCardMultigetExpectation{
		{Path: outside.Path, ErrorCodes: []int{403, 404}},
	}); err != nil {
		return err
	}
	if t.Feats.HasACL && t.Feats.HasSecondUser && t.Client2 != nil {
		return strictCardReportInaccessible(ctx, t, target, targetVersion, first)
	}
	t.Notef("inaccessible multiget variant skipped: ACL and a second user are required")
	return nil
}

func registerStrictCardMultiget(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-multiget",
		Cases: []harness.Case{
			{
				ID: "19e.4a-carddav-multiget-href-errors", Group: "strict-carddav-multiget", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardMultiget,
			},
		},
	})
}
