package groups

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictAlreadySucceededCaseID = "19b.7-verified-already-succeeded"

type strictAlreadyProbe struct {
	name     string
	family   string
	scenario string
}

type strictAlreadyState struct {
	captured       bool
	GETStatus      int
	Body           string
	ETag           string
	LastModified   string
	ContentType    string
	PropfindStatus int
	ResourceType   strictLivePropertyValue
	Marker         strictLivePropertyValue
	Members        []string
}

type strictAlreadyRunState struct {
	t               *harness.T
	root            string
	sentinel        string
	rootCreated     bool
	sentinelCreated bool
	generated       []string
	baseline        strictAlreadyState
}

func strictAlreadyProbeList() []strictAlreadyProbe {
	var probes []strictAlreadyProbe
	for _, family := range []string{"If-Match", "If-Unmodified-Since"} {
		for _, scenario := range []string{"different", "nonduplicate", "duplicate", "true-control"} {
			probes = append(probes, strictAlreadyProbe{
				name:     strings.ToLower(strings.ReplaceAll(family, "-", "")) + "-" + scenario,
				family:   family,
				scenario: scenario,
			})
		}
	}
	return probes
}

func strictAlreadyCapture(ctx context.Context, t *harness.T, root, path string) (strictAlreadyState, error) {
	state := strictAlreadyState{}
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return state, err
	}
	state.GETStatus = get.Status
	state.Body = string(get.Body)
	state.ETag = get.Headers.Get("ETag")
	state.LastModified = get.Headers.Get("Last-Modified")
	state.ContentType = get.Headers.Get("Content-Type")
	propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>", `<X:marker xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return state, err
	}
	state.PropfindStatus = propfind.Status
	if propfind.Status == 207 {
		rootXML, err := strictParseXML(propfind.Body)
		if err != nil {
			return state, fmt.Errorf("PROPFIND %s: %w", path, err)
		}
		response := strictXMLResponse(rootXML, path)
		if response == nil {
			return state, fmt.Errorf("PROPFIND %s omitted its response", path)
		}
		state.ResourceType = strictLiveProperty(response, davNamespace, "resourcetype")
		state.Marker = strictLiveProperty(response, testNamespace, "marker")
	}
	members, err := strictMemberHrefs(ctx, t, root)
	if err != nil {
		return state, err
	}
	state.Members = append([]string(nil), members...)
	sort.Strings(state.Members)
	state.captured = true
	return state, nil
}

func strictAlreadyDiff(before, after strictAlreadyState) []string {
	var differences []string
	if before.GETStatus != after.GETStatus || before.Body != after.Body || before.ContentType != after.ContentType {
		differences = append(differences, "GET/body/Content-Type")
	}
	if before.ETag != after.ETag {
		differences = append(differences, "ETag")
	}
	if before.LastModified != after.LastModified {
		differences = append(differences, "Last-Modified")
	}
	if before.PropfindStatus != after.PropfindStatus || !reflect.DeepEqual(before.ResourceType, after.ResourceType) || !reflect.DeepEqual(before.Marker, after.Marker) {
		differences = append(differences, "properties")
	}
	if !reflect.DeepEqual(before.Members, after.Members) {
		differences = append(differences, "namespace")
	}
	return differences
}

func strictAlreadySetup(ctx context.Context, t *harness.T, root string, probe strictAlreadyProbe) (string, error) {
	path := root + "/" + probe.name + ".txt"
	body := "original"
	if probe.scenario == "nonduplicate" || probe.scenario == "duplicate" {
		body = "final"
	}
	if err := putText(ctx, t, path, body); err != nil {
		return path, err
	}
	if probe.scenario != "duplicate" {
		marker := "stable"
		if probe.scenario == "nonduplicate" {
			marker = "intervening"
		}
		if !strictSetDeadProperty(ctx, t, path, "marker", marker) {
			return path, fmt.Errorf("set marker on %s", path)
		}
	}
	return path, nil
}

func strictAlreadyOpaqueETag(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "W/")
	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return value[1 : len(value)-1]
	}
	return value
}

func strictAlreadyStaleList(current string) string {
	currentOpaque := strictAlreadyOpaqueETag(current)
	first := "caldavtest-stale-a-19b-7"
	second := "caldavtest-stale-b-19b-7"
	if currentOpaque == first {
		first += "-x"
	}
	if currentOpaque == second {
		second += "-x"
	}
	return `"` + first + `", "` + second + `"`
}

func strictAlreadySameMediaType(left, right string) bool {
	leftType, leftParams, leftErr := mime.ParseMediaType(left)
	rightType, rightParams, rightErr := mime.ParseMediaType(right)
	return leftErr == nil && rightErr == nil && strings.EqualFold(leftType, rightType) && reflect.DeepEqual(leftParams, rightParams)
}

func strictAlreadyMediaTypeChanged(left, right string) bool {
	if left == right {
		return false
	}
	if left == "" || right == "" {
		return true
	}
	return !strictAlreadySameMediaType(left, right)
}

func strictAlreadyHeader(probe strictAlreadyProbe, before strictAlreadyState) (string, bool) {
	if probe.scenario == "nonduplicate" || probe.scenario == "duplicate" {
		if before.Body != "final" || !strictAlreadySameMediaType(before.ContentType, "text/plain; charset=utf-8") {
			return "", false
		}
	}
	if probe.family == "If-Match" {
		if probe.scenario == "true-control" {
			return "*", true
		}
		if before.ETag == "" {
			return "", false
		}
		return strictAlreadyStaleList(before.ETag), true
	}
	lastModified, err := http.ParseTime(before.LastModified)
	if before.LastModified == "" || err != nil {
		return "", false
	}
	if probe.scenario == "true-control" {
		return lastModified.Add(time.Hour).UTC().Format(http.TimeFormat), true
	}
	return lastModified.Add(-time.Hour).UTC().Format(http.TimeFormat), true
}

func strictAlreadySameDate(left, right string) bool {
	if left == right {
		return true
	}
	leftTime, leftErr := http.ParseTime(left)
	rightTime, rightErr := http.ParseTime(right)
	return leftErr == nil && rightErr == nil && leftTime.Equal(rightTime)
}

func strictAlreadyCheckCurrentValidators(t *harness.T, label string, respHeaders http.Header, current strictAlreadyState) {
	if etag := respHeaders.Get("ETag"); etag != "" {
		if current.ETag == "" || etag != current.ETag {
			t.Errorf("%s emitted ETag %q, current validator is %q", label, etag, current.ETag)
		}
	}
	if lastModified := respHeaders.Get("Last-Modified"); lastModified != "" {
		if current.LastModified == "" || !strictAlreadySameDate(lastModified, current.LastModified) {
			t.Errorf("%s emitted Last-Modified %q, current validator is %q", label, lastModified, current.LastModified)
		}
	}
}

func strictAlreadyRunProbe(ctx context.Context, t *harness.T, root string, probe strictAlreadyProbe) (bool, error) {
	path, err := strictAlreadySetup(ctx, t, root, probe)
	if err != nil {
		return false, err
	}
	before, err := strictAlreadyCapture(ctx, t, root, path)
	if err != nil {
		return false, err
	}
	if before.GETStatus != 200 || before.PropfindStatus != 207 {
		return false, fmt.Errorf("fixture %s returned GET %d PROPFIND %d", path, before.GETStatus, before.PropfindStatus)
	}
	if probe.scenario == "different" && before.Body == "different-final" {
		return false, fmt.Errorf("fixture %s already has the different requested final state", path)
	}
	headerValue, available := strictAlreadyHeader(probe, before)
	if !available {
		t.Notef("reduced coverage: %s %s requires verified requested final state and a usable current validator", probe.name, probe.family)
		return false, nil
	}
	requestBody := "final"
	if probe.scenario == "different" {
		requestBody = "different-final"
	} else if probe.scenario == "true-control" {
		requestBody = "changed-final"
	}
	resp, err := t.Fixtures.Request(ctx, "PUT", path, []byte(requestBody), map[string]string{
		"Content-Type": "text/plain; charset=utf-8",
		probe.family:   headerValue,
	})
	if err != nil {
		return true, err
	}
	label := probe.name + " " + probe.family
	if probe.scenario == "true-control" {
		strictExpectStatus(t, label+" true control", resp, 200, 204)
	} else {
		strictNoteStatus(t, label+" "+probe.scenario, resp)
	}
	is2xx := resp.Status >= 200 && resp.Status < 300
	switch probe.scenario {
	case "different":
		if resp.Status != 412 {
			t.Errorf("%s false precondition with absent requested final state returned HTTP %d, want 412", label, resp.Status)
		}
	case "nonduplicate", "duplicate":
		if resp.Status != 412 && !is2xx {
			t.Errorf("%s already-final response returned HTTP %d, want 412 or 2xx", label, resp.Status)
		}
		if is2xx && probe.scenario == "nonduplicate" {
			if etag := resp.Headers.Get("ETag"); etag != "" {
				t.Errorf("%s non-duplicate already-succeeded response emitted validator ETag %q", label, etag)
			}
			if lastModified := resp.Headers.Get("Last-Modified"); lastModified != "" {
				t.Errorf("%s non-duplicate already-succeeded response emitted validator Last-Modified %q", label, lastModified)
			}
		}
		if is2xx && probe.scenario == "duplicate" {
			strictAlreadyCheckCurrentValidators(t, label+" immediate duplicate", resp.Headers, before)
		}
	}
	after, err := strictAlreadyCapture(ctx, t, root, path)
	if err != nil {
		return true, err
	}
	if probe.scenario != "true-control" {
		if differences := strictAlreadyDiff(before, after); len(differences) != 0 {
			t.Errorf("%s changed state after false precondition: %s", label, strings.Join(differences, "; "))
		}
		return true, nil
	}
	if after.GETStatus != 200 || after.Body != "changed-final" {
		t.Errorf("%s true control GET/body = %d/%q, want 200/changed-final", label, after.GETStatus, after.Body)
	}
	if strictAlreadyMediaTypeChanged(after.ContentType, before.ContentType) || !reflect.DeepEqual(after.ResourceType, before.ResourceType) || !reflect.DeepEqual(after.Marker, before.Marker) || !reflect.DeepEqual(after.Members, before.Members) {
		t.Errorf("%s true control changed unrelated metadata, properties, or namespace", label)
	}
	if is2xx {
		if after.ETag != "" || after.LastModified != "" {
			strictAlreadyCheckCurrentValidators(t, label+" true control", resp.Headers, after)
		} else if resp.Headers.Get("ETag") != "" || resp.Headers.Get("Last-Modified") != "" {
			t.Notef("reduced coverage: %s true control emitted a validator not exposed by GET", label)
		}
	}
	return true, nil
}

func strictAlreadyDelete(ctx context.Context, t *harness.T, path string) error {
	resp, err := t.Fixtures.Request(ctx, "DELETE", path, nil, nil)
	if err != nil {
		return err
	}
	if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
		return fmt.Errorf("cleanup DELETE %s returned HTTP %d", path, resp.Status)
	}
	return nil
}

func strictAlreadyCleanupAbsent(ctx context.Context, t *harness.T, path string) error {
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if get.Status == 404 {
		return nil
	}
	probe, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	if probe.Status != 404 {
		return fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d", path, get.Status, probe.Status)
	}
	return nil
}

func strictAlreadyCleanup(ctx context.Context, state *strictAlreadyRunState) error {
	if !state.rootCreated {
		return nil
	}
	var errs []error
	paths := append([]string(nil), state.generated...)
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		if err := strictAlreadyDelete(ctx, state.t, path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range paths {
		if err := strictAlreadyCleanupAbsent(ctx, state.t, path); err != nil {
			errs = append(errs, err)
		}
	}
	if state.sentinelCreated {
		if state.baseline.captured {
			current, err := strictAlreadyCapture(ctx, state.t, state.root, state.sentinel)
			if err != nil {
				errs = append(errs, err)
			} else if differences := strictAlreadyDiff(state.baseline, current); len(differences) != 0 {
				errs = append(errs, fmt.Errorf("original baseline changed: %s", strings.Join(differences, "; ")))
			}
		}
		if err := strictAlreadyDelete(ctx, state.t, state.sentinel); err != nil {
			errs = append(errs, err)
		}
		if err := strictAlreadyCleanupAbsent(ctx, state.t, state.sentinel); err != nil {
			errs = append(errs, err)
		}
	}
	if err := strictAlreadyDelete(ctx, state.t, state.root); err != nil {
		errs = append(errs, err)
	}
	if err := strictAlreadyCleanupAbsent(ctx, state.t, state.root); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func runStrictAlreadySucceeded(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-7")}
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
	probes := strictAlreadyProbeList()
	for _, probe := range probes {
		path := state.root + "/" + probe.name + ".txt"
		state.generated = append(state.generated, path)
		ran, err := strictAlreadyRunProbe(ctx, t, state.root, probe)
		if ran {
			executed++
		}
		if err != nil {
			return err
		}
	}
	if executed == 0 {
		t.Notef("no usable validators for verified already-succeeded profiles")
		return fixtures.ErrUnsupported
	}
	t.Notef("verified %d/%d already-succeeded and true-control probes; %d reduced-coverage profiles", executed, len(probes), len(probes)-executed)
	return nil
}
