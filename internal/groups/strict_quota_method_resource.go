package groups

import (
	"context"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/dav"
)

func strictQuotaMethodFiller(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, before strictQuotaMethodSnapshot, filler string) (strictQuotaMethodResult, strictQuotaMethodSnapshot, error) {
	t := state.base.t
	available := before.quota.available
	if available == nil {
		t.Notef("reduced coverage: %s quota-available-bytes is omitted", fixture.name)
		return strictQuotaMethodReduced, before, nil
	}
	if !available.IsUint64() || available.Uint64() >= strictQuotaMethodMaximumBody {
		t.Notef("reduced coverage: %s available quota exceeds the bounded filler limit", fixture.name)
		return strictQuotaMethodReduced, before, nil
	}
	if available.Sign() == 0 {
		return strictQuotaMethodSuccess, before, nil
	}
	body := strictQuotaAccountingBody(int(available.Uint64()), 31)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", filler, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return strictQuotaMethodFailure, before, err
	}
	after, err := strictQuotaMethodCapture(ctx, state, fixture, fixture.name+" filler after")
	if err != nil {
		return strictQuotaMethodFailure, before, err
	}
	if !strictQuotaMethodCheckAllocation(t, fixture.name+" filler", before.quota, after.quota) {
		return strictQuotaMethodFailure, after, nil
	}
	if strictQuotaMethodRejection(response.Status) {
		strictQuotaMethodResponseNote(t, fixture.name+" filler refusal", response)
		if differences := strictQuotaMethodDiff(before, after, fixture.addedPath); len(differences) != 0 {
			t.Errorf("%s filler refusal changed fixture state: %s", fixture.name, strings.Join(differences, "; "))
			return strictQuotaMethodFailure, after, nil
		}
		return strictQuotaMethodReduced, after, nil
	}
	if response.Status != http.StatusCreated || after.header.Paths[filler].Body != string(body) {
		t.Errorf("%s filler returned HTTP %d with incorrect stored content", fixture.name, response.Status)
		return strictQuotaMethodFailure, after, nil
	}
	strictNoteStatus(t, fixture.name+" filler", response)
	return strictQuotaMethodSuccess, after, nil
}

func strictQuotaMethodSetMarkerControl(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, before strictQuotaMethodSnapshot, path, value string) (strictQuotaMethodResult, strictQuotaMethodSnapshot, error) {
	body := dav.PropPatchSetBody(`<X:marker xmlns:X="` + testNamespace + `">` + value + `</X:marker>`)
	result, after, response, err := strictQuotaMethodControl(ctx, state, fixture, before, fixture.name+" marker "+path, "PROPPATCH", path, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"}, http.StatusMultiStatus)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, after, err
	}
	failed, success := strictQuotaMethodPropertyResponse(state.base.t, fixture.name+" marker control", response, path, "marker")
	if failed || !success || after.header.Paths[path].Marker.Status != http.StatusOK || after.header.Paths[path].Marker.Text != value {
		state.base.t.Errorf("%s marker control did not store %q", fixture.name, value)
		return strictQuotaMethodFailure, after, nil
	}
	return strictQuotaMethodSuccess, after, nil
}

func strictQuotaMethodResourceCopyMove(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, method string) (strictQuotaMethodResult, error) {
	t := state.base.t
	col := state.base.root + "/" + fixture.name
	source := col + "/source.txt"
	control := col + "/control.txt"
	destination := col + "/destination.txt"
	filler := col + "/filler.bin"
	fixture.source = source
	fixture.destination = destination
	strictQuotaMethodTrackFixture(state, fixture, []string{col}, []string{source, control, destination, filler})
	before, err := strictQuotaMethodCapture(ctx, state, fixture, fixture.name+" initial")
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	result, after, _, err := strictQuotaMethodControl(ctx, state, fixture, before, fixture.name+" MKCOL", "MKCOL", col, nil, nil, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, fixture.name+" source PUT", "PUT", source, []byte("source-body"), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	result, after, err = strictQuotaMethodSetMarkerControl(ctx, state, fixture, before, source, "source-marker")
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	before = after
	headers := map[string]string{"Destination": t.Client.Root() + "/" + control, "Overwrite": "F"}
	result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, fixture.name+" valid "+method, method, source, nil, headers, http.StatusCreated)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	sourceBefore := before.header.Paths[source]
	controlAfter := after.header.Paths[control]
	if controlAfter.Body != sourceBefore.Body {
		t.Errorf("%s valid control destination body = %q, want %q", fixture.name, controlAfter.Body, sourceBefore.Body)
		return strictQuotaMethodFailure, nil
	}
	if method == "COPY" {
		if !reflect.DeepEqual(sourceBefore, after.header.Paths[source]) {
			t.Errorf("%s valid COPY changed its source", fixture.name)
			return strictQuotaMethodFailure, nil
		}
		if controlAfter.Marker.Status != http.StatusOK || controlAfter.Marker.Text != sourceBefore.Marker.Text {
			t.Notef("SHOULD: %s valid COPY omitted the dead marker", fixture.name)
		}
	} else {
		if after.header.Paths[source].PropfindStatus != http.StatusNotFound || controlAfter.Marker.Status != http.StatusOK || controlAfter.Marker.Text != sourceBefore.Marker.Text {
			t.Errorf("%s valid MOVE did not move content and dead properties exactly once", fixture.name)
			return strictQuotaMethodFailure, nil
		}
	}
	before = after
	result, after, err = strictQuotaMethodDeleteControl(ctx, state, fixture, before, fixture.name+" control DELETE", control)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	if method == "MOVE" {
		before = after
		result, after, _, err = strictQuotaMethodControl(ctx, state, fixture, before, fixture.name+" candidate source PUT", "PUT", source, []byte("source-body"), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated)
		if err != nil || result != strictQuotaMethodSuccess {
			return result, err
		}
		before = after
		result, after, err = strictQuotaMethodSetMarkerControl(ctx, state, fixture, before, source, "source-marker")
		if err != nil || result != strictQuotaMethodSuccess {
			return result, err
		}
	}
	before = after
	result, before, err = strictQuotaMethodFiller(ctx, state, fixture, before, filler)
	if err != nil || result != strictQuotaMethodSuccess {
		return result, err
	}
	headers = map[string]string{"Destination": t.Client.Root() + "/" + destination, "Overwrite": "F"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, source, nil, headers)
	if err != nil {
		return strictQuotaMethodFailure, err
	}
	strictQuotaMethodResponseNote(t, fixture.name+" candidate", response)
	after, err = strictQuotaMethodCapture(ctx, state, fixture, fixture.name+" candidate after")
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
	sourceAfter := after.header.Paths[source]
	destinationAfter := after.header.Paths[destination]
	sourceExists := sourceAfter.PropfindStatus == http.StatusMultiStatus
	destinationExists := destinationAfter.PropfindStatus == http.StatusMultiStatus
	if method == "COPY" {
		if !reflect.DeepEqual(before.header.Paths[source], sourceAfter) {
			t.Errorf("%s candidate changed the COPY source", fixture.name)
			return strictQuotaMethodFailure, nil
		}
		if destinationExists && destinationAfter.Body != before.header.Paths[source].Body {
			t.Errorf("%s left a partial destination file", fixture.name)
			return strictQuotaMethodFailure, nil
		}
		if destinationExists && (destinationAfter.Marker.Status != http.StatusOK || destinationAfter.Marker.Text != before.header.Paths[source].Marker.Text) {
			t.Notef("SHOULD: %s destination omitted the dead marker", fixture.name)
		}
		if response.Status >= 200 && response.Status < 300 {
			if response.Status != http.StatusCreated || !destinationExists {
				t.Errorf("%s success returned HTTP %d without a destination", fixture.name, response.Status)
				return strictQuotaMethodFailure, nil
			}
			return strictQuotaMethodAccepted(t, fixture.name), nil
		}
		if !strictQuotaMethodRejection(response.Status) {
			t.Errorf("%s candidate returned HTTP %d", fixture.name, response.Status)
			return strictQuotaMethodFailure, nil
		}
		strictQuotaMethodRecordedMutation(t, fixture.name, destinationExists)
		return strictQuotaMethodSuccess, nil
	}
	if sourceExists == destinationExists {
		t.Errorf("%s MOVE left duplication or loss: source=%t destination=%t", fixture.name, sourceExists, destinationExists)
		return strictQuotaMethodFailure, nil
	}
	if sourceExists {
		if !reflect.DeepEqual(before.header.Paths[source], sourceAfter) {
			t.Errorf("%s rolled-back MOVE source changed", fixture.name)
			return strictQuotaMethodFailure, nil
		}
		if response.Status >= 200 && response.Status < 300 {
			t.Errorf("%s successful MOVE left the source in place", fixture.name)
			return strictQuotaMethodFailure, nil
		}
		if !strictQuotaMethodRejection(response.Status) {
			t.Errorf("%s candidate returned HTTP %d", fixture.name, response.Status)
			return strictQuotaMethodFailure, nil
		}
		t.Notef("%s rejection rolled back to the complete source", fixture.name)
		return strictQuotaMethodSuccess, nil
	}
	if destinationAfter.Body != before.header.Paths[source].Body || destinationAfter.Marker.Status != http.StatusOK || destinationAfter.Marker.Text != before.header.Paths[source].Marker.Text {
		t.Errorf("%s moved destination lost content or dead properties", fixture.name)
		return strictQuotaMethodFailure, nil
	}
	if response.Status >= 200 && response.Status < 300 {
		if response.Status != http.StatusCreated {
			t.Errorf("%s successful MOVE returned HTTP %d, want 201", fixture.name, response.Status)
			return strictQuotaMethodFailure, nil
		}
		return strictQuotaMethodAccepted(t, fixture.name), nil
	}
	if !strictQuotaMethodRejection(response.Status) {
		t.Errorf("%s candidate returned HTTP %d", fixture.name, response.Status)
		return strictQuotaMethodFailure, nil
	}
	strictQuotaMethodRecordedMutation(t, fixture.name, true)
	return strictQuotaMethodSuccess, nil
}
