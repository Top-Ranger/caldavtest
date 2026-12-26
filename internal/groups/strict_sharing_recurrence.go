package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictSharingRecurrenceTZID = "Caldavtest-Recurrence-Zone"

type strictSharingRecurrenceComponent struct {
	recurrenceID string
	tzid         string
	start        string
	end          string
	summary      string
	location     string
	exdate       string
	master       bool
}

type strictSharingRecurrenceComponentValue struct {
	component strictSharingResourceComponent
	rawID     string
	floating  bool
}

type strictSharingRecurrenceDiff struct {
	strictSharingResourceComponentDiff
	rawID    string
	floating bool
}

func strictSharingRecurrenceBody(uid string, todo bool, components ...strictSharingRecurrenceComponent) []byte {
	var body strings.Builder
	body.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n")
	zoned := false
	for _, component := range components {
		zoned = zoned || component.tzid != ""
	}
	if zoned {
		body.WriteString(strictCalendarZoneComponent(strictCalendarZone{id: strictSharingRecurrenceTZID, offset: "-0500"}))
	}
	if todo {
		body.WriteString(strictCalendarComponent("VTODO", uid+"-todo", ""))
	}
	for _, component := range components {
		parameter := ""
		if component.tzid != "" {
			parameter = ";TZID=" + component.tzid
		}
		body.WriteString("BEGIN:VEVENT\r\nUID:" + uid + "\r\n")
		if component.recurrenceID != "" {
			body.WriteString("RECURRENCE-ID" + parameter + ":" + component.recurrenceID + "\r\n")
		}
		body.WriteString("DTSTAMP:20260101T000000Z\r\nDTSTART" + parameter + ":" + component.start + "\r\nDTEND" + parameter + ":" + component.end + "\r\n")
		if component.master {
			body.WriteString("RRULE:FREQ=DAILY;COUNT=3\r\n")
		}
		if component.exdate != "" {
			body.WriteString("EXDATE" + parameter + ":" + component.exdate + "\r\n")
		}
		body.WriteString("SUMMARY:" + component.summary + "\r\n")
		if component.location != "" {
			body.WriteString("LOCATION:" + component.location + "\r\n")
		}
		body.WriteString("END:VEVENT\r\n")
	}
	body.WriteString("END:VCALENDAR\r\n")
	return []byte(body.String())
}

func strictSharingRecurrenceMaster(start, tzid string) strictSharingRecurrenceComponent {
	end := "20990202T100000Z"
	if start == "20990202T090000" {
		end = "20990202T100000"
	}
	return strictSharingRecurrenceComponent{tzid: tzid, start: start, end: end, summary: "Master", location: "Room", master: true}
}

func strictSharingRecurrenceOverride(master strictSharingRecurrenceComponent, summary string) strictSharingRecurrenceComponent {
	override := master
	override.recurrenceID = master.start
	override.summary = summary
	override.exdate = ""
	override.master = false
	return override
}

func strictSharingRecurrenceOffset(value string) (int, error) {
	if len(value) != 5 || value[0] != '+' && value[0] != '-' {
		return 0, fmt.Errorf("invalid UTC offset %q", value)
	}
	hours, hourErr := strconv.Atoi(value[1:3])
	minutes, minuteErr := strconv.Atoi(value[3:5])
	if hourErr != nil || minuteErr != nil || hours > 23 || minutes > 59 {
		return 0, fmt.Errorf("invalid UTC offset %q", value)
	}
	seconds := hours*3600 + minutes*60
	if value[0] == '-' {
		seconds = -seconds
	}
	return seconds, nil
}

func strictSharingRecurrenceZones(body []byte) (map[string]int, error) {
	zones := map[string]int{}
	lines := ical.Unfold(string(body))
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VTIMEZONE" || frame.end < frame.start {
			continue
		}
		tzid := ""
		offsets := map[string]int{}
		for index := frame.start + 1; index < frame.end; index++ {
			name, value, _ := strictAllowedChangeLineProperty(lines[index])
			value = strings.TrimSpace(value)
			switch name {
			case "TZID":
				if tzid != "" && tzid != value {
					return nil, fmt.Errorf("VTIMEZONE contains multiple TZID values")
				}
				tzid = value
			case "TZOFFSETTO":
				offset, err := strictSharingRecurrenceOffset(value)
				if err != nil {
					return nil, err
				}
				offsets[value] = offset
			}
		}
		if tzid == "" {
			return nil, fmt.Errorf("VTIMEZONE has no TZID")
		}
		if len(offsets) != 1 {
			return nil, fmt.Errorf("VTIMEZONE %s has %d distinct TZOFFSETTO values, want one fixed offset", tzid, len(offsets))
		}
		zoneKey := strings.ToUpper(tzid)
		if _, exists := zones[zoneKey]; exists {
			return nil, fmt.Errorf("duplicate VTIMEZONE %s", tzid)
		}
		for _, offset := range offsets {
			zones[zoneKey] = offset
		}
	}
	return zones, nil
}

func strictSharingRecurrenceComponents(body []byte) (map[string]strictSharingRecurrenceComponentValue, error) {
	components, err := strictSharingResourceChangeComponents(body)
	if err != nil {
		return nil, err
	}
	zones, err := strictSharingRecurrenceZones(body)
	if err != nil {
		return nil, err
	}
	normalized := map[string]strictSharingRecurrenceComponentValue{}
	for key, component := range components {
		value := strictSharingRecurrenceComponentValue{component: component, floating: true}
		if key != "" {
			property, err := strictSharingResourceChangeProperty(component, "RECURRENCE-ID")
			if err != nil {
				return nil, err
			}
			value.rawID = strings.TrimSpace(property.value)
			normalizedID := value.rawID
			switch {
			case strings.HasSuffix(value.rawID, "Z"):
				value.floating = false
				parsed, err := time.Parse("20060102T150405Z", value.rawID)
				if err != nil {
					return nil, fmt.Errorf("RECURRENCE-ID %q is invalid: %w", value.rawID, err)
				}
				normalizedID = parsed.UTC().Format("20060102T150405Z")
			case property.parameters["TZID"] != "":
				value.floating = false
				tzid := property.parameters["TZID"]
				offset, ok := zones[strings.ToUpper(tzid)]
				if !ok {
					return nil, fmt.Errorf("RECURRENCE-ID TZID %s has no fixed VTIMEZONE offset", tzid)
				}
				parsed, err := time.ParseInLocation("20060102T150405", value.rawID, time.FixedZone(tzid, offset))
				if err != nil {
					return nil, fmt.Errorf("RECURRENCE-ID %q is invalid: %w", value.rawID, err)
				}
				normalizedID = parsed.UTC().Format("20060102T150405Z")
			default:
				if _, err := time.Parse("20060102T150405", value.rawID); err != nil {
					if _, dateErr := time.Parse("20060102", value.rawID); dateErr != nil {
						return nil, fmt.Errorf("floating RECURRENCE-ID %q is invalid", value.rawID)
					}
				}
			}
			key = normalizedID
		}
		if _, exists := normalized[key]; exists {
			return nil, fmt.Errorf("duplicate normalized RECURRENCE-ID %s", key)
		}
		normalized[key] = value
	}
	return normalized, nil
}

func strictSharingRecurrenceDiffs(beforeBody, afterBody []byte) (map[string]strictSharingRecurrenceDiff, error) {
	before, err := strictSharingRecurrenceComponents(beforeBody)
	if err != nil {
		return nil, err
	}
	after, err := strictSharingRecurrenceComponents(afterBody)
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
	diffs := map[string]strictSharingRecurrenceDiff{}
	for key := range keys {
		beforeComponent, beforeOK := before[key]
		afterComponent, afterOK := after[key]
		value := afterComponent
		if !afterOK {
			value = beforeComponent
		}
		diff := strictSharingRecurrenceDiff{strictSharingResourceComponentDiff: strictSharingResourceComponentDiff{added: !beforeOK && afterOK, removed: beforeOK && !afterOK, properties: map[string]bool{}, parameters: map[string]map[string]bool{}}, rawID: value.rawID, floating: value.floating}
		switch {
		case beforeOK && afterOK:
			diff.properties, diff.parameters = strictSharingResourceDiffProperties(beforeComponent.component, afterComponent.component, map[string]bool{})
			diff.changed = len(diff.properties) != 0
		case diff.added && key != "":
			if master, ok := after[""]; ok {
				diff.properties, diff.parameters = strictSharingResourceDiffProperties(master.component, afterComponent.component, map[string]bool{"RECURRENCE-ID": true, "RRULE": true})
				diff.changed = len(diff.properties) != 0
			}
		case diff.removed && key != "":
			if master, ok := before[""]; ok {
				diff.properties, diff.parameters = strictSharingResourceDiffProperties(master.component, beforeComponent.component, map[string]bool{"RECURRENCE-ID": true, "RRULE": true})
				diff.changed = len(diff.properties) != 0
			}
		default:
			diff.changed = true
		}
		diffs[key] = diff
	}
	return diffs, nil
}

func strictSharingRecurrenceDiffForIdentifier(identifier string, diffs map[string]strictSharingRecurrenceDiff) (string, strictSharingRecurrenceDiff, error) {
	if diff, ok := diffs[identifier]; ok {
		return identifier, diff, nil
	}
	for key, diff := range diffs {
		if diff.rawID == identifier && key != identifier {
			if !diff.floating {
				return "", diff, fmt.Errorf("recurrence identifier %q must be normalized to UTC %q for a non-floating value", identifier, key)
			}
		}
	}
	return "", strictSharingRecurrenceDiff{}, fmt.Errorf("recurrence %q did not change in the actual fixture", identifier)
}

func strictSharingRecurrenceFlags(node *strictXMLNode, key string, diff strictSharingRecurrenceDiff) error {
	if !diff.added && !diff.removed && !diff.changed {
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
	if (len(changes) != 0) != diff.changed {
		return fmt.Errorf("recurrence %q changes presence differs from the actual fixture", key)
	}
	if len(changes) == 1 {
		if err := strictSharingResourceChangeValidateProperties(changes[0], diff.strictSharingResourceComponentDiff); err != nil {
			return err
		}
	}
	return nil
}

func strictSharingRecurrenceCombined(node *strictXMLNode, master *strictXMLNode, identifier string, diffs map[string]strictSharingRecurrenceDiff) error {
	if !strictSharingResourceChangeEmpty(master) {
		return fmt.Errorf("master is not empty")
	}
	masterDiff, ok := diffs[""]
	if !ok || masterDiff.added || masterDiff.removed || !masterDiff.changed {
		return fmt.Errorf("combined master/recurrence identifier is not an actual cancellation master change")
	}
	key, recurrenceDiff, err := strictSharingRecurrenceDiffForIdentifier(identifier, diffs)
	if err != nil {
		return err
	}
	if !recurrenceDiff.removed || recurrenceDiff.added {
		return fmt.Errorf("combined master/recurrence identifier %q is not an actual removed override", key)
	}
	added := strictXMLChildren(node, calendarserverNS, "added")
	removed := strictXMLChildren(node, calendarserverNS, "removed")
	changes := strictXMLChildren(node, calendarserverNS, "changes")
	if len(added) != 0 || len(removed) != 1 || len(changes) != 1 {
		return fmt.Errorf("combined cancellation requires removed and master changes without added")
	}
	if !strictSharingResourceChangeEmpty(removed[0]) {
		return fmt.Errorf("combined cancellation removed is not empty")
	}
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS {
			return fmt.Errorf("recurrence contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
		switch child.Name.Local {
		case "master", "recurrenceid", "recurrence-id", "added", "removed", "changes":
		default:
			return fmt.Errorf("recurrence contains unexpected CS:%s", child.Name.Local)
		}
	}
	return strictSharingResourceChangeValidateProperties(changes[0], masterDiff.strictSharingResourceComponentDiff)
}

func strictSharingRecurrenceValidateEntry(node *strictXMLNode, diffs map[string]strictSharingRecurrenceDiff) (string, bool, error) {
	masters := strictXMLChildren(node, calendarserverNS, "master")
	dtdIDs := strictXMLChildren(node, calendarserverNS, "recurrenceid")
	proseIDs := strictXMLChildren(node, calendarserverNS, "recurrence-id")
	if len(masters) > 1 || len(dtdIDs)+len(proseIDs) > 1 {
		return "", false, fmt.Errorf("recurrence contains duplicate master or recurrence identifiers")
	}
	identifierCount := len(dtdIDs) + len(proseIDs)
	if len(masters) == 1 && identifierCount == 1 {
		var identifierNode *strictXMLNode
		if len(dtdIDs) == 1 {
			identifierNode = dtdIDs[0]
		} else {
			identifierNode = proseIDs[0]
		}
		identifier := strings.TrimSpace(strictXMLText(identifierNode))
		if identifier == "" || len(identifierNode.Children) != 0 || len(strictSharingNotificationAttributes(identifierNode)) != 0 {
			return "", false, fmt.Errorf("recurrence identifier must be one nonempty value")
		}
		if err := strictSharingRecurrenceCombined(node, masters[0], identifier, diffs); err != nil {
			return "", false, err
		}
		key, _, err := strictSharingRecurrenceDiffForIdentifier(identifier, diffs)
		return key, true, err
	}
	if len(masters)+identifierCount != 1 {
		return "", false, fmt.Errorf("recurrence must contain exactly one master or recurrence identifier")
	}
	key := ""
	combined := false
	if identifierCount == 1 {
		var identifierNode *strictXMLNode
		if len(dtdIDs) == 1 {
			identifierNode = dtdIDs[0]
		} else {
			identifierNode = proseIDs[0]
		}
		identifier := strings.TrimSpace(strictXMLText(identifierNode))
		if identifier == "" || len(identifierNode.Children) != 0 || len(strictSharingNotificationAttributes(identifierNode)) != 0 {
			return "", false, fmt.Errorf("recurrence identifier must be one nonempty value")
		}
		var err error
		key, _, err = strictSharingRecurrenceDiffForIdentifier(identifier, diffs)
		if err != nil {
			return "", false, err
		}
	} else if !strictSharingResourceChangeEmpty(masters[0]) {
		return "", false, fmt.Errorf("master is not empty")
	}
	diff := diffs[key]
	if err := strictSharingRecurrenceFlags(node, key, diff); err != nil {
		return "", false, err
	}
	last := -1
	for _, child := range node.Children {
		if child.Name.Space != calendarserverNS {
			return "", false, fmt.Errorf("recurrence contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
		rank := -1
		switch child.Name.Local {
		case "master", "recurrenceid", "recurrence-id":
			rank = 0
		case "added":
			rank = 1
		case "removed":
			rank = 2
		case "changes":
			rank = 3
		}
		if rank < 0 || rank < last {
			return "", false, fmt.Errorf("recurrence contains unexpected or out-of-order CS:%s", child.Name.Local)
		}
		last = rank
	}
	return key, combined, nil
}

func strictSharingRecurrenceValidateCalendarChanges(nodes []*strictXMLNode, transition strictSharingResourceChangeTransition) error {
	diffs, err := strictSharingRecurrenceDiffs(transition.before, transition.after)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, node := range nodes {
		recurrences := strictXMLChildren(node, calendarserverNS, "recurrence")
		if len(recurrences) == 0 {
			return fmt.Errorf("calendar-changes contains no recurrence")
		}
		for _, child := range node.Children {
			if child.Name.Space != calendarserverNS || child.Name.Local != "recurrence" {
				return fmt.Errorf("calendar-changes contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
			}
		}
		for _, recurrence := range recurrences {
			key, combined, err := strictSharingRecurrenceValidateEntry(recurrence, diffs)
			if err != nil {
				return err
			}
			identifiers := []string{"id:" + key}
			if key == "" {
				identifiers[0] = "master"
			}
			if combined {
				identifiers = append(identifiers, "master")
			}
			for _, identifier := range identifiers {
				if seen[identifier] {
					return fmt.Errorf("calendar-changes repeats recurrence identifier %s", identifier)
				}
				seen[identifier] = true
			}
		}
	}
	return nil
}

func strictSharingRecurrenceRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	base := &strictSharingNotifyFixture{env: env, batch: "19h.12b", profile: strictSharingNotifyProfile{name: "recurrence-matrix", access: "read", actorOwner: true, components: []string{"VEVENT", "VTODO"}}}
	fixture := &strictSharingResourceChangeFixture{strictSharingNotifyFixture: base, recipient: t.Client2, history: map[string][]strictSharingResourceChangeTransition{}, batch: "19h.12b", recurrenceValidator: strictSharingRecurrenceValidateCalendarChanges}
	stages := []string{"unchanged-add", "changed-add", "override-change", "unchanged-remove", "changed-remove", "cancellation", "orphan-add", "orphan-change", "orphan-remove"}
	defer func() {
		if fixture.cleaned || fixture.flow == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := strictSharingNotifyCleanupStages(cleanupCtx, t, base, stages); err != nil {
			t.Errorf("19h.12b deferred cleanup: %v", err)
		}
	}()
	if err := strictSharingNotifySetup(ctx, t, base); err != nil {
		return err
	}
	fixture.identity, err = strictSharingResourceChangeIdentityDiscover(ctx, t, t.Client, ownPrincipal(t))
	if err != nil {
		return err
	}
	t.Notef("19h.12b specification note: prose uses recurrence-id while the DTD and examples use recurrenceid; either single spelling is validated and duplicate identifiers are rejected")
	t.Notef("19h.12b specification note: cancellation prose requires master alongside a recurrence identifier although the DTD makes them alternatives; separate DTD-shaped entries and an emitted combined cancellation are validated without requiring that contradictory shape")
	t.Notef("19h.12b calendar-changes remains optional under section 5.3.1; omission is accepted and every emitted recurrence detail is checked against the actual before/after fixture")
	uid := func(stage string) string { return fixture.flow.token + "-" + stage + "@caldavtest.local" }
	utc := strictSharingRecurrenceMaster("20990202T090000Z", "")
	zoned := strictSharingRecurrenceMaster("20990202T090000", strictSharingRecurrenceTZID)
	floating := strictSharingRecurrenceMaster("20990202T090000", "")
	orphan := strictSharingRecurrenceOverride(utc, "Master")
	operateOrphan := func(stage string, body []byte) error {
		fixture.unsupportedRefusal = true
		err := fixture.operate(ctx, t, stage, "updated", body)
		fixture.unsupportedRefusal = false
		return err
	}
	if err := fixture.operate(ctx, t, "unchanged-add", "created", strictSharingRecurrenceBody(uid("unchanged-add"), false, utc)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "unchanged-add", "updated", strictSharingRecurrenceBody(uid("unchanged-add"), false, utc, strictSharingRecurrenceOverride(utc, "Master"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "changed-add", "created", strictSharingRecurrenceBody(uid("changed-add"), false, zoned)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "changed-add", "updated", strictSharingRecurrenceBody(uid("changed-add"), false, zoned, strictSharingRecurrenceOverride(zoned, "Override"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "override-change", "created", strictSharingRecurrenceBody(uid("override-change"), false, floating, strictSharingRecurrenceOverride(floating, "Master"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "override-change", "updated", strictSharingRecurrenceBody(uid("override-change"), false, floating, strictSharingRecurrenceOverride(floating, "Changed"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "unchanged-remove", "created", strictSharingRecurrenceBody(uid("unchanged-remove"), false, utc, strictSharingRecurrenceOverride(utc, "Master"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "unchanged-remove", "updated", strictSharingRecurrenceBody(uid("unchanged-remove"), false, utc)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "changed-remove", "created", strictSharingRecurrenceBody(uid("changed-remove"), false, utc, strictSharingRecurrenceOverride(utc, "Override"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "changed-remove", "updated", strictSharingRecurrenceBody(uid("changed-remove"), false, utc)); err != nil {
		return err
	}
	cancelled := utc
	cancelled.exdate = utc.start
	if err := fixture.operate(ctx, t, "cancellation", "created", strictSharingRecurrenceBody(uid("cancellation"), false, utc, strictSharingRecurrenceOverride(utc, "Master"))); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "cancellation", "updated", strictSharingRecurrenceBody(uid("cancellation"), false, cancelled)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "orphan-add", "created", strictSharingRecurrenceBody(uid("orphan-add"), true)); err != nil {
		return err
	}
	if err := operateOrphan("orphan-add", strictSharingRecurrenceBody(uid("orphan-add"), false, orphan)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "orphan-change", "created", strictSharingRecurrenceBody(uid("orphan-change"), true)); err != nil {
		return err
	}
	if err := operateOrphan("orphan-change", strictSharingRecurrenceBody(uid("orphan-change"), false, orphan)); err != nil {
		return err
	}
	changedOrphan := orphan
	changedOrphan.summary = "Changed"
	if err := fixture.operate(ctx, t, "orphan-change", "updated", strictSharingRecurrenceBody(uid("orphan-change"), false, changedOrphan)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "orphan-remove", "created", strictSharingRecurrenceBody(uid("orphan-remove"), true)); err != nil {
		return err
	}
	if err := operateOrphan("orphan-remove", strictSharingRecurrenceBody(uid("orphan-remove"), false, orphan)); err != nil {
		return err
	}
	if err := fixture.operate(ctx, t, "orphan-remove", "updated", strictSharingRecurrenceBody(uid("orphan-remove"), true)); err != nil {
		return err
	}
	if err := strictSharingNotifyCleanupStages(ctx, t, base, stages); err != nil {
		t.Errorf("19h.12b cleanup: %v", err)
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	t.Notef("19h.12b nine-profile recurrence matrix and baseline-preserving verified cleanup completed")
	return nil
}
