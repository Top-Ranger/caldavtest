package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictLivePropertyCopyMoveCaseID = "19b.3-live-property-copy-move-matrix"

var strictLivePropertyNames = []string{
	"creationdate",
	"displayname",
	"getcontentlanguage",
	"getcontentlength",
	"getcontenttype",
	"getetag",
	"getlastmodified",
	"lockdiscovery",
	"resourcetype",
	"supportedlock",
}

type strictLivePropertyValue struct {
	Status       int
	Text         string
	Canonical    string
	Collection   bool
	MixedContent bool
	Tokens       []string
}

type strictLiveProperties struct {
	Values map[string]strictLivePropertyValue
}

type strictLiveGET struct {
	Status          int
	Body            string
	ContentLanguage string
	ContentLength   string
	ContentType     string
	ETag            string
	LastModified    string
}

type strictLiveSnapshot struct {
	Properties strictLiveProperties
	GET        strictLiveGET
}

type strictLiveCopyMoveScenario struct {
	name       string
	method     string
	depth      string
	collection bool
}

type strictLiveCopyMoveNode struct {
	source      string
	destination string
	collection  bool
}

type strictLiveCopyMoveState struct {
	t               *harness.T
	root            string
	sentinel        string
	rootCreated     bool
	sentinelCreated bool
	generated       []string
	locks           map[string]map[string]bool
	baseline        strictLiveSnapshot
	baselineMembers []string
}

func strictLivePropertyKey(space, local string) string {
	return space + " " + local
}

func strictLiveEscape(value string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(value))
	return out.String()
}

func strictLiveCanonical(node *strictXMLNode) string {
	if node == nil {
		return ""
	}
	var out strings.Builder
	out.WriteString("<")
	out.WriteString(strconv.Quote(node.Name.Space))
	out.WriteString(" ")
	out.WriteString(strconv.Quote(node.Name.Local))
	attrs := append([]xml.Attr(nil), node.Attr...)
	sort.Slice(attrs, func(i, j int) bool {
		if attrs[i].Name.Space != attrs[j].Name.Space {
			return attrs[i].Name.Space < attrs[j].Name.Space
		}
		if attrs[i].Name.Local != attrs[j].Name.Local {
			return attrs[i].Name.Local < attrs[j].Name.Local
		}
		return attrs[i].Value < attrs[j].Value
	})
	for _, attr := range attrs {
		out.WriteString(" ")
		out.WriteString(strconv.Quote(attr.Name.Space))
		out.WriteString(" ")
		out.WriteString(strconv.Quote(attr.Name.Local))
		out.WriteString("=")
		out.WriteString(strconv.Quote(attr.Value))
	}
	out.WriteString(">")
	out.WriteString(strconv.Quote(node.Text))
	for _, child := range node.Children {
		out.WriteString(strictLiveCanonical(child))
	}
	out.WriteString(">")
	return out.String()
}

func strictLiveProperty(response *strictXMLNode, space, local string) strictLivePropertyValue {
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			continue
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, node := range strictXMLChildren(prop, space, local) {
			value := strictLivePropertyValue{
				Status:       status,
				Text:         strictXMLText(node),
				Canonical:    strictLiveCanonical(node),
				MixedContent: strings.TrimSpace(node.Text) != "",
			}
			if space == davNamespace && local == "resourcetype" {
				value.Collection = strictXMLFirst(node, davNamespace, "collection") != nil
			}
			if space == davNamespace && local == "lockdiscovery" {
				for _, active := range strictXMLChildren(node, davNamespace, "activelock") {
					locktoken := strictXMLFirst(active, davNamespace, "locktoken")
					token := strictXMLText(strictXMLFirst(locktoken, davNamespace, "href"))
					if token != "" {
						value.Tokens = append(value.Tokens, token)
					}
				}
				sort.Strings(value.Tokens)
			}
			return value
		}
	}
	return strictLivePropertyValue{}
}

func strictLiveReadProperties(ctx context.Context, t *harness.T, path, label string) strictLiveProperties {
	props := ""
	for _, name := range strictLivePropertyNames {
		props += "<D:" + name + "/>"
	}
	props += `<X:dead xmlns:X="` + testNamespace + `"/>`
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props), map[string]string{"Depth": "0"})
	if err != nil {
		t.Errorf("%s PROPFIND: %v", label, err)
		return strictLiveProperties{}
	}
	if !strictExpectStatus(t, label+" PROPFIND", resp, 207) {
		return strictLiveProperties{}
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s malformed multistatus: %v", label, err)
		return strictLiveProperties{}
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s multistatus missing %s", label, path)
		return strictLiveProperties{}
	}
	values := map[string]strictLivePropertyValue{}
	for _, name := range strictLivePropertyNames {
		values[strictLivePropertyKey(davNamespace, name)] = strictLiveProperty(response, davNamespace, name)
	}
	values[strictLivePropertyKey(testNamespace, "dead")] = strictLiveProperty(response, testNamespace, "dead")
	return strictLiveProperties{Values: values}
}

func strictLiveReadGET(ctx context.Context, t *harness.T, path, label string, required bool) strictLiveGET {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Errorf("%s GET: %v", label, err)
		return strictLiveGET{}
	}
	get := strictLiveGET{
		Status:          resp.Status,
		Body:            string(resp.Body),
		ContentLanguage: resp.Headers.Get("Content-Language"),
		ContentLength:   resp.Headers.Get("Content-Length"),
		ContentType:     resp.Headers.Get("Content-Type"),
		ETag:            resp.Headers.Get("ETag"),
		LastModified:    resp.Headers.Get("Last-Modified"),
	}
	if resp.Status != 200 {
		if required {
			t.Errorf("%s GET status %d, want 200", label, resp.Status)
		} else {
			t.Notef("%s GET returned HTTP %d; collection GET metadata comparison is reduced", label, resp.Status)
		}
	}
	return get
}

func strictLiveRead(ctx context.Context, t *harness.T, path, label string, getRequired bool) strictLiveSnapshot {
	return strictLiveSnapshot{
		Properties: strictLiveReadProperties(ctx, t, path, label),
		GET:        strictLiveReadGET(ctx, t, path, label, getRequired),
	}
}

func strictLiveValue(properties strictLiveProperties, space, local string) strictLivePropertyValue {
	return properties.Values[strictLivePropertyKey(space, local)]
}

func strictLiveExpectMissing(ctx context.Context, t *harness.T, path, label string) {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Errorf("%s GET: %v", label, err)
		return
	}
	if resp.Status == 404 {
		return
	}
	t.Errorf("%s remains after %s: GET status %d, want 404", path, label, resp.Status)
}

func strictLiveSetSourceProperties(ctx context.Context, t *harness.T, path, value string) {
	body := dav.PropPatchSetBody(
		"<D:displayname>"+strictLiveEscape(value)+"</D:displayname>",
		"<D:getcontentlanguage>en</D:getcontentlanguage>",
		`<X:dead xmlns:X="`+testNamespace+`">`+strictLiveEscape(value)+`</X:dead>`,
	)
	resp, err := t.Fixtures.Request(ctx, "PROPPATCH", path, body, nil)
	if err != nil {
		t.Errorf("PROPPATCH %s: %v", path, err)
		return
	}
	ms := t.ExpectMultistatus(resp)
	response := strictResponse(t, ms, path, "PROPPATCH "+path)
	if response == nil {
		return
	}
	for _, property := range []struct {
		space string
		local string
	}{
		{davNamespace, "displayname"},
		{davNamespace, "getcontentlanguage"},
		{testNamespace, "dead"},
	} {
		ps := strictPropstat(response, property.space, property.local)
		status := 0
		if ps != nil {
			status, _ = dav.StatusCode(ps.Status)
		}
		if status == 200 {
			continue
		}
		t.Notef("PROPPATCH %s: {%s}%s status %d; preservation coverage is reduced", path, property.space, property.local, status)
	}
}

func strictLiveLock(ctx context.Context, state *strictLiveCopyMoveState, path, label string) string {
	t := state.t
	resp, err := t.Fixtures.Request(ctx, "LOCK", path, dav.LockBody("caldavtest", 120), map[string]string{"Depth": "0"})
	if err != nil {
		t.Notef("%s LOCK failed: %v; lock-specific COPY/MOVE coverage is reduced", label, err)
		return ""
	}
	if resp.Status != 200 {
		t.Notef("%s LOCK returned HTTP %d; lock-specific COPY/MOVE coverage is reduced", label, resp.Status)
		return ""
	}
	token := lockToken(resp.Body)
	if token == "" {
		token = strings.Trim(strings.TrimSpace(resp.Headers.Get("Lock-Token")), "<>")
	}
	if token == "" {
		t.Notef("%s LOCK returned no token; lock-specific COPY/MOVE coverage is reduced", label)
		return ""
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
	return token
}

func strictLiveUnlock(ctx context.Context, state *strictLiveCopyMoveState, path, token string) error {
	resp, err := state.t.Fixtures.Request(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
	if err != nil {
		return err
	}
	delete(state.locks[path], token)
	if resp.Status < 200 || resp.Status >= 300 {
		return fmt.Errorf("UNLOCK %s returned HTTP %d", path, resp.Status)
	}
	return nil
}

func strictLiveNotePreserved(t *harness.T, label, name string, source, destination strictLivePropertyValue) {
	if source.Status != 200 {
		t.Notef("%s source DAV:%s is absent; value-preservation coverage is reduced", label, name)
		return
	}
	if destination.Status != 200 {
		t.Notef("SHOULD: %s destination DAV:%s is absent instead of behaving as a live property", label, name)
		return
	}
	if source.Text != destination.Text {
		t.Notef("SHOULD: %s DAV:%s value changed from %q to %q", label, name, source.Text, destination.Text)
	}
}

func strictLiveCheckComputed(t *harness.T, label string, snapshot strictLiveSnapshot) {
	get := snapshot.GET
	if get.Status != 200 {
		return
	}
	for _, property := range []struct {
		name   string
		header string
	}{
		{"getcontentlanguage", get.ContentLanguage},
		{"getcontentlength", get.ContentLength},
		{"getcontenttype", get.ContentType},
		{"getetag", get.ETag},
		{"getlastmodified", get.LastModified},
	} {
		if property.header == "" {
			t.Notef("%s GET omitted %s; DAV:%s conditional comparison is reduced", label, property.name, property.name)
			continue
		}
		value := strictLiveValue(snapshot.Properties, davNamespace, property.name)
		if value.Status != 200 {
			t.Errorf("%s GET returned %s but DAV:%s status is %d, want 200", label, property.name, property.name, value.Status)
			continue
		}
		if property.name == "getcontentlength" {
			got, err := strconv.ParseInt(value.Text, 10, 64)
			want, headerErr := strconv.ParseInt(property.header, 10, 64)
			if err != nil || headerErr != nil || got != want {
				t.Errorf("%s DAV:getcontentlength = %q, GET Content-Length = %q", label, value.Text, property.header)
			}
			continue
		}
		if value.Text != property.header {
			t.Errorf("%s DAV:%s = %q, GET header = %q", label, property.name, value.Text, property.header)
		}
	}
}

func strictLiveCheckResourceType(t *harness.T, label string, properties strictLiveProperties, collection bool) {
	value := strictLiveValue(properties, davNamespace, "resourcetype")
	if value.Status != 200 {
		t.Errorf("%s DAV:resourcetype status %d, want 200", label, value.Status)
		return
	}
	if value.MixedContent {
		t.Errorf("%s DAV:resourcetype contains text or mixed content", label)
	}
	if value.Collection != collection {
		t.Errorf("%s DAV:resourcetype collection = %t, want %t", label, value.Collection, collection)
	}
}

func strictLiveCheckSupportedLock(t *harness.T, label string, properties strictLiveProperties, locked bool) {
	value := strictLiveValue(properties, davNamespace, "supportedlock")
	if value.Status != 200 {
		t.Notef("%s DAV:supportedlock status %d; destination capability comparison is reduced", label, value.Status)
		return
	}
	if !strings.Contains(value.Canonical, `"lockentry"`) {
		if locked {
			t.Errorf("%s DAV:supportedlock has no DAV:lockentry after a successful exclusive write lock", label)
		} else {
			t.Notef("%s DAV:supportedlock has no DAV:lockentry; lock capability comparison is reduced", label)
		}
		return
	}
	if locked && (!strings.Contains(value.Canonical, `"exclusive"`) || !strings.Contains(value.Canonical, `"write"`)) {
		t.Errorf("%s DAV:supportedlock does not advertise the exclusive write lock that succeeded", label)
	}
}

func strictLiveCheckInitialDestination(state *strictLiveCopyMoveState, scenario strictLiveCopyMoveScenario, node strictLiveCopyMoveNode, source, destination strictLiveSnapshot, sourceToken string) {
	t := state.t
	label := scenario.name + " destination " + node.destination
	strictLiveCheckResourceType(t, label, destination.Properties, node.collection)
	strictLiveCheckComputed(t, label, destination)
	deadSource := strictLiveValue(source.Properties, testNamespace, "dead")
	deadDestination := strictLiveValue(destination.Properties, testNamespace, "dead")
	if scenario.method == "MOVE" {
		if deadSource.Status == 200 && (deadDestination.Status != 200 || deadDestination.Text != deadSource.Text) {
			t.Errorf("%s MOVE dead property = status %d value %q, want status 200 value %q", label, deadDestination.Status, deadDestination.Text, deadSource.Text)
		}
	} else if deadSource.Status == 200 && (deadDestination.Status != 200 || deadDestination.Text != deadSource.Text) {
		t.Notef("SHOULD: %s COPY did not duplicate the dead property", label)
	}
	creationSource := strictLiveValue(source.Properties, davNamespace, "creationdate")
	creationDestination := strictLiveValue(destination.Properties, davNamespace, "creationdate")
	if creationDestination.Status == 200 {
		if _, err := time.Parse(time.RFC3339, creationDestination.Text); err != nil {
			t.Errorf("%s DAV:creationdate = %q, want RFC 3339: %v", label, creationDestination.Text, err)
		}
	}
	if scenario.method == "MOVE" {
		strictLiveNotePreserved(t, label, "creationdate", creationSource, creationDestination)
	} else if creationSource.Status == 200 && creationDestination.Status != 200 {
		t.Notef("%s COPY destination DAV:creationdate is absent; re-initialization coverage is reduced", label)
	} else if creationSource.Status == 200 && creationDestination.Status == 200 && creationSource.Text == creationDestination.Text {
		t.Notef("SHOULD: %s COPY retained the source DAV:creationdate instead of re-initializing it", label)
	}
	for _, name := range []string{"displayname", "getcontentlanguage", "getcontenttype"} {
		strictLiveNotePreserved(t, label, name, strictLiveValue(source.Properties, davNamespace, name), strictLiveValue(destination.Properties, davNamespace, name))
	}
	lockDiscovery := strictLiveValue(destination.Properties, davNamespace, "lockdiscovery")
	if sourceToken != "" {
		for _, token := range lockDiscovery.Tokens {
			if token == sourceToken {
				t.Errorf("%s lockdiscovery contains source lock token %q; locks must not be copied or moved", label, token)
				if state.locks[node.destination] == nil {
					state.locks[node.destination] = map[string]bool{}
				}
				state.locks[node.destination][token] = true
			}
		}
	}
	if lockDiscovery.Status != 200 {
		t.Notef("%s DAV:lockdiscovery status %d; initial destination lock-state comparison is reduced", label, lockDiscovery.Status)
	}
	strictLiveCheckSupportedLock(t, label, destination.Properties, false)
	if !node.collection && source.GET.Status == 200 && destination.GET.Status == 200 && source.GET.Body != destination.GET.Body {
		t.Errorf("%s body does not match the source before mutation", label)
	}
}

func strictLiveMutateDestination(ctx context.Context, t *harness.T, scenario strictLiveCopyMoveScenario, node strictLiveCopyMoveNode, before strictLiveSnapshot) strictLiveSnapshot {
	if node.collection {
		return before
	}
	if strictLiveValue(before.Properties, davNamespace, "resourcetype").Status != 200 || before.GET.Status != 200 {
		return before
	}
	label := scenario.name + " mutated destination " + node.destination
	body := []byte("destination-mutated-" + scenario.name + "-" + node.destination)
	resp, err := t.Fixtures.Request(ctx, "PUT", node.destination, body, map[string]string{
		"Content-Type":     "application/octet-stream",
		"Content-Language": "fr",
	})
	if err != nil {
		t.Errorf("%s PUT: %v", label, err)
		return before
	}
	if !strictExpectStatus(t, label+" PUT", resp, 200, 204) {
		return before
	}
	after := strictLiveRead(ctx, t, node.destination, label, true)
	strictLiveCheckResourceType(t, label, after.Properties, false)
	strictLiveCheckComputed(t, label, after)
	length := strictLiveValue(after.Properties, davNamespace, "getcontentlength")
	if length.Status == 200 && length.Text != strconv.Itoa(len(body)) {
		t.Errorf("%s DAV:getcontentlength = %q after destination mutation, want %d", label, length.Text, len(body))
	}
	if before.GET.ETag != "" && after.GET.ETag == before.GET.ETag {
		t.Notef("%s destination ETag did not change after body mutation; liveness is established only by header/property agreement", label)
	}
	if before.GET.LastModified != "" && after.GET.LastModified == before.GET.LastModified {
		t.Notef("%s destination Last-Modified did not change after body mutation; timestamp resolution may be coarse", label)
	}
	strictLiveCheckSupportedLock(t, label, after.Properties, false)
	return after
}

func strictLiveCheckDestinationLock(ctx context.Context, state *strictLiveCopyMoveState, scenario strictLiveCopyMoveScenario, node strictLiveCopyMoveNode, sourceToken string, locking bool) error {
	if node.source == "" || !locking {
		return nil
	}
	t := state.t
	label := scenario.name + " destination lock " + node.destination
	token := strictLiveLock(ctx, state, node.destination, label)
	if token == "" {
		return nil
	}
	if token == sourceToken {
		t.Errorf("%s reused source lock token %q", label, token)
	}
	properties := strictLiveReadProperties(ctx, t, node.destination, label)
	discovery := strictLiveValue(properties, davNamespace, "lockdiscovery")
	if discovery.Status != 200 {
		t.Errorf("%s DAV:lockdiscovery status %d after LOCK, want 200", label, discovery.Status)
	} else {
		found := false
		for _, candidate := range discovery.Tokens {
			if candidate == token {
				found = true
			}
			if candidate == sourceToken && sourceToken != "" {
				t.Errorf("%s DAV:lockdiscovery retained source token %q", label, sourceToken)
			}
		}
		if !found {
			t.Errorf("%s DAV:lockdiscovery omitted new destination token %q", label, token)
		}
	}
	strictLiveCheckSupportedLock(t, label, properties, true)
	if err := strictLiveUnlock(ctx, state, node.destination, token); err != nil {
		return err
	}
	after := strictLiveReadProperties(ctx, t, node.destination, label+" after UNLOCK")
	discovery = strictLiveValue(after, davNamespace, "lockdiscovery")
	if discovery.Status == 200 {
		for _, candidate := range discovery.Tokens {
			if candidate == token {
				t.Errorf("%s DAV:lockdiscovery retained released token %q", label, token)
				if state.locks[node.destination] == nil {
					state.locks[node.destination] = map[string]bool{}
				}
				state.locks[node.destination][token] = true
			}
		}
	} else {
		t.Notef("%s DAV:lockdiscovery status %d after UNLOCK; released-lock comparison is reduced", label, discovery.Status)
	}
	return nil
}

func strictLiveMembers(ctx context.Context, t *harness.T, path, label string) []string {
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "1"})
	if err != nil {
		t.Errorf("%s Depth-1 PROPFIND: %v", label, err)
		return nil
	}
	if !strictExpectStatus(t, label+" Depth-1 PROPFIND", resp, 207) {
		return nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("%s malformed Depth-1 multistatus: %v", label, err)
		return nil
	}
	members := make([]string, 0, len(ms.Responses))
	for _, response := range ms.Responses {
		members = append(members, strictHrefPath(response.Href))
	}
	sort.Strings(members)
	return members
}

func strictLiveScenarioNodes(root string, scenario strictLiveCopyMoveScenario) []strictLiveCopyMoveNode {
	base := root + "/" + scenario.name
	if !scenario.collection {
		return []strictLiveCopyMoveNode{{source: base + "-src.txt", destination: base + "-dst.txt"}}
	}
	nodes := []strictLiveCopyMoveNode{
		{source: base + "-src", destination: base + "-dst", collection: true},
		{source: base + "-src/child", destination: base + "-dst/child", collection: true},
		{source: base + "-src/child/nested.txt", destination: base + "-dst/child/nested.txt"},
		{source: base + "-src/root.txt", destination: base + "-dst/root.txt"},
	}
	if scenario.depth == "0" {
		return nodes[:1]
	}
	return nodes
}

func strictLiveAllScenarioNodes(root string, scenario strictLiveCopyMoveScenario) []strictLiveCopyMoveNode {
	copy := scenario
	copy.depth = "infinity"
	return strictLiveScenarioNodes(root, copy)
}

func strictLiveSetupScenario(ctx context.Context, state *strictLiveCopyMoveState, scenario strictLiveCopyMoveScenario) ([]strictLiveCopyMoveNode, error) {
	t := state.t
	nodes := strictLiveAllScenarioNodes(state.root, scenario)
	for _, node := range nodes {
		state.generated = append(state.generated, node.source, node.destination)
	}
	for _, node := range nodes {
		if node.collection {
			if err := t.Fixtures.MKCOL(ctx, node.source); err != nil {
				return nil, err
			}
		} else {
			if err := putText(ctx, t, node.source, "source-"+scenario.name+"-"+node.source); err != nil {
				return nil, err
			}
		}
		strictLiveSetSourceProperties(ctx, t, node.source, scenario.name+"-"+node.source)
	}
	return nodes, nil
}

func strictLiveRunScenario(ctx context.Context, state *strictLiveCopyMoveState, scenario strictLiveCopyMoveScenario, locking bool) error {
	t := state.t
	nodes, err := strictLiveSetupScenario(ctx, state, scenario)
	if err != nil {
		return err
	}
	activeNodes := nodes
	if scenario.collection && scenario.depth == "0" {
		activeNodes = nodes[:1]
	}
	var sourceToken string
	if locking {
		sourceToken = strictLiveLock(ctx, state, nodes[0].source, scenario.name+" source lock")
	}
	sourceSnapshots := map[string]strictLiveSnapshot{}
	for _, node := range nodes {
		sourceSnapshots[node.source] = strictLiveRead(ctx, t, node.source, scenario.name+" source "+node.source, !node.collection)
	}
	headers := map[string]string{
		"Destination": t.Client.Root() + "/" + nodes[0].destination,
		"Overwrite":   "F",
	}
	if scenario.collection {
		headers["Depth"] = scenario.depth
	}
	if sourceToken != "" {
		headers["If"] = "<" + t.Client.Root() + "/" + nodes[0].source + "> (<" + sourceToken + ">)"
	}
	resp, err := t.Fixtures.Request(ctx, scenario.method, nodes[0].source, nil, headers)
	if err != nil {
		t.Errorf("%s %s: %v", scenario.name, scenario.method, err)
		return nil
	}
	if !strictExpectStatus(t, scenario.name+" "+scenario.method, resp, 201) {
		return nil
	}
	for _, node := range activeNodes {
		t.Fixtures.Track(node.destination)
	}
	for _, node := range activeNodes {
		source := sourceSnapshots[node.source]
		destination := strictLiveRead(ctx, t, node.destination, scenario.name+" destination "+node.destination, !node.collection)
		strictLiveCheckInitialDestination(state, scenario, node, source, destination, sourceToken)
		strictLiveMutateDestination(ctx, t, scenario, node, destination)
		if scenario.method == "COPY" {
			after := strictLiveRead(ctx, t, node.source, scenario.name+" independent source "+node.source, !node.collection)
			if !reflect.DeepEqual(source, after) {
				t.Errorf("%s source changed after destination mutation for %s", scenario.name, node.source)
			}
		} else {
			strictLiveExpectMissing(ctx, t, node.source, scenario.name+" MOVE")
		}
	}
	if scenario.collection && scenario.depth == "0" {
		for _, node := range nodes[1:] {
			after := strictLiveRead(ctx, t, node.source, scenario.name+" retained source descendant "+node.source, !node.collection)
			if !reflect.DeepEqual(sourceSnapshots[node.source], after) {
				t.Errorf("%s source descendant changed after Depth-0 COPY: %s", scenario.name, node.source)
			}
			strictLiveExpectMissing(ctx, t, node.destination, scenario.name+" Depth-0 COPY descendant")
		}
	}
	if scenario.collection && scenario.depth == "0" {
		members := strictLiveMembers(ctx, t, nodes[0].destination, scenario.name+" depth-0 destination")
		want := []string{strictHrefPath("/" + nodes[0].destination)}
		if !reflect.DeepEqual(members, want) {
			t.Errorf("%s Depth-0 COPY members = %v, want only %v", scenario.name, members, want)
		}
	}
	if err := strictLiveCheckDestinationLock(ctx, state, scenario, nodes[0], sourceToken, locking); err != nil {
		return err
	}
	if scenario.method == "MOVE" {
		for _, node := range nodes {
			strictLiveExpectMissing(ctx, t, node.source, scenario.name+" full-source MOVE")
		}
	}
	return nil
}

func strictLiveDelete(ctx context.Context, state *strictLiveCopyMoveState, path string) error {
	resp, err := state.t.Fixtures.Request(ctx, "DELETE", path, nil, nil)
	if err != nil {
		return err
	}
	if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
		return fmt.Errorf("cleanup DELETE %s returned HTTP %d", path, resp.Status)
	}
	return nil
}

func strictLiveCleanupAbsent(ctx context.Context, state *strictLiveCopyMoveState, path string) error {
	resp, err := state.t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if resp.Status == 404 {
		return nil
	}
	probe, probeErr := state.t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if probeErr != nil {
		return probeErr
	}
	if probe.Status != 404 {
		return fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d", path, resp.Status, probe.Status)
	}
	return nil
}

func strictLiveCleanup(ctx context.Context, state *strictLiveCopyMoveState) error {
	if !state.rootCreated {
		return nil
	}
	var errs []error
	for path, tokens := range state.locks {
		for token := range tokens {
			resp, err := state.t.Fixtures.Request(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			delete(state.locks[path], token)
			if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 && resp.Status != 409 && resp.Status != 412 {
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, resp.Status))
			}
		}
	}
	paths := append([]string(nil), state.generated...)
	sort.Slice(paths, func(i, j int) bool {
		left := strings.Count(paths[i], "/")
		right := strings.Count(paths[j], "/")
		if left != right {
			return left > right
		}
		return paths[i] > paths[j]
	})
	for _, path := range paths {
		if err := strictLiveDelete(ctx, state, path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range paths {
		if err := strictLiveCleanupAbsent(ctx, state, path); err != nil {
			errs = append(errs, err)
		}
	}
	if state.sentinelCreated {
		current := strictLiveRead(ctx, state.t, state.sentinel, "cleanup sentinel", true)
		if !reflect.DeepEqual(state.baseline, current) {
			errs = append(errs, fmt.Errorf("unrelated sentinel %s changed", state.sentinel))
		}
		members := strictLiveMembers(ctx, state.t, state.root, "cleanup baseline")
		if !reflect.DeepEqual(state.baselineMembers, members) {
			errs = append(errs, fmt.Errorf("collection baseline members = %v, want %v", members, state.baselineMembers))
		}
		if err := strictLiveDelete(ctx, state, state.sentinel); err != nil {
			errs = append(errs, err)
		}
		if err := strictLiveCleanupAbsent(ctx, state, state.sentinel); err != nil {
			errs = append(errs, err)
		}
	}
	if state.rootCreated {
		if err := strictLiveDelete(ctx, state, state.root); err != nil {
			errs = append(errs, err)
		}
		if err := strictLiveCleanupAbsent(ctx, state, state.root); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func runStrictLivePropertyCopyMove(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictLiveCopyMoveState{
		t:     t,
		root:  davCol(t, "col-19b-3"),
		locks: map[string]map[string]bool{},
	}
	state.sentinel = state.root + "/sentinel.txt"
	scenarios := []strictLiveCopyMoveScenario{
		{name: "resource-copy", method: "COPY"},
		{name: "resource-move", method: "MOVE"},
		{name: "collection-copy-zero", method: "COPY", depth: "0", collection: true},
		{name: "collection-copy-infinity", method: "COPY", depth: "infinity", collection: true},
		{name: "collection-move-infinity", method: "MOVE", depth: "infinity", collection: true},
	}
	defer func() {
		runErr = errors.Join(runErr, strictLiveCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, state.root); err != nil {
		return err
	}
	state.rootCreated = true
	if err := putText(ctx, t, state.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	state.sentinelCreated = true
	strictLiveSetSourceProperties(ctx, t, state.sentinel, "unrelated-sentinel")
	state.baseline = strictLiveRead(ctx, t, state.sentinel, "original sentinel", true)
	state.baselineMembers = strictLiveMembers(ctx, t, state.root, "original baseline")
	locking := t.Feats.Allow["LOCK"]
	if !locking {
		t.Notef("LOCK is not advertised; lockdiscovery and supportedlock mutation coverage is reduced")
	}
	for _, scenario := range scenarios {
		if err := strictLiveRunScenario(ctx, state, scenario, locking); err != nil {
			return err
		}
	}
	t.Notef("verified RFC 4918 section 15 live-property COPY/MOVE behavior across 5 scenarios; computed values were checked against destination GET state and SHOULD-level differences were recorded as notes")
	return nil
}
