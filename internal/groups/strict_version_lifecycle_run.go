package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictVersionLifecyclePut(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, body string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", strings.TrimPrefix(state.target, "/"), []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.7 checked-out PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return strictVersionLifecycleFail(t, "19c.7 checked-out PUT", fmt.Errorf("returned HTTP %d, want 200/201/204", response.Status))
	}
	return nil
}

func strictVersionLifecycleLocation(t *harness.T, state *strictVersionLifecycleState, response *client.Response) (string, error) {
	location := strings.TrimSpace(response.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if location == "" || err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return "", strictVersionLifecycleFail(t, "19c.7 CHECKIN Location", fmt.Errorf("Location = %q, want an absolute HTTP(S) URL", location))
	}
	base, err := strictVersionLifecycleOptionsBase(t, response, state.target)
	if err != nil {
		return "", err
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, location)
	if err != nil {
		return "", strictVersionLifecycleFail(t, "19c.7 CHECKIN Location", err)
	}
	if !sameOrigin {
		return "", strictACEvaluationSkipf("cross-origin CHECKIN Location %q was not dereferenced", location)
	}
	path := strictPrincipalMatchPath(resolved.EscapedPath())
	state.newPath = path
	if path == state.oldPath || path == state.target || path == state.historyPath {
		return "", strictVersionLifecycleFail(t, "19c.7 CHECKIN Location", fmt.Errorf("new version URL %s reused an existing lifecycle URL", path))
	}
	return path, nil
}

func strictVersionLifecycleProtocolError(t *harness.T, err error) error {
	var transport *url.Error
	if strictACEvaluationIsSkip(err) || errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictVersionLifecycleFail(t, "19c.7 lifecycle", err)
}

func strictVersionLifecycleRunLifecycle(ctx context.Context, t *harness.T, state *strictVersionLifecycleState) error {
	state.vcCreated = true
	if _, err := strictVersionLifecycleMethod(ctx, t, state, "VERSION-CONTROL", "19c.7 initial VERSION-CONTROL", "version-control-response", http.StatusOK, http.StatusCreated); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.7 initial checked-in resource", "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	state.oldPath, err = strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return err
	}
	state.historyPath, err = strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return err
	}
	if !strictVersionLifecyclePrefixMatch(state.historyPath, state.prefixes) {
		return strictACEvaluationSkipf("version history %s is outside the preflighted same-origin collections", state.historyPath)
	}
	if state.oldPath == state.target || state.oldPath == state.historyPath {
		return strictVersionLifecycleFail(t, "19c.7 initial VERSION-CONTROL", fmt.Errorf("initial version URL reused a lifecycle URL"))
	}
	if _, _, err := strictVersionLifecycleCheckVC(ctx, t, state, "19c.7 initial checked-in", state.oldPath, "", state.historyPath, "v1", "blue"); err != nil {
		return err
	}
	oldName, err := strictVersionLifecycleCheckVersion(ctx, t, state.oldPath, "19c.7 initial root version", state.historyPath, nil, nil, nil, "", "v1", "blue", state.baselineType, "", "")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleCheckHistory(ctx, t, state.historyPath, "19c.7 initial history", []string{state.oldPath}, state.oldPath); err != nil {
		return err
	}
	if _, err := strictVersionLifecycleMethod(ctx, t, state, "VERSION-CONTROL", "19c.7 idempotent VERSION-CONTROL", "version-control-response", http.StatusOK, http.StatusCreated); err != nil {
		return err
	}
	if _, _, err := strictVersionLifecycleCheckVC(ctx, t, state, "19c.7 idempotent checked-in", state.oldPath, "", state.historyPath, "v1", "blue"); err != nil {
		return err
	}
	if _, err := strictVersionLifecycleCheckVersion(ctx, t, state.oldPath, "19c.7 idempotent root version", state.historyPath, nil, nil, nil, oldName, "v1", "blue", state.baselineType, "", ""); err != nil {
		return err
	}
	if err := strictVersionLifecycleCheckHistory(ctx, t, state.historyPath, "19c.7 idempotent history", []string{state.oldPath}, state.oldPath); err != nil {
		return err
	}
	if _, err := strictVersionLifecycleMethod(ctx, t, state, "CHECKOUT", "19c.7 CHECKOUT", "checkout-response", http.StatusOK, http.StatusNoContent); err != nil {
		return err
	}
	checkoutFork, checkinFork, err := strictVersionLifecycleCheckVC(ctx, t, state, "19c.7 checked-out", "", state.oldPath, state.historyPath, "v1", "blue")
	if err != nil {
		return err
	}
	if _, err := strictVersionLifecycleCheckVersion(ctx, t, state.oldPath, "19c.7 checked-out root version", state.historyPath, nil, nil, []string{state.target}, oldName, "v1", "blue", state.baselineType, "", ""); err != nil {
		return err
	}
	if err := strictVersionLifecycleCheckHistory(ctx, t, state.historyPath, "19c.7 checked-out history", []string{state.oldPath}, state.oldPath); err != nil {
		return err
	}
	if err := strictVersionLifecyclePut(ctx, t, state, "v2"); err != nil {
		return err
	}
	if !strictSetDeadProperty(ctx, t, state.target, "color", "red") {
		return fmt.Errorf("19c.7 checked-out dead-property update failed")
	}
	laterCheckoutFork, laterCheckinFork, err := strictVersionLifecycleCheckVC(ctx, t, state, "19c.7 modified checked-out", "", state.oldPath, state.historyPath, "v2", "red")
	if err != nil {
		return err
	}
	if laterCheckoutFork != checkoutFork || laterCheckinFork != checkinFork {
		return strictVersionLifecycleFail(t, "19c.7 modified checked-out", fmt.Errorf("fork properties changed without a client update"))
	}
	versionType := state.currentType
	checkin, err := strictVersionLifecycleMethod(ctx, t, state, "CHECKIN", "19c.7 CHECKIN", "checkin-response", http.StatusOK, http.StatusCreated)
	if err != nil {
		return err
	}
	newPath, err := strictVersionLifecycleLocation(t, state, checkin)
	if err != nil {
		return err
	}
	if _, _, err := strictVersionLifecycleCheckVC(ctx, t, state, "19c.7 checked-in new version", newPath, "", state.historyPath, "v2", "red"); err != nil {
		return err
	}
	newName, err := strictVersionLifecycleCheckVersion(ctx, t, newPath, "19c.7 new version", state.historyPath, []string{state.oldPath}, nil, nil, "", "v2", "red", versionType, checkoutFork, checkinFork)
	if err != nil {
		return err
	}
	if newName == oldName {
		return strictVersionLifecycleFail(t, "19c.7 new version", fmt.Errorf("version-name %q was reused", newName))
	}
	if _, err := strictVersionLifecycleCheckVersion(ctx, t, state.oldPath, "19c.7 old version after CHECKIN", state.historyPath, nil, []string{newPath}, nil, oldName, "v1", "blue", state.baselineType, "", ""); err != nil {
		return err
	}
	if err := strictVersionLifecycleCheckHistory(ctx, t, state.historyPath, "19c.7 final history", []string{state.oldPath, newPath}, state.oldPath); err != nil {
		return err
	}
	return nil
}
