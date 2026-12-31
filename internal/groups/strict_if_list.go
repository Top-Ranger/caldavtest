package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictIfListCaseID = "19b.20-if-list-evaluation-matrix"

type strictIfListResult int

const (
	strictIfListSuccess strictIfListResult = iota
	strictIfListReduced
	strictIfListFailure
)

type strictIfListState struct {
	base           *strictAlreadyRunState
	locks          map[string]map[string]bool
	probes         int
	successes      int
	rejections     int
	lockCreations  int
	moves          int
	weakComparison string
}

type strictIfListProbe struct {
	label          string
	path           string
	header         string
	secondHeader   string
	body           string
	want           []int
	weakComparison *string
}

func strictIfListTag(t *harness.T, path string) string {
	return "<" + t.Client.Root() + "/" + strings.TrimPrefix(path, "/") + ">"
}

func strictIfListStaleETag(current string) string {
	stale := `"caldavtest-stale-19b-20"`
	if current == stale {
		return `"caldavtest-stale-19b-20-alternate"`
	}
	return stale
}

func strictIfListWeakETag(current string) string {
	if strings.HasPrefix(current, "W/") {
		return current
	}
	return "W/" + current
}

func strictIfListTrack(state *strictIfListState, path string) {
	state.base.generated = append(state.base.generated, path)
}

func strictIfListTrackLock(state *strictIfListState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictIfListPolicy(t *harness.T, label string, response *client.Response) strictIfListResult {
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusLocked, http.StatusNotImplemented:
		t.Notef("reduced coverage: %s returned HTTP %d", label, response.Status)
		return strictIfListReduced
	default:
		t.Errorf("%s returned HTTP %d", label, response.Status)
		return strictIfListFailure
	}
}

func strictIfListCreateCollection(ctx context.Context, state *strictIfListState, path string) (strictIfListResult, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, nil)
	if err != nil {
		return strictIfListFailure, err
	}
	strictNoteStatus(t, "19b.20 MKCOL "+path, response)
	if response.Status != http.StatusCreated {
		if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
			return strictIfListReduced, nil
		}
		t.Errorf("19b.20 MKCOL %s returned HTTP %d, want 201", path, response.Status)
		return strictIfListFailure, nil
	}
	t.Fixtures.Track(path)
	strictIfListTrack(state, path)
	return strictIfListSuccess, nil
}

func strictIfListCreateFile(ctx context.Context, state *strictIfListState, path, body string) (string, strictIfListResult, error) {
	t := state.base.t
	if err := putText(ctx, t, path, body); err != nil {
		return "", strictIfListFailure, err
	}
	strictIfListTrack(state, path)
	if !strictSetDeadProperty(ctx, t, path, "marker", "stable-"+path) {
		return "", strictIfListFailure, fmt.Errorf("set marker on %s", path)
	}
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return "", strictIfListFailure, err
	}
	if response.Status != http.StatusOK || string(response.Body) != body {
		t.Errorf("19b.20 fixture GET %s returned HTTP %d body %q, want 200 %q", path, response.Status, response.Body, body)
		return "", strictIfListFailure, nil
	}
	return response.Headers.Get("ETag"), strictIfListSuccess, nil
}

func strictIfListLock(ctx context.Context, state *strictIfListState, path, depth string) (string, strictIfListResult, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, dav.LockBody("caldavtest", 300), map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return "", strictIfListFailure, err
	}
	strictNoteStatus(t, "19b.20 LOCK "+path, response)
	strictIfListTrackLock(state, path, strictUnmappedResponseToken(response))
	if response.Status != http.StatusOK {
		return "", strictIfListPolicy(t, "19b.20 LOCK "+path, response), nil
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	actives, ok := strictClass2ResponseActives(t, "19b.20 LOCK "+path, response)
	if !ok {
		return "", strictIfListFailure, nil
	}
	if token == "" || len(actives) != 1 || actives[0].token != token {
		t.Errorf("19b.20 LOCK %s header/activelock token mismatch", path)
		return "", strictIfListFailure, nil
	}
	if !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != depth {
		t.Errorf("19b.20 LOCK %s write/scope/depth = %t/%q/%q, want true/exclusive/%q", path, actives[0].write, actives[0].scope, actives[0].depth, depth)
		return "", strictIfListFailure, nil
	}
	strictIfListTrackLock(state, path, token)
	state.lockCreations++
	return token, strictIfListSuccess, nil
}

func strictIfListSuccessDifferences(before, after strictAlreadyState) []string {
	var differences []string
	if before.GETStatus != after.GETStatus || before.ContentType != after.ContentType {
		differences = append(differences, "GET/Content-Type")
	}
	if before.PropfindStatus != after.PropfindStatus || !reflect.DeepEqual(before.ResourceType, after.ResourceType) || !reflect.DeepEqual(before.Marker, after.Marker) {
		differences = append(differences, "properties")
	}
	if !reflect.DeepEqual(before.Members, after.Members) {
		differences = append(differences, "namespace")
	}
	return differences
}

func strictIfListRunProbe(ctx context.Context, state *strictIfListState, probe strictIfListProbe) (strictIfListResult, error) {
	t := state.base.t
	before, err := strictAlreadyCapture(ctx, t, state.base.root, probe.path)
	if err != nil {
		return strictIfListFailure, err
	}
	headers := map[string]string{
		"Content-Type":  "text/plain; charset=utf-8",
		"If":            probe.header,
		"Cache-Control": "no-cache",
		"Pragma":        "no-cache",
	}
	state.probes++
	var response *client.Response
	if probe.secondHeader != "" {
		response, err = t.Client.Do(ctx, client.Request{
			Method: "PUT", Path: "/" + probe.path, Body: []byte(probe.body), Headers: headers,
			HeaderAdds: []string{"If: " + probe.secondHeader}, NoRedirect: true,
		})
	} else {
		response, err = t.Fixtures.RequestNoRedirect(ctx, "PUT", probe.path, []byte(probe.body), headers)
	}
	if err != nil {
		return strictIfListFailure, err
	}
	strictNoteStatus(t, "19b.20 "+probe.label, response)
	success := response.Status >= 200 && response.Status < 300
	accepted := false
	if probe.weakComparison != nil {
		accepted = success || response.Status == http.StatusPreconditionFailed
	} else {
		for _, status := range probe.want {
			accepted = accepted || response.Status == status
		}
	}
	if !accepted {
		t.Errorf("19b.20 %s returned HTTP %d, want %v", probe.label, response.Status, probe.want)
		return strictIfListFailure, nil
	}
	if probe.weakComparison != nil {
		if success {
			*probe.weakComparison = "weak"
		} else {
			*probe.weakComparison = "strong"
		}
	}
	after, err := strictAlreadyCapture(ctx, t, state.base.root, probe.path)
	if err != nil {
		return strictIfListFailure, err
	}
	if success {
		state.successes++
		if after.Body != probe.body {
			t.Errorf("19b.20 %s stored body = %q, want %q", probe.label, after.Body, probe.body)
			return strictIfListFailure, nil
		}
		if differences := strictIfListSuccessDifferences(before, after); len(differences) != 0 {
			t.Errorf("19b.20 %s changed unrelated state: %s", probe.label, strings.Join(differences, "; "))
			return strictIfListFailure, nil
		}
		return strictIfListSuccess, nil
	}
	state.rejections++
	if differences := strictAlreadyDiff(before, after); len(differences) != 0 {
		t.Errorf("19b.20 %s changed rejected state: %s", probe.label, strings.Join(differences, "; "))
		return strictIfListFailure, nil
	}
	return strictIfListSuccess, nil
}

func strictIfListRequireETag(t *harness.T, label, etag string) (strictIfListResult, bool) {
	if etag != "" && !strings.HasPrefix(etag, "W/") {
		return strictIfListSuccess, true
	}
	t.Notef("reduced coverage: %s requires a strong GET ETag, got %q", label, etag)
	return strictIfListReduced, false
}

func strictIfListRunScope(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	collection := state.base.root + "/scope"
	path := collection + "/child.txt"
	result, err := strictIfListCreateCollection(ctx, state, collection)
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	_, result, err = strictIfListCreateFile(ctx, state, path, "scope-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	token, result, err := strictIfListLock(ctx, state, collection, "infinity")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "scope", path: path, header: "(<" + token + ">)", body: "scope-updated", want: []int{200, 204}})
}

func strictIfListRunExact(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	path := state.base.root + "/exact.txt"
	_, result, err := strictIfListCreateFile(ctx, state, path, "exact-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "exact", path: path, header: "(<urn:caldavtest:definitely-stale>)", body: "must-not-change", want: []int{412}})
}

func strictIfListRunStaleSubmission(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	path := state.base.root + "/stale-submission.txt"
	_, result, err := strictIfListCreateFile(ctx, state, path, "stale-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	_, result, err = strictIfListLock(ctx, state, path, "0")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "stale-submission", path: path, header: "(<urn:caldavtest:stale>) (Not <DAV:no-lock>)", body: "must-not-change", want: []int{423}})
}

func strictIfListRunFalseListSubmission(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	t := state.base.t
	path := state.base.root + "/false-list-submission.txt"
	other := state.base.root + "/false-list-other.txt"
	_, result, err := strictIfListCreateFile(ctx, state, path, "submission-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	_, result, err = strictIfListCreateFile(ctx, state, other, "other-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	token, result, err := strictIfListLock(ctx, state, path, "0")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	header := strictIfListTag(t, other) + " (<" + token + ">) (Not <DAV:no-lock>)"
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "false-list-submission", path: path, header: header, body: "submission-updated", want: []int{200, 204}})
}

func strictIfListRunMove(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	t := state.base.t
	source := state.base.root + "/move-source.txt"
	destination := state.base.root + "/move-destination.txt"
	other := state.base.root + "/move-other.txt"
	for _, fixture := range []struct {
		path string
		body string
	}{{source, "move-body"}, {destination, "destination-old"}, {other, "move-other"}} {
		_, result, err := strictIfListCreateFile(ctx, state, fixture.path, fixture.body)
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
	}
	sourceToken, result, err := strictIfListLock(ctx, state, source, "0")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	destinationToken, result, err := strictIfListLock(ctx, state, destination, "0")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	beforeMembers, err := strictMemberHrefs(ctx, t, state.base.root)
	if err != nil {
		return strictIfListFailure, err
	}
	header := strictIfListTag(t, other) + " (<" + sourceToken + ">) (Not <DAV:no-lock>) " + strictIfListTag(t, destination) + " (<" + destinationToken + ">)"
	state.probes++
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MOVE", source, nil, map[string]string{
		"Destination": t.Client.Root() + "/" + destination, "Overwrite": "T", "If": header,
		"Cache-Control": "no-cache", "Pragma": "no-cache",
	})
	if err != nil {
		return strictIfListFailure, err
	}
	state.moves++
	strictNoteStatus(t, "19b.20 move-source-destination", response)
	if response.Status != http.StatusNoContent {
		t.Errorf("19b.20 move-source-destination returned HTTP %d, want 204", response.Status)
		return strictIfListFailure, nil
	}
	state.successes++
	sourceGet, err := t.Fixtures.GET(ctx, source)
	if err != nil {
		return strictIfListFailure, err
	}
	if sourceGet.Status != http.StatusNotFound {
		t.Errorf("19b.20 MOVE source GET returned HTTP %d, want 404", sourceGet.Status)
		return strictIfListFailure, nil
	}
	destinationGet, err := t.Fixtures.GET(ctx, destination)
	if err != nil {
		return strictIfListFailure, err
	}
	if destinationGet.Status != http.StatusOK || string(destinationGet.Body) != "move-body" {
		t.Errorf("19b.20 MOVE destination GET returned HTTP %d body %q, want 200 move-body", destinationGet.Status, destinationGet.Body)
		return strictIfListFailure, nil
	}
	afterMembers, err := strictMemberHrefs(ctx, t, state.base.root)
	if err != nil {
		return strictIfListFailure, err
	}
	expectedMembers := make([]string, 0, len(beforeMembers))
	for _, member := range beforeMembers {
		if !strictSameHref(member, "/"+source) {
			expectedMembers = append(expectedMembers, member)
		}
	}
	if !strictHrefSetEqual(expectedMembers, afterMembers) {
		t.Errorf("19b.20 MOVE namespace = %v, want %v", afterMembers, expectedMembers)
		return strictIfListFailure, nil
	}
	result, err = strictIfListRunProbe(ctx, state, strictIfListProbe{label: "move-old-source", path: destination, header: "(<" + sourceToken + ">) (Not <DAV:no-lock>)", body: "must-not-change", want: []int{423}})
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "move-destination-lock", path: destination, header: "(<" + destinationToken + ">)", body: "destination-after-move", want: []int{200, 204}})
}

func strictIfListRunBoolean(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	for _, scenario := range []string{"and", "or", "not", "not-or"} {
		path := state.base.root + "/" + scenario + ".txt"
		etag, result, err := strictIfListCreateFile(ctx, state, path, scenario+"-original")
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
		if result, ok := strictIfListRequireETag(state.base.t, scenario, etag); !ok {
			return result, nil
		}
		stale := strictIfListStaleETag(etag)
		probe := strictIfListProbe{label: scenario, path: path, body: scenario + "-updated", want: []int{200, 204}}
		switch scenario {
		case "and":
			probe.header = "([" + etag + "] [" + stale + "]) ([" + stale + "])"
			probe.body = "must-not-change"
			probe.want = []int{412}
		case "or":
			probe.header = "([" + stale + "]) ([" + etag + "])"
		case "not":
			probe.header = "(Not [" + etag + "] [" + stale + "])"
			probe.body = "must-not-change"
			probe.want = []int{412}
		case "not-or":
			probe.header = "(Not [" + stale + "] [" + etag + "])"
		}
		result, err = strictIfListRunProbe(ctx, state, probe)
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
	}
	return strictIfListSuccess, nil
}

func strictIfListRunTagged(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	t := state.base.t
	for _, scenario := range []string{"tagged-or", "tagged-association", "sticky"} {
		path := state.base.root + "/" + scenario + ".txt"
		other := state.base.root + "/" + scenario + "-other.txt"
		etag, result, err := strictIfListCreateFile(ctx, state, path, scenario+"-original")
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
		otherETag, result, err := strictIfListCreateFile(ctx, state, other, scenario+"-other")
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
		if result, ok := strictIfListRequireETag(state.base.t, scenario, etag); !ok {
			return result, nil
		}
		if result, ok := strictIfListRequireETag(state.base.t, scenario+" other", otherETag); !ok {
			return result, nil
		}
		stale := strictIfListStaleETag(etag)
		otherStale := strictIfListStaleETag(otherETag)
		probe := strictIfListProbe{label: scenario, path: path, body: scenario + "-updated", want: []int{200, 204}}
		switch scenario {
		case "tagged-or":
			probe.header = strictIfListTag(t, path) + " ([" + stale + "]) " + strictIfListTag(t, other) + " ([" + otherETag + "])"
		case "tagged-association":
			probe.header = strictIfListTag(t, other) + " ([" + otherStale + "])"
			probe.body = "must-not-change"
			probe.want = []int{412}
		case "sticky":
			probe.header = strictIfListTag(t, other) + " ([" + otherStale + "]) ([" + otherETag + "])"
		}
		result, err = strictIfListRunProbe(ctx, state, probe)
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
	}
	return strictIfListSuccess, nil
}

func strictIfListRunETags(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	strong := state.base.root + "/strong.txt"
	strongETag, result, err := strictIfListCreateFile(ctx, state, strong, "strong-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	if result, ok := strictIfListRequireETag(state.base.t, "strong", strongETag); !ok {
		return result, nil
	}
	result, err = strictIfListRunProbe(ctx, state, strictIfListProbe{label: "strong", path: strong, header: "([" + strongETag + "])", body: "strong-updated", want: []int{200, 204}})
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	weak := state.base.root + "/weak.txt"
	weakETag, result, err := strictIfListCreateFile(ctx, state, weak, "weak-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	if result, ok := strictIfListRequireETag(state.base.t, "weak", weakETag); !ok {
		return result, nil
	}
	weakTag := strictIfListWeakETag(weakETag)
	result, err = strictIfListRunProbe(ctx, state, strictIfListProbe{label: "weak", path: weak, header: "([" + weakTag + "])", body: "weak-updated", weakComparison: &state.weakComparison})
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	weakNot := state.base.root + "/weak-not.txt"
	weakNotETag, result, err := strictIfListCreateFile(ctx, state, weakNot, "weak-not-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	if result, ok := strictIfListRequireETag(state.base.t, "weak Not", weakNotETag); !ok {
		return result, nil
	}
	probe := strictIfListProbe{label: "weak-not", path: weakNot, header: "(Not [" + strictIfListWeakETag(weakNotETag) + "])", body: "weak-not-updated", want: []int{200, 204}}
	if state.weakComparison == "weak" {
		probe.body = "must-not-change"
		probe.want = []int{412}
	}
	result, err = strictIfListRunProbe(ctx, state, probe)
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	state.base.t.Notef("19b.20 entity-tags use %s comparison", state.weakComparison)
	return strictIfListSuccess, nil
}

func strictIfListRunUnmapped(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	t := state.base.t
	for _, scenario := range []string{"unmapped-etag", "unmapped-not-etag", "unmapped-token", "unmapped-not-token"} {
		path := state.base.root + "/" + scenario + ".txt"
		_, result, err := strictIfListCreateFile(ctx, state, path, scenario+"-original")
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
		missing := state.base.root + "/" + scenario + "-missing.txt"
		probe := strictIfListProbe{label: scenario, path: path, body: scenario + "-updated", want: []int{200, 204}}
		switch scenario {
		case "unmapped-etag":
			probe.header = strictIfListTag(t, missing) + " ([\"4217\"])"
			probe.body = "must-not-change"
			probe.want = []int{412}
		case "unmapped-not-etag":
			probe.header = strictIfListTag(t, missing) + " (Not [\"4217\"])"
		case "unmapped-token":
			probe.header = strictIfListTag(t, missing) + " (<urn:caldavtest:absent>)"
			probe.body = "must-not-change"
			probe.want = []int{412}
		case "unmapped-not-token":
			probe.header = strictIfListTag(t, missing) + " (Not <urn:caldavtest:absent>)"
		}
		result, err = strictIfListRunProbe(ctx, state, probe)
		if err != nil || result != strictIfListSuccess {
			return result, err
		}
	}
	return strictIfListSuccess, nil
}

func strictIfListRunSyntax(ctx context.Context, state *strictIfListState) (strictIfListResult, error) {
	t := state.base.t
	mixed := state.base.root + "/mixed.txt"
	etag, result, err := strictIfListCreateFile(ctx, state, mixed, "mixed-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	if result, ok := strictIfListRequireETag(state.base.t, "mixed", etag); !ok {
		return result, nil
	}
	header := "([" + etag + "]) " + strictIfListTag(t, mixed) + " ([" + etag + "])"
	result, err = strictIfListRunProbe(ctx, state, strictIfListProbe{label: "mixed", path: mixed, header: header, body: "must-not-change", want: []int{400}})
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	repeated := state.base.root + "/repeated.txt"
	_, result, err = strictIfListCreateFile(ctx, state, repeated, "repeated-original")
	if err != nil || result != strictIfListSuccess {
		return result, err
	}
	return strictIfListRunProbe(ctx, state, strictIfListProbe{label: "repeated", path: repeated, header: "(<urn:caldavtest:stale>)", secondHeader: "(Not <DAV:no-lock>)", body: "must-not-change", want: []int{400}})
}

func strictIfListCleanup(ctx context.Context, state *strictIfListState) error {
	var errs []error
	paths := make([]string, 0, len(state.locks))
	for path := range state.locks {
		paths = append(paths, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		tokens := make([]string, 0, len(state.locks[path]))
		for token := range state.locks[path] {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			switch response.Status {
			case http.StatusNoContent, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed:
				delete(state.locks[path], token)
			default:
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, response.Status))
			}
		}
	}
	return errors.Join(errors.Join(errs...), strictAlreadyCleanup(ctx, state.base))
}

func runStrictIfList(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-20")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictIfListState{base: base, locks: map[string]map[string]bool{}}
	defer func() {
		runErr = errors.Join(runErr, strictIfListCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, base.root); err != nil {
		return err
	}
	base.rootCreated = true
	if err := putText(ctx, t, base.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	base.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, base.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	base.baseline, err = strictAlreadyCapture(ctx, t, base.root, base.sentinel)
	if err != nil {
		return err
	}
	options, err := t.Fixtures.Options(ctx, base.root)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.20 parent OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 || !strictHeaderToken(options.Headers, "DAV", "1") || !strictHeaderToken(options.Headers, "DAV", "2") {
		return fmt.Errorf("parent OPTIONS returned HTTP %d with DAV %q, want Class 1 and Class 2: %w", options.Status, options.Headers.Get("DAV"), fixtures.ErrUnsupported)
	}
	scenarios := []struct {
		label string
		run   func(context.Context, *strictIfListState) (strictIfListResult, error)
	}{
		{"scope", strictIfListRunScope},
		{"exact", strictIfListRunExact},
		{"stale-submission", strictIfListRunStaleSubmission},
		{"false-list-submission", strictIfListRunFalseListSubmission},
		{"move", strictIfListRunMove},
		{"boolean", strictIfListRunBoolean},
		{"tagged", strictIfListRunTagged},
		{"etags", strictIfListRunETags},
		{"unmapped", strictIfListRunUnmapped},
		{"syntax", strictIfListRunSyntax},
	}
	for _, scenario := range scenarios {
		result, err := scenario.run(ctx, state)
		if err != nil {
			return err
		}
		if result == strictIfListFailure {
			return nil
		}
		if result == strictIfListReduced {
			if state.probes == 0 && state.lockCreations == 0 {
				return fmt.Errorf("no If-list lock profile could be exercised at %s: %w", scenario.label, fixtures.ErrUnsupported)
			}
			t.Notef("reduced coverage: %s scenario was not fully exercised", scenario.label)
		}
	}
	if state.probes == 0 || state.lockCreations == 0 {
		return fmt.Errorf("no complete If-list matrix could be exercised: %w", fixtures.ErrUnsupported)
	}
	t.Notef("completed If-list matrix with %d probes (%d successful, %d rejected), %d lock creations, and %d MOVE", state.probes, state.successes, state.rejections, state.lockCreations, state.moves)
	return nil
}
