package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

func strictQuotaMethodControl(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, before strictQuotaMethodSnapshot, label, method, path string, body []byte, headers map[string]string, expected ...int) (strictQuotaMethodResult, strictQuotaMethodSnapshot, *client.Response, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, path, body, headers)
	if err != nil {
		return strictQuotaMethodFailure, before, nil, err
	}
	after, err := strictQuotaMethodCapture(ctx, state, fixture, label+" after")
	if err != nil {
		return strictQuotaMethodFailure, before, response, err
	}
	strictQuotaMethodCheckAllocation(t, label, before.quota, after.quota)
	if strictQuotaMethodRejection(response.Status) {
		strictQuotaMethodResponseNote(t, label+" control refusal", response)
		if differences := strictQuotaMethodDiff(before, after, fixture.addedPath); len(differences) != 0 {
			t.Errorf("%s refusal changed fixture state: %s", label, strings.Join(differences, "; "))
			return strictQuotaMethodFailure, after, response, nil
		}
		return strictQuotaMethodReduced, after, response, nil
	}
	matched := false
	for _, status := range expected {
		matched = matched || response.Status == status
	}
	if !matched {
		t.Errorf("%s returned HTTP %d, want %v", label, response.Status, expected)
		return strictQuotaMethodFailure, after, response, nil
	}
	strictNoteStatus(t, label+" control", response)
	return strictQuotaMethodSuccess, after, response, nil
}

func strictQuotaMethodDeleteControl(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, before strictQuotaMethodSnapshot, label, path string) (strictQuotaMethodResult, strictQuotaMethodSnapshot, error) {
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, label, "DELETE", path, nil, nil, http.StatusOK, http.StatusNoContent)
	return result, after, err
}

func strictQuotaMethodParent(path string) string {
	index := strings.LastIndex(strings.TrimSuffix(path, "/"), "/")
	if index <= 0 {
		return ""
	}
	return strings.TrimSuffix(path, "/")[:index]
}

func strictQuotaMethodNamespace(t *harness.T, label string, fixture *strictQuotaMethodFixture, snapshot strictHeaderSnapshot, skipMembers map[string]bool) bool {
	valid := true
	collectionSet := map[string]bool{}
	for _, path := range fixture.header.collections {
		collectionSet[path] = true
	}
	for _, path := range fixture.header.paths {
		current := snapshot.Paths[path]
		if current.PropfindStatus != http.StatusMultiStatus && current.PropfindStatus != http.StatusNotFound {
			t.Errorf("%s %s PROPFIND status = %d, want 207 or 404", label, path, current.PropfindStatus)
			valid = false
			continue
		}
		exists := current.PropfindStatus == http.StatusMultiStatus
		if fixture.header.bodyPaths[path] {
			wantGET := http.StatusNotFound
			if exists {
				wantGET = http.StatusOK
			}
			if current.GETStatus != wantGET {
				t.Errorf("%s %s GET/PROPFIND existence = %d/%d", label, path, current.GETStatus, current.PropfindStatus)
				valid = false
			}
		}
		if !exists {
			continue
		}
		parent := strictQuotaMethodParent(path)
		if parent != "" && snapshot.Paths[parent].PropfindStatus == http.StatusNotFound {
			t.Errorf("%s %s exists while its parent %s is absent", label, path, parent)
			valid = false
		}
		if current.ResourceType.Status != http.StatusOK || current.ResourceType.Collection != collectionSet[path] {
			t.Errorf("%s %s has inconsistent resourcetype", label, path)
			valid = false
		}
		if !collectionSet[path] || skipMembers[path] {
			continue
		}
		if current.MembersStatus != http.StatusMultiStatus {
			t.Errorf("%s %s Depth-1 status = %d", label, path, current.MembersStatus)
			valid = false
			continue
		}
		expected := []string{strictHrefPath("/" + path)}
		for _, candidate := range fixture.header.paths {
			if candidate != path && strictQuotaMethodParent(candidate) == path && snapshot.Paths[candidate].PropfindStatus == http.StatusMultiStatus {
				expected = append(expected, strictHrefPath("/"+candidate))
			}
		}
		actual := append([]string(nil), current.Members...)
		sort.Strings(expected)
		sort.Strings(actual)
		if !reflect.DeepEqual(expected, actual) {
			t.Errorf("%s %s members = %v, want %v", label, path, actual, expected)
			valid = false
		}
	}
	return valid
}

func strictQuotaMethodAccepted(t *harness.T, label string) strictQuotaMethodResult {
	t.Notef("reduced coverage: %s succeeded within the previous allocation; exhaustion is inconclusive", label)
	return strictQuotaMethodReduced
}

func strictQuotaMethodRecordedMutation(t *harness.T, label string, changed bool) {
	if changed {
		t.Notef("%s rejection left a recorded partial outcome; no atomic rollback is invented for this method", label)
	}
}

func strictQuotaMethodPutCreate(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/put-create"
	control := col + "/control.txt"
	target := col + "/target.txt"
	strictQuotaMethodTrackFixture(state, fixture, []string{col}, []string{control, target})
	before, err := strictQuotaMethodCapture(ctx, state, fixture, "put-create initial")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, "put-create MKCOL", "MKCOL", col, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, "put-create valid PUT", "PUT", control, []byte("control"), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	if after.header.Paths[control].Body != "control" {
		t.Errorf("put-create valid control stored %q", after.header.Paths[control].Body)
		return strictQuotaMethodFailure, nil
	}
	before = after
	result, after, err = strictQuotaMethodDeleteControl(ctx, state, fixture, before, "put-create control DELETE", control)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	size, reason := strictQuotaMethodCandidateSize(before, 1)
	if reason != "" {
		t.Notef("reduced coverage: put-create %s", reason)
		return strictQuotaMethodReduced, nil
	}
	body := strictQuotaAccountingBody(size, 19)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", target, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	strictQuotaMethodResponseNote(t, "put-create candidate", response)
	after, err = strictQuotaMethodCapture(ctx, state, fixture, "put-create candidate after")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	allocation := strictQuotaMethodCheckAllocation(t, "put-create candidate", before.quota, after.quota)
	namespace := strictQuotaMethodNamespace(t, "put-create", fixture, after.header, nil)
	if !allocation || !namespace {
		return strictQuotaMethodFailure, nil
	}
	if response.Status >= 200 && response.Status < 300 {
		if response.Status != http.StatusCreated || after.header.Paths[target].Body != string(body) {
			t.Errorf("put-create success status/body = %d/%d, want 201/%d", response.Status, len(after.header.Paths[target].Body), len(body))
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodAccepted(t, "put-create"), nil
	}
	if !strictQuotaMethodRejection(response.Status) {
		t.Errorf("put-create candidate returned HTTP %d", response.Status)
		return strictQuotaMethodFailure, nil
	}
	strictQuotaMethodRecordedMutation(t, "put-create", after.header.Paths[target].PropfindStatus == http.StatusMultiStatus)
	return strictQuotaMethodSuccess, nil
}

func strictQuotaMethodPutOverwrite(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/put-overwrite"
	target := col + "/target.txt"
	strictQuotaMethodTrackFixture(state, fixture, []string{col}, []string{target})
	before, err := strictQuotaMethodCapture(ctx, state, fixture, "put-overwrite initial")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, "put-overwrite MKCOL", "MKCOL", col, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, "put-overwrite create", "PUT", target, []byte("original"), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, "put-overwrite valid overwrite", "PUT", target, []byte("control"), map[string]string{"Content-Type": "text/plain"}, http.StatusOK, http.StatusNoContent)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	if after.header.Paths[target].Body != "control" {
		t.Errorf("put-overwrite valid control stored %q", after.header.Paths[target].Body)
		return strictQuotaMethodFailure, nil
	}
	before = after
	size, reason := strictQuotaMethodCandidateSize(before, 1)
	if reason != "" {
		t.Notef("reduced coverage: put-overwrite %s", reason)
		return strictQuotaMethodReduced, nil
	}
	body := strictQuotaAccountingBody(size, 23)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", target, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	strictQuotaMethodResponseNote(t, "put-overwrite candidate", response)
	after, err = strictQuotaMethodCapture(ctx, state, fixture, "put-overwrite candidate after")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	allocation := strictQuotaMethodCheckAllocation(t, "put-overwrite candidate", before.quota, after.quota)
	namespace := strictQuotaMethodNamespace(t, "put-overwrite", fixture, after.header, nil)
	if !allocation || !namespace {
		return strictQuotaMethodFailure, nil
	}
	if response.Status >= 200 && response.Status < 300 {
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent || after.header.Paths[target].Body != string(body) {
			t.Errorf("put-overwrite success returned HTTP %d with incorrect stored content", response.Status)
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodAccepted(t, "put-overwrite"), nil
	}
	if !strictQuotaMethodRejection(response.Status) {
		t.Errorf("put-overwrite candidate returned HTTP %d", response.Status)
		return strictQuotaMethodFailure, nil
	}
	changed := !reflect.DeepEqual(before.header.Paths[target], after.header.Paths[target])
	strictQuotaMethodRecordedMutation(t, "put-overwrite", changed)
	return strictQuotaMethodSuccess, nil
}

func strictQuotaMethodPropertyResponse(t *harness.T, label string, response *client.Response, path string, expected ...string) (bool, bool) {
	if response.Status != http.StatusMultiStatus {
		return false, false
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus: %v", label, err)
		return false, false
	}
	resource := strictResponse(t, multistatus, path, label)
	if resource == nil {
		return false, false
	}
	failed := false
	success := true
	for _, local := range expected {
		if strictPropstat(resource, testNamespace, local) == nil {
			t.Errorf("%s omitted the propstat for %s", label, local)
			success = false
		}
	}
	seen := 0
	for _, propstat := range resource.Propstats {
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			t.Errorf("%s has invalid propstat status %q", label, propstat.Status)
			success = false
			continue
		}
		seen++
		if code >= 200 && code < 300 {
			if failed {
				success = false
			}
			continue
		}
		failed = true
		success = false
		strictNoteStatus(t, fmt.Sprintf("%s propstat", label), &client.Response{Status: code})
		if code != http.StatusInsufficientStorage {
			t.Notef("SHOULD: %s property failure used HTTP %d instead of 507", label, code)
		}
	}
	if seen == 0 {
		t.Errorf("%s omitted property statuses", label)
		return false, false
	}
	if failed {
		strictExpectNo200Propstats(t, label, resource)
		found, err := strictHasXMLElement(response.Body, davNamespace, "quota-not-exceeded")
		if err != nil {
			t.Errorf("%s returned malformed error XML: %v", label, err)
		} else if !found {
			t.Notef("SHOULD: %s property failure omitted DAV:quota-not-exceeded", label)
		}
	}
	return failed, success && !failed
}

func strictQuotaMethodProppatch(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/proppatch"
	target := col + "/target.txt"
	fixture.addedPath = target
	strictQuotaMethodTrackFixture(state, fixture, []string{col}, []string{target})
	before, err := strictQuotaMethodCapture(ctx, state, fixture, "proppatch initial")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, "proppatch MKCOL", "MKCOL", col, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, "proppatch PUT", "PUT", target, []byte("original"), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	controlBody := dav.PropPatchSetBody(`<X:marker xmlns:X="` + testNamespace + `">stable</X:marker>`)
	result, after, response, err := strictQuotaMethodControl(ctx, state, fixture, before, "proppatch valid control", "PROPPATCH", target, controlBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"}, http.StatusMultiStatus)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	failed, success := strictQuotaMethodPropertyResponse(t, "proppatch valid control", response, target, "marker")
	if failed || !success || after.header.Paths[target].Marker.Status != http.StatusOK || after.header.Paths[target].Marker.Text != "stable" {
		t.Errorf("proppatch valid control did not store the marker atomically")
		return strictQuotaMethodFailure, nil
	}
	before = after
	candidate := []byte(`<D:propertyupdate xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:set><D:prop><X:marker>changed</X:marker></D:prop></D:set><D:set><D:prop><X:added>value</X:added></D:prop></D:set></D:propertyupdate>`)
	size, reason := strictQuotaMethodCandidateSize(before, len(candidate))
	if reason != "" {
		t.Notef("reduced coverage: proppatch %s", reason)
		return strictQuotaMethodReduced, nil
	}
	padding := size - len(candidate)
	candidate = append(candidate, make([]byte, padding)...)
	for index := len(candidate) - padding; index < len(candidate); index++ {
		candidate[index] = ' '
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", target, candidate, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	after, err = strictQuotaMethodCapture(ctx, state, fixture, "proppatch candidate after")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	allocation := strictQuotaMethodCheckAllocation(t, "proppatch candidate", before.quota, after.quota)
	if !allocation {
		return strictQuotaMethodFailure, nil
	}
	if response.Status == http.StatusMultiStatus {
		failed, success = strictQuotaMethodPropertyResponse(t, "proppatch candidate", response, target, "marker", "added")
		if failed {
			if differences := strictQuotaMethodDiff(before, after, target); len(differences) != 0 {
				t.Errorf("proppatch atomic failure changed properties: %s", strings.Join(differences, "; "))
				return strictQuotaMethodFailure, nil
			}
			return strictQuotaMethodSuccess, nil
		}
		if success && after.header.Paths[target].Marker.Text == "changed" && after.added.Status == http.StatusOK && after.added.Text == "value" {
			return strictQuotaMethodAccepted(t, "proppatch"), nil
		}
		t.Errorf("proppatch success response and stored properties disagree")
		return strictQuotaMethodFailure, nil
	}
	strictQuotaMethodResponseNote(t, "proppatch candidate", response)
	if strictQuotaMethodRejection(response.Status) {
		if differences := strictQuotaMethodDiff(before, after, target); len(differences) != 0 {
			t.Errorf("proppatch high-level failure changed properties: %s", strings.Join(differences, "; "))
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodSuccess, nil
	}
	t.Errorf("proppatch candidate returned HTTP %d, want 207 or high-level rejection", response.Status)
	return strictQuotaMethodFailure, nil
}

func strictQuotaMethodMKCOL(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/mkcol"
	control := col + "/control"
	target := col + "/target"
	strictQuotaMethodTrackFixture(state, fixture, []string{col, control, target}, nil)
	before, err := strictQuotaMethodCapture(ctx, state, fixture, "mkcol initial")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, "mkcol parent", "MKCOL", col, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, "mkcol valid control", "MKCOL", control, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, err = strictQuotaMethodDeleteControl(ctx, state, fixture, before, "mkcol control DELETE", control)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	size, reason := strictQuotaMethodCandidateSize(before, 1)
	if reason != "" {
		t.Notef("reduced coverage: mkcol %s", reason)
		return strictQuotaMethodReduced, nil
	}
	body := strictQuotaAccountingBody(size, 29)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", target, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	strictQuotaMethodResponseNote(t, "mkcol candidate", response)
	after, err = strictQuotaMethodCapture(ctx, state, fixture, "mkcol candidate after")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	allocation := strictQuotaMethodCheckAllocation(t, "mkcol candidate", before.quota, after.quota)
	namespace := strictQuotaMethodNamespace(t, "mkcol", fixture, after.header, map[string]bool{target: true})
	if !allocation || !namespace {
		return strictQuotaMethodFailure, nil
	}
	if response.Status == http.StatusUnsupportedMediaType {
		if differences := strictQuotaMethodDiff(before, after, ""); len(differences) != 0 {
			t.Errorf("mkcol unsupported-body refusal changed state: %s", strings.Join(differences, "; "))
			return strictQuotaMethodFailure, nil
		}
		t.Notef("reduced coverage: mkcol does not support the bounded candidate entity")
		return strictQuotaMethodReduced, nil
	}
	if response.Status >= 200 && response.Status < 300 {
		if response.Status != http.StatusCreated || after.header.Paths[target].ResourceType.Collection != true {
			t.Errorf("mkcol success returned HTTP %d without a collection", response.Status)
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodAccepted(t, "mkcol"), nil
	}
	if !strictQuotaMethodRejection(response.Status) {
		t.Errorf("mkcol candidate returned HTTP %d", response.Status)
		return strictQuotaMethodFailure, nil
	}
	strictQuotaMethodRecordedMutation(t, "mkcol", after.header.Paths[target].PropfindStatus == http.StatusMultiStatus)
	return strictQuotaMethodSuccess, nil
}
