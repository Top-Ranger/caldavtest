package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictExtendedMKCOLFailureCaseID = "19b.15a-extended-mkcol-property-failures"

type strictExtendedMKCOLFailureProfile struct {
	name                 string
	body                 []byte
	properties           []strictExtendedMKCOLProperty
	failing              strictExtendedMKCOLProperty
	precondition         string
	preconditionRequired bool
}

func strictExtendedMKCOLFailureProfiles() []strictExtendedMKCOLFailureProfile {
	dependents := `<D:displayname>partial-name</D:displayname><X:order>partial</X:order><X:dead attr="partial"><X:child>partial</X:child></X:dead>`
	resourceType := strictExtendedMKCOLProperty{space: davNamespace, local: "resourcetype"}
	displayname := strictExtendedMKCOLProperty{space: davNamespace, local: "displayname"}
	order := strictExtendedMKCOLProperty{space: testNamespace, local: "order"}
	dead := strictExtendedMKCOLProperty{space: testNamespace, local: "dead"}
	getetag := strictExtendedMKCOLProperty{space: davNamespace, local: "getetag"}
	return []strictExtendedMKCOLFailureProfile{
		{
			name:       "unsupported-resourcetype",
			body:       []byte(`<D:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:set><D:prop><D:resourcetype><D:collection/>unsupported-mixed-content</D:resourcetype></D:prop></D:set><D:set><D:prop>` + dependents + `</D:prop></D:set></D:mkcol>`),
			properties: []strictExtendedMKCOLProperty{resourceType, displayname, order, dead},
			failing:    resourceType, precondition: "valid-resourcetype", preconditionRequired: true,
		},
		{
			name:       "protected-getetag",
			body:       []byte(`<D:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:set><D:prop><D:getetag>"client-supplied"</D:getetag></D:prop></D:set><D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype>` + dependents + `</D:prop></D:set></D:mkcol>`),
			properties: []strictExtendedMKCOLProperty{getetag, resourceType, displayname, order, dead},
			failing:    getetag, precondition: "cannot-modify-protected-property",
		},
	}
}

func strictExtendedMKCOLFailureTopValid(status int) bool {
	return status == http.StatusMultiStatus || status >= 400 && status < 600
}

func strictExtendedMKCOLFailureResponse(t *harness.T, profile strictExtendedMKCOLFailureProfile, response *client.Response) bool {
	label := "19b.15a " + profile.name
	strictNoteStatus(t, label+" top-level response", response)
	valid := true
	if !strictExtendedMKCOLFailureTopValid(response.Status) {
		t.Errorf("%s returned top-level HTTP %d, want 207 with failing propstats or a 4xx/5xx failure", label, response.Status)
		valid = false
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed DAV:mkcol-response XML: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol-response" {
		t.Errorf("%s response root is not DAV:mkcol-response", label)
		return false
	}
	seen := map[strictExtendedMKCOLProperty]bool{}
	for _, propstat := range strictXMLChildren(root, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, property := range profile.properties {
			if strictXMLFirst(prop, property.space, property.local) == nil {
				continue
			}
			seen[property] = true
			code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
			name := strictExtendedMKCOLPropertyName(property)
			if statusErr != nil {
				t.Errorf("%s %s propstat has an invalid status: %v", label, name, statusErr)
				valid = false
				continue
			}
			t.Notef("%s %s propstat returned HTTP %d", label, name, code)
			if code >= 200 && code < 300 {
				t.Errorf("%s atomic property failure contains successful %s propstat HTTP %d", label, name, code)
				valid = false
				continue
			}
			if code < 400 || code >= 600 {
				t.Errorf("%s %s propstat returned HTTP %d, want a 4xx/5xx failure", label, name, code)
				valid = false
				continue
			}
			if property == profile.failing {
				if code != http.StatusForbidden {
					t.Notef("%s failing %s propstat used HTTP %d instead of the usual 403", label, name, code)
				}
				errorNode := strictXMLFirst(propstat, davNamespace, "error")
				precondition := strictXMLFirst(errorNode, davNamespace, profile.precondition)
				if profile.preconditionRequired && precondition == nil {
					t.Errorf("%s failing %s propstat omitted DAV:%s", label, name, profile.precondition)
					valid = false
				}
				if !profile.preconditionRequired && code == http.StatusForbidden && precondition == nil {
					t.Notef("SHOULD: %s failing %s propstat omitted DAV:%s", label, name, profile.precondition)
				}
			} else if code != http.StatusFailedDependency {
				t.Notef("%s dependent %s propstat used HTTP %d instead of 424", label, name, code)
			}
		}
	}
	for _, property := range profile.properties {
		if !seen[property] {
			t.Errorf("%s response missing propstat for %s", label, strictExtendedMKCOLPropertyName(property))
			valid = false
		}
	}
	if valid {
		t.Notef("validated %s DAV:mkcol-response for %d requested properties with top-level HTTP %d", profile.name, len(profile.properties), response.Status)
	}
	return valid
}

func strictExtendedMKCOLFailureControlReadback(ctx context.Context, t *harness.T, path string) (bool, error) {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	if response.Status != 207 {
		t.Errorf("19b.15a valid control readback PROPFIND returned HTTP %d, want 207", response.Status)
		return false, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19b.15a valid control readback returned malformed XML: %v", err)
		return false, nil
	}
	resourceResponse := strictXMLResponse(root, path)
	resourceType := strictXMLProperty(resourceResponse, davNamespace, "resourcetype", 200)
	if resourceResponse == nil || resourceType == nil {
		t.Errorf("19b.15a valid control readback omitted the exact target or successful DAV:resourcetype")
		return false, nil
	}
	collection := strictXMLFirst(resourceType, davNamespace, "collection")
	if len(resourceType.Children) != 1 || collection == nil || strings.TrimSpace(resourceType.Text) != "" || strings.TrimSpace(collection.Text) != "" {
		t.Errorf("19b.15a valid control resourcetype must contain only DAV:collection without mixed content")
		return false, nil
	}
	return true, nil
}

func runStrictExtendedMKCOLFailure(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-15a")}
	state.sentinel = state.root + "/sentinel.txt"
	defer func() {
		runErr = errors.Join(runErr, strictAlreadyCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, state.root); err != nil {
		return err
	}
	state.rootCreated = true
	if err := putText(ctx, t, state.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	state.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, state.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	state.baseline, err = strictAlreadyCapture(ctx, t, state.root, state.sentinel)
	if err != nil {
		return err
	}
	options, err := t.Fixtures.Options(ctx, state.root)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.15a OPTIONS "+state.root, options)
	if options.Status < 200 || options.Status >= 300 {
		t.Notef("reduced coverage: OPTIONS %s returned HTTP %d, so extended MKCOL support cannot be discovered", state.root, options.Status)
		return fmt.Errorf("OPTIONS %s returned HTTP %d: %w", state.root, options.Status, fixtures.ErrUnsupported)
	}
	if !strictHeaderToken(options.Headers, "DAV", "extended-mkcol") {
		t.Notef("reduced coverage: OPTIONS %s DAV header %q does not advertise extended-mkcol", state.root, options.Headers.Get("DAV"))
		return fmt.Errorf("OPTIONS %s does not advertise extended-mkcol: %w", state.root, fixtures.ErrUnsupported)
	}
	control := state.root + "/control"
	if err := strictExtendedMKCOLInvalidPreflight(ctx, t, control); err != nil {
		return err
	}
	state.generated = append(state.generated, control)
	t.Fixtures.Track(control)
	created, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", control, strictExtendedMKCOLInvalidControlBody(), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.15a valid extended MKCOL control "+control, created)
	if created.Status != http.StatusCreated {
		if strictExtendedMKCOLInvalidCapabilityRefusal(created.Status) {
			t.Notef("reduced coverage: valid extended MKCOL control returned HTTP %d; property-failure probes are not exercised", created.Status)
			return fmt.Errorf("valid extended MKCOL control returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("19b.15a valid extended MKCOL control returned HTTP %d, want 201", created.Status)
		return nil
	}
	controlValid, err := strictExtendedMKCOLFailureControlReadback(ctx, t, control)
	if err != nil {
		return err
	}
	if !controlValid {
		return nil
	}
	profiles := strictExtendedMKCOLFailureProfiles()
	for _, profile := range profiles {
		target := state.root + "/" + profile.name
		label := "19b.15a " + profile.name
		if err := strictExtendedMKCOLInvalidPreflight(ctx, t, target); err != nil {
			return err
		}
		state.generated = append(state.generated, target)
		t.Fixtures.Track(target)
		response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", target, profile.body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return err
		}
		strictExtendedMKCOLFailureResponse(t, profile, response)
		if _, err := strictExtendedMKCOLInvalidVerifyAbsent(ctx, t, state, control, target, label); err != nil {
			return err
		}
		if err := strictExtendedMKCOLInvalidCleanupTarget(ctx, t, target); err != nil {
			return err
		}
		state.generated = state.generated[:len(state.generated)-1]
	}
	t.Notef("completed %d extended MKCOL property-failure probes; actual top-level and propstat statuses were recorded and every generated target was cleaned", len(profiles))
	return nil
}
