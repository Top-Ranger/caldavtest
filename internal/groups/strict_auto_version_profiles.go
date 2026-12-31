package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictAutoVersionLockMode int

const (
	strictAutoVersionUnlocked strictAutoVersionLockMode = iota
	strictAutoVersionLockedUnlock
	strictAutoVersionLockedTimeout
	strictAutoVersionRefusal
	strictAutoVersionBadToken
)

type strictAutoVersionCoreProfile struct {
	name     string
	value    string
	method   string
	lockMode strictAutoVersionLockMode
}

type strictAutoVersionLockInfo struct {
	token   string
	timeout string
	seconds int
}

var strictAutoVersionCoreProfiles = []strictAutoVersionCoreProfile{
	{name: "checkout-checkin-put", value: "checkout-checkin", method: http.MethodPut, lockMode: strictAutoVersionUnlocked},
	{name: "checkout-checkin-proppatch", value: "checkout-checkin", method: "PROPPATCH", lockMode: strictAutoVersionUnlocked},
	{name: "checkout-checkin-locked-put-unlock", value: "checkout-checkin", method: http.MethodPut, lockMode: strictAutoVersionLockedUnlock},
	{name: "checkout-unlocked-checkin-put", value: "checkout-unlocked-checkin", method: http.MethodPut, lockMode: strictAutoVersionUnlocked},
	{name: "checkout-unlocked-checkin-proppatch", value: "checkout-unlocked-checkin", method: "PROPPATCH", lockMode: strictAutoVersionUnlocked},
	{name: "checkout-unlocked-checkin-locked-put-unlock", value: "checkout-unlocked-checkin", method: http.MethodPut, lockMode: strictAutoVersionLockedUnlock},
	{name: "checkout-unlocked-checkin-locked-proppatch-timeout", value: "checkout-unlocked-checkin", method: "PROPPATCH", lockMode: strictAutoVersionLockedTimeout},
	{name: "checkout-put", value: "checkout", method: http.MethodPut, lockMode: strictAutoVersionUnlocked},
	{name: "checkout-proppatch", value: "checkout", method: "PROPPATCH", lockMode: strictAutoVersionUnlocked},
	{name: "checkout-locked-put-unlock", value: "checkout", method: http.MethodPut, lockMode: strictAutoVersionLockedUnlock},
	{name: "locked-checkout-unlocked-put", value: "locked-checkout", method: http.MethodPut, lockMode: strictAutoVersionRefusal},
	{name: "locked-checkout-unlocked-proppatch", value: "locked-checkout", method: "PROPPATCH", lockMode: strictAutoVersionRefusal},
	{name: "locked-checkout-locked-put-unlock", value: "locked-checkout", method: http.MethodPut, lockMode: strictAutoVersionLockedUnlock},
	{name: "locked-checkout-locked-proppatch-timeout", value: "locked-checkout", method: "PROPPATCH", lockMode: strictAutoVersionLockedTimeout},
	{name: "locked-checkout-bad-token", value: "locked-checkout", method: http.MethodPut, lockMode: strictAutoVersionBadToken},
}

func strictAutoVersionDiscoverCurrent(ctx context.Context, t *harness.T, vc *strictAutoVersionVC, label string) (string, bool, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, vc.target, label, "checked-in", "checked-out")
	if err != nil {
		return "", false, err
	}
	_, checkedIn, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-in", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return "", false, err
	}
	_, checkedOut, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-out", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return "", false, err
	}
	if checkedIn == http.StatusOK && checkedOut == http.StatusOK || checkedIn == http.StatusNotFound && checkedOut == http.StatusNotFound {
		return "", false, fmt.Errorf("%s checked-in/checked-out statuses = %d/%d", label, checkedIn, checkedOut)
	}
	if checkedOut == http.StatusOK {
		current, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
		return current, true, err
	}
	current, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	return current, false, err
}

func strictAutoVersionValidateNewPath(state *strictAutoVersionState, vc *strictAutoVersionVC, path string, requireUnused bool) error {
	if path == "" || path == vc.old || path == vc.target || path == vc.history {
		return fmt.Errorf("new version URL %q reuses a lifecycle URL", path)
	}
	if !strictVersionLifecyclePrefixMatch(path, vc.prefixes) {
		return strictACEvaluationSkipf("new version URL %s is outside the preflighted same-origin collections", path)
	}
	if requireUnused && (state.versions[path] || state.known[path]) {
		return fmt.Errorf("new version URL %s was already used", path)
	}
	return nil
}

func strictAutoVersionExpectCheckedInNew(ctx context.Context, t *harness.T, fixture *strictAutoVersionFixture, vc *strictAutoVersionVC, body, color, auto string, locks []string, bindings map[string]string, members []string, requireUnused bool, label string) (string, error) {
	current, checkedOut, err := strictAutoVersionDiscoverCurrent(ctx, t, vc, label+" current")
	if err != nil {
		return "", err
	}
	if checkedOut {
		return "", fmt.Errorf("%s resource remains checked out at %s", label, current)
	}
	if err := strictAutoVersionValidateNewPath(fixture.state, vc, current, requireUnused); err != nil {
		return "", err
	}
	err = strictAutoVersionExpectLinear(ctx, t, fixture.state, vc, strictAutoVersionExpectOptions{
		newPath: current, body: body, color: color, autoVersion: auto,
		mode: strictAutoVersionNewCheckedIn, lockTokens: locks, bindings: bindings, members: members,
	}, label)
	return current, err
}

func strictAutoVersionPut(ctx context.Context, t *harness.T, path, body, token, label string) error {
	headers := map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	if token != "" {
		headers["If"] = "<" + path + "> (<" + token + ">)"
	}
	response, err := strictAutoVersionRequest(ctx, t, http.MethodPut, path, []byte(body), headers, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/201/204", label, response.Status)
	}
	return nil
}

func strictAutoVersionProppatch(ctx context.Context, t *harness.T, path, color, token, label string) error {
	headers := map[string]string{"Content-Type": "application/xml; charset=utf-8"}
	if token != "" {
		headers["If"] = "<" + path + "> (<" + token + ">)"
	}
	response, err := strictAutoVersionRequest(ctx, t, "PROPPATCH", path, strictWrongStateColorProperty(color), headers, label)
	if err != nil {
		return err
	}
	return strictWrongStatePatchSuccess(response, path, strictWrongStatePropertyKey{space: testNamespace, local: "color"}, t.Client)
}

func strictAutoVersionLock(ctx context.Context, t *harness.T, fixture *strictAutoVersionFixture, vc *strictAutoVersionVC, timeout int, label string) (strictAutoVersionLockInfo, error) {
	options, err := strictAutoVersionRequest(ctx, t, http.MethodOptions, vc.target, nil, nil, label+" OPTIONS")
	if err != nil {
		return strictAutoVersionLockInfo{}, err
	}
	if options.Status != http.StatusOK {
		return strictAutoVersionLockInfo{}, fmt.Errorf("%s OPTIONS returned HTTP %d, want 200", label, options.Status)
	}
	if !hasToken(davTokens(options.Headers), "2") {
		return strictAutoVersionLockInfo{}, strictACEvaluationSkipf("%s OPTIONS omits DAV:2", label)
	}
	headers := map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8", "Timeout": fmt.Sprintf("Second-%d", timeout)}
	response, err := strictAutoVersionRequest(ctx, t, "LOCK", vc.target, dav.LockBody("caldavtest", timeout), headers, label+" LOCK")
	if err != nil {
		return strictAutoVersionLockInfo{}, err
	}
	if response.Status != http.StatusOK {
		if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
			return strictAutoVersionLockInfo{}, strictACEvaluationSkipf("%s LOCK returned HTTP %d", label, response.Status)
		}
		return strictAutoVersionLockInfo{}, fmt.Errorf("%s LOCK returned HTTP %d, want 200", label, response.Status)
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		return strictAutoVersionLockInfo{}, fmt.Errorf("%s LOCK omitted Lock-Token", label)
	}
	fixture.state.trackLock(vc.target, token)
	actives, ok := strictClass2ResponseActives(t, label+" LOCK", response)
	if !ok || len(actives) != 1 || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "0" {
		return strictAutoVersionLockInfo{}, fmt.Errorf("%s LOCK returned an invalid activelock", label)
	}
	selected := actives[0].timeout
	if selected == "" {
		selected = strings.TrimSpace(response.Headers.Get("Timeout"))
	}
	if _, ok := strictClass2TimeoutValue(selected); !ok {
		return strictAutoVersionLockInfo{}, fmt.Errorf("%s LOCK returned invalid timeout %q", label, selected)
	}
	info := strictAutoVersionLockInfo{token: token, timeout: selected, seconds: -1}
	if strings.HasPrefix(selected, "Second-") {
		seconds, err := strconv.Atoi(strings.TrimPrefix(selected, "Second-"))
		if err != nil || seconds <= 0 {
			return strictAutoVersionLockInfo{}, fmt.Errorf("%s LOCK returned invalid timeout %q", label, selected)
		}
		info.seconds = seconds
	}
	return info, nil
}

func strictAutoVersionTimeoutDelay(info strictAutoVersionLockInfo, label string) (time.Duration, error) {
	if info.seconds <= 0 || info.seconds > 2 {
		return 0, strictACEvaluationSkipf("%s selected timeout %s exceeds the bounded timeout profile", label, info.timeout)
	}
	return time.Duration(info.seconds+1) * time.Second, nil
}

func strictAutoVersionUnlock(ctx context.Context, t *harness.T, path, token, label string) error {
	response, err := strictAutoVersionRequest(ctx, t, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"}, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/204", label, response.Status)
	}
	return nil
}

func strictAutoVersionModify(ctx context.Context, t *harness.T, profile strictAutoVersionCoreProfile, path, token string) (string, string, error) {
	body := "v1"
	color := "blue"
	label := "19c.14 " + profile.name + " " + profile.method
	if profile.method == http.MethodPut {
		body = "v2-" + profile.name
		if err := strictAutoVersionPut(ctx, t, path, body, token, label); err != nil {
			return "", "", err
		}
	} else {
		color = "red-" + profile.name
		if err := strictAutoVersionProppatch(ctx, t, path, color, token, label); err != nil {
			return "", "", err
		}
	}
	return body, color, nil
}

func strictAutoVersionExpectRefusal(ctx context.Context, t *harness.T, fixture *strictAutoVersionFixture, vc *strictAutoVersionVC, before *strictAutoVersionSnapshot, response *client.Response, profile strictAutoVersionCoreProfile) error {
	var responseErr error
	if profile.method == http.MethodPut {
		responseErr = strictWrongStateTopLevelError(response, "cannot-modify-version-controlled-content")
	} else {
		responseErr = strictWrongStatePropfindError(response, vc.target, "color", "cannot-modify-version-controlled-property", t.Client)
	}
	after, err := strictAutoVersionCapture(ctx, t, fixture.state, vc.target, vc.history, vc.collection, "19c.14 "+profile.name+" refusal readback")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("19c.14 %s refusal changed resource, history, version, lock, or membership state", profile.name)
	}
	return responseErr
}

func strictAutoVersionRunCore(ctx context.Context, t *harness.T, state *strictAutoVersionState, profile strictAutoVersionCoreProfile) error {
	fixture, vc, err := strictAutoVersionNewFileVC(ctx, t, state, profile.name, profile.value)
	if err != nil {
		return err
	}
	token := ""
	delay := time.Duration(0)
	if profile.lockMode == strictAutoVersionLockedUnlock || profile.lockMode == strictAutoVersionLockedTimeout || profile.lockMode == strictAutoVersionBadToken {
		timeout := 300
		if profile.lockMode == strictAutoVersionLockedTimeout {
			timeout = 2
		}
		info, err := strictAutoVersionLock(ctx, t, fixture, vc, timeout, "19c.14 "+profile.name)
		if err != nil {
			return err
		}
		token = info.token
		if profile.lockMode == strictAutoVersionLockedTimeout {
			delay, err = strictAutoVersionTimeoutDelay(info, "19c.14 "+profile.name)
			if err != nil {
				return err
			}
		}
	}
	requestToken := token
	if profile.lockMode == strictAutoVersionBadToken {
		requestToken = "urn:uuid:strict-auto-version-wrong"
	}
	var before *strictAutoVersionSnapshot
	if profile.lockMode == strictAutoVersionRefusal || profile.lockMode == strictAutoVersionBadToken {
		before, err = strictAutoVersionCapture(ctx, t, state, vc.target, vc.history, false, "19c.14 "+profile.name+" before")
		if err != nil {
			return err
		}
	}
	if profile.lockMode == strictAutoVersionRefusal || profile.lockMode == strictAutoVersionBadToken {
		headers := map[string]string{"Content-Type": "text/plain; charset=utf-8"}
		body := []byte("must-not-write")
		if profile.method == "PROPPATCH" {
			headers["Content-Type"] = "application/xml; charset=utf-8"
			body = strictWrongStateColorProperty("must-not-write")
		}
		if requestToken != "" {
			headers["If"] = "<" + vc.target + "> (<" + requestToken + ">)"
		}
		response, err := strictAutoVersionRequest(ctx, t, profile.method, vc.target, body, headers, "19c.14 "+profile.name+" refusal")
		if err != nil {
			return err
		}
		return strictAutoVersionExpectRefusal(ctx, t, fixture, vc, before, response, profile)
	}
	body, color, err := strictAutoVersionModify(ctx, t, profile, vc.target, token)
	if err != nil {
		return err
	}
	if profile.lockMode == strictAutoVersionUnlocked && profile.value == "checkout" || profile.lockMode == strictAutoVersionLockedUnlock && profile.value != "checkout-checkin" || profile.lockMode == strictAutoVersionLockedTimeout {
		var locks []string
		if token != "" {
			locks = append(locks, token)
		}
		if err := strictAutoVersionExpectLinear(ctx, t, state, vc, strictAutoVersionExpectOptions{
			newPath: vc.old, body: body, color: color, autoVersion: profile.value,
			mode: strictAutoVersionExistingCheckedOut, lockTokens: locks,
		}, "19c.14 "+profile.name+" checked-out"); err != nil {
			return err
		}
	} else {
		locks := []string{}
		if token != "" {
			locks = append(locks, token)
		}
		if _, err := strictAutoVersionExpectCheckedInNew(ctx, t, fixture, vc, body, color, profile.value, locks, nil, nil, true, "19c.14 "+profile.name+" automatic checkin"); err != nil {
			return err
		}
	}
	if profile.lockMode == strictAutoVersionLockedUnlock {
		if err := strictAutoVersionUnlock(ctx, t, vc.target, token, "19c.14 "+profile.name+" UNLOCK"); err != nil {
			return err
		}
		if profile.value == "checkout-checkin" {
			current, _, err := strictAutoVersionDiscoverCurrent(ctx, t, vc, "19c.14 "+profile.name+" post-UNLOCK current")
			if err != nil {
				return err
			}
			return strictAutoVersionExpectLinear(ctx, t, state, vc, strictAutoVersionExpectOptions{
				newPath: current, body: body, color: color, autoVersion: profile.value,
				mode: strictAutoVersionNewCheckedIn,
			}, "19c.14 "+profile.name+" post-UNLOCK")
		}
		_, err = strictAutoVersionExpectCheckedInNew(ctx, t, fixture, vc, body, color, profile.value, nil, nil, nil, true, "19c.14 "+profile.name+" UNLOCK auto-checkin")
		return err
	}
	if profile.lockMode == strictAutoVersionLockedTimeout {
		time.Sleep(delay)
		_, err = strictAutoVersionExpectCheckedInNew(ctx, t, fixture, vc, body, color, profile.value, nil, nil, nil, true, "19c.14 "+profile.name+" timeout auto-checkin")
		return err
	}
	return nil
}

var strictAutoVersionProfiles = func() []strictAutoVersionProfile {
	profiles := make([]strictAutoVersionProfile, 0, len(strictAutoVersionCoreProfiles))
	for _, core := range strictAutoVersionCoreProfiles {
		profile := core
		profiles = append(profiles, strictAutoVersionProfile{name: profile.name, run: func(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
			return strictAutoVersionRunCore(ctx, t, state, profile)
		}})
	}
	return profiles
}()
