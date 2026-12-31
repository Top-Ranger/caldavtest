package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictBindFailureFixture struct {
	state        *strictBindFailureState
	name         string
	root         string
	header       strictHeaderFixture
	names        map[string]string
	locks        map[string]map[string]bool
	cycleParent  string
	cycleSegment string
}

type strictBindFailurePathState struct {
	strictHeaderPathState
	ResourceID       string
	ResourceIDStatus int
	LockTokens       []string
}

type strictBindFailureSnapshot struct {
	Paths map[string]strictBindFailurePathState
}

func strictBindFailureNewFixture(state *strictBindFailureState, name string) *strictBindFailureFixture {
	fixture := &strictBindFailureFixture{
		state: state, name: name, root: state.base.root + "/" + name,
		header: strictHeaderFixture{bodyPaths: map[string]bool{}, existing: map[string]bool{}, destinationOf: map[string]string{}},
		names:  map[string]string{}, locks: map[string]map[string]bool{},
	}
	fixture.names["root"] = fixture.root
	return fixture
}

func strictBindFailureBaseFixture(state *strictBindFailureState) *strictBindFailureFixture {
	fixture := &strictBindFailureFixture{
		state: state, name: "baseline", root: state.base.root,
		header: strictHeaderFixture{bodyPaths: map[string]bool{}, existing: map[string]bool{}, destinationOf: map[string]string{}},
		names:  map[string]string{}, locks: map[string]map[string]bool{},
	}
	fixture.addCollection("root", state.base.root, false)
	fixture.addFile("sentinel", state.base.sentinel, false)
	return fixture
}

func (fixture *strictBindFailureFixture) addCollection(name, path string, track bool) {
	fixture.names[name] = path
	fixture.header.paths = append(fixture.header.paths, path)
	fixture.header.collections = append(fixture.header.collections, path)
	fixture.header.existing[path] = false
	if track {
		fixture.state.base.generated = append(fixture.state.base.generated, path)
		fixture.state.base.t.Fixtures.Track(path)
	}
}

func (fixture *strictBindFailureFixture) addFile(name, path string, track bool) {
	fixture.names[name] = path
	fixture.header.paths = append(fixture.header.paths, path)
	fixture.header.bodyPaths[path] = true
	fixture.header.existing[path] = false
	if track {
		fixture.state.base.generated = append(fixture.state.base.generated, path)
		fixture.state.base.t.Fixtures.Track(path)
	}
}

func (fixture *strictBindFailureFixture) path(name string) string {
	return fixture.names[name]
}

func (fixture *strictBindFailureFixture) mark(name string, exists bool) {
	fixture.header.existing[fixture.path(name)] = exists
}

func strictBindFailureCapture(ctx context.Context, fixture *strictBindFailureFixture) (strictBindFailureSnapshot, error) {
	t := fixture.state.base.t
	snapshot := strictBindFailureSnapshot{Paths: map[string]strictBindFailurePathState{}}
	collectionSet := map[string]bool{}
	for _, path := range fixture.header.collections {
		collectionSet[path] = true
	}
	for _, path := range fixture.header.paths {
		state := strictBindFailurePathState{}
		if fixture.header.bodyPaths[path] {
			get, err := t.Fixtures.GET(ctx, path)
			if err != nil {
				return snapshot, err
			}
			state.GETStatus = get.Status
			state.Body = string(get.Body)
			state.ETag = get.Headers.Get("ETag")
		}
		props := []string{"<D:resourcetype/>", `<X:marker xmlns:X="` + testNamespace + `"/>`, "<D:resource-id/>", "<D:lockdiscovery/>"}
		response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props...), map[string]string{"Depth": "0"})
		if err != nil {
			return snapshot, err
		}
		state.PropfindStatus = response.Status
		if response.Status == http.StatusMultiStatus {
			root, err := strictParseXML(response.Body)
			if err != nil {
				return snapshot, fmt.Errorf("PROPFIND %s: %w", path, err)
			}
			resource := strictXMLResponse(root, path)
			if resource == nil {
				return snapshot, fmt.Errorf("PROPFIND %s omitted its response", path)
			}
			state.ResourceType = strictLiveProperty(resource, davNamespace, "resourcetype")
			state.Marker = strictLiveProperty(resource, testNamespace, "marker")
			if property := strictXMLProperty(resource, davNamespace, "resource-id", http.StatusOK); property != nil {
				state.ResourceIDStatus = http.StatusOK
				state.ResourceID = strictXMLText(strictXMLFirst(property, davNamespace, "href"))
			} else if strictXMLProperty(resource, davNamespace, "resource-id", http.StatusNotFound) != nil {
				state.ResourceIDStatus = http.StatusNotFound
			}
			if discovery := strictXMLProperty(resource, davNamespace, "lockdiscovery", http.StatusOK); discovery != nil {
				for _, active := range strictXMLChildren(discovery, davNamespace, "activelock") {
					locktoken := strictXMLFirst(active, davNamespace, "locktoken")
					token := strictXMLText(strictXMLFirst(locktoken, davNamespace, "href"))
					if token == "" {
						return snapshot, fmt.Errorf("PROPFIND %s returned an activelock without a token", path)
					}
					state.LockTokens = append(state.LockTokens, token)
				}
				sort.Strings(state.LockTokens)
			}
		}
		if collectionSet[path] {
			members, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "1"})
			if err != nil {
				return snapshot, err
			}
			state.Members, state.MembersStatus, err = strictHeaderMembers(members.Body, members.Status, path)
			if err != nil {
				return snapshot, fmt.Errorf("PROPFIND Depth:1 %s: %w", path, err)
			}
		}
		snapshot.Paths[path] = state
	}
	return snapshot, nil
}

func strictBindFailureCheckFixture(t *harness.T, fixture *strictBindFailureFixture, snapshot strictBindFailureSnapshot) error {
	valid := true
	for _, path := range fixture.header.paths {
		state := snapshot.Paths[path]
		if fixture.header.existing[path] {
			if state.PropfindStatus != http.StatusMultiStatus {
				t.Errorf("%s fixture %s PROPFIND status = %d, want 207", fixture.name, path, state.PropfindStatus)
				valid = false
				continue
			}
			parsed, err := url.Parse(state.ResourceID)
			if state.ResourceIDStatus != http.StatusOK || state.ResourceID == "" || err != nil || !parsed.IsAbs() || parsed.Scheme == "" || strings.ContainsAny(state.ResourceID, " \t\r\n") {
				t.Errorf("%s fixture %s resource-id = %q/status %d, want an absolute URI", fixture.name, path, state.ResourceID, state.ResourceIDStatus)
				valid = false
			}
			if fixture.header.bodyPaths[path] && state.GETStatus != http.StatusOK {
				t.Errorf("%s fixture %s GET status = %d, want 200", fixture.name, path, state.GETStatus)
				valid = false
			}
		} else {
			if state.PropfindStatus != http.StatusNotFound {
				t.Errorf("%s fixture %s PROPFIND status = %d, want 404", fixture.name, path, state.PropfindStatus)
				valid = false
			}
			if fixture.header.bodyPaths[path] && state.GETStatus != http.StatusNotFound {
				t.Errorf("%s fixture %s GET status = %d, want 404", fixture.name, path, state.GETStatus)
				valid = false
			}
		}
	}
	if !valid {
		return fmt.Errorf("%s fixture validation failed", fixture.name)
	}
	return nil
}

func strictBindFailureDiff(before, after strictBindFailureSnapshot) []string {
	paths := map[string]bool{}
	for path := range before.Paths {
		paths[path] = true
	}
	for path := range after.Paths {
		paths[path] = true
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	var differences []string
	for _, path := range ordered {
		left, leftOK := before.Paths[path]
		right, rightOK := after.Paths[path]
		if !leftOK || !rightOK || !reflect.DeepEqual(left, right) {
			differences = append(differences, path)
		}
	}
	return differences
}

func strictBindFailurePresence(ctx context.Context, t *harness.T, path string) (bool, error) {
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return false, err
	}
	probe, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	absent := probe.Status == http.StatusNotFound && (get.Status == http.StatusNotFound || get.Status == http.StatusMethodNotAllowed)
	return !absent, nil
}

func strictBindFailureBaseSetup(ctx context.Context, state *strictBindFailureState) error {
	t := state.base.t
	if err := t.Fixtures.MKCOL(ctx, state.base.root); err != nil {
		exists, checkErr := strictBindFailurePresence(ctx, t, state.base.root)
		if checkErr != nil {
			return errors.Join(err, checkErr)
		}
		if exists {
			state.base.rootCreated = true
			t.Fixtures.Track(state.base.root)
			t.Errorf("root MKCOL refusal created or mutated %s", state.base.root)
		}
		return err
	}
	state.base.rootCreated = true
	if err := putText(ctx, t, state.base.sentinel, "unrelated-sentinel"); err != nil {
		exists, checkErr := strictBindFailurePresence(ctx, t, state.base.sentinel)
		if checkErr != nil {
			return errors.Join(err, checkErr)
		}
		if exists {
			t.Fixtures.Track(state.base.sentinel)
			state.base.generated = append(state.base.generated, state.base.sentinel)
			t.Errorf("sentinel PUT refusal created or mutated %s", state.base.sentinel)
		}
		return err
	}
	state.base.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, state.base.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	state.baseFixture = strictBindFailureBaseFixture(state)
	state.baseFixture.mark("root", true)
	state.baseFixture.mark("sentinel", true)
	baseline, err := strictBindFailureCapture(ctx, state.baseFixture)
	if err != nil {
		return err
	}
	if err := strictBindFailureCheckFixture(t, state.baseFixture, baseline); err != nil {
		return err
	}
	state.baseline = baseline
	state.baselineReady = true
	return nil
}

func strictBindFailureCompareBaseline(ctx context.Context, state *strictBindFailureState) error {
	if !state.baselineReady {
		return nil
	}
	current, err := strictBindFailureCapture(ctx, state.baseFixture)
	if err != nil {
		return err
	}
	if differences := strictBindFailureDiff(state.baseline, current); len(differences) != 0 {
		return fmt.Errorf("original baseline changed: %s", strings.Join(differences, "; "))
	}
	return nil
}

func strictBindFailureProfileCleanup(ctx context.Context, state *strictBindFailureState) error {
	fixture := state.current
	if fixture == nil {
		return nil
	}
	t := state.base.t
	var errs []error
	if fixture.cycleParent != "" {
		body := strictBindFailureBody("UNBIND", strictBindFailureBodyValid, fixture.cycleSegment, "")
		response, err := t.Fixtures.RequestNoRedirect(ctx, "UNBIND", fixture.cycleParent, body, map[string]string{"DAV": "bind", "Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			errs = append(errs, err)
		} else if response.Status != http.StatusOK && response.Status != http.StatusNoContent && response.Status != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("cycle cleanup UNBIND returned HTTP %d", response.Status))
		}
	}
	paths := make([]string, 0, len(fixture.locks))
	for path := range fixture.locks {
		paths = append(paths, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		tokens := make([]string, 0, len(fixture.locks[path]))
		for token := range fixture.locks[path] {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			response, err := t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			switch response.Status {
			case http.StatusOK, http.StatusNoContent, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed:
			default:
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, response.Status))
			}
		}
	}
	generated := append([]string(nil), state.base.generated...)
	sort.Sort(sort.Reverse(sort.StringSlice(generated)))
	for _, path := range generated {
		if err := strictHeaderDelete(ctx, state.base, path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range generated {
		if err := strictHeaderCleanupAbsent(ctx, state.base, path); err != nil {
			errs = append(errs, err)
		}
	}
	if err := strictBindFailureCompareBaseline(ctx, state); err != nil {
		if len(errs) == 0 {
			t.Errorf("profile cleanup changed baseline: %v", err)
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		state.base.generated = nil
		fixture.locks = map[string]map[string]bool{}
	}
	return errors.Join(errs...)
}

func strictBindFailureFinalCleanup(ctx context.Context, state *strictBindFailureState) error {
	var errs []error
	if state.current != nil {
		if err := strictBindFailureProfileCleanup(ctx, state); err != nil {
			errs = append(errs, err)
		}
	}
	if err := strictBindFailureCompareBaseline(ctx, state); err != nil {
		state.base.t.Errorf("final baseline comparison failed: %v", err)
		errs = append(errs, err)
	}
	if state.base.sentinelCreated {
		if err := strictHeaderDelete(ctx, state.base, state.base.sentinel); err != nil {
			errs = append(errs, err)
		}
		if err := strictHeaderCleanupAbsent(ctx, state.base, state.base.sentinel); err != nil {
			errs = append(errs, err)
		}
	}
	if state.base.rootCreated {
		if err := strictHeaderDelete(ctx, state.base, state.base.root); err != nil {
			errs = append(errs, err)
		}
		if err := strictHeaderCleanupAbsent(ctx, state.base, state.base.root); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
