package groups

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictHeaderCopyMoveCaseID = "19b.4-invalid-overwrite-depth"

type strictHeaderProbe struct {
	name                string
	method              string
	header              string
	value               string
	collection          bool
	destinationExisting bool
	positive            bool
	collectionControl   bool
}

type strictHeaderPathState struct {
	GETStatus      int
	Body           string
	ETag           string
	PropfindStatus int
	ResourceType   strictLivePropertyValue
	Marker         strictLivePropertyValue
	MembersStatus  int
	Members        []string
}

type strictHeaderSnapshot struct {
	Paths map[string]strictHeaderPathState
}

type strictHeaderFixture struct {
	probe         strictHeaderProbe
	col           string
	source        string
	destination   string
	paths         []string
	collections   []string
	bodyPaths     map[string]bool
	existing      map[string]bool
	sourcePaths   []string
	destinationOf map[string]string
}

type strictHeaderRunState struct {
	t               *harness.T
	root            string
	sentinel        string
	rootCreated     bool
	sentinelCreated bool
	generated       []string
	baseline        strictHeaderSnapshot
	baselineReady   bool
	baselinePaths   []string
	baselineCols    []string
	baselineBodies  map[string]bool
}

func strictHeaderProbeList() []strictHeaderProbe {
	var probes []strictHeaderProbe
	overwrite := []struct {
		name  string
		value string
	}{
		{name: "lower-t", value: "t"},
		{name: "numeric-zero", value: "0"},
		{name: "long-true", value: "TRUE"},
		{name: "empty", value: ""},
	}
	for _, method := range []string{"COPY", "MOVE"} {
		for i, probe := range overwrite {
			probes = append(probes, strictHeaderProbe{
				name:                strings.ToLower(method) + "-overwrite-" + probe.name,
				method:              method,
				header:              "Overwrite",
				value:               probe.value,
				collection:          i%2 == 1,
				destinationExisting: i == 2 || i == 3,
			})
		}
	}
	copyDepth := []struct {
		name  string
		value string
	}{
		{name: "one", value: "1"},
		{name: "two", value: "2"},
		{name: "empty", value: ""},
		{name: "infinite", value: "infinite"},
	}
	for i, probe := range copyDepth {
		probes = append(probes, strictHeaderProbe{
			name:                "copy-collection-depth-" + probe.name,
			method:              "COPY",
			header:              "Depth",
			value:               probe.value,
			collection:          true,
			destinationExisting: i%2 == 0,
		})
	}
	moveDepth := []struct {
		name  string
		value string
	}{
		{name: "zero", value: "0"},
		{name: "one", value: "1"},
		{name: "two", value: "2"},
		{name: "empty", value: ""},
		{name: "infinite", value: "infinite"},
	}
	for i, probe := range moveDepth {
		probes = append(probes, strictHeaderProbe{
			name:                "move-collection-depth-" + probe.name,
			method:              "MOVE",
			header:              "Depth",
			value:               probe.value,
			collection:          true,
			destinationExisting: i%2 == 0,
		})
	}
	for _, method := range []string{"COPY", "MOVE"} {
		for _, probe := range []struct {
			name  string
			value string
		}{
			{name: "zero", value: "0"},
			{name: "one", value: "1"},
			{name: "infinity", value: "infinity"},
			{name: "invalid", value: "bogus"},
		} {
			probes = append(probes, strictHeaderProbe{
				name:     strings.ToLower(method) + "-resource-depth-ignored-" + probe.name,
				method:   method,
				header:   "Depth",
				value:    probe.value,
				positive: true,
			})
		}
	}
	probes = append(probes,
		strictHeaderProbe{name: "valid-copy-collection-zero", method: "COPY", header: "Depth", value: "0", collection: true, positive: true, collectionControl: true},
		strictHeaderProbe{name: "valid-copy-collection-infinity", method: "COPY", header: "Depth", value: "infinity", collection: true, positive: true, collectionControl: true},
		strictHeaderProbe{name: "valid-move-collection-infinity", method: "MOVE", header: "Depth", value: "infinity", collection: true, positive: true, collectionControl: true},
	)
	return probes
}

func strictHeaderMembers(respBody []byte, status int, path string) ([]string, int, error) {
	if status != 207 {
		return nil, status, nil
	}
	ms, err := dav.ParseMultistatus(respBody)
	if err != nil {
		return nil, status, err
	}
	members := make([]string, 0, len(ms.Responses))
	for _, response := range ms.Responses {
		members = append(members, strictHrefPath(response.Href))
	}
	sort.Strings(members)
	return members, status, nil
}

func strictHeaderCapture(ctx context.Context, t *harness.T, fixture *strictHeaderFixture) (strictHeaderSnapshot, error) {
	snapshot := strictHeaderSnapshot{Paths: map[string]strictHeaderPathState{}}
	collectionSet := map[string]bool{}
	for _, path := range fixture.collections {
		collectionSet[path] = true
	}
	for _, path := range fixture.paths {
		state := strictHeaderPathState{}
		if fixture.bodyPaths[path] {
			get, err := t.Fixtures.GET(ctx, path)
			if err != nil {
				return snapshot, err
			}
			state.GETStatus = get.Status
			state.Body = string(get.Body)
			state.ETag = get.Headers.Get("ETag")
		}
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>", `<X:marker xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
		if err != nil {
			return snapshot, err
		}
		state.PropfindStatus = propfind.Status
		if propfind.Status == 207 {
			root, err := strictParseXML(propfind.Body)
			if err != nil {
				return snapshot, fmt.Errorf("PROPFIND %s: %w", path, err)
			}
			response := strictXMLResponse(root, path)
			if response == nil {
				return snapshot, fmt.Errorf("PROPFIND %s omitted its response", path)
			}
			state.ResourceType = strictLiveProperty(response, davNamespace, "resourcetype")
			state.Marker = strictLiveProperty(response, testNamespace, "marker")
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

func strictHeaderValidateFixture(t *harness.T, fixture *strictHeaderFixture, snapshot strictHeaderSnapshot, label string) {
	for _, path := range fixture.paths {
		state := snapshot.Paths[path]
		if fixture.existing[path] {
			if state.PropfindStatus != 207 {
				t.Errorf("%s fixture %s PROPFIND status %d, want 207", label, path, state.PropfindStatus)
			}
			if fixture.bodyPaths[path] && state.GETStatus != 200 {
				t.Errorf("%s fixture %s GET status %d, want 200", label, path, state.GETStatus)
			}
		} else {
			if state.PropfindStatus != 404 {
				t.Errorf("%s fixture %s PROPFIND status %d, want 404", label, path, state.PropfindStatus)
			}
			if fixture.bodyPaths[path] && state.GETStatus != 404 {
				t.Errorf("%s fixture %s GET status %d, want 404", label, path, state.GETStatus)
			}
		}
	}
}

func strictHeaderDiff(before, after strictHeaderSnapshot) []string {
	var differences []string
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
	for _, path := range ordered {
		left, leftOK := before.Paths[path]
		right, rightOK := after.Paths[path]
		if !leftOK || !rightOK {
			differences = append(differences, path+" presence")
			continue
		}
		if left.GETStatus != right.GETStatus || left.Body != right.Body || left.ETag != right.ETag {
			differences = append(differences, path+" GET/body/ETag")
		}
		if left.PropfindStatus != right.PropfindStatus || !reflect.DeepEqual(left.ResourceType, right.ResourceType) || !reflect.DeepEqual(left.Marker, right.Marker) {
			differences = append(differences, path+" properties")
		}
		if left.MembersStatus != right.MembersStatus || !reflect.DeepEqual(left.Members, right.Members) {
			differences = append(differences, path+" namespace")
		}
	}
	return differences
}

func strictHeaderSetupFixture(ctx context.Context, t *harness.T, root string, probe strictHeaderProbe) (*strictHeaderFixture, error) {
	fixture := &strictHeaderFixture{
		probe:         probe,
		col:           root + "/" + probe.name,
		bodyPaths:     map[string]bool{},
		existing:      map[string]bool{},
		destinationOf: map[string]string{},
	}
	fixture.source = fixture.col + "/source"
	fixture.destination = fixture.col + "/destination"
	if !probe.collection {
		fixture.source += ".txt"
		fixture.destination += ".txt"
	}
	if err := t.Fixtures.MKCOL(ctx, fixture.col); err != nil {
		return fixture, err
	}
	fixture.paths = []string{fixture.col}
	fixture.collections = []string{fixture.col}
	fixture.existing[fixture.col] = true
	if !probe.collection {
		fixture.paths = append(fixture.paths, fixture.source, fixture.destination)
		fixture.bodyPaths[fixture.source] = true
		fixture.bodyPaths[fixture.destination] = true
		fixture.existing[fixture.source] = true
		fixture.existing[fixture.destination] = probe.destinationExisting
		fixture.sourcePaths = []string{fixture.source}
		fixture.destinationOf[fixture.source] = fixture.destination
		if err := putText(ctx, t, fixture.source, "source-"+probe.name); err != nil {
			return fixture, err
		}
		if !strictSetDeadProperty(ctx, t, fixture.source, "marker", "source-"+probe.name) {
			return fixture, fmt.Errorf("set source marker on %s", fixture.source)
		}
		if probe.destinationExisting {
			if err := putText(ctx, t, fixture.destination, "destination-original-"+probe.name); err != nil {
				return fixture, err
			}
			if !strictSetDeadProperty(ctx, t, fixture.destination, "marker", "destination-"+probe.name) {
				return fixture, fmt.Errorf("set destination marker on %s", fixture.destination)
			}
		}
		return fixture, nil
	}
	sourceChild := fixture.source + "/child.txt"
	sourceNested := fixture.source + "/nested"
	sourceDeep := sourceNested + "/deep.txt"
	destinationChild := fixture.destination + "/child.txt"
	destinationNested := fixture.destination + "/nested"
	destinationDeep := destinationNested + "/deep.txt"
	destinationOld := fixture.destination + "/old.txt"
	fixture.paths = append(fixture.paths,
		fixture.source, sourceChild, sourceNested, sourceDeep,
		fixture.destination, destinationChild, destinationNested, destinationDeep, destinationOld,
	)
	fixture.collections = append(fixture.collections, fixture.source, sourceNested, fixture.destination, destinationNested)
	fixture.bodyPaths[sourceChild] = true
	fixture.bodyPaths[sourceDeep] = true
	fixture.bodyPaths[destinationChild] = true
	fixture.bodyPaths[destinationDeep] = true
	fixture.bodyPaths[destinationOld] = true
	fixture.existing[fixture.source] = true
	fixture.existing[sourceChild] = true
	fixture.existing[sourceNested] = true
	fixture.existing[sourceDeep] = true
	fixture.existing[fixture.destination] = probe.destinationExisting
	fixture.existing[destinationOld] = probe.destinationExisting
	fixture.sourcePaths = []string{fixture.source, sourceChild, sourceNested, sourceDeep}
	fixture.destinationOf[fixture.source] = fixture.destination
	fixture.destinationOf[sourceChild] = destinationChild
	fixture.destinationOf[sourceNested] = destinationNested
	fixture.destinationOf[sourceDeep] = destinationDeep
	for _, path := range []string{fixture.source, sourceNested} {
		if err := t.Fixtures.MKCOL(ctx, path); err != nil {
			return fixture, err
		}
	}
	for _, path := range []string{sourceChild, sourceDeep} {
		if err := putText(ctx, t, path, "source-body-"+probe.name+"-"+path); err != nil {
			return fixture, err
		}
	}
	for _, path := range []string{fixture.source, sourceDeep} {
		if !strictSetDeadProperty(ctx, t, path, "marker", "source-marker-"+probe.name+"-"+path) {
			return fixture, fmt.Errorf("set source marker on %s", path)
		}
	}
	if probe.destinationExisting {
		if err := t.Fixtures.MKCOL(ctx, fixture.destination); err != nil {
			return fixture, err
		}
		if err := putText(ctx, t, destinationOld, "destination-original-"+probe.name); err != nil {
			return fixture, err
		}
		for _, path := range []string{fixture.destination, destinationOld} {
			if !strictSetDeadProperty(ctx, t, path, "marker", "destination-marker-"+probe.name+"-"+path) {
				return fixture, fmt.Errorf("set destination marker on %s", path)
			}
		}
	}
	return fixture, nil
}

func strictHeaderExpectedMembers(before []string, source, destination, method string) []string {
	members := map[string]bool{}
	for _, member := range before {
		if method == "MOVE" && member == strictHrefPath("/"+source) {
			continue
		}
		members[member] = true
	}
	members[strictHrefPath("/"+destination)] = true
	ordered := make([]string, 0, len(members))
	for member := range members {
		ordered = append(ordered, member)
	}
	sort.Strings(ordered)
	return ordered
}

func strictHeaderCheckMarker(t *harness.T, label, method string, source, destination strictHeaderPathState) {
	if source.Marker.Status != 200 {
		return
	}
	if method == "MOVE" {
		if destination.Marker.Status != 200 || destination.Marker.Text != source.Marker.Text {
			t.Errorf("%s MOVE marker = status %d value %q, want status 200 value %q", label, destination.Marker.Status, destination.Marker.Text, source.Marker.Text)
		}
		return
	}
	if destination.Marker.Status != 200 || destination.Marker.Text != source.Marker.Text {
		t.Notef("SHOULD: %s COPY did not preserve marker property", label)
	}
}

func strictHeaderCheckPositive(t *harness.T, fixture *strictHeaderFixture, before, after strictHeaderSnapshot) {
	probe := fixture.probe
	label := probe.name
	sourceRootBefore := before.Paths[fixture.source]
	destinationAfter := after.Paths[fixture.destination]
	if probe.method == "COPY" {
		for _, path := range fixture.sourcePaths {
			if !reflect.DeepEqual(before.Paths[path], after.Paths[path]) {
				t.Errorf("%s COPY changed source path %s", label, path)
			}
		}
	} else {
		for _, path := range fixture.sourcePaths {
			state := after.Paths[path]
			if state.PropfindStatus != 404 || fixture.bodyPaths[path] && state.GETStatus != 404 {
				t.Errorf("%s MOVE source %s remains: GET %d PROPFIND %d", label, path, state.GETStatus, state.PropfindStatus)
			}
		}
	}
	if !probe.collection {
		if destinationAfter.GETStatus != 200 || destinationAfter.Body != sourceRootBefore.Body {
			t.Errorf("%s destination GET/body = %d/%q, want 200/%q", label, destinationAfter.GETStatus, destinationAfter.Body, sourceRootBefore.Body)
		}
		if destinationAfter.ResourceType.Status != 200 || destinationAfter.ResourceType.Collection {
			t.Errorf("%s destination resourcetype is not a non-collection", label)
		}
		strictHeaderCheckMarker(t, label, probe.method, sourceRootBefore, destinationAfter)
	} else if probe.collectionControl && probe.value == "0" {
		if destinationAfter.PropfindStatus != 207 || destinationAfter.ResourceType.Status != 200 || !destinationAfter.ResourceType.Collection {
			t.Errorf("%s Depth:0 destination is not a collection", label)
		}
		strictHeaderCheckMarker(t, label, probe.method, sourceRootBefore, destinationAfter)
		for _, source := range fixture.sourcePaths[1:] {
			destination := fixture.destinationOf[source]
			state := after.Paths[destination]
			if state.PropfindStatus != 404 || state.MembersStatus != 0 && state.MembersStatus != 404 {
				t.Errorf("%s Depth:0 copied descendant %s: PROPFIND %d members %d", label, destination, state.PropfindStatus, state.MembersStatus)
			}
		}
	} else {
		for _, source := range fixture.sourcePaths {
			destination := fixture.destinationOf[source]
			sourceBefore := before.Paths[source]
			destinationState := after.Paths[destination]
			if destinationState.PropfindStatus != 207 || destinationState.ResourceType.Status != 200 || destinationState.ResourceType.Collection != sourceBefore.ResourceType.Collection {
				t.Errorf("%s destination %s has wrong existence or resourcetype", label, destination)
			}
			if fixture.bodyPaths[source] && fixture.bodyPaths[destination] && (destinationState.GETStatus != 200 || destinationState.Body != sourceBefore.Body) {
				t.Errorf("%s destination %s GET/body = %d/%q, want 200/%q", label, destination, destinationState.GETStatus, destinationState.Body, sourceBefore.Body)
			}
			strictHeaderCheckMarker(t, label+" "+destination, probe.method, sourceBefore, destinationState)
			if sourceBefore.MembersStatus == 207 {
				want := []string{}
				for _, member := range sourceBefore.Members {
					relative := strings.TrimPrefix(member, strictHrefPath("/"+fixture.source))
					want = append(want, strictHrefPath("/"+fixture.destination+relative))
				}
				sort.Strings(want)
				if !reflect.DeepEqual(destinationState.Members, want) {
					t.Errorf("%s destination members %v, want %v", label, destinationState.Members, want)
				}
			}
		}
	}
	wantMembers := strictHeaderExpectedMembers(before.Paths[fixture.col].Members, fixture.source, fixture.destination, probe.method)
	if got := after.Paths[fixture.col].Members; !reflect.DeepEqual(got, wantMembers) {
		t.Errorf("%s root members = %v, want %v", label, got, wantMembers)
	}
}

func strictHeaderRunProbe(ctx context.Context, t *harness.T, root string, probe strictHeaderProbe) error {
	fixture, err := strictHeaderSetupFixture(ctx, t, root, probe)
	if err != nil {
		return err
	}
	before, err := strictHeaderCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	strictHeaderValidateFixture(t, fixture, before, probe.name+" before")
	headers := map[string]string{
		"Destination": t.Client.Root() + "/" + fixture.destination,
		probe.header:  probe.value,
	}
	if probe.header != "Overwrite" {
		if probe.positive {
			headers["Overwrite"] = "F"
		} else {
			headers["Overwrite"] = "T"
		}
	}
	resp, err := t.Fixtures.Request(ctx, probe.method, fixture.source, nil, headers)
	if err != nil {
		return err
	}
	if probe.positive {
		strictExpectStatus(t, probe.name+" valid control", resp, 201)
	} else {
		strictNoteStatus(t, probe.name+" invalid "+probe.header, resp)
		if resp.Status >= 200 && resp.Status < 300 {
			t.Errorf("%s accepted invalid %s value %q with HTTP %d", probe.name, probe.header, probe.value, resp.Status)
		}
	}
	after, err := strictHeaderCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	if probe.positive {
		strictHeaderCheckPositive(t, fixture, before, after)
	} else if differences := strictHeaderDiff(before, after); len(differences) != 0 {
		t.Errorf("%s changed source/destination bytes, properties, or namespace after rejection: %s", probe.name, strings.Join(differences, "; "))
	}
	return nil
}

func strictHeaderDelete(ctx context.Context, state *strictHeaderRunState, path string) error {
	resp, err := state.t.Fixtures.Request(ctx, "DELETE", path, nil, nil)
	if err != nil {
		return err
	}
	if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
		return fmt.Errorf("cleanup DELETE %s returned HTTP %d", path, resp.Status)
	}
	return nil
}

func strictHeaderCleanupAbsent(ctx context.Context, state *strictHeaderRunState, path string) error {
	get, err := state.t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if get.Status == 404 {
		return nil
	}
	probe, err := state.t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	if probe.Status != 404 {
		return fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d", path, get.Status, probe.Status)
	}
	return nil
}

func strictHeaderCleanup(ctx context.Context, state *strictHeaderRunState) error {
	if !state.rootCreated {
		return nil
	}
	var errs []error
	paths := append([]string(nil), state.generated...)
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		if err := strictHeaderDelete(ctx, state, path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range paths {
		if err := strictHeaderCleanupAbsent(ctx, state, path); err != nil {
			errs = append(errs, err)
		}
	}
	if state.sentinelCreated {
		if state.baselineReady {
			fixture := &strictHeaderFixture{paths: state.baselinePaths, collections: state.baselineCols, bodyPaths: state.baselineBodies}
			current, err := strictHeaderCapture(ctx, state.t, fixture)
			if err != nil {
				errs = append(errs, err)
			} else if differences := strictHeaderDiff(state.baseline, current); len(differences) != 0 {
				errs = append(errs, fmt.Errorf("original baseline changed: %s", strings.Join(differences, "; ")))
			}
		}
		if err := strictHeaderDelete(ctx, state, state.sentinel); err != nil {
			errs = append(errs, err)
		}
		if err := strictHeaderCleanupAbsent(ctx, state, state.sentinel); err != nil {
			errs = append(errs, err)
		}
	}
	if err := strictHeaderDelete(ctx, state, state.root); err != nil {
		errs = append(errs, err)
	}
	if err := strictHeaderCleanupAbsent(ctx, state, state.root); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func runStrictHeaderCopyMove(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictHeaderRunState{t: t, root: davCol(t, "col-19b-4")}
	state.sentinel = state.root + "/sentinel.txt"
	defer func() {
		runErr = errors.Join(runErr, strictHeaderCleanup(ctx, state))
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
	state.baselinePaths = []string{state.root, state.sentinel}
	state.baselineCols = []string{state.root}
	state.baselineBodies = map[string]bool{state.sentinel: true}
	baselineFixture := &strictHeaderFixture{paths: state.baselinePaths, collections: state.baselineCols, bodyPaths: state.baselineBodies}
	var err error
	state.baseline, err = strictHeaderCapture(ctx, t, baselineFixture)
	if err != nil {
		return err
	}
	state.baselineReady = true
	probes := strictHeaderProbeList()
	for _, probe := range probes {
		state.generated = append(state.generated, state.root+"/"+probe.name)
		if err := strictHeaderRunProbe(ctx, t, state.root, probe); err != nil {
			return err
		}
	}
	t.Notef("verified %d invalid Overwrite/Depth and valid control probes with actual statuses and complete fixture-state comparisons", len(probes))
	return nil
}
