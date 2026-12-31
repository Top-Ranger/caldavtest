package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLRejectCaseID = "19f.8b-dasl-basicsearch-invalid-matrix"
const strictDASLRejectNamespace = "urn:caldavtest:dasl-reject"

type strictDASLRejectProbe struct {
	label           string
	root            string
	selectXML       string
	where           string
	limit           *string
	includeVersions bool
	property        strictDASLProperty
}

type strictDASLRejectResult struct {
	order     []string
	responses map[string]*strictXMLNode
	truncated bool
}

type strictDASLRejectSnapshot struct {
	members map[string][]string
	bodies  map[string]string
	values  map[string]strictDASLValue
}

type strictDASLRejectRun struct {
	t        *harness.T
	root     string
	one      string
	three    string
	sentinel string
	lengths  map[string]strictDASLValue
	displays map[string]strictDASLValue
	baseline strictDASLRejectSnapshot
	full     int
	reduced  int
	should   int
	controls int
}

type strictDASLRejectAssertionError struct {
	err error
}

func (err *strictDASLRejectAssertionError) Error() string {
	return err.err.Error()
}

func (err *strictDASLRejectAssertionError) Unwrap() error {
	return err.err
}

func strictDASLRejectAssertion(err error) error {
	if err == nil || errors.Is(err, fixtures.ErrUnsupported) || errors.Is(err, harness.ErrNotApplicable) {
		return err
	}
	var assertion *strictDASLRejectAssertionError
	if errors.As(err, &assertion) {
		return err
	}
	return &strictDASLRejectAssertionError{err: err}
}

func strictDASLRejectAssertf(format string, args ...any) error {
	return &strictDASLRejectAssertionError{err: fmt.Errorf(format, args...)}
}

func strictDASLRejectProperty(local string) strictDASLProperty {
	return strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: local, prefix: "D"}}
}

func strictDASLRejectBody(probe strictDASLRejectProbe) []byte {
	selectXML := probe.selectXML
	if selectXML == "" {
		selectXML = strictDASLPropertyXML(strictDASLRejectProperty("getcontentlength"))
	}
	where := probe.where
	if where == "" {
		where = `<D:not><D:is-collection/></D:not>`
	}
	include := ""
	if probe.includeVersions {
		include = "<D:include-versions/>"
	}
	limit := ""
	if probe.limit != nil {
		limit = "<D:limit><D:nresults>" + xmlEsc(*probe.limit) + "</D:nresults></D:limit>"
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:"><D:basicsearch><D:select>` + selectXML + `</D:select><D:from><D:scope><D:href>` + xmlEsc(strictDASLPath(probe.root)) + `</D:href><D:depth>1</D:depth>` + include + `</D:scope></D:from><D:where>` + where + `</D:where>` + limit + `</D:basicsearch></D:searchrequest>`)
}

func strictDASLRejectTypedOperand(space, local, value string) string {
	property := strictDASLProperty{datatype: &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "datatype"}, Children: []*strictXMLNode{{Name: xml.Name{Space: space, Local: local}}}}}
	return strictDASLTypedLiteral(property, value)
}

func strictDASLRejectEquation(property strictDASLProperty, operand string, caseless bool) string {
	attribute := ""
	if caseless {
		attribute = ` caseless="yes"`
	}
	return strictDASLFilesWhere(`<D:eq` + attribute + `>` + strictDASLPropertyXML(property) + operand + `</D:eq>`)
}

func strictDASLRejectParseResponse(cl *client.Client, response *client.Response, probe strictDASLRejectProbe, baselines map[string]strictDASLValue) (strictDASLRejectResult, error) {
	result, err := strictDASLRejectParseResponseInner(cl, response, probe, baselines)
	return result, strictDASLRejectAssertion(err)
}

func strictDASLRejectParseResponseInner(cl *client.Client, response *client.Response, probe strictDASLRejectProbe, baselines map[string]strictDASLValue) (strictDASLRejectResult, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLRejectResult{}, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictDASLRejectResult{}, fmt.Errorf("SEARCH response root is not DAV:multistatus")
	}
	result := strictDASLRejectResult{responses: map[string]*strictXMLNode{}}
	for _, target := range strictXMLChildren(root, davNamespace, "response") {
		hrefs := strictXMLChildren(target, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response requires one nonempty href")
		}
		resolved, err := strictDASLResolveHREF(cl, response, strictXMLText(hrefs[0]))
		if err != nil {
			return strictDASLRejectResult{}, err
		}
		href := strictDASLPath(resolved)
		if result.responses[href] != nil {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH returned duplicate href %s", href)
		}
		if statusNode := strictXMLFirst(target, davNamespace, "status"); statusNode != nil {
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				return strictDASLRejectResult{}, err
			}
			if href == strictDASLPath(probe.root) && code == http.StatusInsufficientStorage {
				result.truncated = true
				result.responses[href] = target
				continue
			}
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response %s has unexpected response-level status %q", href, strictXMLText(statusNode))
		}
		baseline, ok := baselines[href]
		if !ok {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH returned non-matching or out-of-scope href %s", href)
		}
		if len(strictXMLChildren(target, davNamespace, "propstat")) == 0 {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response %s omitted DAV:propstat", href)
		}
		value, err := strictDASLResponseValue(target, probe.property)
		if err != nil {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response %s: %w", href, err)
		}
		if value.status != baseline.status {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response %s property status %d differs from baseline %d", href, value.status, baseline.status)
		}
		if value.status == http.StatusOK && (value.node == nil || baseline.node == nil || !strictNotificationXMLEqual(value.node, baseline.node)) {
			return strictDASLRejectResult{}, fmt.Errorf("SEARCH response %s property differs from baseline", href)
		}
		result.order = append(result.order, href)
		result.responses[href] = target
	}
	return result, nil
}

func strictDASLRejectRequirement(result strictDASLRejectResult, want map[string]bool) error {
	return strictDASLRejectAssertion(strictDASLRequireSet(strictDASLResult{order: result.order, responses: result.responses}, want))
}

func strictDASLRejectPrecondition(t *harness.T, response *client.Response, label string) error {
	if response.Status < 400 || response.Status > 499 {
		return strictDASLRejectAssertf("%s returned HTTP %d, want an appropriate 4xx precondition failure", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLRejectAssertf("%s returned malformed error XML: %v", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return strictDASLRejectAssertf("%s returned HTTP %d without top-level DAV:error", label, response.Status)
	}
	conditions := strictXMLChildren(root, davNamespace, "search-scope-valid")
	if len(conditions) != 1 {
		return strictDASLRejectAssertf("%s returned %d direct DAV:search-scope-valid conditions, want one", label, len(conditions))
	}
	for _, child := range root.Children {
		if child.Name.Space == davNamespace && (child.Name.Local == "response" || child.Name.Local == "multistatus") {
			return strictDASLRejectAssertf("%s returned search result content outside its precondition", label)
		}
	}
	t.Notef("19f.8b %s returned HTTP %d with direct DAV:search-scope-valid", label, response.Status)
	return nil
}

func strictDASLRejectExactStatus(t *harness.T, response *client.Response, status int, label string) error {
	if response.Status != status {
		return strictDASLRejectAssertf("%s returned HTTP %d, want %d", label, response.Status, status)
	}
	t.Notef("19f.8b %s returned HTTP %d", label, response.Status)
	return nil
}

func strictDASLRejectNon2xx(t *harness.T, response *client.Response, label string) error {
	if response.Status >= 200 && response.Status < 300 {
		return strictDASLRejectAssertf("%s accepted an invalid nresults value with HTTP %d", label, response.Status)
	}
	t.Notef("19f.8b %s rejected with HTTP %d; no unique status is assigned", label, response.Status)
	return nil
}

func strictDASLRejectSnapshotKey(path string, property strictDASLProperty) string {
	return strictDASLPath(path) + "|" + strictPrincipalSearchPropertyKey(property.name)
}

func strictDASLRejectTakeSnapshot(ctx context.Context, t *harness.T, home, root string, paths []string, properties []strictDASLProperty) (strictDASLRejectSnapshot, error) {
	snapshot := strictDASLRejectSnapshot{members: map[string][]string{}, bodies: map[string]string{}, values: map[string]strictDASLValue{}}
	for _, collection := range []string{home, root} {
		members := strictLiveMembers(ctx, t, collection, "19f.8b state snapshot")
		if members == nil {
			return strictDASLRejectSnapshot{}, fmt.Errorf("19f.8b state snapshot PROPFIND %s failed", collection)
		}
		snapshot.members[strictDASLPath(collection)] = members
	}
	for _, path := range paths {
		response, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return strictDASLRejectSnapshot{}, err
		}
		if response.Status != http.StatusOK {
			return strictDASLRejectSnapshot{}, fmt.Errorf("19f.8b state snapshot GET %s returned HTTP %d", path, response.Status)
		}
		snapshot.bodies[strictDASLPath(path)] = string(response.Body)
		props := make([]string, 0, len(properties))
		for _, property := range properties {
			props = append(props, strictPrincipalSearchEmptyProperty(property.name))
		}
		response, err = t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props...), map[string]string{"Depth": "0"})
		if err != nil {
			return strictDASLRejectSnapshot{}, err
		}
		if response.Status != http.StatusMultiStatus {
			return strictDASLRejectSnapshot{}, fmt.Errorf("19f.8b state snapshot PROPFIND %s returned HTTP %d", path, response.Status)
		}
		target, err := strictDASLSingleResponse(t.Client, response, path)
		if err != nil {
			return strictDASLRejectSnapshot{}, err
		}
		for _, property := range properties {
			value, err := strictDASLResponseValue(target, property)
			if err != nil {
				return strictDASLRejectSnapshot{}, err
			}
			snapshot.values[strictDASLRejectSnapshotKey(path, property)] = value
		}
	}
	return snapshot, nil
}

func strictDASLRejectSnapshotsEqual(left, right strictDASLRejectSnapshot) bool {
	if !reflect.DeepEqual(left.bodies, right.bodies) || len(left.members) != len(right.members) || len(left.values) != len(right.values) {
		return false
	}
	for path, members := range left.members {
		if !strictHrefSetEqual(members, right.members[path]) {
			return false
		}
	}
	for key, value := range left.values {
		other, ok := right.values[key]
		if !ok || value.status != other.status {
			return false
		}
		if value.node == nil || other.node == nil {
			if value.node != nil || other.node != nil {
				return false
			}
		} else if !strictNotificationXMLEqual(value.node, other.node) {
			return false
		}
	}
	return true
}

func (run *strictDASLRejectRun) checkState(ctx context.Context, label string) error {
	home := run.t.Feats.PlainHome
	if home == "" {
		home = davBase(run.t)
	}
	actual, err := strictDASLRejectTakeSnapshot(ctx, run.t, home, run.root, []string{run.one, run.three, run.sentinel}, []strictDASLProperty{strictDASLRejectProperty("getcontentlength"), strictDASLRejectProperty("displayname")})
	if err != nil {
		return err
	}
	if !strictDASLRejectSnapshotsEqual(run.baseline, actual) {
		run.t.Errorf("19f.8b %s changed protected membership, content, or properties", label)
		return fmt.Errorf("19f.8b %s changed protected state", label)
	}
	return nil
}

func (run *strictDASLRejectRun) send(ctx context.Context, probe strictDASLRejectProbe) (*client.Response, error) {
	response, err := run.t.Fixtures.RequestNoRedirect(ctx, "SEARCH", probe.root, strictDASLRejectBody(probe), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	if err := run.checkState(ctx, probe.label); err != nil {
		return nil, err
	}
	return response, nil
}

func (run *strictDASLRejectRun) success(ctx context.Context, probe strictDASLRejectProbe, baselines map[string]strictDASLValue) (strictDASLRejectResult, int, error) {
	response, err := run.send(ctx, probe)
	if err != nil {
		return strictDASLRejectResult{}, 0, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLRejectResult{}, response.Status, nil
	}
	result, err := strictDASLRejectParseResponse(run.t.Client, response, probe, baselines)
	return result, response.Status, err
}

func (run *strictDASLRejectRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.8b reduced: "+format, args...)
}

func (run *strictDASLRejectRun) reduceCells(count int, format string, args ...any) {
	run.reduced += count
	run.t.Notef("19f.8b reduced %d cells: "+format, append([]any{count}, args...)...)
}

func strictDASLRejectReduced(err error) bool {
	return errors.Is(err, fixtures.ErrUnsupported)
}
