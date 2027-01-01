package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictCurrentPrincipalCaseID = "19f.2-current-user-principal-protection"

type strictCurrentPrincipalBaseline struct {
	href    string
	aliases []string
}

type strictCurrentPrincipalProfile struct {
	name       string
	method     string
	collection bool
	patch      string
}

type strictCurrentPrincipalFixture struct {
	profile          strictCurrentPrincipalProfile
	source           string
	destination      string
	sourceChild      string
	destinationChild string
	body             []byte
	childBody        []byte
}

type strictCurrentPrincipalHTTPStatus struct {
	status int
}

func (e *strictCurrentPrincipalHTTPStatus) Error() string {
	return fmt.Sprintf("HTTP %d", e.status)
}

func strictCurrentPrincipalProfiles() []strictCurrentPrincipalProfile {
	return []strictCurrentPrincipalProfile{
		{name: "patch-file-set", patch: "set"},
		{name: "patch-file-remove", patch: "remove"},
		{name: "patch-collection-set", collection: true, patch: "set"},
		{name: "patch-collection-remove", collection: true, patch: "remove"},
		{name: "copy-file", method: "COPY"},
		{name: "copy-collection", method: "COPY", collection: true},
		{name: "move-file", method: "MOVE"},
		{name: "move-collection", method: "MOVE", collection: true},
	}
}

func strictCurrentPrincipalRequired(f *discovery.Features) bool {
	return f.CurrentPrincipal != "" && f.HasSecondUser
}

func strictCurrentPrincipalReduced(err error) bool {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return true
	}
	var status *strictCurrentPrincipalHTTPStatus
	return errors.As(err, &status) && (status.status == http.StatusUnauthorized || status.status == http.StatusForbidden || status.status == http.StatusNotFound || status.status == http.StatusMethodNotAllowed)
}

func strictCurrentPrincipalRootPath(cl *client.Client) string {
	base, err := url.Parse(cl.Base())
	if err != nil {
		return "/"
	}
	path := strings.TrimSuffix(base.EscapedPath(), "/")
	if path == "" {
		return "/"
	}
	return path + "/"
}

func strictCurrentPrincipalResponsePath(response *client.Response, fallback string) string {
	if response != nil && response.URL != nil {
		return response.URL.EscapedPath()
	}
	return fallback
}

func strictCurrentPrincipalRead(ctx context.Context, cl *client.Client, path, label string) (string, error) {
	response, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:current-user-principal/>"),
		Headers: map[string]string{"Depth": "0"}, NoRedirect: true,
	})
	if err != nil {
		return "", err
	}
	if response.Status != http.StatusMultiStatus {
		return "", &strictCurrentPrincipalHTTPStatus{status: response.Status}
	}
	target, err := strictCardAdditionalReportResponse(cl, response, strictCurrentPrincipalResponsePath(response, path))
	if err != nil {
		return "", err
	}
	property := strictXMLProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if property == nil || len(property.Children) != 1 {
		return "", fmt.Errorf("%s requires one successful current-user-principal value", label)
	}
	value := property.Children[0]
	if value.Name.Space != davNamespace || value.Name.Local != "href" || strings.TrimSpace(strictXMLText(value)) == "" {
		return "", fmt.Errorf("%s current-user-principal is not one nonempty DAV:href", label)
	}
	href, ok := strictPrincipalHref(strictXMLText(value), response.URL)
	if !ok {
		return "", fmt.Errorf("%s current-user-principal %q is not an HTTP(S) URL", label, strictXMLText(value))
	}
	return href, nil
}

func strictCurrentPrincipalAliasContains(aliases []string, href string) bool {
	for _, alias := range aliases {
		if strictSameHref(alias, href) {
			return true
		}
	}
	return false
}

func strictCurrentPrincipalAliasesOverlap(left, right strictCurrentPrincipalBaseline) bool {
	for _, leftAlias := range left.aliases {
		if strictCurrentPrincipalAliasContains(right.aliases, leftAlias) {
			return true
		}
	}
	return false
}

func strictCurrentPrincipalVerify(ctx context.Context, t *harness.T, cl *client.Client, path, label string, baseline strictCurrentPrincipalBaseline) (bool, error) {
	href, err := strictCurrentPrincipalRead(ctx, cl, path, label)
	if err != nil {
		if strictCurrentPrincipalReduced(err) {
			t.Notef("%s: principal read-back is reduced: %v", label, err)
			return false, nil
		}
		t.Errorf("%s: %v", label, err)
		return false, err
	}
	if !strictCurrentPrincipalAliasContains(baseline.aliases, href) {
		t.Errorf("%s: current-user-principal %q is outside the authenticated user's principal aliases", label, href)
		return false, fmt.Errorf("%s returned another principal's value", label)
	}
	if !strictSameHref(href, baseline.href) {
		t.Notef("SHOULD: %s used alternate principal URI %q instead of the consistent baseline %q", label, href, baseline.href)
	}
	return true, nil
}

func strictCurrentPrincipalDiscover(ctx context.Context, t *harness.T, cl *client.Client, label string) (strictCurrentPrincipalBaseline, error) {
	href, err := strictCurrentPrincipalRead(ctx, cl, strictCurrentPrincipalRootPath(cl), label+" root")
	if err != nil {
		return strictCurrentPrincipalBaseline{}, err
	}
	principalPath, err := strictPrincipalSearchResolve(cl, href)
	if err != nil {
		return strictCurrentPrincipalBaseline{}, fmt.Errorf("%s principal href %q was not dereferenced: %v: %w", label, href, err, fixtures.ErrUnsupported)
	}
	aliasResponse, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: principalPath,
		Body:    dav.PropfindBody(false, "<D:principal-URL/>", "<D:alternate-URI-set/>"),
		Headers: map[string]string{"Depth": "0"}, NoRedirect: true,
	})
	if err != nil {
		return strictCurrentPrincipalBaseline{}, err
	}
	if aliasResponse.Status != http.StatusMultiStatus {
		return strictCurrentPrincipalBaseline{}, &strictCurrentPrincipalHTTPStatus{status: aliasResponse.Status}
	}
	target, err := strictCardAdditionalReportResponse(cl, aliasResponse, strictCurrentPrincipalResponsePath(aliasResponse, principalPath))
	if err != nil {
		return strictCurrentPrincipalBaseline{}, err
	}
	var aliases []string
	for _, name := range []string{"principal-URL", "alternate-URI-set"} {
		property := strictXMLProperty(target, davNamespace, name, http.StatusOK)
		if property == nil {
			continue
		}
		hrefs := strictXMLHrefs(property)
		if len(hrefs) == 0 && name == "principal-URL" {
			aliases = append(aliases, strictXMLText(property))
		}
		aliases = append(aliases, hrefs...)
	}
	baseline := strictCurrentPrincipalBaseline{href: href, aliases: aliases}
	if !strictCurrentPrincipalAliasContains(aliases, href) {
		t.Errorf("%s: current-user-principal %q is absent from principal-URL and alternate-URI-set", label, href)
		return strictCurrentPrincipalBaseline{}, fmt.Errorf("%s principal aliases do not contain the current value", label)
	}
	return baseline, nil
}

func strictCurrentPrincipalVerifyUnauthenticated(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (bool, error) {
	response, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:current-user-principal/>"),
		Headers: map[string]string{"Depth": "0"}, NoRedirect: true, NoAuth: true,
	})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusUnauthorized {
		if response.Headers.Get("WWW-Authenticate") == "" {
			t.Errorf("%s: 401 challenge omitted WWW-Authenticate", label)
			return false, fmt.Errorf("%s omitted the authentication challenge", label)
		}
		return true, nil
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
		t.Notef("%s: unauthenticated read-back is reduced by HTTP %d", label, response.Status)
		return false, nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s: HTTP %d, want 401 or 207 with DAV:unauthenticated", label, response.Status)
		return false, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	target, err := strictCardAdditionalReportResponse(cl, response, strictCurrentPrincipalResponsePath(response, path))
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false, err
	}
	property := strictXMLProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if property == nil || len(property.Children) != 1 || property.Children[0].Name.Space != davNamespace || property.Children[0].Name.Local != "unauthenticated" {
		t.Errorf("%s: unauthenticated response did not contain exactly one DAV:unauthenticated value", label)
		return false, fmt.Errorf("%s leaked an authenticated principal", label)
	}
	return true, nil
}

func strictCurrentPrincipalPatchResponse(ctx context.Context, t *harness.T, cl *client.Client, path, label string, response *client.Response) error {
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 500 {
		if response.Status != http.StatusForbidden {
			t.Notef("SHOULD: %s used high-level HTTP %d instead of the usual 403", label, response.Status)
		}
		strictNoteXMLElement(t, label+" protected-property error", response.Body, davNamespace, "cannot-modify-protected-property")
		return nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s: HTTP %d, want 207 property failure or high-level 4xx rejection", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	target, err := strictCardAdditionalReportResponse(cl, response, strictCurrentPrincipalResponsePath(response, path))
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	valid := true
	found := false
	for _, propstat := range strictXMLChildren(target, davNamespace, "propstat") {
		code := strictStatusCode(t, label+" propstat", strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if code >= 200 && code < 300 {
			t.Errorf("%s: protected PROPPATCH contained successful propstat HTTP %d", label, code)
			valid = false
		}
		property := strictXMLFirst(strictXMLFirst(propstat, davNamespace, "prop"), davNamespace, "current-user-principal")
		if property == nil {
			continue
		}
		found = true
		if code < 400 || code >= 500 {
			t.Errorf("%s: current-user-principal propstat HTTP %d is not a 4xx failure", label, code)
			valid = false
		}
		if code != http.StatusForbidden {
			t.Notef("SHOULD: %s used propstat HTTP %d instead of the usual 403", label, code)
		}
		errorNode := strictXMLFirst(propstat, davNamespace, "error")
		if strictXMLFirst(errorNode, davNamespace, "cannot-modify-protected-property") == nil {
			t.Notef("SHOULD: %s omitted DAV:cannot-modify-protected-property", label)
		}
	}
	if !found {
		t.Errorf("%s: response omitted the current-user-principal propstat", label)
		valid = false
	}
	strictNoteXMLElement(t, label+" protected-property error", response.Body, davNamespace, "cannot-modify-protected-property")
	if !valid {
		return fmt.Errorf("%s returned an invalid protected-property response", label)
	}
	return nil
}

func strictCurrentPrincipalBody(ctx context.Context, t *harness.T, path string, want []byte, label string) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK {
		t.Errorf("%s: GET returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if string(response.Body) != string(want) {
		t.Errorf("%s: content changed", label)
		return fmt.Errorf("%s changed content", label)
	}
	return nil
}

func strictCurrentPrincipalAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if response.Status != http.StatusNotFound {
		t.Errorf("%s: GET returned HTTP %d, want 404", label, response.Status)
		return fmt.Errorf("%s remains at HTTP %d", label, response.Status)
	}
	return nil
}

func strictCurrentPrincipalCreateCollection(ctx context.Context, t *harness.T, path string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, nil)
	if err != nil {
		return err
	}
	if response.Status == http.StatusBadRequest || response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fmt.Errorf("MKCOL %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("MKCOL %s returned HTTP %d, want 201", path, response.Status)
		return fmt.Errorf("MKCOL %s returned HTTP %d", path, response.Status)
	}
	t.Fixtures.Track(path)
	return nil
}

func strictCurrentPrincipalCreateFile(ctx context.Context, t *harness.T, path string, body []byte) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	if response.Status == http.StatusBadRequest || response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fmt.Errorf("PUT %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		t.Errorf("PUT %s returned HTTP %d, want 201/204", path, response.Status)
		return fmt.Errorf("PUT %s returned HTTP %d", path, response.Status)
	}
	t.Fixtures.Track(path)
	return nil
}

func strictCurrentPrincipalSetupFixture(ctx context.Context, t *harness.T, root string, profile strictCurrentPrincipalProfile) (*strictCurrentPrincipalFixture, error) {
	base := fixtures.JoinPath(root, profile.name)
	fixture := &strictCurrentPrincipalFixture{
		profile: profile, body: []byte(profile.name + "-source-body"), childBody: []byte(profile.name + "-child-body"),
	}
	if profile.collection {
		fixture.source = base + "-source"
		fixture.destination = base + "-destination"
		fixture.sourceChild = fixture.source + "/child.txt"
		fixture.destinationChild = fixture.destination + "/child.txt"
	} else {
		fixture.source = base + "-source.txt"
		fixture.destination = base + "-destination.txt"
	}
	if profile.method != "" {
		t.Fixtures.Track(fixture.destination)
	}
	if profile.collection {
		if profile.method != "" {
			t.Fixtures.Track(fixture.destinationChild)
		}
		if err := strictCurrentPrincipalCreateCollection(ctx, t, fixture.source); err != nil {
			return nil, err
		}
		if err := strictCurrentPrincipalCreateFile(ctx, t, fixture.sourceChild, fixture.childBody); err != nil {
			return nil, err
		}
	} else if err := strictCurrentPrincipalCreateFile(ctx, t, fixture.source, fixture.body); err != nil {
		return nil, err
	}
	return fixture, nil
}

func strictCurrentPrincipalVerifyFixtureBody(ctx context.Context, t *harness.T, fixture *strictCurrentPrincipalFixture, path, label string, destination bool) error {
	if fixture.profile.collection {
		if destination {
			return strictCurrentPrincipalBody(ctx, t, fixture.destinationChild, fixture.childBody, label)
		}
		return strictCurrentPrincipalBody(ctx, t, fixture.sourceChild, fixture.childBody, label)
	}
	if destination {
		return strictCurrentPrincipalBody(ctx, t, fixture.destination, fixture.body, label)
	}
	return strictCurrentPrincipalBody(ctx, t, fixture.source, fixture.body, label)
}

func strictCurrentPrincipalRunPatch(ctx context.Context, t *harness.T, fixture *strictCurrentPrincipalFixture, alice, bob strictCurrentPrincipalBaseline) (bool, error) {
	label := "19f.2 " + fixture.profile.name
	forged := bob.href
	property := `<D:current-user-principal xmlns:D="DAV:"><D:href>` + xmlEsc(forged) + `</D:href></D:current-user-principal>`
	body := dav.PropPatchSetBody(property)
	if fixture.profile.patch == "remove" {
		body = dav.PropPatchRemoveBody(`<D:current-user-principal xmlns:D="DAV:"/>`)
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", fixture.source, body, nil)
	if err != nil {
		return false, err
	}
	if err := strictCurrentPrincipalPatchResponse(ctx, t, t.Client, fixture.source, label, response); err != nil {
		return false, err
	}
	if err := strictCurrentPrincipalVerifyFixtureBody(ctx, t, fixture, fixture.source, label+" source content", false); err != nil {
		return false, err
	}
	aliceOK, err := strictCurrentPrincipalVerify(ctx, t, t.Client, fixture.source, label+" Alice read-back", alice)
	if err != nil {
		return false, err
	}
	bobOK, err := strictCurrentPrincipalVerify(ctx, t, t.Client2, fixture.source, label+" Bob read-back", bob)
	if err != nil {
		return false, err
	}
	return aliceOK && bobOK, nil
}

func strictCurrentPrincipalRunTransfer(ctx context.Context, t *harness.T, fixture *strictCurrentPrincipalFixture, alice, bob strictCurrentPrincipalBaseline) (bool, error) {
	label := "19f.2 " + fixture.profile.name
	preflight, err := t.Fixtures.GET(ctx, fixture.destination)
	if err != nil {
		return false, err
	}
	if preflight.Status != http.StatusNotFound {
		t.Errorf("%s: destination preflight returned HTTP %d, want 404", label, preflight.Status)
		return false, fmt.Errorf("%s destination already exists", label)
	}
	destination := strings.TrimSuffix(t.Client.Root(), "/") + fixture.destination
	if _, err := strictPrincipalSearchResolve(t.Client, destination); err != nil {
		return false, fmt.Errorf("%s unsafe Destination: %w", label, err)
	}
	depth := "0"
	if fixture.profile.collection || fixture.profile.method == "MOVE" {
		depth = "infinity"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, fixture.profile.method, fixture.source, nil, map[string]string{
		"Destination": destination, "Depth": depth, "Overwrite": "F",
	})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 500 {
		if err := strictCurrentPrincipalVerifyFixtureBody(ctx, t, fixture, fixture.source, label+" refused source", false); err != nil {
			return false, err
		}
		if err := strictCurrentPrincipalAbsent(ctx, t, fixture.destination, label+" refused destination"); err != nil {
			return false, err
		}
		if _, err := strictCurrentPrincipalVerify(ctx, t, t.Client, fixture.source, label+" refused source Alice", alice); err != nil {
			return false, err
		}
		if _, err := strictCurrentPrincipalVerify(ctx, t, t.Client2, fixture.source, label+" refused source Bob", bob); err != nil {
			return false, err
		}
		t.Notef("%s: transfer refused with HTTP %d and unchanged state; coverage reduced", label, response.Status)
		return false, nil
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s: HTTP %d, want 201", label, response.Status)
		return false, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if err := strictCurrentPrincipalVerifyFixtureBody(ctx, t, fixture, fixture.destination, label+" destination content", true); err != nil {
		return false, err
	}
	if fixture.profile.method == "COPY" {
		if err := strictCurrentPrincipalVerifyFixtureBody(ctx, t, fixture, fixture.source, label+" copied source content", false); err != nil {
			return false, err
		}
	} else if err := strictCurrentPrincipalAbsent(ctx, t, fixture.source, label+" moved source"); err != nil {
		return false, err
	}
	aliceOK, err := strictCurrentPrincipalVerify(ctx, t, t.Client, fixture.destination, label+" destination Alice", alice)
	if err != nil {
		return false, err
	}
	bobOK, err := strictCurrentPrincipalVerify(ctx, t, t.Client2, fixture.destination, label+" destination Bob", bob)
	if err != nil {
		return false, err
	}
	childOK := true
	if fixture.profile.collection {
		childAlice, err := strictCurrentPrincipalVerify(ctx, t, t.Client, fixture.destinationChild, label+" destination child Alice", alice)
		if err != nil {
			return false, err
		}
		childBob, err := strictCurrentPrincipalVerify(ctx, t, t.Client2, fixture.destinationChild, label+" destination child Bob", bob)
		if err != nil {
			return false, err
		}
		childOK = childAlice && childBob
	}
	unauthenticatedOK, err := strictCurrentPrincipalVerifyUnauthenticated(ctx, t, t.Client, fixture.destination, label+" destination unauthenticated")
	if err != nil {
		return false, err
	}
	sourceOK := true
	if fixture.profile.method == "COPY" {
		sourceOK, err = strictCurrentPrincipalVerify(ctx, t, t.Client, fixture.source, label+" copied source Alice", alice)
		if err != nil {
			return false, err
		}
	}
	return aliceOK && bobOK && childOK && unauthenticatedOK && sourceOK, nil
}

func strictCurrentPrincipalRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil || !t.Feats.HasSecondUser {
		return fmt.Errorf("second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	alice, err := strictCurrentPrincipalDiscover(ctx, t, t.Client, "19f.2 Alice baseline")
	if err != nil {
		if strictCurrentPrincipalReduced(err) {
			return fmt.Errorf("Alice principal baseline is unavailable: %v: %w", err, fixtures.ErrUnsupported)
		}
		return err
	}
	bob, err := strictCurrentPrincipalDiscover(ctx, t, t.Client2, "19f.2 Bob baseline")
	if err != nil {
		if strictCurrentPrincipalReduced(err) {
			return fmt.Errorf("Bob principal baseline is unavailable: %v: %w", err, fixtures.ErrUnsupported)
		}
		return err
	}
	if strictCurrentPrincipalAliasesOverlap(alice, bob) {
		return fmt.Errorf("second user maps to the same principal aliases: %w", fixtures.ErrUnsupported)
	}
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	baselineMembers := strictLiveMembers(ctx, t, home, "19f.2 original home")
	sentinel := t.Fixtures.HomePath(home, "strict-current-principal-sentinel.txt")
	sentinelBody := []byte("strict-current-principal-unrelated-sentinel")
	if err := strictCurrentPrincipalCreateFile(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	root := t.Fixtures.HomePath(home, "strict-current-principal")
	if err := strictCurrentPrincipalCreateCollection(ctx, t, root); err != nil {
		return err
	}
	fullPatches := 0
	fullTransfers := 0
	reduced := 0
	control := false
	for _, profile := range strictCurrentPrincipalProfiles() {
		fixture, err := strictCurrentPrincipalSetupFixture(ctx, t, root, profile)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19f.2 %s fixture is reduced: %v", profile.name, err)
				reduced++
				continue
			}
			return err
		}
		if !control {
			ok, err := strictCurrentPrincipalVerify(ctx, t, t.Client2, fixture.source, "19f.2 second-user readable control", bob)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("second user cannot read the generated fixture: %w", fixtures.ErrUnsupported)
			}
			control = true
		}
		if profile.method == "" {
			ok, err := strictCurrentPrincipalRunPatch(ctx, t, fixture, alice, bob)
			if err != nil {
				return err
			}
			if ok {
				fullPatches++
			} else {
				reduced++
			}
			continue
		}
		ok, err := strictCurrentPrincipalRunTransfer(ctx, t, fixture, alice, bob)
		if err != nil {
			return err
		}
		if ok {
			fullTransfers++
		} else {
			reduced++
		}
	}
	if err := strictCurrentPrincipalBody(ctx, t, sentinel, sentinelBody, "19f.2 unrelated sentinel before cleanup"); err != nil {
		return err
	}
	expectedMembers := append(append([]string(nil), baselineMembers...), strictHrefPath(sentinel), strictHrefPath(root))
	if members := strictLiveMembers(ctx, t, home, "19f.2 generated home"); !strictHrefSetEqual(members, expectedMembers) {
		t.Errorf("19f.2 generated home members = %v, want %v", members, expectedMembers)
		return fmt.Errorf("19f.2 generated home membership differs")
	}
	t.Notef("19f.2 verified %d protected-patch and %d transfer profiles with %d reduced profiles", fullPatches, fullTransfers, reduced)
	if fullPatches == 0 || fullTransfers == 0 {
		return fmt.Errorf("19f.2 no complete two-user patch/transfer coverage: %w", fixtures.ErrUnsupported)
	}
	if cleanupErrors := t.Fixtures.Cleanup(ctx); len(cleanupErrors) != 0 {
		return fmt.Errorf("19f.2 explicit cleanup: %v", cleanupErrors)
	}
	if members := strictLiveMembers(ctx, t, home, "19f.2 restored home"); !strictHrefSetEqual(members, baselineMembers) {
		t.Errorf("19f.2 restored home members = %v, want original %v", members, baselineMembers)
		return fmt.Errorf("19f.2 cleanup did not restore home membership")
	}
	return nil
}

func registerStrictCurrentPrincipal(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-current-principal",
		Cases: []harness.Case{
			{
				ID: strictCurrentPrincipalCaseID, Group: "strict-current-principal", Kind: harness.Negative,
				RequiresFunc: strictCurrentPrincipalRequired,
				Run:          strictCurrentPrincipalRun,
			},
		},
	})
}
