package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictPatchAtomicCaseID = "19b.13-atomic-patch-matrix"
const strictPatchAtomicObserverHeader = "X-Caldavtest-Atomic-Observer"
const strictPatchAtomicObserverCount = 4

const strictPatchAtomicExpectedJSON = `{"name":"after","nested":{"keep":true,"added":true}}`
const strictPatchAtomicJSONControl = `[{"op":"replace","path":"/name","value":"after"},{"op":"remove","path":"/count"},{"op":"add","path":"/nested/added","value":true}]`
const strictPatchAtomicJSONFailure = `[{"op":"replace","path":"/name","value":"after"},{"op":"remove","path":"/count"},{"op":"test","path":"/name","value":"wrong"}]`
const strictPatchAtomicMergeControl = `{"name":"after","count":null,"nested":{"added":true}}`
const strictPatchAtomicMergeFailure = `{"name":"after","count":null,"nested":{"added":true},}`

type strictPatchAtomicObservation struct {
	status  int
	headers http.Header
	body    []byte
	err     error
}

type strictPatchAtomicResult struct {
	resp         *client.Response
	final        *client.Response
	observations []strictPatchAtomicObservation
	err          error
}

func strictPatchAtomicDocuments(format patchMediaType) ([]byte, []byte, bool) {
	switch format.kind {
	case "application/json-patch+json":
		return []byte(strictPatchAtomicJSONControl), []byte(strictPatchAtomicJSONFailure), true
	case "application/merge-patch+json":
		return []byte(strictPatchAtomicMergeControl), []byte(strictPatchAtomicMergeFailure), true
	default:
		return nil, nil, false
	}
}

func strictPatchAtomicRunProbe(ctx context.Context, t *harness.T, path string, format patchMediaType, body []byte, etag string) strictPatchAtomicResult {
	result := strictPatchAtomicResult{}
	headers := map[string]string{"Content-Type": format.value}
	if etag != "" {
		headers["If-Match"] = etag
	}
	type patchResponse struct {
		resp *client.Response
		err  error
	}
	patchDone := make(chan patchResponse, 1)
	go func() {
		resp, err := t.Fixtures.Request(ctx, "PATCH", path, body, headers)
		patchDone <- patchResponse{resp: resp, err: err}
	}()
	for index := 0; index < strictPatchAtomicObserverCount; index++ {
		observed, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{strictPatchAtomicObserverHeader: "19b.13", "Cache-Control": "no-cache"})
		observation := strictPatchAtomicObservation{err: err}
		if observed != nil {
			observation.status = observed.Status
			observation.headers = observed.Headers
			observation.body = observed.Body
		}
		result.observations = append(result.observations, observation)
	}
	select {
	case patch := <-patchDone:
		result.resp = patch.resp
		result.err = patch.err
	case <-ctx.Done():
		result.err = ctx.Err()
		return result
	}
	if result.err != nil {
		return result
	}
	result.final, result.err = t.Fixtures.GET(ctx, path)
	return result
}

func strictPatchAtomicAddDiscovery(t *harness.T, discovery *strictPatchDiscovery, result strictPatchAtomicResult) {
	if result.resp != nil {
		if err := discovery.add(result.resp.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on atomic PATCH response: %v", err)
		}
	}
	for _, observation := range result.observations {
		if observation.headers != nil {
			if err := discovery.add(observation.headers); err != nil {
				t.Errorf("invalid Accept-Patch on atomic observer response: %v", err)
			}
		}
	}
	if result.final != nil {
		if err := discovery.add(result.final.Headers); err != nil {
			t.Errorf("invalid Accept-Patch on atomic final GET: %v", err)
		}
	}
}

func strictPatchAtomicCheckObservers(t *harness.T, label string, observations []strictPatchAtomicObservation, control bool) (bool, int, int) {
	valid := true
	baselineCount, expectedCount := 0, 0
	for _, observation := range observations {
		if observation.err != nil {
			t.Errorf("%s observer GET failed: %v", label, observation.err)
			valid = false
			continue
		}
		if observation.status != 200 {
			t.Notef("reduced coverage: %s observer GET returned HTTP %d", label, observation.status)
			continue
		}
		if strictPatchJSONEqual(observation.body, []byte(strictPatchBaselineJSON)) {
			baselineCount++
			continue
		}
		if control && strictPatchJSONEqual(observation.body, []byte(strictPatchAtomicExpectedJSON)) {
			expectedCount++
			continue
		}
		t.Errorf("%s exposed a partial or unexpected representation during PATCH: %q", label, truncate(string(observation.body), 160))
		valid = false
	}
	t.Notef("%s observer states baseline=%d expected=%d", label, baselineCount, expectedCount)
	return valid, baselineCount, expectedCount
}

func strictPatchAtomicRunResource(ctx context.Context, t *harness.T, path string, discovery *strictPatchDiscovery) (int, int, error) {
	options, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		return 0, 0, err
	}
	strictNoteStatus(t, "atomic PATCH OPTIONS "+path, options)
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
		controlBody, failureBody, pinned := strictPatchAtomicDocuments(format)
		label := path + " " + format.value
		if !pinned {
			if _, xml := xmlPatchMediaType([]patchMediaType{format}); xml {
				t.Notef("reduced coverage: %s is implementation-specific; no atomic propstat shape or multi-resource semantics are inferred", label)
			} else {
				t.Notef("reduced coverage: %s has no pinned patch document specification", label)
			}
			continue
		}
		for _, control := range []bool{true, false} {
			body := failureBody
			probeLabel := "failure " + label
			if control {
				body = controlBody
				probeLabel = "control " + label
			}
			reset, err := t.Fixtures.Request(ctx, "PUT", path, []byte(strictPatchBaselineJSON), map[string]string{"Content-Type": "application/json"})
			if err != nil {
				return attempted, executed, err
			}
			if err := discovery.add(reset.Headers); err != nil {
				t.Errorf("invalid Accept-Patch on atomic reset PUT %s: %v", path, err)
			}
			if !strictPatchSuccess(reset.Status) {
				t.Notef("reduced coverage: reset PUT %s returned HTTP %d; %s was not exercised", path, reset.Status, probeLabel)
				continue
			}
			before, err = t.Fixtures.GET(ctx, path)
			if err != nil {
				return attempted, executed, err
			}
			if err := discovery.add(before.Headers); err != nil {
				t.Errorf("invalid Accept-Patch on atomic baseline GET %s: %v", path, err)
			}
			if before.Status != 200 || !strictPatchJSONEqual(before.Body, []byte(strictPatchBaselineJSON)) {
				t.Errorf("%s reset did not restore the JSON baseline", probeLabel)
				continue
			}
			etag := ""
			if current, ok := strictPatchStrongETag(before.Headers.Get("ETag")); ok {
				etag = current
			} else {
				t.Notef("reduced coverage: %s has no strong current ETag; PATCH is unconditional", probeLabel)
			}
			attempted++
			result := strictPatchAtomicRunProbe(ctx, t, path, format, body, etag)
			strictPatchAtomicAddDiscovery(t, discovery, result)
			if result.err != nil {
				return attempted, executed, result.err
			}
			strictNoteStatus(t, "atomic "+probeLabel, result.resp)
			observersValid, _, expectedCount := strictPatchAtomicCheckObservers(t, probeLabel, result.observations, control)
			valid := observersValid
			if control {
				if !strictPatchSuccess(result.resp.Status) {
					t.Errorf("valid multi-change control %s returned HTTP %d", probeLabel, result.resp.Status)
					valid = false
				} else if result.final.Status != 200 || !strictPatchJSONEqual(result.final.Body, []byte(strictPatchAtomicExpectedJSON)) {
					t.Errorf("valid multi-change control %s did not produce the complete expected representation", probeLabel)
					valid = false
				}
				if expectedCount == 0 {
					t.Notef("reduced coverage: %s observers saw only baseline or non-200 states; in-flight timing is unconfirmed", probeLabel)
				}
			} else {
				if strictPatchSuccess(result.resp.Status) {
					t.Errorf("failing multi-change probe %s returned successful HTTP %d", probeLabel, result.resp.Status)
					valid = false
				}
				if result.final.Status != 200 || !strictPatchJSONEqual(result.final.Body, []byte(strictPatchBaselineJSON)) {
					t.Errorf("failing multi-change probe %s left a partial representation: %q", probeLabel, truncate(string(result.final.Body), 160))
					valid = false
				}
				if format.kind == "application/merge-patch+json" && result.resp.Status != 400 {
					t.Notef("SHOULD: malformed merge PATCH %s returned HTTP %d instead of 400", probeLabel, result.resp.Status)
				}
			}
			if valid {
				executed++
			}
		}
	}
	return attempted, executed, nil
}

func runStrictPatchAtomic(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-13")}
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
		resourceAttempted, resourceExecuted, err := strictPatchAtomicRunResource(ctx, t, path, discovery)
		attempted += resourceAttempted
		executed += resourceExecuted
		if err != nil {
			return err
		}
	}
	t.Notef("validated %d/%d atomic multi-change PATCH probes", executed, attempted)
	if attempted > 0 {
		t.Notef("reduced coverage: RFC 6902 and RFC 7396 define operations within one JSON target, not multi-HTTP-resource documents; no multi-resource atomicity claim is made")
		t.Notef("reduced coverage: concurrent observer timing is server-scheduled; endpoint states alone do not confirm in-flight coverage")
	}
	if attempted == 0 {
		return fmt.Errorf("no pinned advertised PATCH format could be exercised: %w", fixtures.ErrUnsupported)
	}
	return nil
}
