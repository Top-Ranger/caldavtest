package groups

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictLegacyExpectReportError(t *harness.T, label string, resp *client.Response, space, local string) {
	strictExpectErrorIn(t, label, resp, space, local, 403, 409)
	strictExpectNoReportResponses(t, label, resp.Body)
}

func strictLegacyExpectHTTPReportError(t *harness.T, label string, resp *client.Response, status int) {
	strictExpectStatus(t, label, resp, status)
	strictExpectNoReportResponses(t, label, resp.Body)
	if status == 400 && strings.Contains(string(resp.Body), "BEGIN:VFREEBUSY") {
		t.Errorf("%s: rejected free-busy query returned a VFREEBUSY result", label)
	}
}

func strictLegacyAbsent(ctx context.Context, t *harness.T, label, path string) error {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if resp.Status == 404 {
		return nil
	}
	if resp.Status == 200 {
		t.Errorf("%s: rejected target remains readable with HTTP 200", label)
		return nil
	}
	propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	if propfind.Status != 404 {
		t.Errorf("%s: target GET returned HTTP %d and PROPFIND returned HTTP %d, want 404", label, resp.Status, propfind.Status)
	}
	return nil
}

func strictLegacyPutAbsent(ctx context.Context, t *harness.T, label, path string, body []byte, contentType, space, local string, statuses ...int) error {
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": contentType})
	if err != nil {
		return err
	}
	if local == "" {
		strictExpectStatus(t, label, resp, statuses...)
	} else {
		strictExpectErrorIn(t, label, resp, space, local, statuses...)
	}
	return strictLegacyAbsent(ctx, t, label, path)
}

func strictLegacyCaptureState(ctx context.Context, t *harness.T, path, depth string, extra ...string) (map[string]string, error) {
	properties := []string{"<D:resourcetype/>", "<D:getetag/>", "<D:displayname/>"}
	properties = append(properties, extra...)
	ms, _, err := t.Fixtures.Propfind(ctx, path, depth, false, properties...)
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, response := range ms.Responses {
		href := strings.TrimSpace(response.Href)
		if href == "" {
			return nil, fmt.Errorf("PROPFIND %s returned a response without href", path)
		}
		var propstats []string
		for _, propstat := range response.Propstats {
			propstats = append(propstats, propstat.Status+"\x00"+propstat.Prop.InnerXML)
		}
		sort.Strings(propstats)
		state[href] = response.Status + "\x00" + strings.Join(propstats, "\x01")
	}
	return state, nil
}

func strictLegacyCheckState(t *harness.T, label string, before, after map[string]string) {
	if !reflect.DeepEqual(before, after) {
		t.Errorf("%s: collection state changed\nbefore: %v\nafter: %v", label, before, after)
	}
}

func strictLegacyReport(ctx context.Context, t *harness.T, label, collection string, body []byte, headers map[string]string) (*client.Response, error) {
	before, err := strictLegacyCaptureState(ctx, t, collection, "1")
	if err != nil {
		return nil, err
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", collection, body, headers)
	if err != nil {
		return nil, err
	}
	after, stateErr := strictLegacyCaptureState(ctx, t, collection, "1")
	if stateErr != nil {
		return nil, stateErr
	}
	strictLegacyCheckState(t, label, before, after)
	return resp, nil
}

func strictLegacyResponse(t *harness.T, label, path string, resp *client.Response) *dav.Response {
	if !strictExpectStatus(t, label, resp, 207) {
		return nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return nil
	}
	return strictResponse(t, ms, path, label)
}

func strictLegacyEmptyMultistatus(t *harness.T, label string, resp *client.Response) {
	if !strictExpectStatus(t, label, resp, 207) {
		return
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return
	}
	if len(ms.Responses) != 0 {
		t.Errorf("%s: empty multiget returned %d DAV:response elements, want 0", label, len(ms.Responses))
	}
}

func strictLegacyMultigetHrefError(t *harness.T, label, href string, resp *client.Response) {
	if !strictExpectStatus(t, label, resp, 207) {
		return
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return
	}
	if len(ms.Responses) != 1 {
		t.Errorf("%s: multiget returned %d responses, want exactly the requested href error", label, len(ms.Responses))
	}
	response := strictResponse(t, ms, href, label)
	if response == nil {
		return
	}
	code, err := dav.StatusCode(response.Status)
	if err != nil || code != 403 && code != 404 {
		t.Errorf("%s: response status = %q, want 403 or 404", label, response.Status)
	}
	if len(response.Propstats) != 0 {
		t.Errorf("%s: error response contained %d propstats, want response-level status only", label, len(response.Propstats))
	}
}

func strictLegacyLocationPath(t *harness.T, requestPath, rawurl string) (string, bool) {
	root, err := url.Parse(t.Client.Root())
	if err != nil {
		return "", false
	}
	reference, err := url.Parse(strings.TrimSpace(rawurl))
	if err != nil {
		return "", false
	}
	base := root.ResolveReference(&url.URL{Path: "/" + strings.TrimPrefix(requestPath, "/")})
	absolute := base.ResolveReference(reference)
	if absolute.Scheme != root.Scheme || absolute.Host != root.Host || absolute.RawQuery != "" || absolute.Fragment != "" {
		return "", false
	}
	path := strings.TrimPrefix(absolute.EscapedPath(), "/")
	return path, path != ""
}

func strictLegacyOrdinaryReport(ctx context.Context, t *harness.T, collection, report string, resp *client.Response) error {
	label := report + " on ordinary collection"
	switch resp.Status {
	case 403, 409:
		strictLegacyExpectReportError(t, label, resp, davNamespace, "supported-report")
		return nil
	case 200, 207:
	default:
		t.Errorf("%s: HTTP %d, want advertised success or 403/409 with DAV:supported-report", label, resp.Status)
		return nil
	}
	ms, _, err := t.Fixtures.Propfind(ctx, collection, "0", false, "<D:supported-report-set/>")
	if err != nil {
		return err
	}
	resource := ms.FindHrefSuffix("/" + collection)
	if resource == nil || resource.Prop() == nil || !strings.Contains(resource.Prop().InnerXML, report) {
		t.Errorf("%s succeeded without advertising %s in DAV:supported-report-set", label, report)
		return nil
	}
	if report == "calendar-query" {
		strictLegacyEmptyMultistatus(t, label, resp)
		return nil
	}
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200 with one VFREEBUSY", label, resp.Status)
		return nil
	}
	if err := ical.Validate(resp.Body); err != nil {
		t.Errorf("%s: invalid iCalendar response: %v", label, err)
		return nil
	}
	unfolded := strings.ToUpper(strings.Join(ical.Unfold(string(resp.Body)), "\n"))
	if strings.Count(unfolded, "BEGIN:VFREEBUSY") != 1 || strings.Count(unfolded, "END:VFREEBUSY") != 1 {
		t.Errorf("%s: response does not contain exactly one VFREEBUSY", label)
	}
	if hasFreeBusyProp(unfolded) {
		t.Errorf("%s: empty ordinary collection returned FREEBUSY periods", label)
	}
	return nil
}

func strictLegacyCardProbe(ctx context.Context, t *harness.T, addressbook, name, version string, body, baseline []byte) error {
	label := "legacy CardDAV " + name
	createPath := fixtures.JoinPath(addressbook, name+"-create.vcf")
	resp, err := strictBoundaryPut(ctx, t, createPath, version, body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" create", resp)
	created, err := strictPayloadCardGET(ctx, t, createPath, version)
	if err != nil {
		return err
	}
	strictExpectStatus(t, label+" create GET", created, 404)
	overwritePath := fixtures.JoinPath(addressbook, name+"-overwrite.vcf")
	resp, err = strictBoundaryPut(ctx, t, overwritePath, version, baseline)
	if err != nil {
		return err
	}
	strictExpectStatus(t, label+" baseline PUT", resp, 200, 201, 204)
	before, err := strictPayloadCardGET(ctx, t, overwritePath, version)
	if err != nil {
		return err
	}
	strictExpectStatus(t, label+" baseline GET", before, 200)
	resp, err = strictBoundaryPut(ctx, t, overwritePath, version, body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" overwrite", resp)
	after, err := strictPayloadCardGET(ctx, t, overwritePath, version)
	if err != nil {
		return err
	}
	strictExpectStatus(t, label+" overwrite GET", after, 200)
	strictBoundaryCompare(t, label+" preserved baseline", before.Body, after.Body, version)
	return nil
}
