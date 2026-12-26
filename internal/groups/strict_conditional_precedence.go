package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	strictPrecedenceCaseID  = "19b.9-conditional-precedence-date-matrix"
	strictPrecedenceContent = "0123456789abcdef"
)

type strictPrecedenceProbe struct {
	name      string
	method    string
	setup     string
	headers   map[string]string
	body      string
	expect    string
	statuses  []int
	afterBody string
}

func strictPrecedenceProbeList() []strictPrecedenceProbe {
	probes := []strictPrecedenceProbe{
		{name: "ims-false-newer-get", method: "GET", headers: map[string]string{"If-Modified-Since": "@lm-newer"}, expect: "ims-false", statuses: []int{304, 200}},
		{name: "ims-false-newer-head", method: "HEAD", headers: map[string]string{"If-Modified-Since": "@lm-newer"}, expect: "ims-false", statuses: []int{304, 200}},
		{name: "ims-false-equal-get", method: "GET", headers: map[string]string{"If-Modified-Since": "@lm-exact"}, expect: "ims-false", statuses: []int{304, 200}},
		{name: "ims-false-equal-head", method: "HEAD", headers: map[string]string{"If-Modified-Since": "@lm-exact"}, expect: "ims-false", statuses: []int{304, 200}},
		{name: "ims-true-older-get", method: "GET", headers: map[string]string{"If-Modified-Since": "@lm-older"}, expect: "preserve", statuses: []int{200}},
		{name: "ims-true-older-head", method: "HEAD", headers: map[string]string{"If-Modified-Since": "@lm-older"}, expect: "preserve", statuses: []int{200}},
		{name: "ims-invalid-get", method: "GET", headers: map[string]string{"If-Modified-Since": "not-an-http-date"}, expect: "preserve", statuses: []int{200}},
		{name: "ims-invalid-head", method: "HEAD", headers: map[string]string{"If-Modified-Since": "not-an-http-date"}, expect: "preserve", statuses: []int{200}},
		{name: "ims-ignored-put", method: "PUT", headers: map[string]string{"If-Modified-Since": "@lm-newer"}, body: "changed-final", expect: "changed", statuses: []int{200, 204}, afterBody: "changed-final"},
		{name: "ims-ignored-delete", method: "DELETE", headers: map[string]string{"If-Modified-Since": "@lm-newer"}, expect: "deleted", statuses: []int{200, 204}},
		{name: "ius-false-get", method: "GET", headers: map[string]string{"If-Unmodified-Since": "@lm-older"}, expect: "preserve", statuses: []int{412}},
		{name: "ius-false-head", method: "HEAD", headers: map[string]string{"If-Unmodified-Since": "@lm-older"}, expect: "preserve", statuses: []int{412}},
		{name: "ius-false-put", method: "PUT", headers: map[string]string{"If-Unmodified-Since": "@lm-older"}, body: "different-final", expect: "preserve", statuses: []int{412}},
		{name: "ius-false-delete", method: "DELETE", headers: map[string]string{"If-Unmodified-Since": "@lm-older"}, expect: "preserve", statuses: []int{412}},
		{name: "ius-true-exact-put", method: "PUT", headers: map[string]string{"If-Unmodified-Since": "@lm-exact"}, body: "changed-final", expect: "changed", statuses: []int{200, 204}, afterBody: "changed-final"},
		{name: "ius-invalid-put", method: "PUT", headers: map[string]string{"If-Unmodified-Since": "not-an-http-date"}, body: "changed-final", expect: "changed", statuses: []int{200, 204}, afterBody: "changed-final"},
		{name: "if-range-strong", method: "GET", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@strong-etag"}, expect: "range", statuses: []int{206, 200}},
		{name: "if-range-weak", method: "GET", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@weak-etag"}, expect: "preserve", statuses: []int{200}},
		{name: "if-range-stale", method: "GET", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@stale-etag"}, expect: "preserve", statuses: []int{200}},
		{name: "if-range-without-range", method: "GET", headers: map[string]string{"If-Range": "@fixed-stale"}, expect: "preserve", statuses: []int{200}},
		{name: "if-range-head", method: "HEAD", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@strong-etag"}, expect: "preserve", statuses: []int{200}},
		{name: "if-range-date-match", method: "GET", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@strong-date"}, expect: "range", statuses: []int{206, 200}},
		{name: "if-range-date-stale", method: "GET", headers: map[string]string{"Range": "bytes=2-5", "If-Range": "@stale-date"}, expect: "preserve", statuses: []int{200}},
		{name: "precedence-match-true-skips-ius", method: "PUT", headers: map[string]string{"If-Match": "*", "If-Unmodified-Since": "@lm-older"}, body: "changed-final", expect: "changed", statuses: []int{200, 204}, afterBody: "changed-final"},
		{name: "precedence-match-false-stops", method: "PUT", headers: map[string]string{"If-Match": "@stale-list", "If-Unmodified-Since": "@lm-newer"}, body: "different-final", expect: "preserve", statuses: []int{412}},
		{name: "precedence-ius-false-stops-get", method: "GET", headers: map[string]string{"If-Unmodified-Since": "@lm-older", "If-None-Match": "@stale-etag"}, expect: "preserve", statuses: []int{412}},
		{name: "precedence-ius-true-inm-false", method: "GET", headers: map[string]string{"If-Unmodified-Since": "@lm-newer", "If-None-Match": "@current-etag"}, expect: "preserve", statuses: []int{304}},
		{name: "precedence-inm-false-get", method: "GET", headers: map[string]string{"If-None-Match": "@current-etag"}, expect: "preserve", statuses: []int{304}},
		{name: "precedence-inm-false-head", method: "HEAD", headers: map[string]string{"If-None-Match": "@current-etag"}, expect: "preserve", statuses: []int{304}},
		{name: "precedence-inm-false-put", method: "PUT", headers: map[string]string{"If-None-Match": "@current-etag"}, body: "different-final", expect: "preserve", statuses: []int{412}},
		{name: "precedence-inm-true-skips-ims-if-range", method: "GET", headers: map[string]string{"If-None-Match": "@stale-etag", "If-Modified-Since": "@lm-newer", "Range": "bytes=2-5", "If-Range": "@stale-etag"}, expect: "preserve", statuses: []int{200}},
		{name: "precedence-inm-false-stops-if-range", method: "GET", headers: map[string]string{"If-None-Match": "@current-etag", "If-Modified-Since": "@lm-older", "Range": "bytes=2-5", "If-Range": "@current-etag"}, expect: "preserve", statuses: []int{304}},
		{name: "precedence-ims-false-stops-if-range", method: "GET", headers: map[string]string{"If-Modified-Since": "@lm-newer", "Range": "bytes=2-5", "If-Range": "@strong-etag"}, expect: "ims-false", statuses: []int{304, 200}},
		{name: "precedence-ims-true-if-range", method: "GET", headers: map[string]string{"If-Modified-Since": "@lm-older", "Range": "bytes=2-5", "If-Range": "@strong-etag"}, expect: "range", statuses: []int{206, 200}},
		{name: "precedence-match-exception", method: "PUT", setup: "exception", headers: map[string]string{"If-Match": "@stale-list", "If-Unmodified-Since": "@lm-older", "If-None-Match": "@current-etag"}, body: "final", expect: "exception"},
		{name: "precedence-ius-exception", method: "PUT", setup: "exception", headers: map[string]string{"If-Unmodified-Since": "@lm-older", "If-None-Match": "@current-etag"}, body: "final", expect: "exception"},
		{name: "normal-missing-get", method: "GET", setup: "missing", headers: map[string]string{"If-Match": "@fixed-stale"}, expect: "preserve", statuses: []int{404}},
		{name: "normal-unsupported-post", method: "POST", headers: map[string]string{"If-Match": "@fixed-stale"}, body: "post-should-not-write", expect: "preserve", statuses: []int{405}},
		{name: "normal-options", method: "OPTIONS", headers: map[string]string{"If-Match": "@fixed-stale"}, expect: "preserve", statuses: []int{200, 204}},
	}
	return probes
}

func strictPrecedenceSetup(ctx context.Context, t *harness.T, root string, probe strictPrecedenceProbe) (string, error) {
	path := root + "/" + probe.name + ".txt"
	if probe.setup == "missing" {
		return path, nil
	}
	body := strictPrecedenceContent
	marker := "stable"
	if probe.setup == "exception" {
		body = "final"
		marker = "intervening"
	}
	if err := putText(ctx, t, path, body); err != nil {
		return path, err
	}
	if !strictSetDeadProperty(ctx, t, path, "marker", marker) {
		return path, fmt.Errorf("set marker on %s", path)
	}
	return path, nil
}

func strictPrecedenceDateStrong(ctx context.Context, t *harness.T, path string, before strictAlreadyState) (bool, error) {
	if before.ETag != "" || before.LastModified == "" {
		return false, nil
	}
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return false, err
	}
	lastModified, lmErr := http.ParseTime(before.LastModified)
	date, dateErr := http.ParseTime(resp.Headers.Get("Date"))
	return lmErr == nil && dateErr == nil && date.Sub(lastModified) >= 60*time.Second, nil
}

func strictPrecedenceHeaders(probe strictPrecedenceProbe, before strictAlreadyState, dateStrong bool) (map[string]string, bool) {
	headers := map[string]string{}
	available := true
	for name, placeholder := range probe.headers {
		value := placeholder
		switch placeholder {
		case "@current-etag":
			available = before.ETag != ""
			value = before.ETag
		case "@strong-etag":
			available = before.ETag != "" && !strings.HasPrefix(before.ETag, "W/")
			value = before.ETag
		case "@weak-etag":
			available = before.ETag != ""
			value = strictWeakETag(before.ETag)
		case "@stale-etag":
			available = before.ETag != ""
			value = strings.TrimSpace(strings.Split(strictAlreadyStaleList(before.ETag), ",")[0])
		case "@stale-list":
			available = before.ETag != ""
			value = strictAlreadyStaleList(before.ETag)
		case "@fixed-stale":
			value = `"caldavtest-fixed-stale-19b-9"`
		case "@lm-older", "@lm-newer", "@lm-exact", "@stale-date":
			lastModified, err := http.ParseTime(before.LastModified)
			available = before.LastModified != "" && err == nil
			if placeholder == "@stale-date" {
				available = available && dateStrong
			}
			switch placeholder {
			case "@lm-older", "@stale-date":
				value = lastModified.Add(-time.Hour).UTC().Format(http.TimeFormat)
			case "@lm-newer":
				value = lastModified.Add(time.Hour).UTC().Format(http.TimeFormat)
			default:
				value = lastModified.UTC().Format(http.TimeFormat)
			}
		case "@strong-date":
			_, err := http.ParseTime(before.LastModified)
			available = dateStrong && err == nil
			value = before.LastModified
		}
		if !available {
			return nil, false
		}
		headers[name] = value
	}
	return headers, true
}

func strictPrecedenceRequireStatus(t *harness.T, label string, resp *client.Response, want ...int) bool {
	for _, status := range want {
		if resp.Status == status {
			return true
		}
	}
	t.Errorf("%s returned HTTP %d, want %v", label, resp.Status, want)
	return false
}

func strictPrecedenceCheckResponse(t *harness.T, probe strictPrecedenceProbe, resp *client.Response) {
	label := probe.name
	strictNoteStatus(t, label, resp)
	switch probe.expect {
	case "ims-false":
		if resp.Status == 304 {
			if len(resp.Body) != 0 {
				t.Errorf("%s 304 returned a %d-byte body", label, len(resp.Body))
			}
			return
		}
		if resp.Status == 200 {
			t.Notef("SHOULD: %s false If-Modified-Since returned 200 instead of 304; precedence beyond this response is inconclusive", label)
			if probe.method == "GET" && string(resp.Body) != strictPrecedenceContent {
				t.Errorf("%s body = %q, want full representation", label, resp.Body)
			}
			if probe.method == "HEAD" && len(resp.Body) != 0 {
				t.Errorf("%s HEAD returned a %d-byte body", label, len(resp.Body))
			}
			return
		}
		t.Errorf("%s returned HTTP %d, want 304 or SHOULD-level 200", label, resp.Status)
	case "range":
		if resp.Status == 206 {
			if string(resp.Body) != strictPrecedenceContent[2:6] {
				t.Errorf("%s range body = %q, want %q", label, resp.Body, strictPrecedenceContent[2:6])
			}
			if contentRange := strings.TrimSpace(resp.Headers.Get("Content-Range")); contentRange != "bytes 2-5/16" {
				t.Errorf("%s Content-Range = %q, want bytes 2-5/16", label, contentRange)
			}
			return
		}
		if resp.Status == 200 {
			t.Notef("range ignored: %s returned the full representation", label)
			if string(resp.Body) != strictPrecedenceContent {
				t.Errorf("%s full body = %q, want %q", label, resp.Body, strictPrecedenceContent)
			}
			return
		}
		t.Errorf("%s returned HTTP %d, want 206 or range-ignored 200", label, resp.Status)
	case "exception":
		is2xx := resp.Status >= 200 && resp.Status < 300
		if resp.Status != 412 && !is2xx {
			t.Errorf("%s returned HTTP %d, want 412 or already-succeeded 2xx", label, resp.Status)
		}
		if resp.Status == 412 {
			t.Notef("%s did not verify the already-succeeded exception; later-precondition precedence is inconclusive", label)
		}
		if is2xx {
			if etag := resp.Headers.Get("ETag"); etag != "" {
				t.Errorf("%s non-duplicate exception emitted ETag %q", label, etag)
			}
			if lastModified := resp.Headers.Get("Last-Modified"); lastModified != "" {
				t.Errorf("%s non-duplicate exception emitted Last-Modified %q", label, lastModified)
			}
		}
	default:
		strictPrecedenceRequireStatus(t, label, resp, probe.statuses...)
	}
	if resp.Status == 304 && len(resp.Body) != 0 {
		t.Errorf("%s 304 returned a %d-byte body", label, len(resp.Body))
	}
	if probe.expect == "preserve" && resp.Status == 200 {
		if probe.method == "GET" && string(resp.Body) != strictPrecedenceContent {
			t.Errorf("%s body = %q, want full representation", label, resp.Body)
		}
		if probe.method == "HEAD" && len(resp.Body) != 0 {
			t.Errorf("%s HEAD returned a %d-byte body", label, len(resp.Body))
		}
	}
}

func strictPrecedenceCheckState(t *harness.T, probe strictPrecedenceProbe, path string, before, after strictAlreadyState) {
	label := probe.name
	switch probe.expect {
	case "changed":
		if after.GETStatus != 200 || after.Body != probe.afterBody {
			t.Errorf("%s after GET/body = %d/%q, want 200/%q", label, after.GETStatus, after.Body, probe.afterBody)
		}
		if strictAlreadyMediaTypeChanged(after.ContentType, before.ContentType) || !reflect.DeepEqual(after.ResourceType, before.ResourceType) || !reflect.DeepEqual(after.Marker, before.Marker) || !reflect.DeepEqual(after.Members, before.Members) {
			t.Errorf("%s changed unrelated metadata, properties, or namespace", label)
		}
	case "deleted":
		if after.GETStatus != 404 || after.PropfindStatus != 404 {
			t.Errorf("%s deleted resource remains: GET %d PROPFIND %d", label, after.GETStatus, after.PropfindStatus)
		}
		wantMembers := []string{}
		for _, member := range before.Members {
			if strictHrefPath(member) != strictHrefPath("/"+path) {
				wantMembers = append(wantMembers, member)
			}
		}
		if !reflect.DeepEqual(after.Members, wantMembers) {
			t.Errorf("%s members = %v, want %v", label, after.Members, wantMembers)
		}
	default:
		if differences := strictAlreadyDiff(before, after); len(differences) != 0 {
			t.Errorf("%s changed state: %s", label, strings.Join(differences, "; "))
		}
	}
}

func strictPrecedenceRunProbe(ctx context.Context, t *harness.T, root string, probe strictPrecedenceProbe) (bool, error) {
	path, err := strictPrecedenceSetup(ctx, t, root, probe)
	if err != nil {
		return false, err
	}
	before, err := strictAlreadyCapture(ctx, t, root, path)
	if err != nil {
		return false, err
	}
	if probe.setup == "missing" {
		if before.GETStatus != 404 || before.PropfindStatus != 404 {
			return false, fmt.Errorf("missing fixture %s returned GET %d PROPFIND %d", path, before.GETStatus, before.PropfindStatus)
		}
	} else if before.GETStatus != 200 || before.PropfindStatus != 207 {
		return false, fmt.Errorf("fixture %s returned GET %d PROPFIND %d", path, before.GETStatus, before.PropfindStatus)
	}
	if probe.setup == "exception" && (before.Body != "final" || !strictAlreadySameMediaType(before.ContentType, "text/plain; charset=utf-8")) {
		t.Notef("reduced coverage: %s requested final state is not observable", probe.name)
		return false, nil
	}
	if probe.name == "normal-unsupported-post" || probe.name == "normal-options" {
		var controlBody []byte
		controlHeaders := map[string]string{}
		if probe.name == "normal-unsupported-post" {
			controlBody = []byte(probe.body)
			controlHeaders["Content-Type"] = "text/plain; charset=utf-8"
		}
		control, err := t.Fixtures.Request(ctx, probe.method, path, controlBody, controlHeaders)
		if err != nil {
			return false, err
		}
		strictNoteStatus(t, probe.name+" normal control", control)
		is2xx := control.Status >= 200 && control.Status < 300
		if control.Status == 412 || probe.name == "normal-unsupported-post" && is2xx {
			t.Notef("reduced coverage: %s normal response HTTP %d cannot isolate precondition precedence", probe.name, control.Status)
			return false, nil
		}
		afterControl, err := strictAlreadyCapture(ctx, t, root, path)
		if err != nil {
			return false, err
		}
		if differences := strictAlreadyDiff(before, afterControl); len(differences) != 0 {
			t.Errorf("%s normal control changed state: %s", probe.name, strings.Join(differences, "; "))
		}
		probe.statuses = []int{control.Status}
	}
	dateStrong := false
	if strings.HasPrefix(probe.name, "if-range-date-") {
		dateStrong, err = strictPrecedenceDateStrong(ctx, t, path, before)
		if err != nil {
			return false, err
		}
	}
	headers, available := strictPrecedenceHeaders(probe, before, dateStrong)
	if !available {
		t.Notef("reduced coverage: %s requires an applicable current validator", probe.name)
		return false, nil
	}
	var requestBody []byte
	if probe.body != "" {
		headers["Content-Type"] = "text/plain; charset=utf-8"
		requestBody = []byte(probe.body)
	}
	resp, err := t.Fixtures.Request(ctx, probe.method, path, requestBody, headers)
	if err != nil {
		return true, err
	}
	strictPrecedenceCheckResponse(t, probe, resp)
	after, err := strictAlreadyCapture(ctx, t, root, path)
	if err != nil {
		return true, err
	}
	strictPrecedenceCheckState(t, probe, path, before, after)
	return true, nil
}

func runStrictConditionalPrecedence(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-9")}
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
	executed := 0
	probes := strictPrecedenceProbeList()
	for _, probe := range probes {
		state.generated = append(state.generated, state.root+"/"+probe.name+".txt")
		ran, err := strictPrecedenceRunProbe(ctx, t, state.root, probe)
		if ran {
			executed++
		}
		if err != nil {
			return err
		}
	}
	if executed == 0 {
		return fixtures.ErrUnsupported
	}
	t.Notef("verified %d/%d conditional precedence/date probes; %d reduced-coverage profiles", executed, len(probes), len(probes)-executed)
	return nil
}
