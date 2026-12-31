package groups

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictBindFailureLoopStatus struct {
	code     int
	id       string
	propstat bool
}

type strictBindFailureLoopResponse struct {
	href     string
	path     string
	id       string
	statuses []strictBindFailureLoopStatus
}

func strictBindFailureLoopHref(t *harness.T, href string) (string, bool, bool) {
	parsed, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", true, false
	}
	if parsed.IsAbs() || parsed.Host != "" {
		root, rootErr := url.Parse(t.Client.Root())
		if rootErr != nil {
			return "", true, false
		}
		if !strictParentSameOrigin(parsed, root) {
			return "", false, true
		}
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path == "" {
		return "", true, false
	}
	return strictHrefPath(parsed.Path), true, true
}

func strictBindFailureParseLoop(t *harness.T, body []byte) ([]strictBindFailureLoopResponse, bool, bool) {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("loop response is malformed DAV:multistatus: %v", err)
		return nil, false, false
	}
	valid := true
	reduced := false
	var responses []strictBindFailureLoopResponse
	for _, node := range strictXMLChildren(root, davNamespace, "response") {
		item := strictBindFailureLoopResponse{href: strictXMLText(strictXMLFirst(node, davNamespace, "href"))}
		path, sameOrigin, validHref := strictBindFailureLoopHref(t, item.href)
		if !validHref {
			t.Errorf("loop response has invalid href %q", strictParentSafeHref(item.href))
			valid = false
			continue
		}
		if !sameOrigin {
			t.Notef("reduced coverage: loop response contained cross-origin href %q; it was not dereferenced", strictParentSafeHref(item.href))
			reduced = true
			continue
		}
		item.path = path
		for _, propstat := range strictXMLChildren(node, davNamespace, "propstat") {
			code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
			if statusErr != nil {
				t.Errorf("loop response %s has invalid propstat status", strictParentSafeHref(item.href))
				valid = false
				continue
			}
			identifier := ""
			prop := strictXMLFirst(propstat, davNamespace, "prop")
			resourceID := strictXMLFirst(prop, davNamespace, "resource-id")
			if resourceID != nil {
				identifier = strings.TrimSpace(strictXMLText(strictXMLFirst(resourceID, davNamespace, "href")))
				if identifier != "" {
					parsed, parseErr := url.Parse(identifier)
					if parseErr != nil || !parsed.IsAbs() || parsed.Scheme == "" || strings.ContainsAny(identifier, " \t\r\n") {
						t.Errorf("loop response %s has an invalid resource-id", strictParentSafeHref(item.href))
						valid = false
					}
				}
			}
			item.statuses = append(item.statuses, strictBindFailureLoopStatus{code: code, id: identifier, propstat: true})
			if code == http.StatusOK && identifier != "" {
				item.id = identifier
			}
		}
		if status := strictXMLFirst(node, davNamespace, "status"); status != nil {
			code, statusErr := dav.StatusCode(strictXMLText(status))
			if statusErr != nil {
				t.Errorf("loop response %s has invalid response status", strictParentSafeHref(item.href))
				valid = false
			} else {
				item.statuses = append(item.statuses, strictBindFailureLoopStatus{code: code})
			}
		}
		responses = append(responses, item)
	}
	return responses, valid, reduced
}

func strictBindFailureCheck208(t *harness.T, responses []strictBindFailureLoopResponse) bool {
	valid := true
	reported := map[string]bool{}
	for _, response := range responses {
		if response.id != "" {
			reported[response.id] = true
		}
		has208 := false
		for _, status := range response.statuses {
			if status.code != http.StatusAlreadyReported {
				continue
			}
			has208 = true
			if !status.propstat || status.id == "" {
				t.Errorf("loop response %s has 208 without a propstat resource-id", strictParentSafeHref(response.href))
				valid = false
			}
			if !reported[status.id] {
				t.Errorf("loop response %s has 208 for an unreported resource-id", strictParentSafeHref(response.href))
				valid = false
			}
		}
		if !has208 {
			continue
		}
		base := strings.TrimSuffix(response.path, "/") + "/"
		for _, other := range responses {
			if other.path != response.path && strings.HasPrefix(other.path, base) {
				t.Errorf("loop response included descendant %s of 208 resource %s", strictParentSafeHref(other.href), strictParentSafeHref(response.href))
				valid = false
			}
		}
	}
	return valid
}

func strictBindFailureLoopOnce(ctx context.Context, state *strictBindFailureState, fixture *strictBindFailureFixture, aware bool) (strictBindFailureResult, error) {
	t := state.base.t
	before, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return strictBindFailureFailure, err
	}
	path := fixture.cycleParent + "/" + fixture.cycleSegment
	headers := map[string]string{"Depth": "infinity", "Content-Type": "application/xml; charset=utf-8"}
	if aware {
		headers["DAV"] = "bind"
	}
	body := dav.PropfindBody(false, "<D:resourcetype/>", "<D:resource-id/>")
	loopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	response, err := t.Fixtures.RequestNoRedirect(loopCtx, "PROPFIND", path, body, headers)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(loopCtx.Err(), context.DeadlineExceeded) {
			t.Errorf("%s infinity traversal did not terminate", fixture.name)
			return strictBindFailureFailure, nil
		}
		return strictBindFailureFailure, err
	}
	after, captureErr := strictBindFailureCapture(ctx, fixture)
	if captureErr != nil {
		return strictBindFailureFailure, captureErr
	}
	if differences := strictBindFailureDiff(before, after); len(differences) != 0 {
		t.Errorf("%s loop traversal changed state: %s", fixture.name, strings.Join(differences, "; "))
		return strictBindFailureFailure, nil
	}
	label := fixture.name + " non-bind-aware loop"
	if aware {
		label = fixture.name + " bind-aware loop"
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusLoopDetected {
		state.conclusive++
		return strictBindFailureSuccess, nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 508 or 207 with loop reporting", label, response.Status)
		return strictBindFailureFailure, nil
	}
	responses, valid, reduced := strictBindFailureParseLoop(t, response.Body)
	has208 := false
	has508 := false
	for _, item := range responses {
		for _, status := range item.statuses {
			has208 = has208 || status.code == http.StatusAlreadyReported
			has508 = has508 || status.code == http.StatusLoopDetected
		}
	}
	if has208 && !strictBindFailureCheck208(t, responses) {
		valid = false
	}
	if has208 && !aware {
		t.Notef("SHOULD NOT: %s used 208 without DAV: bind", label)
	}
	if !valid {
		return strictBindFailureFailure, nil
	}
	if reduced {
		state.reduced++
		return strictBindFailureReduced, nil
	}
	if has508 {
		state.conclusive++
		return strictBindFailureSuccess, nil
	}
	if has208 {
		if !aware {
			state.reduced++
			return strictBindFailureReduced, nil
		}
		state.conclusive++
		return strictBindFailureSuccess, nil
	}
	t.Errorf("%s returned 207 without 208 or 508 loop reporting", label)
	return strictBindFailureFailure, nil
}

func strictBindFailureLoopProbes(ctx context.Context, state *strictBindFailureState, fixture *strictBindFailureFixture) (strictBindFailureResult, error) {
	result := strictBindFailureReduced
	for _, aware := range []bool{true, false} {
		current, err := strictBindFailureLoopOnce(ctx, state, fixture, aware)
		if err != nil {
			return strictBindFailureFailure, err
		}
		if current == strictBindFailureFailure {
			return current, nil
		}
		if current == strictBindFailureSuccess {
			result = strictBindFailureSuccess
		}
	}
	return result, nil
}
