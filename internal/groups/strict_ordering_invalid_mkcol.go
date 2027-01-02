package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictInvalidMKCOLProfile struct {
	name  string
	value string
}

type strictInvalidNamespaceProfile struct {
	parent string
	index  int
}

type strictInvalidProtectedProfile struct {
	name     string
	ordering string
	value    string
	remove   bool
	mixed    bool
}

func strictInvalidOrderingExpectMissing(ctx context.Context, t *harness.T, label, path string) error {
	resource, err := strictInvalidOrderingGET(ctx, t, path)
	if err != nil {
		return err
	}
	if resource.status != http.StatusNotFound {
		t.Errorf("%s returned HTTP %d, want 404", label, resource.status)
		return fmt.Errorf("%s returned HTTP %d", label, resource.status)
	}
	return nil
}

func strictInvalidMKCOLRun(ctx context.Context, t *harness.T) error {
	parent := davGenericCol(t, "strict-invalid-mkcol-parent")
	created, err := strictCapabilityCreateCollection(ctx, t, parent, "", "19g.6 invalid Ordering-Type parent", false)
	if err != nil || !created {
		return err
	}
	count := 0
	for _, profile := range []strictInvalidMKCOLProfile{{name: "relative", value: "relative-ordering"}, {name: "missing-host", value: "http://"}} {
		label := "19g.6 MKCOL Ordering-Type " + profile.name
		target := parent + "/" + t.Fixtures.Path("invalid-"+profile.name)
		t.Fixtures.Track(target)
		response, err := t.Fixtures.Request(ctx, "MKCOL", target, nil, map[string]string{"Ordering-Type": profile.value})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" MKCOL", response)
		if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
			t.Notef("%s profile skipped: MKCOL returned HTTP %d", label, response.Status)
			continue
		}
		if response.Status < 400 || response.Status >= 500 {
			t.Errorf("%s returned HTTP %d for a non-absolute Ordering-Type, want appropriate 4xx", label, response.Status)
			if err := strictInvalidOrderingExpectMissing(ctx, t, label+" target", target); err != nil {
				return err
			}
			return fmt.Errorf("%s accepted an invalid Ordering-Type", label)
		}
		if err := strictInvalidOrderingExpectMissing(ctx, t, label+" target", target); err != nil {
			return err
		}
		controlCollection := parent + "/" + t.Fixtures.Path("control-"+profile.name)
		created, err := strictCapabilityCreateCollection(ctx, t, controlCollection, "DAV:custom", label+" valid control", false)
		if err != nil {
			t.Notef("%s profile skipped: valid ordered MKCOL control was refused: %v", label, err)
			continue
		}
		if !created {
			continue
		}
		control, err := strictCapabilityReadSnapshot(ctx, t, controlCollection, label+" valid control")
		if err != nil {
			return err
		}
		if !control.orderingPresent || control.ordering != "DAV:custom" {
			t.Errorf("%s valid control ordering-type = %q, want DAV:custom", label, control.ordering)
			return fmt.Errorf("%s valid control ordering-type differs", label)
		}
		if err := strictCapabilityExpectSnapshot(t, label+" valid control members", controlCollection, control, true, nil); err != nil {
			return err
		}
		count++
	}
	return strictInvalidOrderingFinish("19g.6 invalid MKCOL Ordering-Type", count)
}

func strictInvalidOrderingPlainBase(t *harness.T) string {
	base := davBase(t)
	if t.Feats.PlainHome != "" {
		base = t.Feats.PlainHome
	}
	return base
}

func strictInvalidNamespaceRun(ctx context.Context, t *harness.T) error {
	nested := davGenericCol(t, "strict-invalid-namespace-nested")
	created, err := strictCapabilityCreateCollection(ctx, t, nested, "", "19g.6 namespace nested parent", false)
	if err != nil || !created {
		return err
	}
	var profiles []strictInvalidNamespaceProfile
	seen := map[string]bool{}
	for _, parent := range []string{strictInvalidOrderingPlainBase(t), t.Feats.CalendarHome, t.Feats.AddressbookHome, nested} {
		if parent == "" {
			continue
		}
		key := strictHrefPath(parent)
		if seen[key] {
			continue
		}
		seen[key] = true
		profiles = append(profiles, strictInvalidNamespaceProfile{parent: parent, index: len(profiles)})
	}
	count := 0
	for _, profile := range profiles {
		label := fmt.Sprintf("19g.6 ordered MKCOL namespace %d", profile.index)
		defaultCollection := strings.TrimPrefix(t.Fixtures.HomePath(profile.parent, fmt.Sprintf("namespace-%d-default", profile.index)), "/")
		t.Fixtures.Track(defaultCollection)
		defaultResponse, err := t.Fixtures.Request(ctx, "MKCOL", defaultCollection, nil, nil)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" default MKCOL", defaultResponse)
		if defaultResponse.Status != http.StatusCreated {
			if defaultResponse.Status >= 400 && defaultResponse.Status < 500 {
				t.Notef("%s candidate skipped: default MKCOL returned HTTP %d", label, defaultResponse.Status)
				continue
			}
			t.Errorf("%s default MKCOL returned HTTP %d, want 201", label, defaultResponse.Status)
			return fmt.Errorf("%s default MKCOL returned HTTP %d", label, defaultResponse.Status)
		}
		orderedCollection := strings.TrimPrefix(t.Fixtures.HomePath(profile.parent, fmt.Sprintf("namespace-%d-ordered", profile.index)), "/")
		t.Fixtures.Track(orderedCollection)
		orderedResponse, err := t.Fixtures.Request(ctx, "MKCOL", orderedCollection, nil, map[string]string{"Ordering-Type": "DAV:custom"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" ordered MKCOL", orderedResponse)
		if orderedResponse.Status == http.StatusCreated {
			t.Notef("%s namespace accepts ordered collections; refusal profile not applicable", label)
			snapshot, err := strictCapabilityReadSnapshot(ctx, t, orderedCollection, label+" accepted control")
			if err != nil {
				return err
			}
			if !snapshot.orderingPresent || snapshot.ordering != "DAV:custom" {
				t.Errorf("%s accepted control ordering-type = %q, want DAV:custom", label, snapshot.ordering)
				return fmt.Errorf("%s accepted control ordering-type differs", label)
			}
			continue
		}
		if orderedResponse.Status < 400 || orderedResponse.Status >= 500 {
			t.Errorf("%s ordered MKCOL returned HTTP %d, want 201 or appropriate 4xx", label, orderedResponse.Status)
			return fmt.Errorf("%s ordered MKCOL returned HTTP %d", label, orderedResponse.Status)
		}
		if err := strictInvalidOrderingExpectMissing(ctx, t, label+" refused target", orderedCollection); err != nil {
			return err
		}
		found, parseErr := strictInvalidOrderingPrecondition(orderedResponse.Body, "ordered-collections-supported")
		if parseErr != nil {
			t.Errorf("%s returned malformed error XML: %v", label, parseErr)
			return fmt.Errorf("%s returned malformed error XML", label)
		}
		if !found {
			t.Errorf("%s refused ordered MKCOL after a default MKCOL control but omitted DAV:ordered-collections-supported", label)
			return fmt.Errorf("%s omitted ordered-collections-supported", label)
		}
		count++
	}
	return strictInvalidOrderingFinish("19g.6 ordered-collections-supported", count)
}

func strictInvalidOrderingDeadProperty(ctx context.Context, t *harness.T, collection, label string, wantStatus int, wantValue string) error {
	ms, _, err := t.Fixtures.Propfind(ctx, collection, "0", false, `<X:ordering-guard xmlns:X="urn:caldavtest:test"/>`)
	if err != nil {
		return err
	}
	response := strictResponse(t, ms, collection, label)
	if wantStatus == http.StatusNotFound {
		if !strictExpectPropstat(t, label, response, testNamespace, "ordering-guard", 404) {
			return fmt.Errorf("%s dead property is present", label)
		}
		return nil
	}
	propstat := strictPropstat(response, testNamespace, "ordering-guard", wantStatus)
	if propstat == nil {
		t.Errorf("%s missing dead-property propstat with status %d", label, wantStatus)
		return fmt.Errorf("%s dead property propstat is missing", label)
	}
	value, _ := strictPropText(propstat, testNamespace, "ordering-guard")
	if value != wantValue {
		t.Errorf("%s dead property = %q, want %q", label, value, wantValue)
		return fmt.Errorf("%s dead property differs", label)
	}
	return nil
}

func strictInvalidProtectedControl(ctx context.Context, t *harness.T, collection, label string) error {
	body := dav.PropPatchSetBody(`<X:ordering-guard xmlns:X="urn:caldavtest:test">baseline</X:ordering-guard>`)
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", collection, body, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" valid dead-property control", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s valid dead-property control returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("%s valid control returned HTTP %d", label, response.Status)
	}
	ms, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		t.Errorf("%s valid control returned malformed multistatus: %v", label, err)
		return fmt.Errorf("%s valid control returned malformed multistatus", label)
	}
	resource := strictResponse(t, ms, collection, label+" valid control")
	strictExpectPropstat(t, label+" valid control", resource, testNamespace, "ordering-guard", 200)
	return strictInvalidOrderingDeadProperty(ctx, t, collection, label+" valid control stored", http.StatusOK, "baseline")
}

func strictInvalidProtectedBody(profile strictInvalidProtectedProfile) []byte {
	ordering := `<D:ordering-type xmlns:D="DAV:"><D:href>` + strictOrderXMLEscape(profile.value) + `</D:href></D:ordering-type>`
	if profile.remove {
		return dav.PropPatchRemoveBody(`<D:ordering-type xmlns:D="DAV:"/>`)
	}
	if profile.mixed {
		return dav.PropPatchSetBody(`<X:ordering-guard xmlns:X="urn:caldavtest:test">changed</X:ordering-guard>`, ordering)
	}
	return dav.PropPatchSetBody(ordering)
}

func strictInvalidProtectedRunProfile(ctx context.Context, t *harness.T, profile strictInvalidProtectedProfile) (bool, error) {
	label := "19g.6 protected ordering-type " + profile.name
	collection := davCol(t, "strict-invalid-protected-"+profile.name)
	created, err := strictCapabilityCreateCollection(ctx, t, collection, profile.ordering, label, false)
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
	if err := strictInvalidProtectedControl(ctx, t, collection, label); err != nil {
		return false, err
	}
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", collection, strictInvalidProtectedBody(profile), nil)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" PROPPATCH", response)
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: PROPPATCH returned HTTP %d", label, response.Status)
		return false, nil
	}
	validResponse := true
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207 with failing propstats", label, response.Status)
		validResponse = false
	} else {
		ms, parseErr := dav.ParseMultistatus(response.Body)
		if parseErr != nil {
			t.Errorf("%s returned malformed multistatus: %v", label, parseErr)
			validResponse = false
		} else {
			resource := strictResponse(t, ms, collection, label)
			if resource != nil {
				strictExpectNo200Propstats(t, label, resource)
				strictExpectFailedPropstat(t, label, resource, davNamespace, "ordering-type", 403)
				if profile.mixed {
					strictExpectFailedPropstat(t, label+" dependent dead property", resource, testNamespace, "ordering-guard", 424)
				}
			}
		}
	}
	after, err := strictCapabilityReadSnapshot(ctx, t, collection, label+" after")
	if err != nil {
		return false, err
	}
	if err := strictInvalidOrderingExpectSnapshot(t, label, collection, before, after, profile.ordering == "DAV:custom"); err != nil {
		validResponse = false
	}
	if err := strictInvalidOrderingDeadProperty(ctx, t, collection, label+" after dead property", http.StatusOK, "baseline"); err != nil {
		validResponse = false
	}
	if !validResponse {
		return false, fmt.Errorf("%s invalid response or rollback", label)
	}
	return true, nil
}

func strictInvalidProtectedRun(ctx context.Context, t *harness.T) error {
	profiles := []strictInvalidProtectedProfile{
		{name: "set-custom", ordering: "DAV:custom", value: "DAV:unordered"},
		{name: "set-default", value: "DAV:custom"},
		{name: "remove-custom", ordering: "DAV:custom", remove: true},
		{name: "atomic-mixed", ordering: "DAV:custom", value: "DAV:unordered", mixed: true},
	}
	count := 0
	for _, profile := range profiles {
		counted, err := strictInvalidProtectedRunProfile(ctx, t, profile)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.6 protected ordering-type", count)
}

func registerStrictOrderingInvalid(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-ordering-invalid",
		Cases: []harness.Case{
			{
				ID: "19g.6-invalid-position-headers", Group: "strict-ordering-invalid", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictInvalidPositionRun,
			},
			{
				ID: "19g.6-invalid-orderpatch-positions", Group: "strict-ordering-invalid", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictInvalidOrderpatchRun,
			},
			{
				ID: "19g.6-mkcol-invalid-ordering-type", Group: "strict-ordering-invalid", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictInvalidMKCOLRun,
			},
			{
				ID: "19g.6-mkcol-ordered-collections-supported", Group: "strict-ordering-invalid", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictInvalidNamespaceRun,
			},
			{
				ID: "19g.6-protected-ordering-type", Group: "strict-ordering-invalid", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictInvalidProtectedRun,
			},
		},
	})
}
