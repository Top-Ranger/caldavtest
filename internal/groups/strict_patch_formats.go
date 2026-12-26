package groups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictPatchFormatsCaseID = "19b.12-advertised-patch-formats"

const strictPatchBaselineJSON = `{"name":"before","count":1,"nested":{"keep":true}}`
const strictPatchExpectedJSON = `{"name":"after","count":1,"nested":{"keep":true}}`
const strictPatchMergeDocument = `{"name":"after"}`
const strictPatchJSONDocument = `[{"op":"replace","path":"/name","value":"after"}]`

type strictPatchDiscovery struct {
	formats []patchMediaType
	seen    map[string]bool
}

func newStrictPatchDiscovery() *strictPatchDiscovery {
	return &strictPatchDiscovery{seen: map[string]bool{}}
}

func (d *strictPatchDiscovery) add(headers http.Header) error {
	formats, err := advertisedPatchMediaTypes(headers)
	if err != nil {
		return err
	}
	for _, format := range formats {
		if d.seen[format.value] {
			continue
		}
		if len(d.formats) >= 32 {
			return fmt.Errorf("more than 32 distinct Accept-Patch values")
		}
		d.seen[format.value] = true
		d.formats = append(d.formats, format)
	}
	return nil
}

func strictPatchJSONEqual(left, right []byte) bool {
	var leftValue, rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func strictPatchPinnedBody(format patchMediaType) ([]byte, bool) {
	switch format.kind {
	case "application/json-patch+json":
		return []byte(strictPatchJSONDocument), true
	case "application/merge-patch+json":
		return []byte(strictPatchMergeDocument), true
	default:
		return nil, false
	}
}

func strictPatchStrongETag(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "W/") {
		return "", false
	}
	return value, true
}

func strictPatchContentLocation(root, path, rawurl string) bool {
	rootURL, err := url.Parse(root)
	if err != nil {
		return false
	}
	base := rootURL.ResolveReference(&url.URL{Path: "/" + strings.TrimPrefix(path, "/")})
	reference, err := url.Parse(strings.TrimSpace(rawurl))
	if err != nil || strings.TrimSpace(rawurl) == "" {
		return false
	}
	resolved := base.ResolveReference(reference)
	return strings.EqualFold(resolved.Scheme, rootURL.Scheme) && strings.EqualFold(resolved.Host, rootURL.Host) && resolved.User == nil && resolved.Path == base.Path && resolved.RawQuery == base.RawQuery && resolved.Fragment == ""
}

func strictPatchSuccess(status int) bool {
	return status >= 200 && status < 300
}

func strictPatchRunResource(ctx context.Context, t *harness.T, path string, discovery *strictPatchDiscovery) (int, int, error) {
	options, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		return 0, 0, err
	}
	strictNoteStatus(t, "PATCH format OPTIONS "+path, options)
	if !strictPatchSuccess(options.Status) {
		t.Notef("reduced coverage: OPTIONS %s returned HTTP %d; discovery continues with other responses", path, options.Status)
	}
	if err := discovery.add(options.Headers); err != nil {
		t.Errorf("invalid Accept-Patch on OPTIONS %s: %v", path, err)
	}
	allowPatch := strictHeaderToken(options.Headers, "Allow", "PATCH")
	before, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return 0, 0, err
	}
	if err := discovery.add(before.Headers); err != nil {
		t.Errorf("invalid Accept-Patch on GET %s: %v", path, err)
	}
	if before.Status != 200 || !strictPatchJSONEqual(before.Body, []byte(strictPatchBaselineJSON)) {
		t.Notef("reduced coverage: %s baseline GET returned HTTP %d with body %q", path, before.Status, truncate(string(before.Body), 120))
		return 0, 0, nil
	}
	if allowPatch && len(discovery.formats) == 0 {
		t.Notef("SHOULD: PATCH-capable resource %s omitted Accept-Patch", path)
	} else if !allowPatch && len(discovery.formats) == 0 {
		t.Notef("reduced coverage: %s did not advertise PATCH or a patch document format", path)
	}
	attempted, executed := 0, 0
	for index := 0; index < len(discovery.formats); index++ {
		format := discovery.formats[index]
		body, pinned := strictPatchPinnedBody(format)
		label := path + " " + format.value
		if !pinned {
			if _, xml := xmlPatchMediaType([]patchMediaType{format}); xml {
				t.Notef("reduced coverage: %s is an implementation-specific XML patch format; RFC 5789 defines no generic DAV:patch document semantics", label)
			} else {
				t.Notef("reduced coverage: %s has no pinned patch document specification", label)
			}
			continue
		}
		reset, err := t.Fixtures.Request(ctx, "PUT", path, []byte(strictPatchBaselineJSON), map[string]string{"Content-Type": "application/json"})
		if err != nil {
			return attempted, executed, err
		}
		if err := discovery.add(reset.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on reset PUT %s: %v", path, err)
		}
		if !strictPatchSuccess(reset.Status) {
			t.Notef("reduced coverage: reset PUT %s returned HTTP %d; %s was not exercised", path, reset.Status, format.value)
			continue
		}
		before, err = t.Fixtures.GET(ctx, path)
		if err != nil {
			return attempted, executed, err
		}
		if err := discovery.add(before.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on baseline GET %s: %v", path, err)
		}
		if before.Status != 200 || !strictPatchJSONEqual(before.Body, []byte(strictPatchBaselineJSON)) {
			t.Errorf("%s reset did not restore the JSON baseline: GET returned HTTP %d with body %q", label, before.Status, truncate(string(before.Body), 120))
			continue
		}
		headers := map[string]string{"Content-Type": format.value}
		if etag, ok := strictPatchStrongETag(before.Headers.Get("ETag")); ok {
			headers["If-Match"] = etag
		} else {
			t.Notef("reduced coverage: %s has no strong current ETag; PATCH is unconditional", label)
		}
		attempted++
		resp, err := t.Fixtures.Request(ctx, "PATCH", path, body, headers)
		if err != nil {
			return attempted, executed, err
		}
		if err := discovery.add(resp.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on PATCH %s: %v", label, err)
		}
		strictNoteStatus(t, "advertised PATCH "+label, resp)
		valid := strictPatchSuccess(resp.Status)
		if !valid {
			t.Errorf("advertised pinned format %s returned HTTP %d", label, resp.Status)
		}
		after, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return attempted, executed, err
		}
		if err := discovery.add(after.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on readback GET %s: %v", label, err)
		}
		if strictPatchSuccess(resp.Status) {
			if after.Status != 200 {
				t.Errorf("%s readback GET returned HTTP %d", label, after.Status)
				valid = false
			} else if !strictPatchJSONEqual(after.Body, []byte(strictPatchExpectedJSON)) {
				t.Errorf("%s did not produce the expected JSON representation: %q", label, truncate(string(after.Body), 160))
				valid = false
			}
		}
		if strictPatchSuccess(resp.Status) && after.Status == 200 {
			responseETag := strings.TrimSpace(resp.Headers.Get("ETag"))
			currentETag := strings.TrimSpace(after.Headers.Get("ETag"))
			if responseETag != "" && currentETag == "" {
				t.Notef("reduced coverage: %s returned ETag but readback GET omitted its current validator", label)
			}
			if responseETag != "" && currentETag != "" && responseETag != currentETag {
				t.Errorf("%s returned ETag %q, current validator is %q", label, responseETag, currentETag)
				valid = false
			}
			if location := resp.Headers.Get("Content-Location"); location != "" && !strictPatchContentLocation(t.Client.Root(), path, location) {
				t.Errorf("%s returned Content-Location %q, want the same-origin target %s", label, location, path)
				valid = false
			}
		}
		if valid {
			executed++
		}
	}
	return attempted, executed, nil
}

func runStrictPatchFormats(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-12")}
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
	attempted, executed := 0, 0
	for _, name := range []string{"primary", "secondary"} {
		path := state.root + "/" + name + ".json"
		state.generated = append(state.generated, path)
		t.Fixtures.Track(path)
		initial, err := t.Fixtures.Request(ctx, "PUT", path, []byte(strictPatchBaselineJSON), map[string]string{"Content-Type": "application/json"})
		if err != nil {
			return err
		}
		switch initial.Status {
		case 200, 201, 204:
		case 400, 403, 405, 409, 413, 415:
			return fmt.Errorf("fixtures: PUT %s: status %d: %w", path, initial.Status, fixtures.ErrUnsupported)
		default:
			return fmt.Errorf("fixtures: PUT %s: status %d", path, initial.Status)
		}
		discovery := newStrictPatchDiscovery()
		if err := discovery.add(initial.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on initial PUT %s: %v", path, err)
		}
		resourceAttempted, resourceExecuted, err := strictPatchRunResource(ctx, t, path, discovery)
		attempted += resourceAttempted
		executed += resourceExecuted
		if err != nil {
			return err
		}
	}
	t.Notef("validated %d/%d advertised pinned resource/format PATCH profiles", executed, attempted)
	if attempted == 0 {
		return fmt.Errorf("no pinned advertised PATCH format could be exercised: %w", fixtures.ErrUnsupported)
	}
	return nil
}
