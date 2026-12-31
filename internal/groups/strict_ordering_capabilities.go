package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictCapabilitySnapshot struct {
	members         []string
	ordering        string
	orderingPresent bool
}

type strictCapabilityMKCOLProfile struct {
	name     string
	ordering string
	ordered  bool
	optional bool
}

type strictCapabilitySemanticsProfile struct {
	name         string
	ordering     string
	instructions []strictOrderInstruction
	optional     bool
	partial      bool
	unordered    bool
	want         []string
	prefix       []string
	suffix       []string
}

func strictCapabilityAbsoluteURI(t *harness.T, name string) string {
	return strings.TrimSuffix(t.Client.Root(), "/") + "/caldavtest-ordering-" + name + ".invalid"
}

func strictCapabilityRefusal(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

func strictCapabilityCreateCollection(ctx context.Context, t *harness.T, collection, ordering, label string, optional bool) (bool, error) {
	t.Fixtures.Track(collection)
	headers := map[string]string{}
	if ordering != "" {
		headers["Ordering-Type"] = ordering
	}
	response, err := t.Fixtures.Request(ctx, "MKCOL", collection, nil, headers)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" MKCOL "+collection, response)
	if response.Status == http.StatusCreated {
		return true, nil
	}
	if optional && strictCapabilityRefusal(response.Status) {
		t.Notef("%s optional Ordering-Type profile skipped: MKCOL returned HTTP %d", label, response.Status)
		return false, nil
	}
	if strictCapabilityRefusal(response.Status) {
		return false, fmt.Errorf("%s MKCOL %s returned HTTP %d: %w", label, collection, response.Status, fixtures.ErrUnsupported)
	}
	t.Errorf("%s MKCOL %s returned HTTP %d, want 201", label, collection, response.Status)
	return false, fmt.Errorf("%s MKCOL %s returned HTTP %d", label, collection, response.Status)
}

func strictCapabilityPut(ctx context.Context, t *harness.T, path, body, label string) error {
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusOK || response.Status == http.StatusCreated || response.Status == http.StatusNoContent {
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("%s returned HTTP %d", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
}

func strictCapabilityReadSnapshot(ctx context.Context, t *harness.T, collection, label string) (strictCapabilitySnapshot, error) {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", collection, propfindProps("<D:ordering-type/>"), map[string]string{"Depth": "1"})
	if err != nil {
		return strictCapabilitySnapshot{}, err
	}
	strictNoteStatus(t, label+" ordering PROPFIND", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s ordering PROPFIND returned HTTP %d, want 207", label, response.Status)
		return strictCapabilitySnapshot{}, fmt.Errorf("%s ordering PROPFIND returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s ordering PROPFIND returned malformed XML: %v", label, err)
		return strictCapabilitySnapshot{}, fmt.Errorf("%s ordering PROPFIND returned malformed XML: %w", label, err)
	}
	collectionResponse := strictXMLResponse(root, collection)
	if collectionResponse == nil {
		t.Errorf("%s ordering PROPFIND omitted collection %s", label, collection)
		return strictCapabilitySnapshot{}, fmt.Errorf("%s ordering PROPFIND omitted collection", label)
	}
	snapshot := strictCapabilitySnapshot{}
	orderingNode := strictXMLProperty(collectionResponse, davNamespace, "ordering-type", 200)
	if orderingNode != nil {
		href := strictXMLFirst(orderingNode, davNamespace, "href")
		if href == nil {
			t.Errorf("%s ordering-type omitted DAV:href", label)
			return snapshot, fmt.Errorf("%s ordering-type omitted DAV:href", label)
		}
		snapshot.orderingPresent = true
		snapshot.ordering = strictXMLText(href)
	}
	collectionPath := strictHrefPath(collectionHref(collectionResponse))
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		if responseNode == collectionResponse {
			continue
		}
		href := strictXMLText(strictXMLFirst(responseNode, davNamespace, "href"))
		path := strictHrefPath(href)
		if path != "" && path != collectionPath {
			snapshot.members = append(snapshot.members, path)
		}
	}
	return snapshot, nil
}

func strictCapabilityExpectSnapshot(t *harness.T, label, collection string, snapshot strictCapabilitySnapshot, ordered bool, want []string) error {
	paths := strictOrderPaths(collection, want)
	if ordered {
		return strictOrderExpectMembers(t, label, snapshot.members, paths)
	}
	if !strictHrefSetEqual(snapshot.members, paths) {
		t.Errorf("%s member set = %v, want %v", label, snapshot.members, paths)
		return fmt.Errorf("%s member set differs", label)
	}
	return nil
}

func strictCapabilityExpectOrdering(t *harness.T, label string, snapshot strictCapabilitySnapshot, profile strictCapabilityMKCOLProfile) error {
	if profile.ordering == "" && !snapshot.orderingPresent {
		t.Notef("%s default MKCOL omitted ordering-type; assuming DAV:unordered as permitted by RFC 3648 §4.1.1", label)
		return nil
	}
	want := profile.ordering
	if want == "" {
		want = "DAV:unordered"
	}
	if !snapshot.orderingPresent || snapshot.ordering != want {
		t.Errorf("%s ordering-type = %q (present %t), want %q", label, snapshot.ordering, snapshot.orderingPresent, want)
		return fmt.Errorf("%s ordering-type differs", label)
	}
	return nil
}

func strictCapabilityAllprop(ctx context.Context, t *harness.T, collection, label string) error {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", collection, dav.PropfindBody(true), map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" allprop", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s allprop returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("%s allprop returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s allprop returned malformed XML: %v", label, err)
		return fmt.Errorf("%s allprop returned malformed XML: %w", label, err)
	}
	collectionResponse := strictXMLResponse(root, collection)
	if collectionResponse == nil {
		t.Errorf("%s allprop omitted collection %s", label, collection)
		return fmt.Errorf("%s allprop omitted collection", label)
	}
	if strictXMLProperty(collectionResponse, davNamespace, "ordering-type", 200) != nil {
		t.Notef("SHOULD NOT: %s allprop returned DAV:ordering-type", label)
	}
	return nil
}

func strictCapabilityRunMKCOLProfile(ctx context.Context, t *harness.T, profile strictCapabilityMKCOLProfile) error {
	label := "19g.5b MKCOL " + profile.name
	collection := davCol(t, "strict-ordering-mkcol-"+profile.name)
	ordering := profile.ordering
	if profile.name == "absolute" {
		ordering = strictCapabilityAbsoluteURI(t, "mkcol")
	}
	created, err := strictCapabilityCreateCollection(ctx, t, collection, ordering, label, profile.optional)
	if err != nil || !created {
		return err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := strictCapabilityPut(ctx, t, collection+"/"+segment, segment, label+" fixture PUT "+segment); err != nil {
			return err
		}
	}
	first, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" first")
	if err != nil {
		return err
	}
	second, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" second")
	if err != nil {
		return err
	}
	profile.ordering = ordering
	if err := strictCapabilityExpectOrdering(t, label, first, profile); err != nil {
		return err
	}
	if err := strictCapabilityExpectOrdering(t, label+" second", second, profile); err != nil {
		return err
	}
	if err := strictCapabilityExpectSnapshot(t, label+" first member set", collection, first, profile.ordered, initial); err != nil {
		return err
	}
	if err := strictCapabilityExpectSnapshot(t, label+" second member set", collection, second, profile.ordered, initial); err != nil {
		return err
	}
	return strictCapabilityAllprop(ctx, t, collection, label)
}

func strictCapabilityMKCOLRun(ctx context.Context, t *harness.T) error {
	profiles := []strictCapabilityMKCOLProfile{
		{name: "default"},
		{name: "unordered", ordering: "DAV:unordered"},
		{name: "custom", ordering: "DAV:custom", ordered: true},
		{name: "absolute", ordered: true, optional: true},
	}
	for _, profile := range profiles {
		if err := strictCapabilityRunMKCOLProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}

func strictCapabilitySemanticsBody(ordering string, instructions []strictOrderInstruction) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:"><D:ordering-type><D:href>` + strictOrderXMLEscape(ordering) + `</D:href></D:ordering-type>`)
	for _, instruction := range instructions {
		body.WriteString(`<D:order-member><D:segment>` + strictOrderXMLEscape(instruction.segment) + `</D:segment><D:position>`)
		switch instruction.position {
		case "first", "last":
			body.WriteString(`<D:` + instruction.position + `/>`)
		case "before", "after":
			body.WriteString(`<D:` + instruction.position + `>` + strictOrderXMLEscape(instruction.reference) + `</D:` + instruction.position + `>`)
		}
		body.WriteString(`</D:position></D:order-member>`)
	}
	body.WriteString(`</D:orderpatch>`)
	return []byte(body.String())
}

func strictCapabilitySemanticsProfiles(t *harness.T) []strictCapabilitySemanticsProfile {
	return []strictCapabilitySemanticsProfile{
		{
			name: "partial", ordering: strictCapabilityAbsoluteURI(t, "partial"), optional: true, partial: true,
			instructions: []strictOrderInstruction{{segment: "two.html", position: "first"}, {segment: "one.html", position: "first"}},
			prefix:       []string{"one.html", "two.html"}, suffix: []string{"three.html", "four.html"},
		},
		{
			name: "complete", ordering: strictCapabilityAbsoluteURI(t, "complete"), optional: true,
			instructions: []strictOrderInstruction{{segment: "two.html", position: "first"}, {segment: "one.html", position: "first"}, {segment: "three.html", position: "last"}, {segment: "four.html", position: "last"}},
			want:         []string{"one.html", "two.html", "three.html", "four.html"},
		},
		{name: "unordered", ordering: "DAV:unordered", unordered: true, want: strictOrderInitialMembers()},
	}
}

func strictCapabilityRunSemanticsProfile(ctx context.Context, t *harness.T, profile strictCapabilitySemanticsProfile) error {
	label := "19g.5b ORDERPATCH " + profile.name
	collection := davCol(t, "strict-ordering-semantics-"+profile.name)
	created, err := strictCapabilityCreateCollection(ctx, t, collection, "DAV:custom", label, false)
	if err != nil || !created {
		return err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := strictCapabilityPut(ctx, t, collection+"/"+segment, segment, label+" fixture PUT "+segment); err != nil {
			return err
		}
	}
	before, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" initial")
	if err != nil {
		return err
	}
	if !before.orderingPresent || before.ordering != "DAV:custom" {
		t.Errorf("%s initial ordering-type = %q, want DAV:custom", label, before.ordering)
		return fmt.Errorf("%s initial ordering-type differs", label)
	}
	if err := strictCapabilityExpectSnapshot(t, label+" initial order", collection, before, true, initial); err != nil {
		return err
	}
	response, err := t.Fixtures.Request(ctx, "ORDERPATCH", collection, strictCapabilitySemanticsBody(profile.ordering, profile.instructions), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if profile.optional && strictCapabilityRefusal(response.Status) {
		strictNoteStatus(t, label+" optional ORDERPATCH", response)
		t.Notef("%s optional absolute ordering semantics profile skipped: ORDERPATCH returned HTTP %d", label, response.Status)
		return nil
	}
	if err := strictOrderSuccess(t, label+" ORDERPATCH", response); err != nil {
		return err
	}
	first, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" first final")
	if err != nil {
		return err
	}
	second, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" second final")
	if err != nil {
		return err
	}
	for index, snapshot := range []strictCapabilitySnapshot{first, second} {
		if !snapshot.orderingPresent || snapshot.ordering != profile.ordering {
			t.Errorf("%s final snapshot %d ordering-type = %q, want %q", label, index+1, snapshot.ordering, profile.ordering)
			return fmt.Errorf("%s final ordering-type differs", label)
		}
	}
	if profile.unordered {
		if err := strictCapabilityExpectSnapshot(t, label+" first member set", collection, first, false, profile.want); err != nil {
			return err
		}
		return strictCapabilityExpectSnapshot(t, label+" second member set", collection, second, false, profile.want)
	}
	if profile.partial {
		if len(first.members) != len(initial) {
			t.Errorf("%s final member count = %d, want %d", label, len(first.members), len(initial))
			return fmt.Errorf("%s final member count differs", label)
		}
		prefix := strictOrderPaths(collection, profile.prefix)
		if !strictHrefSetEqual(first.members[:len(prefix)], prefix) || strings.Join(first.members[:len(prefix)], "\x00") != strings.Join(prefix, "\x00") {
			t.Errorf("%s client-specified prefix = %v, want exact %v", label, first.members[:len(prefix)], prefix)
			return fmt.Errorf("%s client-specified prefix differs", label)
		}
		suffix := strictOrderPaths(collection, profile.suffix)
		if !strictHrefSetEqual(first.members[len(prefix):], suffix) {
			t.Errorf("%s server-assigned suffix = %v, want member set %v", label, first.members[len(prefix):], suffix)
			return fmt.Errorf("%s server-assigned suffix differs", label)
		}
		if strings.Join(first.members, "\x00") != strings.Join(second.members, "\x00") {
			t.Errorf("%s ordered PROPFIND results differ between repeated reads", label)
			return fmt.Errorf("%s repeated ordered reads differ", label)
		}
		return strictCapabilityExpectSnapshot(t, label+" second member set", collection, second, false, initial)
	}
	if err := strictCapabilityExpectSnapshot(t, label+" first final order", collection, first, true, profile.want); err != nil {
		return err
	}
	return strictCapabilityExpectSnapshot(t, label+" second final order", collection, second, true, profile.want)
}

func strictCapabilitySemanticsRun(ctx context.Context, t *harness.T) error {
	for _, profile := range strictCapabilitySemanticsProfiles(t) {
		if err := strictCapabilityRunSemanticsProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}

func strictCapabilityOptions(ctx context.Context, t *harness.T, path, label string, optional bool) (*client.Response, bool, error) {
	response, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		if optional {
			t.Notef("%s optional OPTIONS profile skipped: %v", label, err)
			return nil, false, nil
		}
		return nil, false, err
	}
	strictNoteStatus(t, label+" OPTIONS "+path, response)
	if response.Status < 200 || response.Status >= 300 {
		if optional {
			t.Notef("%s optional OPTIONS profile skipped: HTTP %d", label, response.Status)
			return response, false, nil
		}
		t.Errorf("%s OPTIONS %s returned HTTP %d, want 2xx", label, path, response.Status)
		return response, false, fmt.Errorf("%s OPTIONS returned HTTP %d", label, response.Status)
	}
	return response, strictHeaderToken(response.Headers, "DAV", "ordered-collections"), nil
}

func strictCapabilityMethodCount(node *strictXMLNode, method string) int {
	count := 0
	for _, supported := range strictXMLChildren(node, davNamespace, "supported-method") {
		if strings.EqualFold(strictXMLAttr(supported, "", "name"), method) {
			count++
		}
	}
	return count
}

func strictCapabilityLivePropertyCount(node *strictXMLNode, space, local string) int {
	count := 0
	for _, supported := range strictXMLChildren(node, davNamespace, "supported-live-property") {
		property := strictXMLFirst(supported, davNamespace, "prop")
		if strictXMLFirst(property, space, local) != nil {
			count++
		}
	}
	return count
}

func strictCapabilityCheckCollection(ctx context.Context, t *harness.T, collection string, options *client.Response) error {
	label := "19g.5b capability collection"
	allowed := strictAllowMethods(options.Headers.Values("Allow"))
	if !allowed["ORDERPATCH"] {
		t.Errorf("%s OPTIONS Allow omitted ORDERPATCH", label)
		return fmt.Errorf("%s Allow omitted ORDERPATCH", label)
	}
	body := propfindProps("<D:resourcetype/>", "<D:ordering-type/>", "<D:supported-method-set/>", "<D:supported-live-property-set/>")
	response, err := t.Fixtures.Request(ctx, "PROPFIND", collection, body, map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" capability PROPFIND", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s capability PROPFIND returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("%s capability PROPFIND returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s capability PROPFIND returned malformed XML: %v", label, err)
		return fmt.Errorf("%s capability PROPFIND returned malformed XML: %w", label, err)
	}
	resource := strictXMLResponse(root, collection)
	if resource == nil {
		t.Errorf("%s capability PROPFIND omitted %s", label, collection)
		return fmt.Errorf("%s capability PROPFIND omitted collection", label)
	}
	resourceType := strictXMLProperty(resource, davNamespace, "resourcetype", 200)
	if strictXMLFirst(resourceType, davNamespace, "collection") == nil {
		t.Errorf("%s ordered-collections was advertised without a collection resourcetype", label)
		return fmt.Errorf("%s resourcetype is not a collection", label)
	}
	ordering := strictXMLProperty(resource, davNamespace, "ordering-type", 200)
	if href := strictXMLFirst(ordering, davNamespace, "href"); href == nil || strictXMLText(href) != "DAV:custom" {
		t.Errorf("%s capability ordering-type does not match the created DAV:custom collection", label)
		return fmt.Errorf("%s capability ordering-type differs", label)
	}
	methods := strictXMLProperty(resource, davNamespace, "supported-method-set", 200)
	if methods == nil {
		t.Errorf("%s omitted successful DAV:supported-method-set", label)
		return fmt.Errorf("%s supported-method-set is missing", label)
	}
	if count := strictCapabilityMethodCount(methods, "ORDERPATCH"); count != 1 {
		t.Errorf("%s supported-method-set contains ORDERPATCH %d times, want exactly one and agreement with Allow", label, count)
		return fmt.Errorf("%s supported-method-set ORDERPATCH count = %d", label, count)
	}
	live := strictXMLProperty(resource, davNamespace, "supported-live-property-set", 200)
	if live == nil {
		t.Errorf("%s omitted successful DAV:supported-live-property-set", label)
		return fmt.Errorf("%s supported-live-property-set is missing", label)
	}
	if count := strictCapabilityLivePropertyCount(live, davNamespace, "ordering-type"); count != 1 {
		t.Errorf("%s supported-live-property-set contains ordering-type %d times, want exactly one", label, count)
		return fmt.Errorf("%s supported-live-property-set ordering-type count = %d", label, count)
	}
	return nil
}

func strictCapabilityNullProfile(ctx context.Context, t *harness.T, collection string, options *client.Response) (bool, error) {
	label := "19g.5b capability null resource"
	if !strictAllowMethods(options.Headers.Values("Allow"))["LOCK"] {
		t.Notef("%s profile skipped: LOCK is not advertised on the fixture collection", label)
		return false, nil
	}
	path := collection + "/null-resource"
	before, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Notef("%s profile skipped: initial GET failed: %v", label, err)
		return false, nil
	}
	if before.Status != http.StatusNotFound {
		t.Notef("%s profile skipped: initial GET returned HTTP %d, want 404", label, before.Status)
		return false, nil
	}
	t.Fixtures.Track(path)
	lock, err := t.Fixtures.Request(ctx, "LOCK", path, dav.LockBody("caldavtest", 120), nil)
	if err != nil {
		t.Notef("%s profile skipped: LOCK failed: %v", label, err)
		return false, nil
	}
	strictNoteStatus(t, label+" LOCK", lock)
	if lock.Status < 200 || lock.Status >= 300 {
		t.Notef("%s profile skipped: LOCK returned HTTP %d", label, lock.Status)
		return false, nil
	}
	after, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Notef("%s profile skipped: post-LOCK GET failed: %v", label, err)
		return false, nil
	}
	classification := "unknown"
	switch after.Status {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		classification = "null"
	case http.StatusOK:
		classification = "ordinary"
	default:
		t.Notef("%s profile could not classify post-LOCK GET HTTP %d", label, after.Status)
	}
	response, advertised, err := strictCapabilityOptions(ctx, t, path, label, true)
	if err != nil || response == nil {
		return false, err
	}
	if !advertised {
		t.Notef("%s optional ordered-collections token is absent on the %s profile", label, classification)
		return false, nil
	}
	switch classification {
	case "null":
		t.Notef("%s advertises ordered-collections on a lock-null resource, which RFC 3648 §10 permits", label)
	case "ordinary":
		t.Errorf("%s advertises ordered-collections on a locked empty non-collection resource", label)
		return true, nil
	default:
		t.Notef("%s advertises ordered-collections but the resource classification is unknown", label)
	}
	return false, nil
}

func strictCapabilityDiscoveryRun(ctx context.Context, t *harness.T) error {
	collection := davCol(t, "strict-ordering-capability")
	created, err := strictCapabilityCreateCollection(ctx, t, collection, "DAV:custom", "19g.5b capability", false)
	if err != nil || !created {
		return err
	}
	ordinary := collection + "/ordinary.txt"
	if err := strictCapabilityPut(ctx, t, ordinary, "ordinary", "19g.5b capability ordinary fixture PUT"); err != nil {
		return err
	}
	collectionOptions, collectionAdvertised, err := strictCapabilityOptions(ctx, t, collection, "19g.5b capability collection", false)
	if err != nil {
		return err
	}
	_, ordinaryAdvertised, err := strictCapabilityOptions(ctx, t, ordinary, "19g.5b capability ordinary resource", false)
	if err != nil {
		return err
	}
	invalid := false
	if ordinaryAdvertised {
		t.Errorf("19g.5b OPTIONS %s advertises ordered-collections on an ordinary non-collection resource", ordinary)
		invalid = true
	}
	if collectionAdvertised {
		if err := strictCapabilityCheckCollection(ctx, t, collection, collectionOptions); err != nil {
			return err
		}
	} else {
		t.Notef("19g.5b collection OPTIONS does not advertise the optional ordered-collections token")
	}
	nullInvalid, err := strictCapabilityNullProfile(ctx, t, collection, collectionOptions)
	if err != nil {
		return err
	}
	if invalid || nullInvalid {
		return nil
	}
	if !collectionAdvertised {
		return harness.NotApplicablef("19g.5b OPTIONS %s does not advertise optional DAV: ordered-collections", collection)
	}
	return nil
}

func registerStrictOrderingCapabilities(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-ordering-capabilities",
		Cases: []harness.Case{
			{
				ID: "19g.5b-mkcol-ordering-types", Group: "strict-ordering-capabilities", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictCapabilityMKCOLRun,
			},
			{
				ID: "19g.5b-orderpatch-semantics", Group: "strict-ordering-capabilities", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictCapabilitySemanticsRun,
			},
			{
				ID: "19g.5b-capability-discovery", Group: "strict-ordering-capabilities", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictCapabilityDiscoveryRun,
			},
		},
	})
}
