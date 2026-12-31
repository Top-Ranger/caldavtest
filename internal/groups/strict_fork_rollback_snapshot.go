package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictForkRollbackProbe struct {
	method       string
	path         string
	body         []byte
	headers      map[string]string
	precondition string
	property     string
	ignoreLock   bool
	mixed        bool
}

type strictForkRollbackLockInfo struct {
	token   string
	timeout string
	seconds int
}

func strictForkRollbackSnapshotCopy(snapshot map[string]strictWrongStateResource, ignoreLock bool, exclude map[string]bool) map[string]strictWrongStateResource {
	result := map[string]strictWrongStateResource{}
	for path, resource := range snapshot {
		if exclude[path] {
			continue
		}
		cloned := resource
		cloned.properties = map[strictWrongStatePropertyKey]strictWrongStateProperty{}
		for key, property := range resource.properties {
			if ignoreLock && key.space == davNamespace && key.local == "lockdiscovery" {
				continue
			}
			cloned.properties[key] = property
		}
		cloned.body = append([]byte(nil), resource.body...)
		if resource.members != nil {
			cloned.members = map[string]string{}
			for name, value := range resource.members {
				cloned.members[name] = value
			}
		}
		result[path] = cloned
	}
	return result
}

func strictForkRollbackCompare(before, after map[string]strictWrongStateResource, ignoreLock bool, exclude map[string]bool) error {
	left := strictForkRollbackSnapshotCopy(before, ignoreLock, exclude)
	right := strictForkRollbackSnapshotCopy(after, ignoreLock, exclude)
	return strictWrongStateCompare(left, right)
}

func strictForkRollbackCompareChanges(before, after map[string]strictWrongStateResource, keys map[string]map[strictWrongStatePropertyKey]bool, exclude map[string]bool) error {
	left := strictForkRollbackSnapshotCopy(before, false, exclude)
	right := strictForkRollbackSnapshotCopy(after, false, exclude)
	for path, properties := range keys {
		leftResource, leftOK := left[path]
		rightResource, rightOK := right[path]
		if !leftOK || !rightOK {
			return fmt.Errorf("transition resource %s is missing from a snapshot", path)
		}
		for property := range properties {
			delete(leftResource.properties, property)
			delete(rightResource.properties, property)
		}
		left[path] = leftResource
		right[path] = rightResource
	}
	return strictWrongStateCompare(left, right)
}

func strictForkRollbackMixedError(response *client.Response, path, expected string, cl *client.Client) error {
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict {
		return strictWrongStateTopLevelError(response, expected)
	}
	if response.Status != http.StatusMultiStatus {
		return fmt.Errorf("mixed PROPPATCH returned HTTP %d, want 207 or 403/409", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed mixed PROPPATCH multistatus: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return fmt.Errorf("mixed PROPPATCH response root is not DAV:multistatus")
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return fmt.Errorf("mixed PROPPATCH returned %d responses, want one", len(responses))
	}
	href := strictXMLText(strictXMLFirst(responses[0], davNamespace, "href"))
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
	if err != nil {
		return err
	}
	if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(path) {
		return fmt.Errorf("mixed PROPPATCH response href = %s, want %s", resolved, path)
	}
	colorKey := strictWrongStatePropertyKey{space: testNamespace, local: "color"}
	protectedKey := strictWrongStatePropertyKey{space: davNamespace, local: "checked-in"}
	seen := map[strictWrongStatePropertyKey]int{}
	for _, propstat := range strictXMLChildren(responses[0], davNamespace, "propstat") {
		status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return err
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if prop == nil {
			return fmt.Errorf("mixed PROPPATCH propstat omitted DAV:prop")
		}
		for _, property := range prop.Children {
			key := strictWrongStatePropertyKey{space: property.Name.Space, local: property.Name.Local}
			if key != colorKey && key != protectedKey {
				return fmt.Errorf("mixed PROPPATCH returned unexpected property {%s}%s", key.space, key.local)
			}
			seen[key]++
			if status >= 200 && status < 300 {
				return fmt.Errorf("atomic mixed PROPPATCH contains successful {%s}%s propstat HTTP %d", key.space, key.local, status)
			}
			if key == colorKey {
				if status != http.StatusFailedDependency {
					return fmt.Errorf("dependent color propstat status = %d, want 424", status)
				}
				continue
			}
			if status != http.StatusForbidden && status != http.StatusConflict {
				return fmt.Errorf("protected checked-in propstat status = %d, want 403/409", status)
			}
			errorNode := strictXMLFirst(propstat, davNamespace, "error")
			if errorNode == nil {
				return fmt.Errorf("protected checked-in propstat omitted DAV:error")
			}
			if err := strictWrongStateDirectPrecondition(errorNode, expected); err != nil {
				return err
			}
		}
	}
	for _, key := range []strictWrongStatePropertyKey{colorKey, protectedKey} {
		if seen[key] != 1 {
			return fmt.Errorf("mixed PROPPATCH property {%s}%s appears %d times, want exactly one", key.space, key.local, seen[key])
		}
	}
	return nil
}

func strictForkRollbackProbeRun(ctx context.Context, t *harness.T, fixture *strictVersionWrongStateFixture, probe strictForkRollbackProbe) error {
	label := strictForkRollbackLabel + " " + fixture.name + " " + probe.method
	before, err := fixture.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	response, requestErr := t.Client.Do(ctx, client.Request{Method: probe.method, Path: probe.path, Body: probe.body, Headers: probe.headers, NoRedirect: true})
	var responseErr error
	if requestErr != nil {
		responseErr = requestErr
	} else {
		strictNoteStatus(t, label, response)
		switch {
		case probe.mixed:
			responseErr = strictForkRollbackMixedError(response, probe.path, probe.precondition, t.Client)
		case probe.method == "PROPPATCH":
			responseErr = strictWrongStatePropfindError(response, probe.path, probe.property, probe.precondition, t.Client)
		default:
			responseErr = strictWrongStateTopLevelError(response, probe.precondition)
		}
	}
	after, afterErr := fixture.capture(ctx, t, false, label+" after")
	if afterErr != nil {
		return afterErr
	}
	if err := strictForkRollbackCompare(before, after, probe.ignoreLock, nil); err != nil {
		return fmt.Errorf("failed %s did not restore prior state: %w", probe.method, err)
	}
	return responseErr
}

func strictForkRollbackExpectAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("%s GET returned HTTP %d, want 404", label, response.Status)
	}
	response, err = t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPFIND", response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("%s PROPFIND returned HTTP %d, want 404", label, response.Status)
	}
	return nil
}

func strictForkRollbackLocation(t *harness.T, response *client.Response, requestPath string) (string, error) {
	location := strings.TrimSpace(response.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if location == "" || err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("Location = %q, want an absolute HTTP(S) URL", location)
	}
	base := response.URL
	if base == nil {
		base, err = strictVersionLifecycleResourceBase(t.Client, requestPath)
		if err != nil {
			return "", err
		}
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, location)
	if err != nil {
		return "", err
	}
	if !sameOrigin {
		return "", strictACEvaluationSkipf("cross-origin Location %q was not dereferenced", location)
	}
	return strictPrincipalMatchPath(resolved.EscapedPath()), nil
}

func strictForkRollbackLock(ctx context.Context, t *harness.T, fixture *strictVersionWrongStateFixture, path string, timeout int, label string) (strictForkRollbackLockInfo, error) {
	beforeOptions, err := fixture.capture(ctx, t, true, label+" OPTIONS before")
	if err != nil {
		return strictForkRollbackLockInfo{}, err
	}
	options, err := strictForkRollbackRequest(ctx, t, http.MethodOptions, path, nil, nil, label+" OPTIONS")
	if err != nil {
		return strictForkRollbackLockInfo{}, err
	}
	if options.Status != http.StatusOK {
		after, captureErr := fixture.capture(ctx, t, false, label+" refused OPTIONS readback")
		if captureErr != nil {
			return strictForkRollbackLockInfo{}, captureErr
		}
		if err := strictWrongStateCompare(beforeOptions, after); err != nil {
			return strictForkRollbackLockInfo{}, fmt.Errorf("refused OPTIONS changed state: %w", err)
		}
		if options.Status >= 400 && options.Status < 500 || options.Status == http.StatusNotImplemented {
			return strictForkRollbackLockInfo{}, strictACEvaluationSkipf("%s OPTIONS returned HTTP %d with unchanged state", label, options.Status)
		}
		return strictForkRollbackLockInfo{}, fmt.Errorf("%s OPTIONS returned HTTP %d, want 200", label, options.Status)
	}
	if !hasToken(davTokens(options.Headers), "2") {
		return strictForkRollbackLockInfo{}, strictACEvaluationSkipf("%s OPTIONS omits DAV:2", label)
	}
	before, err := fixture.capture(ctx, t, true, label+" LOCK before")
	if err != nil {
		return strictForkRollbackLockInfo{}, err
	}
	headers := map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8", "Timeout": fmt.Sprintf("Second-%d", timeout)}
	response, err := strictForkRollbackRequest(ctx, t, "LOCK", path, dav.LockBody("caldavtest", timeout), headers, label+" LOCK")
	if err != nil {
		return strictForkRollbackLockInfo{}, err
	}
	if response.Status != http.StatusOK {
		if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
			after, captureErr := fixture.capture(ctx, t, false, label+" refused LOCK readback")
			if captureErr != nil {
				return strictForkRollbackLockInfo{}, captureErr
			}
			if err := strictWrongStateCompare(before, after); err != nil {
				return strictForkRollbackLockInfo{}, fmt.Errorf("refused LOCK changed state: %w", err)
			}
			return strictForkRollbackLockInfo{}, strictACEvaluationSkipf("%s LOCK returned HTTP %d with unchanged state", label, response.Status)
		}
		return strictForkRollbackLockInfo{}, fmt.Errorf("%s LOCK returned HTTP %d, want 200", label, response.Status)
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		return strictForkRollbackLockInfo{}, fmt.Errorf("%s LOCK omitted Lock-Token", label)
	}
	fixture.state.locks = append(fixture.state.locks, strictWrongStateLock{path: path, token: token})
	actives, ok := strictClass2ResponseActives(t, label+" LOCK", response)
	if !ok || len(actives) != 1 || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "0" {
		return strictForkRollbackLockInfo{}, fmt.Errorf("%s LOCK returned an invalid activelock", label)
	}
	selected := actives[0].timeout
	if selected == "" {
		selected = strings.TrimSpace(response.Headers.Get("Timeout"))
	}
	if _, ok := strictClass2TimeoutValue(selected); !ok {
		return strictForkRollbackLockInfo{}, fmt.Errorf("%s LOCK returned invalid timeout %q", label, selected)
	}
	info := strictForkRollbackLockInfo{token: token, timeout: selected, seconds: -1}
	if strings.HasPrefix(selected, "Second-") {
		seconds, err := strconv.Atoi(strings.TrimPrefix(selected, "Second-"))
		if err != nil || seconds <= 0 {
			return strictForkRollbackLockInfo{}, fmt.Errorf("%s LOCK returned invalid timeout %q", label, selected)
		}
		info.seconds = seconds
	}
	return info, nil
}

func strictForkRollbackTimeoutDelay(info strictForkRollbackLockInfo, label string) (time.Duration, error) {
	if info.seconds <= 0 || info.seconds > 2 {
		return 0, strictACEvaluationSkipf("%s selected timeout %s exceeds the bounded timeout profile", label, info.timeout)
	}
	return time.Duration(info.seconds+1) * time.Second, nil
}

func strictForkRollbackExpectLock(ctx context.Context, t *harness.T, path, token, label string) error {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, "lockdiscovery")
	if err != nil {
		return err
	}
	for _, candidate := range strictForkRollbackLockTokens(resource) {
		if candidate == token {
			return nil
		}
	}
	return fmt.Errorf("%s lock %s is absent; lock timeout occurred despite the failed auto-checkin", label, token)
}
