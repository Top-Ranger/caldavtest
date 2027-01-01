package groups

import (
	"context"
	"fmt"
	"net/url"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictITIPStoredPair struct {
	negative []byte
	baseline []byte
}

func strictITIPStoredPairFor(component, method, uid, organizer, attendee string) (strictITIPStoredPair, error) {
	negative, err := strictITIPCellBody(component, method, uid, organizer, attendee)
	if err != nil {
		return strictITIPStoredPair{}, err
	}
	root, err := strictITIPParse(negative)
	if err != nil {
		return strictITIPStoredPair{}, err
	}
	if err := strictITIPRemove(root, strictITIPRule{Path: "METHOD", Kind: "P"}); err != nil {
		return strictITIPStoredPair{}, err
	}
	return strictITIPStoredPair{negative: negative, baseline: strictITIPSerialize(root)}, nil
}

func strictITIPAddMethod(body []byte, method string) ([]byte, error) {
	root, err := strictITIPParse(body)
	if err != nil {
		return nil, err
	}
	if strictITIPPropertyCount(root, "METHOD") != 0 {
		return nil, fmt.Errorf("stored baseline already contains METHOD")
	}
	root.Properties = append(root.Properties, "METHOD:"+method)
	return strictITIPSerialize(root), nil
}

func strictITIPRead(ctx context.Context, t *harness.T, path string, status int) ([]byte, error) {
	resp, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: strictDefaultCalendarRequestPath(path), NoRedirect: true})
	if err != nil {
		return nil, err
	}
	if resp.Status != status {
		return nil, fmt.Errorf("GET %s returned HTTP %d, want %d", path, resp.Status, status)
	}
	return resp.Body, nil
}

func strictITIPSetupPut(ctx context.Context, t *harness.T, state *strictITIPRunState, label, path string, body []byte) ([]byte, bool, error) {
	state.endpoints.second.track(path)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return t.Client2.Do(ctx, client.Request{Method: "PUT", Path: strictDefaultCalendarRequestPath(path), Body: body, NoRedirect: true, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
	})
	if err != nil {
		return nil, false, err
	}
	strictNoteStatus(t, label, resp)
	if resp.Status < 200 || resp.Status >= 300 {
		if !strictEntryPointClean(diff) {
			strictEntryPointExpectUnchanged(t, label+" refused setup", diff)
			return nil, false, fmt.Errorf("%s refusal changed state", label)
		}
		if _, err := strictITIPRead(ctx, t, path, 404); err != nil {
			return nil, false, err
		}
		t.Notef("%s: profile skipped after unchanged HTTP %d setup refusal", label, resp.Status)
		return nil, false, nil
	}
	if !strictITIPAllowAdditions(t, label, diff) {
		return nil, false, fmt.Errorf("%s changed preexisting state", label)
	}
	stored, err := strictITIPRead(ctx, t, path, 200)
	if err != nil {
		return nil, false, err
	}
	return stored, true, nil
}

func strictITIPDestination(t *harness.T, path string) (string, error) {
	root, err := url.Parse(t.Client2.Root())
	if err != nil {
		return "", err
	}
	reference := &url.URL{Path: strictDefaultCalendarRequestPath(path)}
	resolved := root.ResolveReference(reference)
	if !strictParentSameOrigin(resolved, root) {
		return "", fmt.Errorf("cross-origin Destination %s: %w", resolved.String(), fixtures.ErrUnsupported)
	}
	return resolved.String(), nil
}

func strictITIPImplicitRejection(ctx context.Context, t *harness.T, state *strictITIPRunState, label, target string, overwrite bool, baseline []byte, source string, sourceBaseline []byte, operation func() (*client.Response, error)) error {
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, operation)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, resp)
	state.implicitProbes++
	valid := strictEntryPointExpectUnchanged(t, label, diff)
	valid = strictExpectErrorIn(t, label+" rejection", resp, caldavNamespace, "valid-calendar-object-resource", 403, 409) && valid
	if resp.Status != 403 && resp.Status != 409 {
		valid = false
	}
	if source != "" {
		stored, err := strictITIPRead(ctx, t, source, 200)
		if err != nil {
			t.Errorf("%s: source readback: %v", label, err)
			valid = false
		} else if !ical.EqualUnordered(sourceBaseline, stored) {
			t.Errorf("%s: failed operation changed the source", label)
			valid = false
		}
	}
	stored, err := strictITIPRead(ctx, t, target, map[bool]int{false: 404, true: 200}[overwrite])
	if err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	} else if overwrite && !ical.EqualUnordered(baseline, stored) {
		t.Errorf("%s: rejected overwrite changed the destination baseline", label)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s rejection or readback failed", label)
	}
	return nil
}

func strictITIPImplicitOperation(ctx context.Context, t *harness.T, state *strictITIPRunState, operation, target, source string, overwrite bool, body []byte) func() (*client.Response, error) {
	return func() (*client.Response, error) {
		if operation == "PUT" {
			return t.Client2.Do(ctx, client.Request{Method: "PUT", Path: strictDefaultCalendarRequestPath(target), Body: body, NoRedirect: true, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
		}
		destination, err := strictITIPDestination(t, target)
		if err != nil {
			return nil, err
		}
		overwriteValue := "F"
		if overwrite {
			overwriteValue = "T"
		}
		return t.Client2.Do(ctx, client.Request{Method: operation, Path: strictDefaultCalendarRequestPath(source), NoRedirect: true, Headers: map[string]string{"Destination": destination, "Overwrite": overwriteValue, "Depth": "0"}})
	}
}

func strictITIPRunImplicitProbe(ctx context.Context, t *harness.T, state *strictITIPRunState, calendar, sourceCollection, component, method, operation string, overwrite bool, pair strictITIPStoredPair) error {
	preserve := map[string]bool{strictDefaultCalendarHref(calendar): true, strictDefaultCalendarHref(sourceCollection): true}
	defer strictITIPResetObjects(ctx, t, state, preserve)
	state.serial++
	name := fmt.Sprintf("%s-%04d.ics", t.Fixtures.Path("strict-itip-object"), state.serial)
	target := fixtures.JoinPath(calendar, name)
	label := fmt.Sprintf("19e.17 implicit %s %s %s %s overwrite=%v", operation, component, method, name, overwrite)
	negative := pair.negative
	var baseline []byte
	if overwrite {
		stored, accepted, err := strictITIPSetupPut(ctx, t, state, label+" destination baseline", target, pair.baseline)
		if err != nil {
			return err
		}
		if !accepted {
			return nil
		}
		baseline = stored
		negative, err = strictITIPAddMethod(stored, method)
		if err != nil {
			return err
		}
	} else {
		if _, err := strictITIPRead(ctx, t, target, 404); err != nil {
			return err
		}
	}
	source := ""
	var sourceBaseline []byte
	if operation != "PUT" {
		state.serial++
		source = fixtures.JoinPath(sourceCollection, fmt.Sprintf("%s-%04d.ics", t.Fixtures.Path("strict-itip-source-object"), state.serial))
		stored, accepted, err := strictITIPSetupPut(ctx, t, state, label+" source baseline", source, negative)
		if err != nil {
			return err
		}
		if !accepted {
			return nil
		}
		sourceBaseline = stored
	}
	operationFunc := strictITIPImplicitOperation(ctx, t, state, operation, target, source, overwrite, negative)
	if operation == "PUT" {
		operationFunc = strictITIPImplicitOperation(ctx, t, state, operation, target, target, overwrite, negative)
	}
	return strictITIPImplicitRejection(ctx, t, state, label, target, overwrite, baseline, source, sourceBaseline, operationFunc)
}

func strictITIPImplicitCoveredPUT(component, method string) bool {
	if component != "VEVENT" && component != "VTODO" {
		return false
	}
	switch method {
	case "REQUEST", "REPLY", "ADD", "CANCEL":
		return true
	default:
		return false
	}
}

func strictITIPRunImplicit(ctx context.Context, t *harness.T, state *strictITIPRunState, organizer, attendee string) error {
	if len(state.endpoints.second.homes) == 0 {
		t.Notef("19e.17 implicit profiles skipped: second-user calendar home is unavailable")
		return nil
	}
	home := state.endpoints.second.homes[0]
	calendar := fixtures.JoinPath(home, t.Fixtures.Path("strict-itip-calendar"))
	state.endpoints.second.track(calendar)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: strictDefaultCalendarRequestPath(calendar), Body: dav.MkcalendarBody("strict-itip-matrix", "VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"), NoRedirect: true})
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19e.17 implicit MKCALENDAR", resp)
	if resp.Status != 201 {
		if !strictEntryPointClean(diff) {
			strictEntryPointExpectUnchanged(t, "19e.17 implicit refused MKCALENDAR", diff)
			return fmt.Errorf("19e.17 implicit setup refusal changed state")
		}
		t.Notef("19e.17 implicit profiles skipped after unchanged HTTP %d MKCALENDAR refusal", resp.Status)
		return nil
	}
	components, present, err := strictSchedulingMatrixCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	sourceCollection := fixtures.JoinPath(home, t.Fixtures.Path("strict-itip-plain-collection"))
	state.endpoints.second.track(sourceCollection)
	sourceResp, _, sourceDiff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return t.Client2.Do(ctx, client.Request{Method: "MKCOL", Path: strictDefaultCalendarRequestPath(sourceCollection), NoRedirect: true})
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19e.17 implicit source MKCOL", sourceResp)
	sourceAvailable := sourceResp.Status == 201
	if !sourceAvailable {
		if !strictEntryPointClean(sourceDiff) {
			strictEntryPointExpectUnchanged(t, "19e.17 implicit refused source MKCOL", sourceDiff)
			return fmt.Errorf("19e.17 source setup refusal changed state")
		}
		t.Notef("19e.17 COPY/MOVE profiles skipped after unchanged HTTP %d source MKCOL refusal", sourceResp.Status)
	}
	ran := false
	for _, component := range strictITIPComponents {
		selected := components[component]
		if !present {
			selected = component == "VEVENT" || component == "VTODO"
		}
		if !selected {
			t.Notef("19e.17 implicit %s profiles skipped: component is not advertised", component)
			continue
		}
		for _, method := range strictITIPMethods {
			uid := fmt.Sprintf("urn:caldavtest:itip:implicit:%s:%s:%x", component, method, t.Fixtures.RNG().Uint64())
			pair, err := strictITIPStoredPairFor(component, method, uid, organizer, attendee)
			if err != nil {
				return err
			}
			operations := []string{"COPY", "MOVE"}
			if !strictITIPImplicitCoveredPUT(component, method) {
				operations = append([]string{"PUT"}, operations...)
			}
			if !sourceAvailable {
				operations = operations[:0]
				if !strictITIPImplicitCoveredPUT(component, method) {
					operations = append(operations, "PUT")
				}
			}
			for _, operation := range operations {
				for _, overwrite := range []bool{false, true} {
					ran = true
					if err := strictITIPRunImplicitProbe(ctx, t, state, calendar, sourceCollection, component, method, operation, overwrite, pair); err != nil {
						return err
					}
				}
			}
		}
	}
	if !ran {
		t.Notef("19e.17 implicit profiles skipped: no applicable component and operation combination")
	}
	return nil
}
