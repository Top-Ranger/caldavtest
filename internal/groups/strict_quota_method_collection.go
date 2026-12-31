package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictQuotaMethodCollectionNode struct {
	suffix     string
	collection bool
}

var strictQuotaMethodCollectionNodes = []strictQuotaMethodCollectionNode{
	{suffix: "", collection: true},
	{suffix: "/root.txt"},
	{suffix: "/failed", collection: true},
	{suffix: "/failed/child.txt"},
	{suffix: "/independent", collection: true},
	{suffix: "/independent/child.txt"},
}

type strictQuotaMethodCollectionResponse struct {
	failed      map[string]bool
	internal    bool
	crossOrigin bool
	valid       bool
}

func strictQuotaMethodCollectionFixture(state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, col string) (string, string, string, string, string) {
	controlSource := col + "/control-source"
	controlDestination := col + "/control-destination"
	source := col + "/source"
	destination := col + "/destination"
	filler := col + "/filler.bin"
	fixture.source = source
	fixture.destination = destination
	collections := []string{col}
	files := []string{filler}
	for _, root := range []string{controlSource, controlDestination, source, destination} {
		for _, node := range strictQuotaMethodCollectionNodes {
			path := root + node.suffix
			if node.collection {
				collections = append(collections, path)
			} else {
				files = append(files, path)
			}
		}
	}
	strictQuotaMethodTrackFixture(state, fixture, collections, files)
	return controlSource, controlDestination, source, destination, filler
}

func strictQuotaMethodShallowFixture(fixture *strictQuotaMethodFixture, col, controlSource, controlDestination string) *strictQuotaMethodFixture {
	shallow := strictQuotaMethodNewFixture(fixture.name + "-control")
	shallow.header.paths = []string{col}
	shallow.header.collections = []string{col}
	shallow.header.bodyPaths = map[string]bool{}
	shallow.header.existing = map[string]bool{}
	shallow.header.destinationOf = map[string]string{}
	for _, root := range []string{controlSource, controlDestination} {
		for _, node := range strictQuotaMethodCollectionNodes {
			path := root + node.suffix
			shallow.header.paths = append(shallow.header.paths, path)
			if node.collection {
				shallow.header.collections = append(shallow.header.collections, path)
			} else {
				shallow.header.bodyPaths[path] = true
			}
		}
	}
	return shallow
}

func strictQuotaMethodReadMarker(ctx context.Context, state *strictQuotaMethodState, path string) (strictLivePropertyValue, error) {
	response, err := state.base.t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<X:marker xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictLivePropertyValue{}, err
	}
	if response.Status == http.StatusNotFound {
		return strictLivePropertyValue{Status: http.StatusNotFound}, nil
	}
	if response.Status != http.StatusMultiStatus {
		return strictLivePropertyValue{}, fmt.Errorf("marker PROPFIND %s returned HTTP %d", path, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictLivePropertyValue{}, err
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		return strictLivePropertyValue{}, fmt.Errorf("marker PROPFIND %s omitted its response", path)
	}
	return strictLiveProperty(resource, testNamespace, "marker"), nil
}

func strictQuotaMethodSetupRequest(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, label, method, path string, body []byte, headers map[string]string, expected ...int) (strictQuotaMethodResult, error) {
	t := state.base.t
	before, err := strictQuotaAccountingRead(ctx, t, state.base.root, label+" before quota")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, path, body, headers)
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	after, err := strictQuotaAccountingRead(ctx, t, state.base.root, label+" after quota")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	if !strictQuotaMethodCheckAllocation(t, label, before, after) {
		return strictQuotaMethodFailure, nil
	}
	matched := false
	for _, status := range expected {
		matched = matched || response.Status == status
	}
	if matched {
		strictNoteStatus(t, label, response)
		return strictQuotaMethodSuccess, nil
	}
	if !strictQuotaMethodRejection(response.Status) {
		t.Errorf("%s returned HTTP %d, want %v", label, response.Status, expected)
		return strictQuotaMethodFailure, nil
	}
	strictQuotaMethodResponseNote(t, label+" refusal", response)
	if method == "PROPPATCH" {
		marker, markerErr := strictQuotaMethodReadMarker(ctx, state, path)
		if markerErr != nil {
			return strictQuotaMethodFailure, markerErr
		}
		if marker.Status == http.StatusOK {
			t.Errorf("%s refusal mutated the marker", label)
			return strictQuotaMethodFailure, nil
		}
	} else {
		get, getErr := t.Fixtures.GET(ctx, path)
		if getErr != nil {
			return strictQuotaMethodFailure, getErr
		}
		probe, probeErr := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
		if probeErr != nil {
			return strictQuotaMethodFailure, probeErr
		}
		exists := get.Status != http.StatusNotFound || probe.Status != http.StatusNotFound
		if method == "DELETE" && !exists {
			t.Errorf("%s refusal removed the control", label)
			return strictQuotaMethodFailure, nil
		}
		if method != "DELETE" && exists {
			t.Errorf("%s refusal created or mutated %s", label, path)
			return strictQuotaMethodFailure, nil
		}
	}
	t.Notef("reduced coverage: %s returned HTTP %d", label, response.Status)
	return strictQuotaMethodReduced, nil
}

func strictQuotaMethodSetupTree(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, root string) (strictQuotaMethodResult, error) {
	for _, node := range strictQuotaMethodCollectionNodes {
		path := root + node.suffix
		if node.collection {
			result, err := strictQuotaMethodSetupRequest(ctx, state, fixture, fixture.name+" setup MKCOL "+path, "MKCOL", path, nil, nil, http.StatusCreated)
			if err != nil || result != strictQuotaMethodSuccess {
				return result, err
			}
			continue
		}
		body := []byte("body" + path)
		result, err := strictQuotaMethodSetupRequest(ctx, state, fixture, fixture.name+" setup PUT "+path, "PUT", path, body, map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
		if err != nil || result != strictQuotaMethodSuccess {
			return result, err
		}
	}
	for _, node := range strictQuotaMethodCollectionNodes {
		path := root + node.suffix
		value := "marker" + node.suffix
		body := dav.PropPatchSetBody(`<X:marker xmlns:X="` + testNamespace + `">` + value + `</X:marker>`)
		result, err := strictQuotaMethodSetupRequest(ctx, state, fixture, fixture.name+" setup marker "+path, "PROPPATCH", path, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"}, http.StatusMultiStatus)
		if err != nil || result != strictQuotaMethodSuccess {
			return result, err
		}
		marker, markerErr := strictQuotaMethodReadMarker(ctx, state, path)
		if markerErr != nil {
			return strictQuotaMethodFailure, markerErr
		}
		if marker.Status != http.StatusOK || marker.Text != value {
			state.base.t.Errorf("%s setup marker %s = status %d value %q", fixture.name, path, marker.Status, marker.Text)
			return strictQuotaMethodFailure, nil
		}
	}
	return strictQuotaMethodSuccess, nil
}

func strictQuotaMethodCollectionHref(t *harness.T, href string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(href))
	if err == nil && parsed.IsAbs() {
		root, rootErr := url.Parse(t.Client.Root())
		if rootErr != nil || !strings.EqualFold(parsed.Scheme, root.Scheme) || !strings.EqualFold(parsed.Host, root.Host) {
			return "", false
		}
	}
	return strictHrefPath(href), true
}

func strictQuotaMethodCollectionResponseInfo(t *harness.T, fixture *strictQuotaMethodFixture, response *client.Response) strictQuotaMethodCollectionResponse {
	info := strictQuotaMethodCollectionResponse{failed: map[string]bool{}, valid: true}
	root, err := strictParseXML(response.Body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s returned malformed DAV:multistatus: %v", fixture.name, err)
		info.valid = false
		return info
	}
	for _, item := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(item, davNamespace, "href"))
		status, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(item, davNamespace, "status")))
		if statusErr != nil {
			t.Errorf("%s response %s has invalid status", fixture.name, href)
			info.valid = false
			continue
		}
		if status == http.StatusCreated || status == http.StatusNoContent {
			t.Notef("SHOULD NOT: %s included success status %d in its 207", fixture.name, status)
			continue
		}
		if status == http.StatusFailedDependency {
			t.Notef("SHOULD NOT: %s included 424 in its 207", fixture.name)
			continue
		}
		if status < 400 {
			continue
		}
		if status >= 600 {
			t.Errorf("%s response %s has invalid error status %d", fixture.name, href, status)
			info.valid = false
			continue
		}
		if status != http.StatusInsufficientStorage {
			t.Notef("SHOULD: %s internal error used HTTP %d instead of 507", fixture.name, status)
		}
		errorElement := strictXMLFirst(item, davNamespace, "error")
		if status == http.StatusInsufficientStorage && strictXMLFirst(errorElement, davNamespace, "quota-not-exceeded") == nil {
			t.Notef("SHOULD: %s 507 response omitted DAV:quota-not-exceeded", fixture.name)
		}
		path, sameOrigin := strictQuotaMethodCollectionHref(t, href)
		if !sameOrigin {
			info.crossOrigin = true
			t.Notef("reduced coverage: %s returned cross-origin error href %q; it was not dereferenced", fixture.name, href)
			continue
		}
		matched := false
		for _, node := range strictQuotaMethodCollectionNodes {
			sourcePath := strictHrefPath("/" + fixture.source + node.suffix)
			destinationPath := strictHrefPath("/" + fixture.destination + node.suffix)
			if path != sourcePath && path != destinationPath {
				continue
			}
			matched = true
			internal := path != sourcePath || node.suffix != ""
			if internal {
				info.internal = true
				info.failed[node.suffix] = node.collection
			}
		}
		if !matched {
			t.Errorf("%s error href %q does not identify a source or destination resource", fixture.name, href)
			info.valid = false
		}
	}
	return info
}

func strictQuotaMethodCollectionFailed(info strictQuotaMethodCollectionResponse, suffix string) bool {
	for failed, collection := range info.failed {
		if collection && (failed == "" || suffix == failed || strings.HasPrefix(suffix, failed+"/")) {
			return true
		}
		if !collection && suffix == failed {
			return true
		}
	}
	return false
}

func strictQuotaMethodCollectionGroupFailed(info strictQuotaMethodCollectionResponse, group string) bool {
	for failed := range info.failed {
		if failed == group || strings.HasPrefix(failed, group+"/") {
			return true
		}
	}
	return false
}

func strictQuotaMethodCollectionCompare(t *harness.T, label, method, suffix string, source strictHeaderPathState, destination strictHeaderPathState) bool {
	if source.ResourceType.Collection != destination.ResourceType.Collection || source.ResourceType.Collection && destination.ResourceType.Status != http.StatusOK {
		t.Errorf("%s %s destination resourcetype differs", label, suffix)
		return false
	}
	if !source.ResourceType.Collection && source.Body != destination.Body {
		t.Errorf("%s %s destination body differs", label, suffix)
		return false
	}
	if destination.Marker.Status != http.StatusOK || destination.Marker.Text != source.Marker.Text {
		if method == "MOVE" {
			t.Errorf("%s %s MOVE destination lost its dead marker", label, suffix)
			return false
		}
		t.Notef("SHOULD: %s %s COPY destination omitted its dead marker", label, suffix)
	}
	return true
}

func strictQuotaMethodCollectionFullSuccess(t *harness.T, fixture *strictQuotaMethodFixture, method string, before, after strictQuotaMethodSnapshot) bool {
	valid := true
	for _, node := range strictQuotaMethodCollectionNodes {
		sourcePath := fixture.source + node.suffix
		destinationPath := fixture.destination + node.suffix
		sourceBefore := before.header.Paths[sourcePath]
		sourceAfter := after.header.Paths[sourcePath]
		destinationAfter := after.header.Paths[destinationPath]
		if method == "COPY" {
			if !reflect.DeepEqual(sourceBefore, sourceAfter) {
				t.Errorf("%s full COPY changed source %s", fixture.name, node.suffix)
				valid = false
			}
		} else if sourceAfter.PropfindStatus != http.StatusNotFound {
			t.Errorf("%s full MOVE source %s remains", fixture.name, node.suffix)
			valid = false
		}
		if destinationAfter.PropfindStatus != http.StatusMultiStatus || !strictQuotaMethodCollectionCompare(t, fixture.name, method, node.suffix, sourceBefore, destinationAfter) {
			t.Errorf("%s full success destination %s is incomplete", fixture.name, node.suffix)
			valid = false
		}
	}
	return valid
}

func strictQuotaMethodCollectionPartial(t *harness.T, fixture *strictQuotaMethodFixture, method string, before, after strictQuotaMethodSnapshot, info strictQuotaMethodCollectionResponse) bool {
	valid := true
	if method == "COPY" {
		for _, node := range strictQuotaMethodCollectionNodes {
			path := fixture.source + node.suffix
			if !reflect.DeepEqual(before.header.Paths[path], after.header.Paths[path]) {
				t.Errorf("%s partial COPY changed source %s", fixture.name, node.suffix)
				valid = false
			}
		}
	} else if after.header.Paths[fixture.source].PropfindStatus != http.StatusMultiStatus {
		t.Errorf("%s partial MOVE removed the source root", fixture.name)
		valid = false
	}
	for _, group := range []string{"/root.txt", "/failed", "/independent"} {
		groupFailed := strictQuotaMethodCollectionGroupFailed(info, group)
		sourceAll := true
		destinationAll := true
		sourceAny := false
		destinationAny := false
		for _, node := range strictQuotaMethodCollectionNodes {
			if node.suffix != group && !strings.HasPrefix(node.suffix, group+"/") {
				continue
			}
			sourcePath := fixture.source + node.suffix
			destinationPath := fixture.destination + node.suffix
			sourceBefore := before.header.Paths[sourcePath]
			sourceAfter := after.header.Paths[sourcePath]
			destinationAfter := after.header.Paths[destinationPath]
			sourceExists := sourceAfter.PropfindStatus == http.StatusMultiStatus
			destinationExists := destinationAfter.PropfindStatus == http.StatusMultiStatus
			sourceAll = sourceAll && sourceExists
			destinationAll = destinationAll && destinationExists
			sourceAny = sourceAny || sourceExists
			destinationAny = destinationAny || destinationExists
			failed := strictQuotaMethodCollectionFailed(info, node.suffix)
			if method == "COPY" {
				if failed && destinationExists {
					t.Errorf("%s copied failed subtree member %s", fixture.name, node.suffix)
					valid = false
				}
				if destinationExists && !failed && !strictQuotaMethodCollectionCompare(t, fixture.name, method, node.suffix, sourceBefore, destinationAfter) {
					valid = false
				}
				continue
			}
			if failed {
				if !sourceExists || destinationExists || !reflect.DeepEqual(sourceBefore, sourceAfter) {
					t.Errorf("%s failed MOVE subtree %s was not preserved only at source", fixture.name, node.suffix)
					valid = false
				}
				continue
			}
			if sourceExists == destinationExists {
				t.Errorf("%s MOVE duplicated or lost %s", fixture.name, node.suffix)
				valid = false
			}
			if sourceExists && !reflect.DeepEqual(sourceBefore, sourceAfter) {
				t.Errorf("%s rolled-back MOVE source %s changed", fixture.name, node.suffix)
				valid = false
			}
			if destinationExists && !strictQuotaMethodCollectionCompare(t, fixture.name, method, node.suffix, sourceBefore, destinationAfter) {
				valid = false
			}
		}
		if groupFailed {
			continue
		}
		if method == "COPY" {
			if destinationAny && !destinationAll {
				t.Errorf("%s partial COPY split independent subtree %s", fixture.name, group)
				valid = false
			}
		} else if sourceAny == destinationAny || sourceAny && !sourceAll || destinationAny && !destinationAll {
			t.Errorf("%s partial MOVE split or duplicated independent subtree %s", fixture.name, group)
			valid = false
		}
	}
	if !strictQuotaMethodCollectionFailed(info, "") && after.header.Paths[fixture.destination].PropfindStatus == http.StatusMultiStatus {
		rootBefore := before.header.Paths[fixture.source]
		rootAfter := after.header.Paths[fixture.destination]
		if !strictQuotaMethodCollectionCompare(t, fixture.name, method, "", rootBefore, rootAfter) {
			valid = false
		}
	}
	return valid
}

func strictQuotaMethodCollectionChanged(fixture *strictQuotaMethodFixture, method string, before, after strictQuotaMethodSnapshot) bool {
	for _, node := range strictQuotaMethodCollectionNodes {
		destination := fixture.destination + node.suffix
		if !reflect.DeepEqual(before.header.Paths[destination], after.header.Paths[destination]) {
			return true
		}
		if method == "MOVE" {
			source := fixture.source + node.suffix
			if !reflect.DeepEqual(before.header.Paths[source], after.header.Paths[source]) {
				return true
			}
		}
	}
	return false
}

func strictQuotaMethodCollectionCopyMove(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, method string) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/" + fixture.name
	controlSource, controlDestination, source, destination, filler := strictQuotaMethodCollectionFixture(state, fixture, col)
	var before strictQuotaMethodSnapshot
	for _, path := range []string{col, controlSource, source} {
		if path == col {
			result, setupErr := strictQuotaMethodSetupRequest(ctx, state, fixture, fixture.name+" setup parent", "MKCOL", path, nil, nil, http.StatusCreated)
			if setupErr != nil || result != strictQuotaMethodSuccess {
				return result, setupErr
			}
			continue
		}
		result, setupErr := strictQuotaMethodSetupTree(ctx, state, fixture, path)
		if setupErr != nil || result != strictQuotaMethodSuccess {
			return result, setupErr
		}
	}
	shallow := strictQuotaMethodShallowFixture(fixture, col, controlSource, controlDestination)
	shallowBefore, err := strictQuotaMethodCapture(ctx, state, shallow, fixture.name+" control before")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	shallow.source = controlSource
	shallow.destination = controlDestination
	headers := map[string]string{"Destination": t.Client.Root() + "/" + controlDestination, "Overwrite": "F", "Depth": "infinity"}
	result, shallowAfter, _, err := strictQuotaMethodControl(ctx, state, shallow, shallowBefore, fixture.name+" valid collection "+method, method, controlSource, nil, headers, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	if !strictQuotaMethodCollectionFullSuccess(t, shallow, method, shallowBefore, shallowAfter) || !strictQuotaMethodNamespace(t, fixture.name+" control", shallow, shallowAfter.header, map[string]bool{col: true}) {
		return strictQuotaMethodFailure, nil
	}
	for _, path := range []string{controlDestination, controlSource} {
		if method == "MOVE" && path == controlSource {
			continue
		}
		result, shallowAfter, err = strictQuotaMethodDeleteControl(ctx, state, shallow, shallowAfter, fixture.name+" control DELETE "+path, path)
		if err != nil || result != strictQuotaMethodSuccess {
			return result, err
		}
	}
	before, err = strictQuotaMethodCapture(ctx, state, fixture, fixture.name+" candidate before")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, before, err = strictQuotaMethodFiller(ctx, state, fixture, before, filler)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	headers = map[string]string{"Destination": t.Client.Root() + "/" + destination, "Overwrite": "F", "Depth": "infinity"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, source, nil, headers)
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	strictQuotaMethodResponseNote(t, fixture.name+" candidate", response)
	after, err := strictQuotaMethodCapture(ctx, state, fixture, fixture.name+" candidate after")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	allocation := strictQuotaMethodCheckAllocation(t, fixture.name+" candidate", before.quota, after.quota)
	namespace := strictQuotaMethodNamespace(t, fixture.name, fixture, after.header, nil)
	if !allocation || !namespace {
		return strictQuotaMethodFailure, nil
	}
	if !reflect.DeepEqual(before.header.Paths[filler], after.header.Paths[filler]) {
		t.Errorf("%s candidate changed the unrelated filler", fixture.name)
		return strictQuotaMethodFailure, nil
	}
	for _, root := range []string{controlSource, controlDestination} {
		for _, node := range strictQuotaMethodCollectionNodes {
			path := root + node.suffix
			if after.header.Paths[path].PropfindStatus != http.StatusNotFound {
				t.Errorf("%s left valid-control residue at %s", fixture.name, path)
				return strictQuotaMethodFailure, nil
			}
		}
	}
	if response.Status == http.StatusCreated {
		if !strictQuotaMethodCollectionFullSuccess(t, fixture, method, before, after) {
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodAccepted(t, fixture.name), nil
	}
	if response.Status == http.StatusMultiStatus {
		info := strictQuotaMethodCollectionResponseInfo(t, fixture, response)
		if !info.valid || !strictQuotaMethodCollectionPartial(t, fixture, method, before, after, info) {
			return strictQuotaMethodFailure, nil
		}
		if info.internal {
			return strictQuotaMethodSuccess, nil
		}
		t.Notef("reduced coverage: %s 207 did not establish a same-origin internal failure", fixture.name)
		return strictQuotaMethodReduced, nil
	}
	if strictQuotaMethodRejection(response.Status) {
		changed := strictQuotaMethodCollectionChanged(fixture, method, before, after)
		if changed {
			t.Errorf("%s internal processing returned HTTP %d instead of 207", fixture.name, response.Status)
			return strictQuotaMethodFailure, nil
		}
		if method == "COPY" {
			for _, node := range strictQuotaMethodCollectionNodes {
				path := source + node.suffix
				if !reflect.DeepEqual(before.header.Paths[path], after.header.Paths[path]) {
					t.Errorf("%s root refusal changed COPY source %s", fixture.name, node.suffix)
					return strictQuotaMethodFailure, nil
				}
			}
		}
		t.Notef("reduced coverage: %s refused at the request root without exercising internal partial success", fixture.name)
		return strictQuotaMethodReduced, nil
	}
	t.Errorf("%s candidate returned HTTP %d, want 201, 207, or rejection", fixture.name, response.Status)
	return strictQuotaMethodFailure, nil
}
