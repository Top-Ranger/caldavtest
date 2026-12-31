package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictDASLRejectSet(paths ...string) map[string]bool {
	result := map[string]bool{}
	for _, path := range paths {
		result[strictDASLPath(path)] = true
	}
	return result
}

func strictDASLRejectReadProperty(ctx context.Context, t *harness.T, path string, property strictDASLProperty) (strictDASLValue, error) {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, strictPrincipalSearchEmptyProperty(property.name)), map[string]string{"Depth": "0"})
	if err != nil {
		return strictDASLValue{}, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLValue{}, fmt.Errorf("19f.8b baseline PROPFIND %s returned HTTP %d", path, response.Status)
	}
	target, err := strictDASLSingleResponse(t.Client, response, path)
	if err != nil {
		return strictDASLValue{}, err
	}
	return strictDASLResponseValue(target, property)
}

func strictDASLRejectSetupDisplay(ctx context.Context, t *harness.T, paths map[string]string) (bool, map[string]strictDASLValue, error) {
	property := strictDASLRejectProperty("displayname")
	for path, value := range paths {
		propertyXML := `<D:displayname xmlns:D="DAV:">` + xmlEsc(value) + `</D:displayname>`
		response, err := t.Fixtures.Request(ctx, "PROPPATCH", path, dav.PropPatchSetBody(propertyXML), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return false, nil, err
		}
		if response.Status >= 400 && response.Status < 500 {
			t.Notef("19f.8b displayname setup on %s returned HTTP %d; caseless coverage reduced", path, response.Status)
			return false, nil, nil
		}
		if response.Status == http.StatusMultiStatus {
			target, err := strictDASLSingleResponse(t.Client, response, path)
			if err != nil {
				return false, nil, err
			}
			value, err := strictDASLResponseValue(target, property)
			if err != nil {
				return false, nil, err
			}
			if value.status >= 400 && value.status < 500 {
				return false, nil, nil
			}
			if value.status < 200 || value.status >= 300 {
				return false, nil, fmt.Errorf("19f.8b displayname PROPPATCH %s returned propstat HTTP %d", path, value.status)
			}
		} else if response.Status < 200 || response.Status >= 300 {
			return false, nil, fmt.Errorf("19f.8b displayname PROPPATCH %s returned HTTP %d", path, response.Status)
		}
	}
	values := map[string]strictDASLValue{}
	for path, expected := range paths {
		value, err := strictDASLRejectReadProperty(ctx, t, path, property)
		if err != nil {
			return false, nil, err
		}
		if value.status != http.StatusOK || value.node == nil || len(value.node.Children) != 0 || strictXMLText(value.node) != expected {
			return false, nil, fmt.Errorf("19f.8b displayname baseline %s does not match its patched value", path)
		}
		values[strictDASLPath(path)] = value
	}
	return true, values, nil
}

func (run *strictDASLRejectRun) probe(label, where string) strictDASLRejectProbe {
	return strictDASLRejectProbe{label: label, root: run.root, where: where, property: strictDASLRejectProperty("getcontentlength")}
}

func (run *strictDASLRejectRun) displayProbe(label, where string) strictDASLRejectProbe {
	property := strictDASLRejectProperty("displayname")
	return strictDASLRejectProbe{label: label, root: run.root, selectXML: strictDASLPropertyXML(property), where: where, property: property}
}

func (run *strictDASLRejectRun) basicControl(ctx context.Context) error {
	probe := run.probe("basic valid control", "")
	result, status, err := run.success(ctx, probe, run.lengths)
	if strictDASLRejectReduced(err) {
		return harness.NotApplicablef("19f.8b basic valid control: %v", err)
	}
	if err != nil {
		return err
	}
	if status != http.StatusMultiStatus {
		return strictDASLRejectAssertf("19f.8b basic valid control returned HTTP %d", status)
	}
	if result.truncated {
		return harness.NotApplicablef("19f.8b basic valid control was truncated before an exact control completed")
	}
	if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one, run.three)); err != nil {
		return fmt.Errorf("19f.8b basic valid control: %w", err)
	}
	run.controls++
	return nil
}

func strictDASLRejectInvalidLimits() []string {
	return []string{"", "-1", "1.5", "abc", "1e2", "0x1"}
}

func (run *strictDASLRejectRun) limitFamily(ctx context.Context) error {
	valid := "2"
	control := run.probe("valid nresults control", "")
	control.limit = &valid
	result, status, err := run.success(ctx, control, run.lengths)
	if strictDASLRejectReduced(err) {
		run.reduceCells(6, "valid nresults control: %v", err)
		return nil
	}
	if err != nil {
		return err
	}
	if status != http.StatusMultiStatus {
		return strictDASLRejectAssertf("19f.8b valid nresults control returned HTTP %d", status)
	}
	if result.truncated {
		run.t.Notef("19f.8b valid nresults control was truncated; partial-result semantics are assigned to 19f.8")
	} else if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one, run.three)); err != nil {
		return fmt.Errorf("19f.8b valid nresults control: %w", err)
	}
	run.controls++
	for _, value := range strictDASLRejectInvalidLimits() {
		value := value
		probe := run.probe(fmt.Sprintf("invalid nresults %q", value), "")
		probe.limit = &value
		response, err := run.send(ctx, probe)
		if err != nil {
			return err
		}
		if err := strictDASLRejectNon2xx(run.t, response, probe.label); err != nil {
			return err
		}
		run.full++
	}
	return nil
}

type strictDASLRejectDatatype struct {
	space string
	local string
}

func strictDASLRejectUnknownTypes() []strictDASLRejectDatatype {
	return []strictDASLRejectDatatype{{space: strictDASLXMLSchema, local: "unknown"}, {space: strictDASLRejectNamespace, local: "unknown"}}
}

func (run *strictDASLRejectRun) typedFamily(ctx context.Context) error {
	length := strictDASLRejectProperty("getcontentlength")
	valid := run.probe("valid typed-literal control", strictDASLRejectEquation(length, strictDASLRejectTypedOperand(strictDASLXMLSchema, "integer", "1"), false))
	result, status, err := run.success(ctx, valid, run.lengths)
	if strictDASLRejectReduced(err) {
		run.reduceCells(3, "valid typed-literal control: %v", err)
		return nil
	}
	if err != nil {
		return err
	}
	if status != http.StatusMultiStatus {
		if status >= 400 && status < 500 {
			run.reduceCells(3, "optional typed-literal control returned HTTP %d", status)
			return nil
		}
		return strictDASLRejectAssertf("19f.8b valid typed-literal control returned HTTP %d", status)
	}
	if result.truncated {
		run.reduceCells(3, "valid typed-literal control was truncated")
		return nil
	}
	if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one)); err != nil {
		return fmt.Errorf("19f.8b valid typed-literal control: %w", err)
	}
	run.controls++
	for _, unknown := range strictDASLRejectUnknownTypes() {
		probe := run.probe("unknown typed-literal type "+unknown.space+" "+unknown.local, strictDASLRejectEquation(length, strictDASLRejectTypedOperand(unknown.space, unknown.local, "1"), false))
		response, err := run.send(ctx, probe)
		if err != nil {
			return err
		}
		if err := strictDASLRejectExactStatus(run.t, response, http.StatusUnprocessableEntity, probe.label); err != nil {
			return err
		}
		run.full++
	}
	uncastable := run.probe("uncastable typed literal", strictDASLRejectEquation(length, strictDASLRejectTypedOperand(strictDASLXMLSchema, "integer", "not-an-integer"), false))
	response, err := run.send(ctx, uncastable)
	if err != nil {
		return err
	}
	if response.Status == http.StatusMultiStatus {
		_, err := strictDASLRejectParseResponse(run.t.Client, response, uncastable, run.lengths)
		if strictDASLRejectReduced(err) {
			run.reduce("uncastable typed literal response: %v", err)
			return nil
		}
		if err != nil {
			return err
		}
		run.should++
		run.t.Notef("SHOULD: 19f.8b uncastable typed literal was accepted with HTTP 207; rejection is SHOULD rather than MUST")
		return nil
	}
	if response.Status >= 400 && response.Status < 500 {
		run.should++
		run.t.Notef("19f.8b uncastable typed literal rejected with HTTP %d; rejection is SHOULD-level", response.Status)
		return nil
	}
	return strictDASLRejectAssertf("19f.8b uncastable typed literal returned HTTP %d", response.Status)
}

func strictDASLRejectOperatorAdvertised(schema strictDASLSchema, space, local string) bool {
	for _, operator := range schema.operators {
		if operator.name.space == space && operator.name.local == local {
			return true
		}
	}
	return false
}

func (run *strictDASLRejectRun) operatorProbes() []struct {
	space, local string
	probe        strictDASLRejectProbe
} {
	display := strictDASLRejectProperty("displayname")
	return []struct {
		space, local string
		probe        strictDASLRejectProbe
	}{
		{davNamespace, "like", run.displayProbe("unsupported like", strictDASLFilesWhere(`<D:like>`+strictDASLPropertyXML(display)+`<D:literal>Alpha</D:literal></D:like>`))},
		{davNamespace, "contains", run.displayProbe("unsupported contains", strictDASLFilesWhere(`<D:contains>Alpha</D:contains>`))},
		{davNamespace, "language-defined", run.displayProbe("unsupported language-defined", strictDASLFilesWhere(`<D:language-defined>`+strictDASLPropertyXML(display)+`</D:language-defined>`))},
		{davNamespace, "language-matches", run.displayProbe("unsupported language-matches", strictDASLFilesWhere(`<D:language-matches>`+strictDASLPropertyXML(display)+`<D:literal>en</D:literal></D:language-matches>`))},
		{strictDASLRejectNamespace, "unsupported", run.displayProbe("unsupported extension operator", strictDASLFilesWhere(`<X:unsupported xmlns:X="`+strictDASLRejectNamespace+`">`+strictDASLPropertyXML(display)+`<D:literal>Alpha</D:literal></X:unsupported>`))},
	}
}

func (run *strictDASLRejectRun) operatorFamily(ctx context.Context, schema strictDASLSchema, supported bool) error {
	probes := run.operatorProbes()
	if !supported {
		run.reduceCells(len(probes), "query schema discovery is unavailable; unsupported-operator cells cannot be established")
		return nil
	}
	for _, operator := range probes {
		if strictDASLRejectOperatorAdvertised(schema, operator.space, operator.local) {
			run.reduce("%s is advertised; rejection coverage is not applicable", operator.probe.label)
			continue
		}
		response, err := run.send(ctx, operator.probe)
		if err != nil {
			return err
		}
		if err := strictDASLRejectExactStatus(run.t, response, http.StatusUnprocessableEntity, operator.probe.label); err != nil {
			return err
		}
		run.full++
	}
	return nil
}

func (run *strictDASLRejectRun) caselessFamily(ctx context.Context, available bool) error {
	if !available {
		run.reduce("displayname setup is unavailable; caseless coverage reduced")
		return nil
	}
	display := strictDASLRejectProperty("displayname")
	control := run.displayProbe("valid displayname control", strictDASLRejectEquation(display, `<D:literal>Alpha</D:literal>`, false))
	result, status, err := run.success(ctx, control, run.displays)
	if strictDASLRejectReduced(err) {
		run.reduce("valid displayname control: %v", err)
		return nil
	}
	if err != nil {
		return err
	}
	if status != http.StatusMultiStatus {
		if status >= 400 && status < 500 {
			run.reduce("optional displayname search returned HTTP %d", status)
			return nil
		}
		return strictDASLRejectAssertf("19f.8b valid displayname control returned HTTP %d", status)
	}
	if result.truncated {
		run.reduce("valid displayname control was truncated")
		return nil
	}
	if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one)); err != nil {
		return fmt.Errorf("19f.8b valid displayname control: %w", err)
	}
	run.controls++
	probe := run.displayProbe("caseless attribute", strictDASLRejectEquation(display, `<D:literal>alpha</D:literal>`, true))
	response, err := run.send(ctx, probe)
	if err != nil {
		return err
	}
	if response.Status == http.StatusMultiStatus {
		result, err := strictDASLRejectParseResponse(run.t.Client, response, probe, run.displays)
		if strictDASLRejectReduced(err) {
			run.reduce("caseless response: %v", err)
			return nil
		}
		if err != nil {
			return err
		}
		if result.truncated {
			run.reduce("caseless response was truncated")
			return nil
		}
		if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one)); err != nil {
			return fmt.Errorf("19f.8b caseless attribute: %w", err)
		}
		run.should++
		run.t.Notef("19f.8b caseless attribute was accepted with the exact caseless result set")
		return nil
	}
	if response.Status >= 400 && response.Status < 500 {
		run.should++
		if response.Status == http.StatusUnprocessableEntity {
			run.t.Notef("19f.8b unsupported caseless attribute returned HTTP 422 as SHOULD recommend")
		} else {
			run.t.Notef("SHOULD: 19f.8b unsupported caseless attribute returned HTTP %d instead of 422", response.Status)
		}
		return nil
	}
	return strictDASLRejectAssertf("19f.8b caseless attribute returned HTTP %d", response.Status)
}

func (run *strictDASLRejectRun) includeFamily(ctx context.Context) error {
	if !run.t.Feats.HasVersioning {
		run.reduce("versioning is not advertised; include-versions rejection coverage reduced")
		return nil
	}
	probe := run.probe("include-versions", "")
	probe.includeVersions = true
	response, err := run.send(ctx, probe)
	if err != nil {
		return err
	}
	if response.Status == http.StatusMultiStatus {
		result, err := strictDASLRejectParseResponse(run.t.Client, response, probe, run.lengths)
		if strictDASLRejectReduced(err) {
			run.reduce("include-versions response: %v", err)
			return nil
		}
		if err != nil {
			return err
		}
		if result.truncated {
			run.reduce("include-versions response was truncated")
			return nil
		}
		if err := strictDASLRejectRequirement(result, strictDASLRejectSet(run.one, run.three)); err != nil {
			return fmt.Errorf("19f.8b include-versions accepted control: %w", err)
		}
		run.reduce("server accepted include-versions with the exact unversioned control set; rejection coverage is not applicable")
		return nil
	}
	if err := strictDASLRejectPrecondition(run.t, response, probe.label); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLRejectRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	original := strictLiveMembers(ctx, t, home, "19f.8b original home")
	if original == nil {
		return fmt.Errorf("19f.8b original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-reject-sentinel.txt")
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.8b sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != "strict-dasl-reject-sentinel" {
				t.Errorf("19f.8b unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.8b explicit cleanup: %v", errs)
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.8b restored home"); !strictHrefSetEqual(members, original) {
			t.Errorf("19f.8b restored home members = %v, want original %v", members, original)
		}
	}()
	if err := putText(ctx, t, sentinel, "strict-dasl-reject-sentinel"); err != nil {
		return err
	}
	sentinelCreated = true
	root := mkDavCol(ctx, t, "strict-dasl-reject")
	one := root + "/one.txt"
	three := root + "/three.txt"
	if err := putText(ctx, t, one, "a"); err != nil {
		return err
	}
	if err := putText(ctx, t, three, "bbb"); err != nil {
		return err
	}
	lengthProperty := strictDASLRejectProperty("getcontentlength")
	lengths := map[string]strictDASLValue{}
	for path, body := range map[string]string{one: "a", three: "bbb"} {
		value, err := strictDASLRejectReadProperty(ctx, t, path, lengthProperty)
		if err != nil {
			return err
		}
		if value.status != http.StatusOK || value.node == nil || len(value.node.Children) != 0 || strictXMLText(value.node) != strconv.Itoa(len(body)) {
			return fmt.Errorf("19f.8b getcontentlength baseline %s does not match its %d-byte body", path, len(body))
		}
		lengths[strictDASLPath(path)] = value
	}
	displayAvailable, displays, err := strictDASLRejectSetupDisplay(ctx, t, map[string]string{one: "Alpha", three: "beta"})
	if err != nil {
		return err
	}
	run := &strictDASLRejectRun{t: t, root: root, one: one, three: three, sentinel: sentinel, lengths: lengths, displays: displays}
	run.baseline, err = strictDASLRejectTakeSnapshot(ctx, t, home, root, []string{one, three, sentinel}, []strictDASLProperty{lengthProperty, strictDASLRejectProperty("displayname")})
	if err != nil {
		return err
	}
	if err := run.basicControl(ctx); err != nil {
		return err
	}
	schema, supported, err := strictDASLDiscover(ctx, t, root)
	if stateErr := run.checkState(ctx, "query schema discovery"); stateErr != nil {
		return stateErr
	}
	if err != nil && !strictDASLRejectReduced(err) {
		return err
	}
	if err := run.limitFamily(ctx); err != nil {
		return err
	}
	if err := run.typedFamily(ctx); err != nil {
		return err
	}
	if err := run.operatorFamily(ctx, schema, supported && err == nil); err != nil {
		return err
	}
	if err := run.caselessFamily(ctx, displayAvailable); err != nil {
		return err
	}
	if err := run.includeFamily(ctx); err != nil {
		return err
	}
	if run.full == 0 {
		return harness.NotApplicablef("19f.8b no mandatory negative cell completed; %d reduced and %d SHOULD profiles", run.reduced, run.should)
	}
	t.Notef("19f.8b verified %d mandatory rejections, %d SHOULD profiles, %d reduced, and %d valid controls", run.full, run.should, run.reduced, run.controls)
	return nil
}

func registerStrictDASLReject(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLRejectCaseID, Group: "strict-dasl", Kind: harness.Negative,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run: func(ctx context.Context, t *harness.T) error {
				err := strictDASLRejectRunCase(ctx, t)
				var assertion *strictDASLRejectAssertionError
				if errors.As(err, &assertion) {
					t.Errorf("19f.8b %v", err)
				}
				return err
			},
		}},
	})
}
