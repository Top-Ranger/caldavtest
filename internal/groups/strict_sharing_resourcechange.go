package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictSharingResourceChangeIdentity struct {
	aliases     []string
	displayName string
}

type strictSharingResourceChangeTransition struct {
	stage       string
	operation   string
	objectPaths []string
	before      []byte
	after       []byte
	started     time.Time
	ended       time.Time
}

type strictSharingResourceChangeFixture struct {
	*strictSharingNotifyFixture
	identity            strictSharingResourceChangeIdentity
	recipient           *client.Client
	history             map[string][]strictSharingResourceChangeTransition
	batch               string
	recurrenceValidator func([]*strictXMLNode, strictSharingResourceChangeTransition) error
	unsupportedRefusal  bool
	cleaned             bool
}

func (fixture *strictSharingResourceChangeFixture) batchLabel() string {
	if fixture.batch != "" {
		return fixture.batch
	}
	return "19h.12"
}

type strictSharingResourceProperty struct {
	value      string
	parameters map[string]string
}

type strictSharingResourceComponent struct {
	recurrenceID string
	properties   map[string][]strictSharingResourceProperty
}

type strictSharingResourceComponentDiff struct {
	added      bool
	removed    bool
	changed    bool
	properties map[string]bool
	parameters map[string]map[string]bool
}

type strictSharingResourceOccurrence struct {
	start    time.Time
	startRaw string
	tzid     string
	summary  string
}

func strictSharingResourceChangeIdentityDiscover(ctx context.Context, t *harness.T, cl *client.Client, principal string) (strictSharingResourceChangeIdentity, error) {
	identity := strictSharingResourceChangeIdentity{aliases: []string{principal}}
	principalPath, err := strictSharingResolvePath(cl, "/", principal)
	if err != nil {
		return identity, err
	}
	root, err := strictSharingPropfindRoot(ctx, cl, principalPath, dav.PropfindBody(false, `<D:displayname/>`), "0")
	if err != nil {
		return identity, err
	}
	response := strictXMLResponse(root, principalPath)
	if response == nil {
		return identity, fmt.Errorf("owner displayname PROPFIND omitted %s", principalPath)
	}
	if property := strictXMLProperty(response, davNamespace, "displayname", 200); property != nil {
		identity.displayName = strictXMLText(property)
	}
	root, err = strictSharingPropfindRoot(ctx, cl, principalPath, dav.PropfindBody(false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), "0")
	if err != nil {
		return identity, err
	}
	response = strictXMLResponse(root, principalPath)
	if response == nil {
		return identity, fmt.Errorf("owner address PROPFIND omitted %s", principalPath)
	}
	property := strictXMLProperty(response, caldavNamespace, "calendar-user-address-set", 200)
	if property == nil {
		return identity, sharingUnsupported("owner calendar-user-address-set is unavailable")
	}
	for _, href := range strictXMLChildren(property, davNamespace, "href") {
		if value := strings.TrimSpace(strictXMLText(href)); value != "" {
			identity.aliases = append(identity.aliases, value)
		}
	}
	if len(identity.aliases) == 1 {
		return identity, sharingUnsupported("owner calendar-user-address-set is empty")
	}
	return identity, nil
}

func strictSharingResourceChangeBody(uid, summary, location string, recurring, override bool) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z", "DTSTART:20990202T090000Z", "DTEND:20990202T100000Z"}
	if recurring {
		lines = append(lines, "RRULE:FREQ=DAILY;COUNT=3")
	}
	lines = append(lines, "SUMMARY:"+summary)
	if location != "" {
		if strings.HasPrefix(location, ";") {
			lines = append(lines, "LOCATION"+location)
		} else {
			lines = append(lines, "LOCATION:"+location)
		}
	}
	lines = append(lines, "END:VEVENT")
	if override {
		lines = append(lines, "BEGIN:VEVENT", "UID:"+uid, "RECURRENCE-ID:20990202T090000Z", "DTSTAMP:20260101T000000Z", "DTSTART:20990202T090000Z", "DTEND:20990202T100000Z", "SUMMARY:"+summary)
		if location != "" {
			lines = append(lines, "LOCATION:"+location)
		}
		lines = append(lines, "END:VEVENT")
	}
	return ical.Serialize(append(lines, "END:VCALENDAR"))
}

func strictSharingResourceChangeComponents(body []byte) (map[string]strictSharingResourceComponent, error) {
	components := map[string]strictSharingResourceComponent{}
	if len(body) == 0 {
		return components, nil
	}
	lines := ical.Unfold(string(body))
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VEVENT" || frame.end < frame.start {
			continue
		}
		component := strictSharingResourceComponent{properties: map[string][]strictSharingResourceProperty{}}
		depth := 0
		for index := frame.start + 1; index < frame.end; index++ {
			trimmed := strings.TrimSpace(lines[index])
			upper := strings.ToUpper(trimmed)
			if strings.HasPrefix(upper, "BEGIN:") {
				depth++
				continue
			}
			if strings.HasPrefix(upper, "END:") {
				depth--
				continue
			}
			if depth != 0 {
				continue
			}
			name, value, rawParameters := strictAllowedChangeLineProperty(lines[index])
			if name == "" {
				continue
			}
			property := strictSharingResourceProperty{value: strings.TrimSpace(value), parameters: map[string]string{}}
			for _, raw := range rawParameters[1:] {
				parameter, parameterValue, ok := strings.Cut(raw, "=")
				if ok {
					property.parameters[strings.ToUpper(strings.TrimSpace(parameter))] = strings.ToUpper(strings.Trim(strings.TrimSpace(parameterValue), `"`))
				}
			}
			component.properties[name] = append(component.properties[name], property)
			if name == "RECURRENCE-ID" {
				component.recurrenceID = property.value
			}
		}
		if component.recurrenceID != "" {
			if _, exists := components[component.recurrenceID]; exists {
				return nil, fmt.Errorf("duplicate RECURRENCE-ID %s", component.recurrenceID)
			}
		}
		if _, exists := components[component.recurrenceID]; exists {
			return nil, fmt.Errorf("duplicate master component")
		}
		components[component.recurrenceID] = component
	}
	return components, nil
}

func strictSharingResourcePropertyEqual(a, b strictSharingResourceProperty) bool {
	if a.value != b.value || len(a.parameters) != len(b.parameters) {
		return false
	}
	for name, value := range a.parameters {
		if b.parameters[name] != value {
			return false
		}
	}
	return true
}

func strictSharingResourcePropertiesEqual(a, b []strictSharingResourceProperty, excluded map[string]bool, name string) bool {
	aFiltered := make([]strictSharingResourceProperty, 0, len(a))
	bFiltered := make([]strictSharingResourceProperty, 0, len(b))
	for _, property := range a {
		if !excluded[name] {
			aFiltered = append(aFiltered, property)
		}
	}
	for _, property := range b {
		if !excluded[name] {
			bFiltered = append(bFiltered, property)
		}
	}
	if len(aFiltered) != len(bFiltered) {
		return false
	}
	used := make([]bool, len(bFiltered))
	for _, left := range aFiltered {
		found := false
		for index, right := range bFiltered {
			if !used[index] && strictSharingResourcePropertyEqual(left, right) {
				used[index] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func strictSharingResourceParameterValues(properties []strictSharingResourceProperty, name string) []string {
	values := []string{}
	for _, property := range properties {
		if value, ok := property.parameters[name]; ok {
			values = append(values, value)
		}
	}
	sort.Strings(values)
	return values
}

func strictSharingResourceDiffProperties(before, after strictSharingResourceComponent, excluded map[string]bool) (map[string]bool, map[string]map[string]bool) {
	changed := map[string]bool{}
	parameters := map[string]map[string]bool{}
	names := map[string]bool{}
	for name := range before.properties {
		names[name] = true
	}
	for name := range after.properties {
		names[name] = true
	}
	for name := range names {
		if excluded[name] || strictSharingResourcePropertiesEqual(before.properties[name], after.properties[name], excluded, name) {
			continue
		}
		changed[name] = true
		parameters[name] = map[string]bool{}
		parameterNames := map[string]bool{}
		for _, property := range before.properties[name] {
			for parameter := range property.parameters {
				parameterNames[parameter] = true
			}
		}
		for _, property := range after.properties[name] {
			for parameter := range property.parameters {
				parameterNames[parameter] = true
			}
		}
		for parameter := range parameterNames {
			left := strictSharingResourceParameterValues(before.properties[name], parameter)
			right := strictSharingResourceParameterValues(after.properties[name], parameter)
			if strings.Join(left, "\x00") != strings.Join(right, "\x00") {
				parameters[name][parameter] = true
			}
		}
	}
	return changed, parameters
}

func strictSharingResourceChangeDiff(beforeBody, afterBody []byte) (map[string]strictSharingResourceComponentDiff, error) {
	before, err := strictSharingResourceChangeComponents(beforeBody)
	if err != nil {
		return nil, err
	}
	after, err := strictSharingResourceChangeComponents(afterBody)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	diffs := map[string]strictSharingResourceComponentDiff{}
	for key := range keys {
		beforeComponent, beforeOK := before[key]
		afterComponent, afterOK := after[key]
		diff := strictSharingResourceComponentDiff{added: !beforeOK && afterOK, removed: beforeOK && !afterOK, properties: map[string]bool{}, parameters: map[string]map[string]bool{}}
		switch {
		case beforeOK && afterOK:
			diff.properties, diff.parameters = strictSharingResourceDiffProperties(beforeComponent, afterComponent, map[string]bool{})
			diff.changed = len(diff.properties) != 0
		case diff.added && key != "":
			if master, ok := after[""]; ok {
				diff.properties, diff.parameters = strictSharingResourceDiffProperties(master, afterComponent, map[string]bool{"RECURRENCE-ID": true, "RRULE": true})
			}
			diff.changed = true
		case diff.removed && key != "":
			if master, ok := before[""]; ok {
				diff.properties, diff.parameters = strictSharingResourceDiffProperties(master, beforeComponent, map[string]bool{"RECURRENCE-ID": true, "RRULE": true})
			}
			diff.changed = true
		default:
			diff.changed = true
		}
		diffs[key] = diff
	}
	return diffs, nil
}

func strictSharingResourceChangeDescendants(node *strictXMLNode, space, local string) []*strictXMLNode {
	if node == nil {
		return nil
	}
	var out []*strictXMLNode
	if node.Name.Space == space && node.Name.Local == local {
		out = append(out, node)
	}
	for _, child := range node.Children {
		out = append(out, strictSharingResourceChangeDescendants(child, space, local)...)
	}
	return out
}

func strictSharingResourceChangeEmpty(node *strictXMLNode) bool {
	return node != nil && len(node.Children) == 0 && strings.TrimSpace(node.Text) == "" && len(strictSharingNotificationAttributes(node)) == 0
}

func strictSharingResourceChangeHref(cl *client.Client, base string, node *strictXMLNode, alternatives []string) bool {
	if node == nil || len(node.Children) != 0 {
		return false
	}
	value := strings.TrimSpace(strictXMLText(node))
	return value != "" && strictSharingNotifyHrefMatch(cl, base, value, alternatives)
}

func (fixture *strictSharingResourceChangeFixture) allObjectPaths() []string {
	unique := map[string]bool{}
	for _, transitions := range fixture.history {
		for _, transition := range transitions {
			for _, path := range transition.objectPaths {
				unique[path] = true
			}
		}
	}
	paths := make([]string, 0, len(unique))
	for path := range unique {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func (fixture *strictSharingResourceChangeFixture) collectionPaths() []string {
	return []string{fixture.actorCollection(), fixture.recipientCollection()}
}

func (fixture *strictSharingResourceChangeFixture) related(value strictSharingSchedulingNotificationValue) bool {
	cl := fixture.recipient
	base := fixture.recipientNotifications()
	for _, href := range strictSharingResourceChangeDescendants(value.body, davNamespace, "href") {
		raw := strings.TrimSpace(strictXMLText(href))
		if strings.Contains(raw, fixture.flow.token) || strictSharingNotifyHrefMatch(cl, base, raw, fixture.allObjectPaths()) || strictSharingNotifyHrefMatch(cl, base, raw, fixture.collectionPaths()) {
			return true
		}
	}
	return strings.Contains(strictXMLText(value.body), fixture.flow.token)
}

func (fixture *strictSharingResourceChangeFixture) own(href string) {
	if !fixture.flow.shareeBaseline[href] {
		fixture.flow.shareeOwned[href] = true
	}
}

func (fixture *strictSharingResourceChangeFixture) transitions(href string, operation string) []strictSharingResourceChangeTransition {
	cl := fixture.recipient
	base := fixture.recipientNotifications()
	var transitions []strictSharingResourceChangeTransition
	for _, candidates := range fixture.history {
		for _, transition := range candidates {
			if operation != "" && transition.operation != operation {
				continue
			}
			if strictSharingNotifyHrefMatch(cl, base, href, transition.objectPaths) {
				transitions = append(transitions, transition)
			}
		}
	}
	sort.Slice(transitions, func(i, j int) bool {
		if transitions[i].started.Equal(transitions[j].started) {
			return transitions[i].stage < transitions[j].stage
		}
		return transitions[i].started.After(transitions[j].started)
	})
	return transitions
}

func strictSharingResourceChangeIdentityHref(cl *client.Client, raw string, identity strictSharingResourceChangeIdentity) bool {
	raw = strings.TrimSpace(raw)
	for _, alias := range identity.aliases {
		alias = strings.TrimSpace(alias)
		if strings.HasPrefix(strings.ToLower(raw), "mailto:") || strings.HasPrefix(strings.ToLower(alias), "mailto:") {
			if strings.EqualFold(raw, alias) {
				return true
			}
			continue
		}
		left, leftErr := strictSharingResolvePath(cl, "/", raw)
		right, rightErr := strictSharingResolvePath(cl, "/", alias)
		if leftErr == nil && rightErr == nil && strictHrefPath(left) == strictHrefPath(right) {
			return true
		}
	}
	return false
}

func strictSharingResourceChangeTimestamp(node *strictXMLNode, transitions []strictSharingResourceChangeTransition) error {
	value := strings.TrimSpace(strictXMLText(node))
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return fmt.Errorf("changed-by dtstamp %q is invalid", value)
	}
	_, offset := parsed.Zone()
	if offset != 0 {
		return fmt.Errorf("changed-by dtstamp %q is not UTC", value)
	}
	for _, transition := range transitions {
		if !parsed.Before(transition.started.Add(-5*time.Minute)) && !parsed.After(transition.ended.Add(5*time.Minute)) {
			return nil
		}
	}
	return fmt.Errorf("changed-by dtstamp %q is outside every actual fixture mutation window", value)
}

func (fixture *strictSharingResourceChangeFixture) validateChangedBy(node *strictXMLNode, transitions []strictSharingResourceChangeTransition) error {
	if len(transitions) == 0 {
		return fmt.Errorf("changed-by has no actual fixture mutation")
	}
	hrefs := strictXMLChildren(node, davNamespace, "href")
	if len(hrefs) != 1 || len(hrefs[0].Children) != 0 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return fmt.Errorf("changed-by must contain exactly one nonempty DAV:href")
	}
	if !strictSharingResourceChangeIdentityHref(fixture.recipient, strictXMLText(hrefs[0]), fixture.identity) {
		return fmt.Errorf("changed-by href %q does not identify the fixture actor", strictXMLText(hrefs[0]))
	}
	common := strictXMLChildren(node, calendarserverNS, "common-name")
	first := strictXMLChildren(node, calendarserverNS, "first-name")
	last := strictXMLChildren(node, calendarserverNS, "last-name")
	stamps := strictXMLChildren(node, calendarserverNS, "dtstamp")
	if len(stamps) > 1 {
		return fmt.Errorf("changed-by contains %d dtstamp values", len(stamps))
	}
	if len(stamps) == 1 {
		if err := strictSharingResourceChangeTimestamp(stamps[0], transitions); err != nil {
			return err
		}
	}
	validName := len(common) == 1 && len(first) == 0 && len(last) == 0 || len(common) == 0 && len(first) == 1 && len(last) == 1
	if !validName {
		return fmt.Errorf("changed-by must contain common-name or first-name and last-name")
	}
	for _, name := range append(append(common, first...), last...) {
		if len(name.Children) != 0 || strings.TrimSpace(strictXMLText(name)) == "" {
			return fmt.Errorf("changed-by %s is empty or structured", name.Name.Local)
		}
	}
	if len(common) == 1 && fixture.identity.displayName != "" && strictXMLText(common[0]) != fixture.identity.displayName {
		return fmt.Errorf("changed-by common-name %q does not match actor displayname %q", strictXMLText(common[0]), fixture.identity.displayName)
	}
	allowed := map[string]bool{"common-name": true, "first-name": true, "last-name": true, "dtstamp": true}
	for _, child := range node.Children {
		if child.Name.Space == davNamespace && child.Name.Local == "href" || child.Name.Space == calendarserverNS && allowed[child.Name.Local] {
			continue
		}
		return fmt.Errorf("changed-by contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
	}
	return nil
}

func strictSharingResourceChangeName(node *strictXMLNode) (string, error) {
	name := strings.ToUpper(strings.TrimSpace(strictXMLAttr(node, "", "name")))
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	if name == "" {
		return "", fmt.Errorf("%s requires a nonempty name attribute", node.Name.Local)
	}
	for _, r := range name {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return "", fmt.Errorf("%s has invalid name %q", node.Name.Local, name)
		}
	}
	return name, nil
}

func strictSharingResourceChangeValidateProperties(node *strictXMLNode, diff strictSharingResourceComponentDiff) error {
	for _, property := range strictXMLChildren(node, calendarserverNS, "changed-property") {
		name, err := strictSharingResourceChangeName(property)
		if err != nil {
			return err
		}
		if !diff.properties[name] {
			return fmt.Errorf("changed-property %s did not change in the actual fixture", name)
		}
		if strings.TrimSpace(property.Text) != "" {
			return fmt.Errorf("changed-property %s contains text", name)
		}
		for _, child := range property.Children {
			if child.Name.Space != calendarserverNS || child.Name.Local != "changed-parameter" {
				return fmt.Errorf("changed-property %s contains unexpected {%s}%s", name, child.Name.Space, child.Name.Local)
			}
			parameter, err := strictSharingResourceChangeName(child)
			if err != nil {
				return err
			}
			if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" || len(strictSharingNotificationAttributes(child)) != 1 || strictXMLAttr(child, "", "name") == "" {
				return fmt.Errorf("changed-parameter %s is not an empty named element", parameter)
			}
			if !diff.parameters[name][parameter] {
				return fmt.Errorf("changed-parameter %s on %s did not change in the actual fixture", parameter, name)
			}
		}
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS || child.Name.Local != "changed-property" {
			return fmt.Errorf("changes contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
	}
	return nil
}

func strictSharingResourceChangeValidateRecurrence(node *strictXMLNode, diffs map[string]strictSharingResourceComponentDiff) error {
	masters := strictXMLChildren(node, calendarserverNS, "master")
	recurrenceIDs := strictXMLChildren(node, calendarserverNS, "recurrenceid")
	if len(masters)+len(recurrenceIDs) != 1 {
		return fmt.Errorf("recurrence must contain exactly one master or recurrenceid")
	}
	key := ""
	if len(recurrenceIDs) == 1 {
		if len(recurrenceIDs[0].Children) != 0 || strings.TrimSpace(strictXMLText(recurrenceIDs[0])) == "" {
			return fmt.Errorf("recurrenceid must be one nonempty value")
		}
		key = strings.TrimSpace(strictXMLText(recurrenceIDs[0]))
	}
	if len(masters) == 1 && !strictSharingResourceChangeEmpty(masters[0]) {
		return fmt.Errorf("master is not empty")
	}
	diff, ok := diffs[key]
	if !ok || !diff.changed {
		return fmt.Errorf("recurrence %q did not change in the actual fixture", key)
	}
	added := strictXMLChildren(node, calendarserverNS, "added")
	removed := strictXMLChildren(node, calendarserverNS, "removed")
	changes := strictXMLChildren(node, calendarserverNS, "changes")
	if len(added) > 1 || len(removed) > 1 || len(changes) > 1 {
		return fmt.Errorf("recurrence %q repeats added, removed, or changes", key)
	}
	if len(added) == 1 && !strictSharingResourceChangeEmpty(added[0]) || len(removed) == 1 && !strictSharingResourceChangeEmpty(removed[0]) {
		return fmt.Errorf("recurrence %q added or removed is not empty", key)
	}
	if (len(added) != 0) != diff.added || (len(removed) != 0) != diff.removed {
		return fmt.Errorf("recurrence %q added/removed flags differ from the actual fixture", key)
	}
	if len(changes) == 1 {
		if err := strictSharingResourceChangeValidateProperties(changes[0], diff); err != nil {
			return err
		}
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS {
			return fmt.Errorf("recurrence contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
		switch child.Name.Local {
		case "master", "recurrenceid", "added", "removed", "changes":
		default:
			return fmt.Errorf("recurrence contains unexpected CS:%s", child.Name.Local)
		}
	}
	return nil
}

func strictSharingResourceChangeValidateCalendarChanges(node *strictXMLNode, transition strictSharingResourceChangeTransition) error {
	diffs, err := strictSharingResourceChangeDiff(transition.before, transition.after)
	if err != nil {
		return err
	}
	recurrences := strictXMLChildren(node, calendarserverNS, "recurrence")
	if len(recurrences) == 0 {
		return fmt.Errorf("calendar-changes contains no recurrence")
	}
	for _, recurrence := range recurrences {
		if err := strictSharingResourceChangeValidateRecurrence(recurrence, diffs); err != nil {
			return err
		}
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS || child.Name.Local != "recurrence" {
			return fmt.Errorf("calendar-changes contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
	}
	return nil
}

func strictSharingResourceChangeProperty(component strictSharingResourceComponent, name string) (strictSharingResourceProperty, error) {
	properties := component.properties[name]
	if len(properties) != 1 {
		return strictSharingResourceProperty{}, fmt.Errorf("component has %d %s values, want one", len(properties), name)
	}
	return properties[0], nil
}

func strictSharingResourceChangeText(value string) string {
	value = strings.ReplaceAll(value, `\N`, "\n")
	value = strings.ReplaceAll(value, `\n`, "\n")
	value = strings.ReplaceAll(value, `\,`, ",")
	value = strings.ReplaceAll(value, `\;`, ";")
	value = strings.ReplaceAll(value, `\\`, `\`)
	return value
}

func strictSharingResourceChangeOccurrences(body []byte, at time.Time) ([]strictSharingResourceOccurrence, []strictSharingResourceOccurrence, error) {
	components, err := strictSharingResourceChangeComponents(body)
	if err != nil {
		return nil, nil, err
	}
	master, ok := components[""]
	if !ok {
		return nil, nil, fmt.Errorf("deleted fixture has no master VEVENT")
	}
	start, err := strictSharingResourceChangeProperty(master, "DTSTART")
	if err != nil {
		return nil, nil, err
	}
	startTime, err := time.Parse("20060102T150405Z", start.value)
	if err != nil {
		return nil, nil, fmt.Errorf("deleted fixture DTSTART %q is not a UTC DATE-TIME", start.value)
	}
	summary, err := strictSharingResourceChangeProperty(master, "SUMMARY")
	if err != nil {
		return nil, nil, err
	}
	count := 1
	if rules := master.properties["RRULE"]; len(rules) != 0 {
		if len(rules) != 1 || rules[0].value != "FREQ=DAILY;COUNT=3" {
			return nil, nil, fmt.Errorf("deleted fixture has unsupported RRULE")
		}
		count = 3
	}
	future := []strictSharingResourceOccurrence{}
	past := []strictSharingResourceOccurrence{}
	for index := 0; index < count; index++ {
		occurrenceStart := startTime.AddDate(0, 0, index)
		occurrence := strictSharingResourceOccurrence{start: occurrenceStart, startRaw: occurrenceStart.Format("20060102T150405Z"), tzid: start.parameters["TZID"], summary: strictSharingResourceChangeText(summary.value)}
		rid := occurrenceStart.Format("20060102T150405Z")
		if override, ok := components[rid]; ok {
			overrideStart, err := strictSharingResourceChangeProperty(override, "DTSTART")
			if err != nil {
				return nil, nil, err
			}
			parsed, err := time.Parse("20060102T150405Z", overrideStart.value)
			if err != nil {
				return nil, nil, err
			}
			occurrence.start = parsed
			occurrence.startRaw = overrideStart.value
			occurrence.tzid = overrideStart.parameters["TZID"]
			if overrideSummary, err := strictSharingResourceChangeProperty(override, "SUMMARY"); err == nil {
				occurrence.summary = strictSharingResourceChangeText(overrideSummary.value)
			}
		}
		if occurrence.start.Before(at) {
			past = append(past, occurrence)
		} else {
			future = append(future, occurrence)
		}
	}
	sort.Slice(future, func(i, j int) bool { return future[i].start.Before(future[j].start) })
	sort.Slice(past, func(i, j int) bool { return past[i].start.After(past[j].start) })
	return future, past, nil
}

func strictSharingResourceChangeValidateDeletedDetails(node *strictXMLNode, transition strictSharingResourceChangeTransition) error {
	components, err := strictSharingResourceChangeComponents(transition.before)
	if err != nil {
		return err
	}
	if len(components) == 0 {
		return fmt.Errorf("deleted-details has no deleted fixture component")
	}
	display := strictXMLChildren(node, calendarserverNS, "deleted-displayname")
	componentNames := strictXMLChildren(node, calendarserverNS, "deleted-component")
	summaries := strictXMLChildren(node, calendarserverNS, "deleted-summary")
	next := strictXMLChildren(node, calendarserverNS, "deleted-next-instance")
	more := strictXMLChildren(node, calendarserverNS, "deleted-had-more-instances")
	if len(display) == 1 {
		return fmt.Errorf("deleted-displayname describes a collection, but the fixture deleted a calendar object")
	}
	if len(componentNames) != 1 || len(summaries) != 1 || len(next) > 1 || len(more) > 1 {
		return fmt.Errorf("deleted-details must contain deleted-component, deleted-summary, and optional instance details")
	}
	if strictXMLText(componentNames[0]) != "VEVENT" {
		return fmt.Errorf("deleted-component %q does not match deleted VEVENT fixture", strictXMLText(componentNames[0]))
	}
	future, past, err := strictSharingResourceChangeOccurrences(transition.before, transition.ended)
	if err != nil {
		return err
	}
	var expected *strictSharingResourceOccurrence
	if len(future) != 0 {
		expected = &future[0]
	} else if len(past) != 0 {
		expected = &past[0]
	}
	if expected == nil {
		return fmt.Errorf("deleted fixture has no occurrence for deleted-summary")
	}
	if strictXMLText(summaries[0]) != expected.summary {
		return fmt.Errorf("deleted-summary %q does not match actual occurrence summary %q", strictXMLText(summaries[0]), expected.summary)
	}
	if len(next) == 1 {
		if len(future) == 0 {
			return fmt.Errorf("deleted-next-instance was emitted without a future occurrence")
		}
		if strictXMLText(next[0]) != expected.startRaw {
			return fmt.Errorf("deleted-next-instance %q does not match actual DTSTART %q", strictXMLText(next[0]), expected.startRaw)
		}
		tzid := strictXMLAttr(next[0], "", "tzid")
		if tzid != expected.tzid {
			return fmt.Errorf("deleted-next-instance tzid %q does not match actual TZID %q", tzid, expected.tzid)
		}
	}
	if len(more) == 1 {
		if !strictSharingResourceChangeEmpty(more[0]) {
			return fmt.Errorf("deleted-had-more-instances is not empty")
		}
		if len(future) <= 1 {
			return fmt.Errorf("deleted-had-more-instances was emitted for only %d future occurrences", len(future))
		}
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS {
			return fmt.Errorf("deleted-details contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
		switch child.Name.Local {
		case "deleted-component", "deleted-summary", "deleted-next-instance", "deleted-had-more-instances":
		default:
			return fmt.Errorf("deleted-details contains unexpected CS:%s", child.Name.Local)
		}
	}
	return nil
}

func (fixture *strictSharingResourceChangeFixture) validateDirectTransition(child *strictXMLNode, transition strictSharingResourceChangeTransition) error {
	changedBy := strictXMLChildren(child, calendarserverNS, "changed-by")
	if len(changedBy) > 1 {
		return fmt.Errorf("%s contains %d changed-by values", child.Name.Local, len(changedBy))
	}
	if len(changedBy) == 1 {
		if err := fixture.validateChangedBy(changedBy[0], []strictSharingResourceChangeTransition{transition}); err != nil {
			return err
		}
	}
	for _, content := range strictXMLChildren(child, calendarserverNS, "content") {
		if !strictSharingResourceChangeEmpty(content) {
			return fmt.Errorf("updated content is not empty")
		}
		if strictSharingDataSameProjection(transition.before, transition.after) {
			return fmt.Errorf("updated content was emitted without an actual body change")
		}
	}
	changeNodes := strictXMLChildren(child, calendarserverNS, "calendar-changes")
	if fixture.recurrenceValidator != nil {
		if len(changeNodes) != 0 {
			if err := fixture.recurrenceValidator(changeNodes, transition); err != nil {
				return err
			}
		}
	} else {
		for _, changes := range changeNodes {
			if err := strictSharingResourceChangeValidateCalendarChanges(changes, transition); err != nil {
				return err
			}
		}
	}
	for _, details := range strictXMLChildren(child, calendarserverNS, "deleted-details") {
		if err := strictSharingResourceChangeValidateDeletedDetails(details, transition); err != nil {
			return err
		}
	}
	return nil
}

func (fixture *strictSharingResourceChangeFixture) validateDirect(child *strictXMLNode) error {
	hrefs := strictXMLChildren(child, davNamespace, "href")
	if len(hrefs) != 1 {
		return fmt.Errorf("%s contains %d hrefs, want one", child.Name.Local, len(hrefs))
	}
	raw := strings.TrimSpace(strictXMLText(hrefs[0]))
	transitions := fixture.transitions(raw, child.Name.Local)
	if len(transitions) == 0 {
		return fmt.Errorf("%s href %q has no matching actual fixture %s transition", child.Name.Local, raw, child.Name.Local)
	}
	content := strictXMLChildren(child, calendarserverNS, "content")
	properties := strictXMLChildren(child, davNamespace, "prop")
	if child.Name.Local != "updated" && len(content) != 0 || child.Name.Local != "updated" && len(properties) != 0 || len(content) > 1 || len(properties) > 1 {
		return fmt.Errorf("%s has invalid content or DAV:prop cardinality", child.Name.Local)
	}
	for _, childNode := range child.Children {
		if childNode.Name.Space == davNamespace && childNode.Name.Local == "href" || childNode.Name.Space == calendarserverNS && childNode.Name.Local == "changed-by" {
			continue
		}
		if childNode.Name.Space == calendarserverNS && childNode.Name.Local == "calendar-changes" && child.Name.Local != "created" || childNode.Name.Space == calendarserverNS && childNode.Name.Local == "deleted-details" && child.Name.Local == "deleted" {
			continue
		}
		if child.Name.Local == "updated" && (childNode.Name.Space == calendarserverNS && childNode.Name.Local == "content" || childNode.Name.Space == davNamespace && childNode.Name.Local == "prop") {
			continue
		}
		if child.Name.Local == "created" {
			continue
		}
		return fmt.Errorf("%s contains unexpected {%s}%s", child.Name.Local, childNode.Name.Space, childNode.Name.Local)
	}
	var last error
	for _, transition := range transitions {
		if err := fixture.validateDirectTransition(child, transition); err == nil {
			return nil
		} else {
			last = err
		}
	}
	return last
}

func strictSharingResourceChangeCounts(value strictSharingSchedulingNotificationValue, cl *client.Client, base string, collections []string) (map[string]int, bool, error) {
	counts := map[string]int{}
	change := strictSharingNotifyResourceChange(value)
	if change == nil {
		return counts, false, nil
	}
	collection := strictXMLFirst(change, calendarserverNS, "collection-changes")
	if collection == nil {
		return counts, false, nil
	}
	hrefs := strictXMLChildren(collection, davNamespace, "href")
	if len(hrefs) != 1 || !strictSharingResourceChangeHref(cl, base, hrefs[0], collections) {
		return counts, false, nil
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		nodes := strictXMLChildren(collection, calendarserverNS, "child-"+operation)
		if len(nodes) > 1 {
			return counts, true, fmt.Errorf("collection-changes contains %d child-%s values", len(nodes), operation)
		}
		if len(nodes) == 0 {
			continue
		}
		raw := strings.TrimSpace(strictXMLText(nodes[0]))
		for _, r := range raw {
			if r < '0' || r > '9' {
				return counts, true, fmt.Errorf("child-%s value %q is not a positive nonzero integer", operation, raw)
			}
		}
		count, err := strconv.Atoi(raw)
		if err != nil || count <= 0 {
			return counts, true, fmt.Errorf("child-%s value %q is not a positive nonzero integer", operation, raw)
		}
		counts[operation] = count
	}
	return counts, true, nil
}

func (fixture *strictSharingResourceChangeFixture) cumulativeCounts() map[string]int {
	counts := map[string]int{}
	for _, transitions := range fixture.history {
		for _, transition := range transitions {
			counts[transition.operation]++
		}
	}
	return counts
}

func (fixture *strictSharingResourceChangeFixture) validateCollection(child *strictXMLNode, href string, before, after strictSharingSchedulingNotificationValue, existed bool, current strictSharingResourceChangeTransition) (bool, error) {
	hrefs := strictXMLChildren(child, davNamespace, "href")
	if len(hrefs) != 1 || !strictSharingResourceChangeHref(fixture.recipient, fixture.recipientNotifications(), hrefs[0], fixture.collectionPaths()) {
		return false, fmt.Errorf("collection-changes must contain one fixture collection href")
	}
	changedBy := strictXMLChildren(child, calendarserverNS, "changed-by")
	properties := strictXMLChildren(child, davNamespace, "prop")
	if len(properties) > 1 {
		return false, fmt.Errorf("collection-changes contains %d DAV:prop values", len(properties))
	}
	var transitions []strictSharingResourceChangeTransition
	for _, candidates := range fixture.history {
		transitions = append(transitions, candidates...)
	}
	for _, changed := range changedBy {
		if err := fixture.validateChangedBy(changed, transitions); err != nil {
			return false, err
		}
	}
	for _, childNode := range child.Children {
		if childNode.Name.Space == davNamespace && (childNode.Name.Local == "href" || childNode.Name.Local == "prop") || childNode.Name.Space == calendarserverNS && childNode.Name.Local == "changed-by" {
			continue
		}
		if childNode.Name.Space == calendarserverNS && (childNode.Name.Local == "child-created" || childNode.Name.Local == "child-updated" || childNode.Name.Local == "child-deleted") {
			continue
		}
		return false, fmt.Errorf("collection-changes contains unexpected {%s}%s", childNode.Name.Space, childNode.Name.Local)
	}
	afterCounts, _, err := strictSharingResourceChangeCounts(after, fixture.recipient, fixture.recipientNotifications(), fixture.collectionPaths())
	if err != nil {
		return false, err
	}
	beforeCounts := map[string]int{}
	if existed {
		beforeCounts, _, err = strictSharingResourceChangeCounts(before, fixture.recipient, fixture.recipientNotifications(), fixture.collectionPaths())
		if err != nil {
			return false, err
		}
	}
	cumulative := fixture.cumulativeCounts()
	evidence := false
	for _, operation := range []string{"created", "updated", "deleted"} {
		afterCount := afterCounts[operation]
		beforeCount := beforeCounts[operation]
		if afterCount == 0 {
			if existed && beforeCount != 0 {
				return false, fmt.Errorf("child-%s count disappeared from a changed collection notification", operation)
			}
			continue
		}
		if existed {
			delta := afterCount - beforeCount
			want := 0
			if operation == current.operation {
				want = 1
			}
			if delta != want {
				return false, fmt.Errorf("child-%s delta = %d, want %d for the actual fixture operation", operation, delta, want)
			}
			if operation == current.operation {
				evidence = true
			}
			continue
		}
		if afterCount > cumulative[operation] {
			return false, fmt.Errorf("child-%s count %d exceeds %d actual fixture operations", operation, afterCount, cumulative[operation])
		}
		if operation == current.operation {
			evidence = true
		}
	}
	return evidence, nil
}

func (fixture *strictSharingResourceChangeFixture) validateDocument(href string, before, after strictSharingSchedulingNotificationValue, existed bool, current strictSharingResourceChangeTransition) (bool, error) {
	root := after.body
	if root == nil || root.Name.Space != calendarserverNS || root.Name.Local != "notification" || len(root.Children) != 2 {
		return false, fmt.Errorf("notification %s must have a CS:notification root with dtstamp and one type", href)
	}
	stamp := root.Children[0]
	if stamp.Name.Space != calendarserverNS || stamp.Name.Local != "dtstamp" || len(stamp.Children) != 0 {
		return false, fmt.Errorf("notification %s first child is not CS:dtstamp", href)
	}
	if _, err := time.Parse(time.RFC3339, strings.TrimSpace(stamp.Text)); err != nil {
		return false, fmt.Errorf("notification %s dtstamp %q is invalid", href, strings.TrimSpace(stamp.Text))
	}
	change := root.Children[1]
	if change.Name.Space != calendarserverNS || change.Name.Local != "resource-change" {
		return false, fmt.Errorf("notification %s type = {%s}%s, want CS:resource-change", href, change.Name.Space, change.Name.Local)
	}
	document := &strictSharingNotificationDocument{typeName: "resource-change", typeChild: change}
	if err := strictSharingCompareNotificationType(document, after.property); err != nil {
		return false, fmt.Errorf("notification %s notificationtype: %w", href, err)
	}
	created := strictXMLChildren(change, calendarserverNS, "created")
	updated := strictXMLChildren(change, calendarserverNS, "updated")
	deleted := strictXMLChildren(change, calendarserverNS, "deleted")
	collections := strictXMLChildren(change, calendarserverNS, "collection-changes")
	kinds := 0
	for _, present := range []bool{len(created) != 0, len(updated) != 0, len(deleted) != 0, len(collections) != 0} {
		if present {
			kinds++
		}
	}
	if kinds != 1 || len(created) > 1 || len(deleted) > 1 || len(collections) > 1 || len(updated) == 0 && len(created) == 0 && len(deleted) == 0 && len(collections) == 0 {
		return false, fmt.Errorf("notification %s resource-change must contain created, updated+, deleted, or collection-changes", href)
	}
	for _, child := range change.Children {
		if child.Name.Space != calendarserverNS {
			return false, fmt.Errorf("notification %s resource-change contains unexpected {%s}%s", href, child.Name.Space, child.Name.Local)
		}
		switch child.Name.Local {
		case "created", "updated", "deleted", "collection-changes":
		default:
			return false, fmt.Errorf("notification %s resource-change contains unexpected CS:%s", href, child.Name.Local)
		}
	}
	evidence := false
	for _, child := range append(append(created, updated...), deleted...) {
		if err := fixture.validateDirect(child); err != nil {
			return false, fmt.Errorf("notification %s %s: %w", href, child.Name.Local, err)
		}
		if child.Name.Local == current.operation {
			hrefs := strictXMLChildren(child, davNamespace, "href")
			if len(hrefs) == 1 && strictSharingResourceChangeHref(fixture.recipient, fixture.recipientNotifications(), hrefs[0], current.objectPaths) {
				evidence = true
			}
		}
	}
	for _, collection := range collections {
		matched, err := fixture.validateCollection(collection, href, before, after, existed, current)
		if err != nil {
			return false, fmt.Errorf("notification %s collection-changes: %w", href, err)
		}
		evidence = evidence || matched
	}
	return evidence, nil
}

func (fixture *strictSharingResourceChangeFixture) validateNotifications(t *harness.T, label string, before, after map[string]strictSharingSchedulingNotificationValue, current strictSharingResourceChangeTransition) error {
	evidence := false
	hrefs := make([]string, 0, len(after))
	for href := range after {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	for _, href := range hrefs {
		value := after[href]
		previous, existed := before[href]
		if existed && strictNotificationXMLEqual(previous.body, value.body) && strictNotificationXMLEqual(previous.property, value.property) {
			continue
		}
		if !fixture.related(value) {
			continue
		}
		fixture.own(href)
		matched, err := fixture.validateDocument(href, previous, value, existed, current)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return err
		}
		evidence = evidence || matched
	}
	if !evidence {
		t.Errorf("%s did not generate a new or changed resource-change document for the actual %s operation", label, current.operation)
		return fmt.Errorf("matching resource-change notification missing")
	}
	return nil
}

func strictSharingResourceChangeReadBoth(ctx context.Context, t *harness.T, fixture *strictSharingResourceChangeFixture, actorPath, recipientPath, label string) ([]byte, error) {
	actorBody, err := strictSharingCalendarGet(ctx, t, fixture.actorClient(t), actorPath, label+" actor GET")
	if err != nil {
		return nil, err
	}
	recipientBody, err := strictSharingCalendarGet(ctx, t, fixture.recipientClient(t), recipientPath, label+" recipient GET")
	if err != nil {
		return nil, err
	}
	if !strictSharingDataSameProjection(actorBody, recipientBody) {
		t.Errorf("%s actor and recipient stored objects differ", label)
		return nil, fmt.Errorf("shared object read-back differs")
	}
	return actorBody, nil
}

func (fixture *strictSharingResourceChangeFixture) operate(ctx context.Context, t *harness.T, stage, operation string, body []byte) error {
	label := fixture.batchLabel() + " " + stage + " " + operation
	actorPath := strictSharingReadonlyPath(fixture.actorCollection(), stage+".ics")
	recipientPath := strictSharingReadonlyPath(fixture.recipientCollection(), stage+".ics")
	actor := fixture.actorClient(t)
	recipient := fixture.recipientClient(t)
	var beforeBody []byte
	var err error
	if operation == "created" {
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor preflight: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient preflight: %v", label, err)
			return err
		}
		t.Fixtures.Track(strings.TrimPrefix(actorPath, "/"))
	} else {
		beforeBody, err = strictSharingResourceChangeReadBoth(ctx, t, fixture, actorPath, recipientPath, label+" before")
		if err != nil {
			return err
		}
	}
	beforeNotifications, err := strictSharingNotifyCapture(ctx, t, fixture.strictSharingNotifyFixture)
	if err != nil {
		return err
	}
	started := time.Now().UTC()
	if operation == "deleted" {
		response, requestErr := actor.Do(ctx, client.Request{Method: "DELETE", Path: actorPath, NoRedirect: true})
		if requestErr != nil {
			return requestErr
		}
		strictNoteStatus(t, label+" DELETE", response)
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
			t.Errorf("%s DELETE returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object delete failed")
		}
	} else {
		response, requestErr := actor.Do(ctx, client.Request{Method: "PUT", Path: actorPath, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if requestErr != nil {
			return requestErr
		}
		strictNoteStatus(t, label+" PUT", response)
		valid := response.Status == http.StatusOK || response.Status == http.StatusNoContent
		if operation == "created" {
			valid = response.Status == http.StatusCreated
		}
		if !valid {
			if fixture.unsupportedRefusal {
				storedBody, readErr := strictSharingResourceChangeReadBoth(ctx, t, fixture, actorPath, recipientPath, label+" refused read-back")
				if readErr != nil {
					return readErr
				}
				if strictSharingDataSameProjection(storedBody, beforeBody) {
					return sharingUnsupported(label + " orphan recurrence fixture returned HTTP " + strconv.Itoa(response.Status) + " without changing the stored object")
				}
				t.Errorf("%s refused orphan recurrence fixture mutated the stored object", label)
				return fmt.Errorf("refused orphan recurrence fixture mutated state")
			}
			t.Errorf("%s PUT returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object mutation failed")
		}
	}
	ended := time.Now().UTC()
	var afterBody []byte
	if operation == "deleted" {
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor absence: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient absence: %v", label, err)
			return err
		}
	} else {
		afterBody, err = strictSharingResourceChangeReadBoth(ctx, t, fixture, actorPath, recipientPath, label+" after")
		if err != nil {
			return err
		}
		if !strictSharingDataSameProjection(afterBody, body) {
			t.Errorf("%s stored object differs from the actual PUT fixture", label)
			return fmt.Errorf("stored object differs from PUT fixture")
		}
	}
	transition := strictSharingResourceChangeTransition{stage: stage, operation: operation, objectPaths: []string{actorPath, recipientPath}, before: beforeBody, after: afterBody, started: started, ended: ended}
	fixture.history[stage] = append(fixture.history[stage], transition)
	afterNotifications, err := strictSharingNotifyCapture(ctx, t, fixture.strictSharingNotifyFixture)
	if err != nil {
		return err
	}
	return fixture.validateNotifications(t, label, beforeNotifications, afterNotifications, transition)
}

func strictSharingResourceChangeRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	base := &strictSharingNotifyFixture{env: env, batch: "19h.12", profile: strictSharingNotifyProfile{name: "resource-change", access: "read", actorOwner: true}}
	fixture := &strictSharingResourceChangeFixture{strictSharingNotifyFixture: base, recipient: t.Client2, history: map[string][]strictSharingResourceChangeTransition{}}
	stages := []string{"event", "recurrence"}
	defer func() {
		if fixture.cleaned || fixture.flow == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingNotifyCleanupStages(cleanupCtx, t, fixture.strictSharingNotifyFixture, stages); err != nil {
			t.Errorf("19h.12 deferred cleanup: %v", err)
		}
	}()
	if err := strictSharingNotifySetup(ctx, t, base); err != nil {
		return err
	}
	fixture.identity, err = strictSharingResourceChangeIdentityDiscover(ctx, t, t.Client, ownPrincipal(t))
	if err != nil {
		return err
	}
	t.Notef("19h.12 specification note: deleted-details is optional in prose and examples but mandatory in the shown DTD; presence is not required and every emitted value is validated")
	t.Notef("19h.12 specification note: section 5.3.2 describes calendar-changes on deleted resources although the deleted DTD omits it; emitted changes are validated without rejecting that prose/DTD tension")
	t.Notef("19h.12 coalescing is SHOULD rather than MUST; independent notification resources and collection-coalesced documents are both accepted")
	uid := fixture.flow.token + "@caldavtest.local"
	if err := fixture.operate(ctx, t, "event", "created", strictSharingResourceChangeBody(uid, "Resource event created", "Old location", false, false)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "event", "updated", strictSharingResourceChangeBody(uid, "Resource event updated", ";LANGUAGE=en:New location", false, false)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "recurrence", "created", strictSharingResourceChangeBody(uid+"-recurrence", "Resource recurrence", "Recurrence location", true, false)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "recurrence", "updated", strictSharingResourceChangeBody(uid+"-recurrence", "Resource recurrence", "Recurrence location", true, true)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "event", "deleted", nil); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "recurrence", "deleted", nil); err != nil {
		return err
	}
	if err := strictSharingNotifyCleanupStages(ctx, t, base, stages); err != nil {
		t.Errorf("19h.12 cleanup: %v", err)
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	return nil
}
