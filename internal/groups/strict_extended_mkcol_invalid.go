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

const strictExtendedMKCOLInvalidCaseID = "19b.15-extended-mkcol-invalid-documents"

type strictExtendedMKCOLInvalidProfile struct {
	name string
	body []byte
}

func strictExtendedMKCOLInvalidProfiles() []strictExtendedMKCOLInvalidProfile {
	properties := `<D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype><D:displayname>partial-name</D:displayname><X:order>partial</X:order><X:dead attr="partial"><X:child>partial</X:child></X:dead></D:prop></D:set>`
	valid := `<D:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `">` + properties + `</D:mkcol>`
	return []strictExtendedMKCOLInvalidProfile{
		{name: "malformed-truncated", body: []byte(`<D:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `">` + properties)},
		{name: "malformed-multiple-roots", body: []byte(valid + valid)},
		{name: "wrong-root-dav", body: []byte(`<D:not-mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `">` + properties + `</D:not-mkcol>`)},
		{name: "wrong-root-namespace", body: []byte(`<X:mkcol xmlns:D="DAV:" xmlns:X="` + testNamespace + `">` + properties + `</X:mkcol>`)},
	}
}

func strictExtendedMKCOLInvalidControlBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:mkcol xmlns:D="DAV:"><D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:set></D:mkcol>`)
}

func strictExtendedMKCOLInvalidCapabilityRefusal(status int) bool {
	switch status {
	case http.StatusForbidden, http.StatusConflict, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity, http.StatusInsufficientStorage:
		return true
	default:
		return false
	}
}

func strictExtendedMKCOLInvalidRejection(t *harness.T, label string, response *client.Response) {
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 600 {
		return
	}
	t.Errorf("%s returned HTTP %d, want an appropriate 4xx/5xx rejection without assigning a universal 400", label, response.Status)
}

func strictExtendedMKCOLInvalidPreflight(ctx context.Context, t *harness.T, path string) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if response.Status != 404 {
		return fmt.Errorf("fixtures: extended MKCOL invalid-document target %s preflight GET returned HTTP %d, want 404", path, response.Status)
	}
	return nil
}

func strictExtendedMKCOLInvalidControlReadback(ctx context.Context, t *harness.T, path string) (bool, error) {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	if response.Status != 207 {
		t.Errorf("19b.15 valid control readback PROPFIND returned HTTP %d, want 207", response.Status)
		return false, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19b.15 valid control readback returned malformed XML: %v", err)
		return false, nil
	}
	resourceResponse := strictXMLResponse(root, path)
	resourceType := strictXMLProperty(resourceResponse, davNamespace, "resourcetype", 200)
	if resourceResponse == nil || resourceType == nil {
		t.Errorf("19b.15 valid control readback omitted the exact target or successful DAV:resourcetype")
		return false, nil
	}
	collection := strictXMLFirst(resourceType, davNamespace, "collection")
	if len(resourceType.Children) != 1 || collection == nil || strings.TrimSpace(resourceType.Text) != "" || strings.TrimSpace(collection.Text) != "" {
		t.Errorf("19b.15 valid control resourcetype must contain only DAV:collection without mixed content")
		return false, nil
	}
	return true, nil
}

func strictExtendedMKCOLInvalidVerifyAbsent(ctx context.Context, t *harness.T, state *strictAlreadyRunState, control, target, label string) (bool, error) {
	get, err := t.Fixtures.GET(ctx, target)
	if err != nil {
		return false, err
	}
	props := `<D:resourcetype/><D:displayname/><X:order xmlns:X="` + testNamespace + `"/><X:dead xmlns:X="` + testNamespace + `"/>`
	probe, err := t.Fixtures.Request(ctx, "PROPFIND", target, dav.PropfindBody(false, props), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	current, err := strictAlreadyCapture(ctx, t, state.root, state.sentinel)
	if err != nil {
		return false, err
	}
	var differences []string
	for _, difference := range strictAlreadyDiff(state.baseline, current) {
		if difference != "namespace" {
			differences = append(differences, difference)
		}
	}
	expectedMembers := append(append([]string(nil), state.baseline.Members...), control)
	if !strictHrefSetEqual(strictExtendedMKCOLMemberSet(expectedMembers), strictExtendedMKCOLMemberSet(current.Members)) {
		differences = append(differences, "namespace")
	}
	if get.Status != 404 || probe.Status != 404 || len(differences) != 0 {
		t.Errorf("%s left target GET %d PROPFIND %d and baseline differences %v; want 404/404, unchanged sentinel state, and only the valid control added", label, get.Status, probe.Status, differences)
		return false, nil
	}
	return true, nil
}

func strictExtendedMKCOLInvalidCleanupTarget(ctx context.Context, t *harness.T, path string) error {
	if err := strictAlreadyDelete(ctx, t, path); err != nil {
		return err
	}
	return strictAlreadyCleanupAbsent(ctx, t, path)
}

func runStrictExtendedMKCOLInvalid(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-15")}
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
	strictNoteStatus(t, "19b.15 OPTIONS "+state.root, options)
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
	strictNoteStatus(t, "19b.15 valid extended MKCOL control "+control, created)
	if created.Status != http.StatusCreated {
		if strictExtendedMKCOLInvalidCapabilityRefusal(created.Status) {
			t.Notef("reduced coverage: valid extended MKCOL control returned HTTP %d; malformed-document probes are not exercised and property-failure analysis remains in 19b.15a", created.Status)
			return fmt.Errorf("valid extended MKCOL control returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("19b.15 valid extended MKCOL control returned HTTP %d, want 201", created.Status)
		return nil
	}
	controlValid, err := strictExtendedMKCOLInvalidControlReadback(ctx, t, control)
	if err != nil {
		return err
	}
	if !controlValid {
		return nil
	}
	profiles := strictExtendedMKCOLInvalidProfiles()
	for _, profile := range profiles {
		target := state.root + "/" + profile.name
		label := "19b.15 " + profile.name
		if err := strictExtendedMKCOLInvalidPreflight(ctx, t, target); err != nil {
			return err
		}
		state.generated = append(state.generated, target)
		t.Fixtures.Track(target)
		response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", target, profile.body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return err
		}
		strictExtendedMKCOLInvalidRejection(t, label, response)
		if _, err := strictExtendedMKCOLInvalidVerifyAbsent(ctx, t, state, control, target, label); err != nil {
			return err
		}
		if err := strictExtendedMKCOLInvalidCleanupTarget(ctx, t, target); err != nil {
			return err
		}
		state.generated = state.generated[:len(state.generated)-1]
	}
	t.Notef("completed %d malformed/wrong-root extended MKCOL probes; actual statuses were recorded without assigning a universal 400 and every generated target was cleaned", len(profiles))
	return nil
}
