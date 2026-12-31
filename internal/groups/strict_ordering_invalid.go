package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictInvalidOrderingResource struct {
	status int
	body   []byte
}

type strictInvalidPositionProfile struct {
	name         string
	method       string
	position     string
	precondition string
	unordered    bool
	replacement  bool
	malformed    bool
}

type strictInvalidOrderpatchProfile struct {
	name         string
	ordering     string
	invalid      string
	precondition string
	unordered    bool
	requestURI   bool
}

func strictInvalidOrderingGET(ctx context.Context, t *harness.T, path string) (strictInvalidOrderingResource, error) {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictInvalidOrderingResource{}, err
	}
	return strictInvalidOrderingResource{status: response.Status, body: append([]byte(nil), response.Body...)}, nil
}

func strictInvalidOrderingExpectResource(t *harness.T, label string, got, want strictInvalidOrderingResource) error {
	if got.status != want.status || !bytes.Equal(got.body, want.body) {
		t.Errorf("%s resource changed from HTTP %d/%q to HTTP %d/%q", label, want.status, want.body, got.status, got.body)
		return fmt.Errorf("%s resource changed", label)
	}
	return nil
}

func strictInvalidOrderingExpectSnapshot(t *harness.T, label, collection string, before, after strictCapabilitySnapshot, ordered bool) error {
	if before.orderingPresent != after.orderingPresent || before.ordering != after.ordering {
		t.Errorf("%s ordering-type changed from %q (present %t) to %q (present %t)", label, before.ordering, before.orderingPresent, after.ordering, after.orderingPresent)
		return fmt.Errorf("%s ordering-type changed", label)
	}
	if ordered {
		return strictOrderExpectMembers(t, label+" member rollback", after.members, before.members)
	}
	if !strictHrefSetEqual(after.members, before.members) {
		t.Errorf("%s member set changed from %v to %v", label, before.members, after.members)
		return fmt.Errorf("%s member set changed", label)
	}
	return nil
}

func strictInvalidOrderingPrecondition(body []byte, precondition string) (bool, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return false, nil
	}
	root, err := strictParseXML(body)
	if err != nil {
		return false, err
	}
	return strictXMLDescendant(root, davNamespace, precondition) != nil, nil
}

func strictInvalidOrderingFinish(label string, count int) error {
	if count == 0 {
		return harness.NotApplicablef("%s no applicable compliant rejection was exercised", label)
	}
	return nil
}

func strictInvalidPositionProfiles() []strictInvalidPositionProfile {
	var profiles []strictInvalidPositionProfile
	for _, method := range []string{"PUT", "MKCOL", "COPY", "MOVE"} {
		profiles = append(profiles,
			strictInvalidPositionProfile{name: strings.ToLower(method) + "-unordered", method: method, position: "first", precondition: "collection-must-be-ordered", unordered: true, replacement: method == "PUT" || method == "COPY"},
			strictInvalidPositionProfile{name: strings.ToLower(method) + "-missing-reference", method: method, position: "before missing.html", precondition: "segment-must-identify-member", replacement: method == "PUT" || method == "MOVE"},
			strictInvalidPositionProfile{name: strings.ToLower(method) + "-self-reference", method: method, position: "self", precondition: "segment-must-identify-member", replacement: method != "MKCOL"},
		)
	}
	for _, position := range []string{"middle", "before", "first extra"} {
		profiles = append(profiles, strictInvalidPositionProfile{name: "put-malformed-" + strings.ReplaceAll(position, " ", "-"), method: "PUT", position: position, malformed: true})
	}
	return profiles
}

func strictInvalidPositionRunProfile(ctx context.Context, t *harness.T, profile strictInvalidPositionProfile) (bool, error) {
	label := "19g.6 Position " + profile.name
	collection := davCol(t, "strict-invalid-position-"+profile.name)
	ordering := "DAV:custom"
	if profile.unordered {
		ordering = ""
	}
	created, err := strictCapabilityCreateCollection(ctx, t, collection, ordering, label, false)
	if err != nil || !created {
		return false, err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := strictCapabilityPut(ctx, t, collection+"/"+segment, segment, label+" fixture PUT "+segment); err != nil {
			return false, err
		}
	}
	targetSegment := "new.txt"
	if profile.method == "MKCOL" {
		targetSegment = "newcol"
	}
	if profile.replacement {
		targetSegment = "four.html"
	}
	target := collection + "/" + targetSegment
	source := target
	if profile.method == "COPY" || profile.method == "MOVE" {
		source = collection + "/three.html"
	}
	before, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" before")
	if err != nil {
		return false, err
	}
	beforeTarget, err := strictInvalidOrderingGET(ctx, t, target)
	if err != nil {
		return false, err
	}
	var beforeSource strictInvalidOrderingResource
	if source != target {
		beforeSource, err = strictInvalidOrderingGET(ctx, t, source)
		if err != nil {
			return false, err
		}
	}
	if !profile.replacement {
		t.Fixtures.Track(target)
	}
	position := profile.position
	if position == "self" {
		position = "after " + targetSegment
	}
	headers := map[string]string{"Position": position}
	var body []byte
	if profile.method == "PUT" {
		body = []byte("rejected\n")
		headers["Content-Type"] = "text/plain; charset=utf-8"
	}
	if profile.method == "COPY" || profile.method == "MOVE" {
		headers["Destination"] = t.Client.Root() + "/" + target
		headers["Overwrite"] = "T"
	}
	response, err := t.Fixtures.Request(ctx, profile.method, source, body, headers)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" "+profile.method, response)
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: method returned HTTP %d without a positioning response", label, response.Status)
		return false, nil
	}
	validResponse := true
	if response.Status < 400 || response.Status >= 500 {
		t.Errorf("%s returned HTTP %d for an invalid Position, want appropriate 4xx", label, response.Status)
		validResponse = false
	}
	if profile.precondition != "" && response.Status >= 400 && response.Status < 500 {
		found, parseErr := strictInvalidOrderingPrecondition(response.Body, profile.precondition)
		if parseErr != nil {
			t.Errorf("%s returned malformed error XML: %v", label, parseErr)
			validResponse = false
		} else if !found {
			t.Errorf("%s omitted DAV:%s", label, profile.precondition)
			validResponse = false
		}
	}
	after, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" after")
	if err != nil {
		return false, err
	}
	if err := strictInvalidOrderingExpectSnapshot(t, label, collection, before, after, !profile.unordered); err != nil {
		validResponse = false
	}
	afterTarget, err := strictInvalidOrderingGET(ctx, t, target)
	if err != nil {
		return false, err
	}
	if err := strictInvalidOrderingExpectResource(t, label+" target", afterTarget, beforeTarget); err != nil {
		validResponse = false
	}
	if source != target {
		afterSource, err := strictInvalidOrderingGET(ctx, t, source)
		if err != nil {
			return false, err
		}
		if err := strictInvalidOrderingExpectResource(t, label+" source", afterSource, beforeSource); err != nil {
			validResponse = false
		}
	}
	if !validResponse {
		return false, fmt.Errorf("%s invalid response or rollback", label)
	}
	if profile.precondition != "" {
		return true, nil
	}
	controlHeaders := map[string]string{"Position": "first", "Content-Type": "text/plain; charset=utf-8"}
	control, err := t.Fixtures.Request(ctx, "PUT", target, []byte("rejected\n"), controlHeaders)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" valid control", control)
	if strictCapabilityRefusal(control.Status) {
		t.Notef("%s profile skipped: valid Position control returned HTTP %d", label, control.Status)
		return false, nil
	}
	if control.Status != http.StatusCreated {
		t.Errorf("%s valid Position control returned HTTP %d, want 201", label, control.Status)
		return false, fmt.Errorf("%s valid control returned HTTP %d", label, control.Status)
	}
	controlTarget, err := strictInvalidOrderingGET(ctx, t, target)
	if err != nil {
		return false, err
	}
	if controlTarget.status != http.StatusOK || string(controlTarget.body) != "rejected\n" {
		t.Errorf("%s valid control stored HTTP %d/%q", label, controlTarget.status, controlTarget.body)
		return false, fmt.Errorf("%s valid control was not stored", label)
	}
	return true, nil
}

func strictInvalidPositionRun(ctx context.Context, t *harness.T) error {
	count := 0
	for _, profile := range strictInvalidPositionProfiles() {
		counted, err := strictInvalidPositionRunProfile(ctx, t, profile)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.6 invalid Position", count)
}

func strictInvalidOrderpatchProfiles() []strictInvalidOrderpatchProfile {
	valid := `<D:order-member><D:segment>three.html</D:segment><D:position><D:last/></D:position></D:order-member>`
	return []strictInvalidOrderpatchProfile{
		{name: "missing-reference", invalid: valid + `<D:order-member><D:segment>two.html</D:segment><D:position><D:before>missing.html</D:before></D:position></D:order-member>`, precondition: "segment-must-identify-member"},
		{name: "self-reference", invalid: valid + `<D:order-member><D:segment>two.html</D:segment><D:position><D:after>two.html</D:after></D:position></D:order-member>`, precondition: "segment-must-identify-member"},
		{name: "malformed-position", invalid: valid + `<D:order-member><D:segment>two.html</D:segment><D:position><D:middle/></D:position></D:order-member>`},
		{name: "relative-ordering", ordering: "relative-ordering", invalid: valid, requestURI: true},
		{name: "unordered-collection", invalid: valid + `<D:order-member><D:segment>two.html</D:segment><D:position><D:first/></D:position></D:order-member>`, precondition: "collection-must-be-ordered", unordered: true},
	}
}

func strictInvalidOrderpatchBody(profile strictInvalidOrderpatchProfile) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:">`)
	if profile.ordering != "" {
		body.WriteString(`<D:ordering-type><D:href>` + strictOrderXMLEscape(profile.ordering) + `</D:href></D:ordering-type>`)
	}
	body.WriteString(profile.invalid)
	body.WriteString(`</D:orderpatch>`)
	return []byte(body.String())
}

func strictInvalidOrderpatchControlBody() []byte {
	return []byte(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:"><D:order-member><D:segment>three.html</D:segment><D:position><D:last/></D:position></D:order-member></D:orderpatch>`)
}

func strictInvalidOrderpatchResponse(root *strictXMLNode, collection, affected, precondition string, requestURI bool) (bool, bool) {
	collectionPath := strictHrefPath("/" + collection)
	affectedPath := strictHrefPath("/" + affected)
	failing := false
	named := precondition == ""
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictHrefPath(collectionHref(response))
		relevant := href == collectionPath || !requestURI && href == affectedPath
		if !relevant {
			continue
		}
		statuses := strictXMLChildren(response, davNamespace, "status")
		for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
			statuses = append(statuses, strictXMLFirst(propstat, davNamespace, "status"))
		}
		responseFailing := false
		for _, status := range statuses {
			code, err := dav.StatusCode(strictXMLText(status))
			if err == nil && code >= 300 {
				responseFailing = true
			}
		}
		if !responseFailing {
			continue
		}
		failing = true
		if precondition != "" && strictXMLDescendant(response, davNamespace, precondition) != nil {
			named = true
		}
	}
	return failing, named
}

func strictInvalidOrderpatchRunProfile(ctx context.Context, t *harness.T, profile strictInvalidOrderpatchProfile) (bool, error) {
	label := "19g.6 ORDERPATCH " + profile.name
	collection := davCol(t, "strict-invalid-orderpatch-"+profile.name)
	ordering := "DAV:custom"
	if profile.unordered {
		ordering = ""
	}
	created, err := strictCapabilityCreateCollection(ctx, t, collection, ordering, label, false)
	if err != nil || !created {
		return false, err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := strictCapabilityPut(ctx, t, collection+"/"+segment, segment, label+" fixture PUT "+segment); err != nil {
			return false, err
		}
	}
	before, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" before")
	if err != nil {
		return false, err
	}
	response, err := t.Fixtures.Request(ctx, "ORDERPATCH", collection, strictInvalidOrderpatchBody(profile), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" ORDERPATCH", response)
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: ORDERPATCH returned HTTP %d", label, response.Status)
		return false, nil
	}
	validResponse := true
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		validResponse = false
	} else {
		root, parseErr := strictParseXML(response.Body)
		if parseErr != nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
			t.Errorf("%s returned a malformed multistatus: %v", label, parseErr)
			validResponse = false
		} else {
			failing, named := strictInvalidOrderpatchResponse(root, collection, collection+"/two.html", profile.precondition, profile.requestURI)
			if !failing {
				t.Errorf("%s omitted a failing response for the request-URI or affected member", label)
				validResponse = false
			}
			if !named {
				t.Errorf("%s omitted DAV:%s from the failing response", label, profile.precondition)
				validResponse = false
			}
		}
	}
	after, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" after")
	if err != nil {
		return false, err
	}
	if err := strictInvalidOrderingExpectSnapshot(t, label, collection, before, after, !profile.unordered); err != nil {
		validResponse = false
	}
	if !validResponse {
		return false, fmt.Errorf("%s invalid response or rollback", label)
	}
	if profile.precondition == "" {
		control, err := t.Fixtures.Request(ctx, "ORDERPATCH", collection, strictInvalidOrderpatchControlBody(), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return false, err
		}
		strictNoteStatus(t, label+" valid control", control)
		if strictCapabilityRefusal(control.Status) {
			t.Notef("%s profile skipped: valid ORDERPATCH control returned HTTP %d", label, control.Status)
			return false, nil
		}
		if control.Status < 200 || control.Status >= 300 {
			t.Errorf("%s valid ORDERPATCH control returned HTTP %d", label, control.Status)
			return false, fmt.Errorf("%s valid control returned HTTP %d", label, control.Status)
		}
		if err := strictOrderSuccess(t, label+" valid control", control); err != nil {
			return false, err
		}
		controlSnapshot, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" valid control snapshot")
		if err != nil {
			return false, err
		}
		if controlSnapshot.orderingPresent != before.orderingPresent || controlSnapshot.ordering != before.ordering {
			t.Errorf("%s valid control changed ordering-type", label)
			return false, fmt.Errorf("%s valid control changed ordering-type", label)
		}
		want := strictOrderPaths(collection, []string{"four.html", "one.html", "two.html", "three.html"})
		if err := strictOrderExpectMembers(t, label+" valid control order", controlSnapshot.members, want); err != nil {
			return false, err
		}
	}
	return true, nil
}

func strictInvalidOrderpatchRun(ctx context.Context, t *harness.T) error {
	count := 0
	for _, profile := range strictInvalidOrderpatchProfiles() {
		counted, err := strictInvalidOrderpatchRunProfile(ctx, t, profile)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.6 invalid ORDERPATCH", count)
}
