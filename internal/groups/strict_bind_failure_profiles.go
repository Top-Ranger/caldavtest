package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictBindFailureParent(path string) string {
	index := strings.LastIndex(strings.TrimSuffix(path, "/"), "/")
	if index <= 0 {
		return ""
	}
	return strings.TrimSuffix(path, "/")[:index]
}

func strictBindFailureUnsupportedStatus(status int) bool {
	switch status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return true
	}
	return false
}

func strictBindFailureSetupStatus(label string, status int) error {
	if strictBindFailureUnsupportedStatus(status) {
		return fmt.Errorf("%s returned HTTP %d: %w", label, status, fixtures.ErrUnsupported)
	}
	return fmt.Errorf("%s returned HTTP %d", label, status)
}

func strictBindFailureCreateCollection(ctx context.Context, fixture *strictBindFailureFixture, name, path string) error {
	t := fixture.state.base.t
	fixture.addCollection(name, path, true)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, nil)
	if err != nil {
		return err
	}
	if response.Status == http.StatusCreated {
		fixture.mark(name, true)
		return nil
	}
	exists, checkErr := strictBindFailurePresence(ctx, t, path)
	if checkErr != nil {
		return checkErr
	}
	if exists {
		t.Errorf("%s MKCOL refusal created or mutated %s", fixture.name, path)
	}
	return strictBindFailureSetupStatus(fixture.name+" MKCOL", response.Status)
}

func strictBindFailureCreateFile(ctx context.Context, fixture *strictBindFailureFixture, name, path, body string) error {
	t := fixture.state.base.t
	fixture.addFile(name, path, true)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	if response.Status == http.StatusCreated {
		fixture.mark(name, true)
		return nil
	}
	exists, checkErr := strictBindFailurePresence(ctx, t, path)
	if checkErr != nil {
		return checkErr
	}
	if exists {
		t.Errorf("%s PUT refusal created or mutated %s", fixture.name, path)
	}
	return strictBindFailureSetupStatus(fixture.name+" PUT", response.Status)
}

func strictBindFailureTrackFile(fixture *strictBindFailureFixture, name, path string) {
	fixture.addFile(name, path, true)
}

func strictBindFailureTrackCollection(fixture *strictBindFailureFixture, name, path string) {
	fixture.addCollection(name, path, true)
}

func strictBindFailureSuccessDiff(fixture *strictBindFailureFixture, invocation strictBindFailureInvocation, before, after strictBindFailureSnapshot) bool {
	t := fixture.state.base.t
	allowed := map[string]bool{invocation.destPath: true, strictBindFailureParent(invocation.destPath): true}
	parents := map[string]bool{strictBindFailureParent(invocation.destPath): true}
	if invocation.method == "REBIND" && invocation.sourcePath != "" {
		allowed[invocation.sourcePath] = true
		allowed[strictBindFailureParent(invocation.sourcePath)] = true
		parents[strictBindFailureParent(invocation.sourcePath)] = true
	}
	valid := true
	for _, path := range strictBindFailureDiff(before, after) {
		if !allowed[path] {
			t.Errorf("%s success changed unrelated path %s", fixture.name, path)
			valid = false
		}
	}
	for path := range parents {
		left := before.Paths[path]
		right := after.Paths[path]
		left.Members = nil
		left.MembersStatus = 0
		right.Members = nil
		right.MembersStatus = 0
		if !reflect.DeepEqual(left, right) {
			t.Errorf("%s success changed non-membership state at parent %s", fixture.name, path)
			valid = false
		}
	}
	return valid
}

func strictBindFailureRelativeMembers(path string, members []string) []string {
	prefix := strictHrefPath("/" + path)
	result := make([]string, 0, len(members))
	for _, member := range members {
		normalized := strictHrefPath(member)
		relative := strings.TrimPrefix(normalized, prefix)
		result = append(result, relative)
	}
	sort.Strings(result)
	return result
}

func strictBindFailureCompareBinding(t *harness.T, label, sourcePath, destinationPath string, source, destination strictBindFailurePathState) bool {
	valid := true
	if destination.PropfindStatus != http.StatusMultiStatus {
		t.Errorf("%s destination PROPFIND status = %d, want 207", label, destination.PropfindStatus)
		return false
	}
	if destination.ResourceID == "" || destination.ResourceID != source.ResourceID {
		t.Errorf("%s destination resource-id = %q, want %q", label, destination.ResourceID, source.ResourceID)
		valid = false
	}
	if !reflect.DeepEqual(destination.ResourceType, source.ResourceType) || !reflect.DeepEqual(destination.Marker, source.Marker) {
		t.Errorf("%s destination resourcetype or dead marker differs", label)
		valid = false
	}
	if source.ResourceType.Collection {
		if !reflect.DeepEqual(strictBindFailureRelativeMembers(destinationPath, destination.Members), strictBindFailureRelativeMembers(sourcePath, source.Members)) || destination.MembersStatus != source.MembersStatus {
			t.Errorf("%s destination collection membership differs", label)
			valid = false
		}
	} else if destination.GETStatus != http.StatusOK || destination.Body != source.Body {
		t.Errorf("%s destination content differs", label)
		valid = false
	}
	return valid
}

func strictBindFailureValidateSuccess(ctx context.Context, fixture *strictBindFailureFixture, invocation strictBindFailureInvocation, response *client.Response, before, after strictBindFailureSnapshot) error {
	t := fixture.state.base.t
	valid := true
	matched := false
	for _, status := range invocation.successStatuses {
		matched = matched || response.Status == status
	}
	if !matched {
		t.Errorf("%s success returned HTTP %d, want %v", fixture.name, response.Status, invocation.successStatuses)
		valid = false
	}
	strictNoteStatus(t, fixture.name+" success", response)
	if len(response.Body) != 0 {
		root, err := strictParseXML(response.Body)
		expected := strings.ToLower(invocation.method) + "-response"
		if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != expected {
			t.Errorf("%s success body is not DAV:%s: %v", fixture.name, expected, err)
			valid = false
		}
	}
	if location := response.Headers.Get("Location"); location != "" {
		parsed, err := url.Parse(location)
		root, rootErr := url.Parse(t.Client.Root())
		if err != nil || rootErr != nil {
			t.Errorf("%s returned invalid Location %q", fixture.name, strictParentSafeHref(location))
			valid = false
		} else if parsed.IsAbs() && (parsed.Scheme != root.Scheme || parsed.Host != root.Host) {
			t.Notef("reduced coverage: %s returned cross-origin Location; it was not dereferenced", fixture.name)
		}
	}
	if !strictBindFailureSuccessDiff(fixture, invocation, before, after) {
		valid = false
	}
	sourceBefore := before.Paths[invocation.sourcePath]
	destinationAfter := after.Paths[invocation.destPath]
	switch invocation.method {
	case "BIND":
		if invocation.crossServer {
			if destinationAfter.PropfindStatus != http.StatusMultiStatus {
				t.Errorf("%s cross-server BIND did not create a local binding", fixture.name)
				valid = false
			}
			t.Notef("reduced coverage: %s remote identity was not dereferenced", fixture.name)
		} else {
			if !reflect.DeepEqual(sourceBefore, after.Paths[invocation.sourcePath]) {
				t.Errorf("%s BIND changed its source", fixture.name)
				valid = false
			}
			if !strictBindFailureCompareBinding(t, fixture.name, invocation.sourcePath, invocation.destPath, sourceBefore, destinationAfter) {
				valid = false
			}
		}
		fixture.header.existing[invocation.destPath] = true
	case "REBIND":
		if invocation.crossServer {
			if destinationAfter.PropfindStatus != http.StatusMultiStatus {
				t.Errorf("%s cross-server REBIND did not create a local binding", fixture.name)
				valid = false
			}
			t.Notef("reduced coverage: %s remote identity and source deletion were not dereferenced", fixture.name)
		} else {
			if after.Paths[invocation.sourcePath].PropfindStatus != http.StatusNotFound {
				t.Errorf("%s REBIND source remains mapped", fixture.name)
				valid = false
			}
			if !strictBindFailureCompareBinding(t, fixture.name, invocation.sourcePath, invocation.destPath, sourceBefore, destinationAfter) {
				valid = false
			}
			fixture.header.existing[invocation.sourcePath] = false
		}
		fixture.header.existing[invocation.destPath] = true
	case "UNBIND":
		if destinationAfter.PropfindStatus != http.StatusNotFound {
			t.Errorf("%s UNBIND target remains mapped", fixture.name)
			valid = false
		}
		if !reflect.DeepEqual(sourceBefore, after.Paths[invocation.sourcePath]) {
			t.Errorf("%s UNBIND changed the remaining source binding", fixture.name)
			valid = false
		}
		fixture.header.existing[invocation.destPath] = false
	}
	if invocation.cycle && valid {
		fixture.cycleParent = strictBindFailureParent(invocation.destPath)
		fixture.cycleSegment = invocation.segment
	}
	if err := strictBindFailureCheckFixture(t, fixture, after); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%s success validation failed", fixture.name)
	}
	return nil
}

func strictBindFailureControl(ctx context.Context, fixture *strictBindFailureFixture, invocation strictBindFailureInvocation) error {
	t := fixture.state.base.t
	before, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return err
	}
	if err := strictBindFailureCheckFixture(t, fixture, before); err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, invocation.method, invocation.path, invocation.body, invocation.headers)
	if err != nil {
		return err
	}
	after, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return err
	}
	if response.Status < 200 || response.Status >= 300 {
		strictNoteStatus(t, fixture.name+" control refusal", response)
		if differences := strictBindFailureDiff(before, after); len(differences) != 0 {
			t.Errorf("%s control refusal changed state: %s", fixture.name, strings.Join(differences, "; "))
		}
		if !strictBindFailureUnsupportedStatus(response.Status) {
			t.Errorf("%s valid control returned HTTP %d", fixture.name, response.Status)
		}
		return strictBindFailureSetupStatus(fixture.name+" control", response.Status)
	}
	return strictBindFailureValidateSuccess(ctx, fixture, invocation, response, before, after)
}

func strictBindFailureLock(ctx context.Context, fixture *strictBindFailureFixture, name string) error {
	t := fixture.state.base.t
	path := fixture.path(name)
	before, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return err
	}
	headers := map[string]string{"Depth": "0", "Timeout": "Second-120", "Content-Type": "application/xml; charset=utf-8"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, strictClass2LockBody("exclusive", ""), headers)
	if err != nil {
		return err
	}
	after, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK {
		strictNoteStatus(t, fixture.name+" LOCK refusal", response)
		if differences := strictBindFailureDiff(before, after); len(differences) != 0 {
			t.Errorf("%s LOCK refusal changed state: %s", fixture.name, strings.Join(differences, "; "))
		}
		if response.Status == http.StatusLocked {
			return fmt.Errorf("%s LOCK returned HTTP 423: %w", fixture.name, fixtures.ErrUnsupported)
		}
		if !strictBindFailureUnsupportedStatus(response.Status) {
			t.Errorf("%s LOCK returned HTTP %d", fixture.name, response.Status)
		}
		return strictBindFailureSetupStatus(fixture.name+" LOCK", response.Status)
	}
	token := strictUnmappedResponseToken(response)
	if token == "" {
		t.Errorf("%s LOCK omitted its token", fixture.name)
		return fmt.Errorf("%s LOCK omitted token", fixture.name)
	}
	if fixture.locks[path] == nil {
		fixture.locks[path] = map[string]bool{}
	}
	fixture.locks[path][token] = true
	found := false
	for _, current := range after.Paths[path].LockTokens {
		found = found || current == token
	}
	if !found {
		t.Errorf("%s LOCK token is absent from lockdiscovery readback", fixture.name)
		return fmt.Errorf("%s LOCK readback missing token", fixture.name)
	}
	return nil
}

func strictBindFailureSegment(profile strictBindFailureProfile) string {
	if profile.segmentSet {
		return profile.segment
	}
	if profile.cycle {
		return "cycle"
	}
	if profile.method == "UNBIND" {
		return "alias.txt"
	}
	return "candidate.txt"
}

func strictBindFailureSafeSegment(segment string) bool {
	return segment != "" && segment != "." && segment != ".." && !strings.Contains(segment, "/")
}

func strictBindFailureSetup(ctx context.Context, state *strictBindFailureState, fixture *strictBindFailureFixture, profile strictBindFailureProfile) (strictBindFailureInvocation, error) {
	var invocation strictBindFailureInvocation
	if err := strictBindFailureCreateCollection(ctx, fixture, "root", fixture.root); err != nil {
		return invocation, err
	}
	collection := fixture.root + "/collection"
	other := fixture.root + "/other"
	if err := strictBindFailureCreateCollection(ctx, fixture, "collection", collection); err != nil {
		return invocation, err
	}
	if err := strictBindFailureCreateCollection(ctx, fixture, "other", other); err != nil {
		return invocation, err
	}
	controlSource := other + "/control-source.txt"
	if err := strictBindFailureCreateFile(ctx, fixture, "control-source", controlSource, "control-source"); err != nil {
		return invocation, err
	}
	controlDestination := collection + "/control.txt"
	controlHeaders := map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"}
	controlStatuses := []int{http.StatusCreated}
	if profile.method == "UNBIND" {
		controlDestination = collection + "/control-alias.txt"
		bind := strictBindFailureInvocation{method: "BIND", path: collection, body: strictBindFailureBody("BIND", strictBindFailureBodyValid, "control-alias.txt", controlSource), headers: controlHeaders, successStatuses: []int{http.StatusCreated}, sourcePath: controlSource, destPath: controlDestination, segment: "control-alias.txt"}
		fixture.addFile("control-alias", controlDestination, true)
		if err := strictBindFailureControl(ctx, fixture, bind); err != nil {
			return invocation, err
		}
		controlHeaders = map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"}
		controlStatuses = []int{http.StatusOK, http.StatusNoContent}
	} else {
		if profile.controlOverwrite {
			if err := strictBindFailureCreateFile(ctx, fixture, "control-destination", controlDestination, "control-destination"); err != nil {
				return invocation, err
			}
			controlHeaders["Overwrite"] = "T"
			controlStatuses = []int{http.StatusOK, http.StatusNoContent}
		} else {
			strictBindFailureTrackFile(fixture, "control-destination", controlDestination)
		}
	}
	controlSegment := "control.txt"
	if profile.method == "UNBIND" {
		controlSegment = "control-alias.txt"
	}
	control := strictBindFailureInvocation{
		method: profile.method, path: collection, body: strictBindFailureBody(profile.method, strictBindFailureBodyValid, controlSegment, controlSource),
		headers: controlHeaders, successStatuses: controlStatuses, sourcePath: controlSource, destPath: controlDestination, segment: controlSegment,
	}
	if err := strictBindFailureControl(ctx, fixture, control); err != nil {
		return invocation, err
	}
	source := other + "/source.txt"
	if err := strictBindFailureCreateFile(ctx, fixture, "source", source, "source"); err != nil {
		return invocation, err
	}
	segment := strictBindFailureSegment(profile)
	destination := collection + "/" + segment
	if profile.method == "UNBIND" {
		if profile.precondition != "unbind-source-exists" {
			fixture.addFile("candidate", destination, true)
			alias := strictBindFailureInvocation{method: "BIND", path: collection, body: strictBindFailureBody("BIND", strictBindFailureBodyValid, segment, source), headers: map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"}, successStatuses: []int{http.StatusCreated}, sourcePath: source, destPath: destination, segment: segment}
			if err := strictBindFailureControl(ctx, fixture, alias); err != nil {
				return invocation, err
			}
		} else {
			strictBindFailureTrackFile(fixture, "candidate", destination)
		}
	} else if profile.existing {
		if err := strictBindFailureCreateFile(ctx, fixture, "candidate", destination, "original-destination"); err != nil {
			return invocation, err
		}
	} else if strictBindFailureSafeSegment(segment) && !profile.cycle {
		strictBindFailureTrackFile(fixture, "candidate", destination)
	}
	href := source
	sourcePath := source
	crossServer := false
	switch profile.hrefKind {
	case strictBindFailureHrefMissing:
		missing := other + "/missing.txt"
		strictBindFailureTrackFile(fixture, "missing", missing)
		href = missing
		sourcePath = missing
	case strictBindFailureHrefCrossServer:
		href = "http://127.0.0.1:1/" + strings.TrimPrefix(source, "/")
		sourcePath = ""
		crossServer = true
	case strictBindFailureHrefCycle, strictBindFailureHrefCycleAlias:
		ancestor := fixture.root + "/ancestor"
		child := ancestor + "/child"
		if err := strictBindFailureCreateCollection(ctx, fixture, "ancestor", ancestor); err != nil {
			return invocation, err
		}
		if err := strictBindFailureCreateCollection(ctx, fixture, "child", child); err != nil {
			return invocation, err
		}
		destination = child + "/" + segment
		if profile.cycle {
			strictBindFailureTrackCollection(fixture, "candidate", destination)
		}
		if profile.hrefKind == strictBindFailureHrefCycleAlias {
			alias := fixture.root + "/ancestor-alias"
			fixture.addCollection("cycle-source", alias, true)
			bind := strictBindFailureInvocation{method: "BIND", path: fixture.root, body: strictBindFailureBody("BIND", strictBindFailureBodyValid, "ancestor-alias", ancestor), headers: map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"}, successStatuses: []int{http.StatusCreated}, sourcePath: ancestor, destPath: alias, segment: "ancestor-alias"}
			if err := strictBindFailureControl(ctx, fixture, bind); err != nil {
				return invocation, err
			}
			href = alias
			sourcePath = alias
		} else {
			href = ancestor
			sourcePath = ancestor
		}
	}
	target := collection
	if profile.targetKind == strictBindFailureTargetFile {
		target = source
	}
	if profile.cycle {
		target = strictBindFailureParent(destination)
	}
	if strictBindFailureSafeSegment(segment) {
		possible := target + "/" + segment
		if possible != destination {
			strictBindFailureTrackFile(fixture, "request-destination", possible)
		}
	} else if segment != "" {
		parts := strings.Split(segment, "/")
		for _, part := range parts {
			if part == "" || part == "." || part == ".." {
				return invocation, fmt.Errorf("%s has unsafe segment %q", fixture.name, segment)
			}
		}
		possible := target
		for index, part := range parts {
			possible += "/" + part
			strictBindFailureTrackFile(fixture, fmt.Sprintf("request-destination-%d", index), possible)
		}
	}
	headers := map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"}
	if profile.overwrite != "" {
		headers["Overwrite"] = profile.overwrite
	}
	invocation = strictBindFailureInvocation{
		method: profile.method, path: target, body: strictBindFailureBody(profile.method, profile.bodyKind, segment, href), headers: headers,
		precondition: profile.precondition, expectedStatus: profile.expectedStatus, successStatuses: []int{http.StatusCreated}, conditional: profile.overwrite != "",
		adaptive: profile.adaptive, sourcePath: sourcePath, destPath: destination, segment: segment, crossServer: crossServer, cycle: profile.cycle,
	}
	lockTarget := ""
	switch profile.lockKind {
	case strictBindFailureLockDestinationCollection:
		lockTarget = "collection"
	case strictBindFailureLockDestinationBinding:
		if profile.method == "UNBIND" {
			lockTarget = "candidate"
		} else {
			lockTarget = "candidate"
		}
	case strictBindFailureLockSourceCollection:
		lockTarget = "other"
	case strictBindFailureLockSourceBinding:
		lockTarget = "source"
	}
	if lockTarget != "" {
		if err := strictBindFailureLock(ctx, fixture, lockTarget); err != nil {
			return invocation, err
		}
	}
	return invocation, nil
}
