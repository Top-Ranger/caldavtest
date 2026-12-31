package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictBindFailureCaseID = "19g.4-bind-precondition-loop-matrix"

type strictBindFailureResult int

const (
	strictBindFailureFailure strictBindFailureResult = iota
	strictBindFailureReduced
	strictBindFailureSuccess
)

type strictBindFailureBodyKind int
type strictBindFailureTargetKind int
type strictBindFailureHrefKind int
type strictBindFailureLockKind int

const (
	strictBindFailureBodyValid strictBindFailureBodyKind = iota
	strictBindFailureBodyMalformed
	strictBindFailureBodyWrongRoot
	strictBindFailureBodyMissingSegment
	strictBindFailureBodyMissingHref
)

const (
	strictBindFailureTargetCollection strictBindFailureTargetKind = iota
	strictBindFailureTargetFile
)

const (
	strictBindFailureHrefSource strictBindFailureHrefKind = iota
	strictBindFailureHrefMissing
	strictBindFailureHrefCrossServer
	strictBindFailureHrefCycle
	strictBindFailureHrefCycleAlias
)

const (
	strictBindFailureLockNone strictBindFailureLockKind = iota
	strictBindFailureLockDestinationCollection
	strictBindFailureLockDestinationBinding
	strictBindFailureLockSourceCollection
	strictBindFailureLockSourceBinding
)

type strictBindFailureProfile struct {
	name             string
	method           string
	precondition     string
	expectedStatus   int
	bodyKind         strictBindFailureBodyKind
	targetKind       strictBindFailureTargetKind
	hrefKind         strictBindFailureHrefKind
	lockKind         strictBindFailureLockKind
	segment          string
	segmentSet       bool
	overwrite        string
	controlOverwrite bool
	existing         bool
	adaptive         bool
	cycle            bool
}

type strictBindFailureState struct {
	base          *strictHeaderRunState
	baseFixture   *strictBindFailureFixture
	selected      map[string]bool
	current       *strictBindFailureFixture
	baseline      strictBindFailureSnapshot
	baselineReady bool
	conclusive    int
	reduced       int
	cycleSeen     bool
}

type strictBindFailureInvocation struct {
	method          string
	path            string
	body            []byte
	headers         map[string]string
	precondition    string
	expectedStatus  int
	successStatuses []int
	conditional     bool
	adaptive        bool
	sourcePath      string
	destPath        string
	segment         string
	crossServer     bool
	cycle           bool
}

func strictBindFailureProfiles() []strictBindFailureProfile {
	return []strictBindFailureProfile{
		{name: "bind-malformed-xml", method: "BIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "bind-wrong-root", method: "BIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "bind-missing-segment-element", method: "BIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "bind-missing-href-element", method: "BIND", bodyKind: strictBindFailureBodyMissingHref},
		{name: "bind-into-collection", method: "BIND", precondition: "bind-into-collection", targetKind: strictBindFailureTargetFile},
		{name: "bind-source-exists", method: "BIND", precondition: "bind-source-exists", hrefKind: strictBindFailureHrefMissing},
		{name: "bind-binding-allowed", method: "BIND", precondition: "binding-allowed", adaptive: true},
		{name: "bind-cross-server", method: "BIND", precondition: "cross-server-binding", hrefKind: strictBindFailureHrefCrossServer, adaptive: true},
		{name: "bind-name-empty", method: "BIND", precondition: "name-allowed", segment: "", segmentSet: true},
		{name: "bind-name-slash", method: "BIND", precondition: "name-allowed", segment: "a/b", segmentSet: true},
		{name: "bind-can-overwrite", method: "BIND", precondition: "can-overwrite", expectedStatus: http.StatusPreconditionFailed, overwrite: "F", controlOverwrite: true, existing: true},
		{name: "bind-cycle", method: "BIND", precondition: "cycle-allowed", hrefKind: strictBindFailureHrefCycle, adaptive: true, cycle: true},
		{name: "bind-locked-update", method: "BIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "bind-locked-overwrite", method: "BIND", precondition: "locked-overwrite-allowed", lockKind: strictBindFailureLockDestinationBinding, controlOverwrite: true, existing: true},
		{name: "unbind-malformed-xml", method: "UNBIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "unbind-wrong-root", method: "UNBIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "unbind-missing-segment-element", method: "UNBIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "unbind-from-collection", method: "UNBIND", precondition: "unbind-from-collection", targetKind: strictBindFailureTargetFile},
		{name: "unbind-source-exists", method: "UNBIND", precondition: "unbind-source-exists", segment: "missing.txt", segmentSet: true},
		{name: "unbind-locked-update", method: "UNBIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "unbind-protected-deletion", method: "UNBIND", precondition: "protected-url-deletion-allowed", lockKind: strictBindFailureLockDestinationBinding},
		{name: "rebind-malformed-xml", method: "REBIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "rebind-wrong-root", method: "REBIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "rebind-missing-segment-element", method: "REBIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "rebind-missing-href-element", method: "REBIND", bodyKind: strictBindFailureBodyMissingHref},
		{name: "rebind-into-collection", method: "REBIND", precondition: "rebind-into-collection", targetKind: strictBindFailureTargetFile},
		{name: "rebind-source-exists", method: "REBIND", precondition: "rebind-source-exists", hrefKind: strictBindFailureHrefMissing},
		{name: "rebind-cross-server", method: "REBIND", precondition: "cross-server-binding", hrefKind: strictBindFailureHrefCrossServer, adaptive: true},
		{name: "rebind-name-empty", method: "REBIND", precondition: "name-allowed", segment: "", segmentSet: true},
		{name: "rebind-name-slash", method: "REBIND", precondition: "name-allowed", segment: "a/b", segmentSet: true},
		{name: "rebind-can-overwrite", method: "REBIND", precondition: "can-overwrite", expectedStatus: http.StatusPreconditionFailed, overwrite: "F", controlOverwrite: true, existing: true},
		{name: "rebind-cycle", method: "REBIND", precondition: "cycle-allowed", hrefKind: strictBindFailureHrefCycleAlias, adaptive: true, cycle: true},
		{name: "rebind-locked-update", method: "REBIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "rebind-protected-modification", method: "REBIND", precondition: "protected-url-modification-allowed", lockKind: strictBindFailureLockDestinationBinding, controlOverwrite: true, existing: true},
		{name: "rebind-locked-source-collection", method: "REBIND", precondition: "locked-source-collection-update-allowed", lockKind: strictBindFailureLockSourceCollection},
		{name: "rebind-protected-source-deletion", method: "REBIND", precondition: "protected-source-url-deletion-allowed", lockKind: strictBindFailureLockSourceBinding},
	}
}

func strictBindFailureBody(method string, kind strictBindFailureBodyKind, segment, href string) []byte {
	root := strings.ToLower(method)
	switch kind {
	case strictBindFailureBodyMalformed:
		return []byte(`<D:` + root + ` xmlns:D="DAV:">`)
	case strictBindFailureBodyWrongRoot:
		return []byte(`<D:wrong xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment><D:href>` + strictBindXMLEscape(href) + `</D:href></D:wrong>`)
	case strictBindFailureBodyMissingSegment:
		if method == "UNBIND" {
			return []byte(`<D:unbind xmlns:D="DAV:"/>`)
		}
		return []byte(`<D:` + root + ` xmlns:D="DAV:"><D:href>` + strictBindXMLEscape(href) + `</D:href></D:` + root + `>`)
	case strictBindFailureBodyMissingHref:
		return []byte(`<D:` + root + ` xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment></D:` + root + `>`)
	default:
		if method == "UNBIND" {
			return []byte(`<D:unbind xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment></D:unbind>`)
		}
		return []byte(`<D:` + root + ` xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment><D:href>` + strictBindXMLEscape(href) + `</D:href></D:` + root + `>`)
	}
}

func strictBindFailureResponseError(t *harness.T, label string, response *client.Response, precondition string, expectedStatus int, conditional bool) bool {
	strictNoteStatus(t, label, response)
	valid := true
	if response.Status < 400 || response.Status >= 600 {
		t.Errorf("%s returned HTTP %d, want actual 4xx/5xx", label, response.Status)
		valid = false
	}
	if expectedStatus != 0 && response.Status != expectedStatus {
		t.Errorf("%s returned HTTP %d, want %d", label, response.Status, expectedStatus)
		valid = false
	}
	if !conditional && response.Status == http.StatusPreconditionFailed {
		t.Errorf("%s returned 412 without a conditional request header", label)
		valid = false
	}
	if len(response.Body) == 0 {
		if precondition != "" {
			t.Errorf("%s omitted DAV:error/%s", label, precondition)
			valid = false
		}
		return valid
	}
	root, err := strictParseXML(response.Body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s returned malformed DAV:error: %v", label, err)
		return false
	}
	if precondition != "" && strictXMLFirst(root, davNamespace, precondition) == nil {
		t.Errorf("%s omitted direct DAV:%s", label, precondition)
		valid = false
	}
	return valid
}

func strictBindFailureRunProbe(ctx context.Context, state *strictBindFailureState, fixture *strictBindFailureFixture, invocation strictBindFailureInvocation) (strictBindFailureResult, error) {
	t := state.base.t
	before, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return strictBindFailureFailure, err
	}
	if err := strictBindFailureCheckFixture(t, fixture, before); err != nil {
		return strictBindFailureFailure, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, invocation.method, invocation.path, invocation.body, invocation.headers)
	if err != nil {
		return strictBindFailureFailure, err
	}
	after, err := strictBindFailureCapture(ctx, fixture)
	if err != nil {
		return strictBindFailureFailure, err
	}
	if response.Status >= 200 && response.Status < 300 {
		if !invocation.adaptive {
			t.Errorf("%s accepted negative request with HTTP %d", fixture.name, response.Status)
			return strictBindFailureFailure, nil
		}
		if err := strictBindFailureValidateSuccess(ctx, fixture, invocation, response, before, after); err != nil {
			return strictBindFailureFailure, err
		}
		state.reduced++
		t.Notef("reduced coverage: %s accepted HTTP %d; the optional behavior is supported", fixture.name, response.Status)
		if invocation.cycle {
			state.cycleSeen = true
			return strictBindFailureLoopProbes(ctx, state, fixture)
		}
		return strictBindFailureReduced, nil
	}
	valid := strictBindFailureResponseError(t, fixture.name, response, invocation.precondition, invocation.expectedStatus, invocation.conditional)
	if differences := strictBindFailureDiff(before, after); len(differences) != 0 {
		t.Errorf("%s failure changed prior state: %s", fixture.name, strings.Join(differences, "; "))
		valid = false
	}
	if !valid {
		return strictBindFailureFailure, nil
	}
	state.conclusive++
	return strictBindFailureSuccess, nil
}

func strictBindFailureRunProfiles(ctx context.Context, t *harness.T, selected map[string]bool) (runErr error) {
	base := &strictHeaderRunState{t: t, root: davCol(t, "col-19g-4")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictBindFailureState{base: base, selected: selected}
	defer func() {
		runErr = errors.Join(runErr, strictBindFailureFinalCleanup(ctx, state))
	}()
	if err := strictBindFailureBaseSetup(ctx, state); err != nil {
		return err
	}
	for _, profile := range strictBindFailureProfiles() {
		if selected != nil && !selected[profile.name] {
			continue
		}
		fixture := strictBindFailureNewFixture(state, profile.name)
		state.current = fixture
		invocation, err := strictBindFailureSetup(ctx, state, fixture, profile)
		result := strictBindFailureReduced
		if err == nil {
			result, err = strictBindFailureRunProbe(ctx, state, fixture, invocation)
		}
		cleanupErr := strictBindFailureProfileCleanup(ctx, state)
		if err != nil && !errors.Is(err, fixtures.ErrUnsupported) {
			return errors.Join(err, cleanupErr)
		}
		if cleanupErr != nil {
			return cleanupErr
		}
		if result == strictBindFailureFailure {
			return fmt.Errorf("%s BIND failure profile failed", profile.name)
		}
		if err != nil {
			state.reduced++
			t.Notef("reduced coverage: %s setup was refused: %v", profile.name, err)
		}
		state.current = nil
	}
	if !state.cycleSeen {
		state.reduced += 2
		t.Notef("reduced coverage: no cycle was accepted; infinity loop traversal is not applicable")
	}
	if state.conclusive == 0 {
		return harness.NotApplicablef("19g.4 no conclusive BIND/UNBIND/REBIND negative profile could be exercised")
	}
	t.Notef("19g.4 verified %d conclusive probes and reduced %d optional or inconclusive probes", state.conclusive, state.reduced)
	return nil
}

func strictBindFailureRun(ctx context.Context, t *harness.T) error {
	return strictBindFailureRunProfiles(ctx, t, nil)
}

func registerStrictBindFailure(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-bind-failure",
		Cases: []harness.Case{
			{
				ID: strictBindFailureCaseID, Group: "strict-bind-failure", Kind: harness.Negative,
				Requires: []string{"bind"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasBind },
				SkipDetail: "bind is not advertised", Run: strictBindFailureRun,
			},
		},
	})
}
