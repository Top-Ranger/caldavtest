package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictWorkingCheckout(ctx context.Context, t *harness.T, state *strictWorkingState, requestPath, source, autoUpdate, label string, apply bool) (string, error) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:checkout xmlns:D="DAV:"><D:fork-ok/></D:checkout>`)
	if apply {
		body = []byte(`<?xml version="1.0" encoding="utf-8"?><D:checkout xmlns:D="DAV:"><D:apply-to-version/><D:fork-ok/></D:checkout>`)
	}
	response, err := strictWorkingMethod(ctx, t, requestPath, "CHECKOUT", label, "checkout-response", body)
	if err != nil {
		return "", err
	}
	path, err := strictWorkingLocation(t, state, response, requestPath, false)
	if err != nil {
		return "", err
	}
	strictWorkingAddWorking(state, path, source, autoUpdate)
	if _, err := strictWorkingExpect(ctx, t, state); err != nil {
		return "", err
	}
	return path, nil
}

func strictWorkingModify(ctx context.Context, t *harness.T, state *strictWorkingState, path, body, color, label string) error {
	working := state.working[path]
	response, err := t.Client.Do(ctx, client.Request{Method: "PUT", Path: path, Body: []byte(body), Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", response)
	if response.Status < 200 || response.Status >= 300 {
		return &strictWorkingHTTPError{label: label + " PUT", status: response.Status}
	}
	working.body = body
	patch, err := t.Client.Do(ctx, client.Request{Method: "PROPPATCH", Path: path, Body: strictWrongStateColorProperty(color), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" color PROPPATCH", patch)
	key := strictWrongStatePropertyKey{space: testNamespace, local: "color"}
	if err := strictWrongStatePatchSuccess(patch, path, key, t.Client); err != nil {
		return err
	}
	working.color = color
	_, err = strictWorkingExpect(ctx, t, state)
	return err
}

func strictWorkingCheckin(ctx context.Context, t *harness.T, state *strictWorkingState, path, label string) (string, error) {
	working := state.working[path]
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:checkin xmlns:D="DAV:"><D:fork-ok/></D:checkin>`)
	response, err := strictWorkingMethod(ctx, t, path, "CHECKIN", label, "checkin-response", body)
	if err != nil {
		return "", err
	}
	newPath, err := strictWorkingLocation(t, state, response, path, true)
	if err != nil {
		return "", err
	}
	strictWorkingAddVersion(state, newPath, working)
	if err := strictWorkingExpectAbsent(ctx, t, path, label+" deleted working resource"); err != nil {
		return "", err
	}
	working.deleted = true
	strictWorkingResetCheckouts(state)
	if _, err := strictWorkingExpect(ctx, t, state); err != nil {
		return "", err
	}
	return newPath, nil
}

func strictWorkingDirect(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	source := state.versions[0]
	path, err := strictWorkingCheckout(ctx, t, state, source, source, "", "19c.13 direct-version CHECKOUT", false)
	if err != nil {
		return err
	}
	state.completed++
	if err := strictWorkingModify(ctx, t, state, path, "v2-direct", "red-direct", "19c.13 direct working resource"); err != nil {
		return err
	}
	if _, err := strictWorkingCheckin(ctx, t, state, path, "19c.13 direct working CHECKIN"); err != nil {
		return err
	}
	state.completed++
	return nil
}

func strictWorkingRefusalStatus(err error) int {
	var responseError *strictWorkingHTTPError
	if !errors.As(err, &responseError) {
		return 0
	}
	if responseError.status >= 400 && responseError.status < 500 || responseError.status == http.StatusNotImplemented {
		return responseError.status
	}
	return 0
}

func strictWorkingForkForbidden(ctx context.Context, t *harness.T, source, local string) (bool, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, source, "19c.13 "+local+" refusal evaluation", local)
	if err != nil {
		return false, err
	}
	value, err := strictVersionLifecycleFork(resource, local)
	if err != nil {
		return false, err
	}
	return strings.Contains(value, "forbidden"), nil
}

func strictWorkingSameSnapshot(before, after *strictWorkingSystemSnapshot) bool {
	return reflect.DeepEqual(before, after)
}

func strictWorkingCheckoutRefusal(ctx context.Context, t *harness.T, state *strictWorkingState, source string, before *strictWorkingSystemSnapshot, err error) error {
	status := strictWorkingRefusalStatus(err)
	if status == 0 {
		return err
	}
	after, captureErr := strictWorkingExpect(ctx, t, state)
	if captureErr != nil {
		return captureErr
	}
	if !strictWorkingSameSnapshot(before, after) {
		return fmt.Errorf("refused working CHECKOUT changed state: %w", err)
	}
	forbidden, forkErr := strictWorkingForkForbidden(ctx, t, source, "checkout-fork")
	if forkErr != nil {
		return forkErr
	}
	if forbidden {
		return strictWorkingReducedf("apply-to-version CHECKOUT returned HTTP %d with applicable checkout-fork=forbidden and no state change", status)
	}
	return err
}

func strictWorkingCheckinRefusal(ctx context.Context, t *harness.T, state *strictWorkingState, working *strictWorkingResource, before *strictWorkingSystemSnapshot, err error) error {
	status := strictWorkingRefusalStatus(err)
	if status == 0 {
		return err
	}
	after, captureErr := strictWorkingExpect(ctx, t, state)
	if captureErr != nil {
		return captureErr
	}
	if !strictWorkingSameSnapshot(before, after) {
		return fmt.Errorf("refused working CHECKIN changed state: %w", err)
	}
	forbidden, forkErr := strictWorkingForkForbidden(ctx, t, working.source, "checkin-fork")
	if forkErr != nil {
		return forkErr
	}
	if forbidden {
		return strictWorkingReducedf("working CHECKIN returned HTTP %d with applicable checkin-fork=forbidden and no state change", status)
	}
	return err
}

func strictWorkingApply(ctx context.Context, t *harness.T, state *strictWorkingState) (string, error) {
	source := state.targetCurrent
	beforeCurrent, err := strictWorkingExpect(ctx, t, state)
	if err != nil {
		return "", err
	}
	currentPath, err := strictWorkingCheckout(ctx, t, state, state.target, source, state.target, "19c.13 apply-to-version current CHECKOUT", true)
	if err != nil {
		return "", strictWorkingCheckoutRefusal(ctx, t, state, source, beforeCurrent, err)
	}
	beforeStale, err := strictWorkingExpect(ctx, t, state)
	if err != nil {
		return "", err
	}
	stalePath, err := strictWorkingCheckout(ctx, t, state, state.target, source, state.target, "19c.13 apply-to-version stale CHECKOUT", true)
	if err != nil {
		return "", strictWorkingCheckoutRefusal(ctx, t, state, source, beforeStale, err)
	}
	state.completed++
	if err := strictWorkingModify(ctx, t, state, currentPath, "v3-current", "green-current", "19c.13 current working resource"); err != nil {
		return "", err
	}
	if err := strictWorkingModify(ctx, t, state, stalePath, "v2-stale", "yellow-stale", "19c.13 stale working resource"); err != nil {
		return "", err
	}
	beforeCheckin, err := strictWorkingExpect(ctx, t, state)
	if err != nil {
		return "", err
	}
	if _, err := strictWorkingCheckin(ctx, t, state, currentPath, "19c.13 auto-update working CHECKIN"); err != nil {
		return "", strictWorkingCheckinRefusal(ctx, t, state, state.working[currentPath], beforeCheckin, err)
	}
	state.completed++
	return stalePath, nil
}

func strictWorkingPrecondition(response *client.Response, expected string) error {
	if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
		return fmt.Errorf("stale auto-update CHECKIN returned HTTP %d, want 403/409", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("stale auto-update error XML: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" || len(root.Children) != 1 {
		return fmt.Errorf("stale auto-update response must be one DAV:error with one direct precondition")
	}
	child := root.Children[0]
	if child.Name.Space != davNamespace || child.Name.Local != expected || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return fmt.Errorf("stale auto-update precondition = {%s}%s, want empty DAV:%s", child.Name.Space, child.Name.Local, expected)
	}
	return nil
}

func strictWorkingStale(ctx context.Context, t *harness.T, state *strictWorkingState, path string) error {
	before, err := strictWorkingExpect(ctx, t, state)
	if err != nil {
		return err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:checkin xmlns:D="DAV:"><D:fork-ok/></D:checkin>`)
	response, err := t.Client.Do(ctx, client.Request{Method: "CHECKIN", Path: path, Body: body, Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.13 stale auto-update CHECKIN", response)
	if err := strictWorkingPrecondition(response, "no-overwrite-by-auto-update"); err != nil {
		return err
	}
	after, err := strictWorkingExpect(ctx, t, state)
	if err != nil {
		return err
	}
	if !strictWorkingSameSnapshot(before, after) {
		return fmt.Errorf("stale auto-update rejection changed controlled, history, version, or working state")
	}
	state.completed++
	return nil
}

func strictWorkingRunProfiles(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	if err := strictWorkingDirect(ctx, t, state); err != nil {
		return err
	}
	stalePath, err := strictWorkingApply(ctx, t, state)
	if err != nil {
		return err
	}
	return strictWorkingStale(ctx, t, state, stalePath)
}
