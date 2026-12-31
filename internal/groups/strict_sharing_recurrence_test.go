package groups

import (
	"strings"
	"testing"
)

func strictSharingRecurrenceTestXML(t *testing.T, inner string) *strictXMLNode {
	t.Helper()
	root, err := strictParseXML([]byte(`<CS:calendar-changes xmlns:CS="` + csNS + `">` + inner + `</CS:calendar-changes>`))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func strictSharingRecurrenceTestTransition(before, after []byte) strictSharingResourceChangeTransition {
	return strictSharingResourceChangeTransition{before: before, after: after}
}

func TestStrictSharingRecurrenceDiffMatrix(t *testing.T) {
	utc := strictSharingRecurrenceMaster("20990202T090000Z", "")
	zoned := strictSharingRecurrenceMaster("20990202T090000", strictSharingRecurrenceTZID)
	floating := strictSharingRecurrenceMaster("20990202T090000", "")
	orphan := strictSharingRecurrenceOverride(utc, "Master")
	changedOrphan := orphan
	changedOrphan.summary = "Changed"
	cancelled := utc
	cancelled.exdate = utc.start
	for _, test := range []struct {
		name           string
		before         []byte
		after          []byte
		key            string
		added          bool
		removed        bool
		changed        bool
		property       string
		masterProperty string
	}{
		{name: "unchanged-add", before: strictSharingRecurrenceBody("u", false, utc), after: strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master")), key: "20990202T090000Z", added: true},
		{name: "changed-add-utc", before: strictSharingRecurrenceBody("u", false, zoned), after: strictSharingRecurrenceBody("u", false, zoned, strictSharingRecurrenceOverride(zoned, "Override")), key: "20990202T140000Z", added: true, changed: true, property: "SUMMARY"},
		{name: "override-change-floating", before: strictSharingRecurrenceBody("u", false, floating, strictSharingRecurrenceOverride(floating, "Master")), after: strictSharingRecurrenceBody("u", false, floating, strictSharingRecurrenceOverride(floating, "Changed")), key: "20990202T090000", changed: true, property: "SUMMARY"},
		{name: "unchanged-remove", before: strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master")), after: strictSharingRecurrenceBody("u", false, utc), key: "20990202T090000Z", removed: true},
		{name: "changed-remove", before: strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Override")), after: strictSharingRecurrenceBody("u", false, utc), key: "20990202T090000Z", removed: true, changed: true, property: "SUMMARY"},
		{name: "cancellation", before: strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master")), after: strictSharingRecurrenceBody("u", false, cancelled), key: "20990202T090000Z", removed: true, masterProperty: "EXDATE"},
		{name: "orphan-add", before: strictSharingRecurrenceBody("u", true), after: strictSharingRecurrenceBody("u", false, orphan), key: "20990202T090000Z", added: true},
		{name: "orphan-change", before: strictSharingRecurrenceBody("u", false, orphan), after: strictSharingRecurrenceBody("u", false, changedOrphan), key: "20990202T090000Z", changed: true, property: "SUMMARY"},
		{name: "orphan-remove", before: strictSharingRecurrenceBody("u", false, orphan), after: strictSharingRecurrenceBody("u", true), key: "20990202T090000Z", removed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			diffs, err := strictSharingRecurrenceDiffs(test.before, test.after)
			if err != nil {
				t.Fatal(err)
			}
			diff, ok := diffs[test.key]
			if !ok {
				t.Fatalf("diffs = %+v, missing key %q", diffs, test.key)
			}
			if diff.added != test.added || diff.removed != test.removed || diff.changed != test.changed {
				t.Errorf("diff = %+v, want added=%v removed=%v changed=%v", diff, test.added, test.removed, test.changed)
			}
			if test.property != "" && !diff.properties[test.property] {
				t.Errorf("diff properties = %+v, want %s", diff.properties, test.property)
			}
			if test.property == "" && len(diff.properties) != 0 {
				t.Errorf("diff properties = %+v, want none", diff.properties)
			}
			if test.masterProperty != "" {
				master := diffs[""]
				if !master.changed || !master.properties[test.masterProperty] {
					t.Errorf("master diff = %+v, want %s", master, test.masterProperty)
				}
			}
		})
	}
}

func TestStrictSharingRecurrenceValidatorReferences(t *testing.T) {
	utc := strictSharingRecurrenceMaster("20990202T090000Z", "")
	zoned := strictSharingRecurrenceMaster("20990202T090000", strictSharingRecurrenceTZID)
	floating := strictSharingRecurrenceMaster("20990202T090000", "")
	orphan := strictSharingRecurrenceOverride(utc, "Master")
	changedOrphan := orphan
	changedOrphan.summary = "Changed"
	cancelled := utc
	cancelled.exdate = utc.start
	unchangedAddBefore := strictSharingRecurrenceBody("u", false, utc)
	unchangedAddAfter := strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master"))
	changedAddBefore := strictSharingRecurrenceBody("u", false, zoned)
	changedAddAfter := strictSharingRecurrenceBody("u", false, zoned, strictSharingRecurrenceOverride(zoned, "Override"))
	overrideBefore := strictSharingRecurrenceBody("u", false, floating, strictSharingRecurrenceOverride(floating, "Master"))
	overrideAfter := strictSharingRecurrenceBody("u", false, floating, strictSharingRecurrenceOverride(floating, "Changed"))
	unchangedRemoveBefore := strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master"))
	unchangedRemoveAfter := strictSharingRecurrenceBody("u", false, utc)
	changedRemoveBefore := strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Override"))
	cancellationBefore := strictSharingRecurrenceBody("u", false, utc, strictSharingRecurrenceOverride(utc, "Master"))
	cancellationAfter := strictSharingRecurrenceBody("u", false, cancelled)
	orphanAddBefore := strictSharingRecurrenceBody("u", true)
	orphanAddAfter := strictSharingRecurrenceBody("u", false, orphan)
	orphanChangeAfter := strictSharingRecurrenceBody("u", false, changedOrphan)
	for _, test := range []struct {
		name   string
		before []byte
		after  []byte
		xml    string
	}{
		{name: "unchanged-add", before: unchangedAddBefore, after: unchangedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:added/></CS:recurrence>`},
		{name: "changed-add", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T140000Z</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`},
		{name: "changed-add-prose-id", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrence-id>20990202T140000Z</CS:recurrence-id><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`},
		{name: "changed-add-empty-changes", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T140000Z</CS:recurrenceid><CS:added/><CS:changes/></CS:recurrence>`},
		{name: "override-change-floating", before: overrideBefore, after: overrideAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000</CS:recurrenceid><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`},
		{name: "unchanged-remove", before: unchangedRemoveBefore, after: unchangedRemoveAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence>`},
		{name: "changed-remove", before: changedRemoveBefore, after: unchangedRemoveAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`},
		{name: "cancellation-separate", before: cancellationBefore, after: cancellationAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence><CS:recurrence><CS:master/><CS:changes><CS:changed-property name="EXDATE"/></CS:changes></CS:recurrence>`},
		{name: "cancellation-combined", before: cancellationBefore, after: cancellationAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:master/><CS:removed/><CS:changes><CS:changed-property name="EXDATE"/></CS:changes></CS:recurrence>`},
		{name: "orphan-add", before: orphanAddBefore, after: orphanAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:added/></CS:recurrence>`},
		{name: "orphan-change", before: orphanAddAfter, after: orphanChangeAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`},
		{name: "orphan-remove", before: orphanAddAfter, after: orphanAddBefore, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence>`},
	} {
		t.Run("valid_"+test.name, func(t *testing.T) {
			node := strictSharingRecurrenceTestXML(t, test.xml)
			if err := strictSharingRecurrenceValidateCalendarChanges([]*strictXMLNode{node}, strictSharingRecurrenceTestTransition(test.before, test.after)); err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := strictSharingRecurrenceValidateCalendarChanges(nil, strictSharingRecurrenceTestTransition(unchangedAddBefore, unchangedAddAfter)); err != nil {
		t.Fatalf("omitted optional calendar-changes: %v", err)
	}
	for _, test := range []struct {
		name   string
		before []byte
		after  []byte
		xml    string
		detail string
	}{
		{name: "local-instead-of-utc", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "must be normalized to UTC"},
		{name: "wrong-id", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990203T140000Z</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "did not change"},
		{name: "added-flag", before: unchangedAddBefore, after: unchangedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence>`, detail: "added/removed flags differ"},
		{name: "extra-changes", before: unchangedAddBefore, after: unchangedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "changes presence differs"},
		{name: "missing-changes", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T140000Z</CS:recurrenceid><CS:added/></CS:recurrence>`, detail: "changes presence differs"},
		{name: "wrong-property", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T140000Z</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="DTSTART"/></CS:changes></CS:recurrence>`, detail: "changed-property DTSTART did not change"},
		{name: "remove-extra-changes", before: unchangedRemoveBefore, after: unchangedRemoveAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "changes presence differs"},
		{name: "remove-missing-changes", before: changedRemoveBefore, after: unchangedRemoveAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence>`, detail: "changes presence differs"},
		{name: "orphan-add-changes", before: orphanAddBefore, after: orphanAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "changes presence differs"},
		{name: "orphan-remove-changes", before: orphanAddAfter, after: orphanAddBefore, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "changes presence differs"},
		{name: "cancellation-master-property", before: cancellationBefore, after: cancellationAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:removed/></CS:recurrence><CS:recurrence><CS:master/><CS:changes><CS:changed-property name="RRULE"/></CS:changes></CS:recurrence>`, detail: "changed-property RRULE did not change"},
		{name: "combined-outside-cancellation", before: overrideBefore, after: overrideAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000</CS:recurrenceid><CS:master/><CS:removed/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "combined master/recurrence identifier"},
		{name: "duplicate-identifiers", before: changedAddBefore, after: changedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T140000Z</CS:recurrenceid><CS:recurrence-id>20990202T140000Z</CS:recurrence-id><CS:added/><CS:changes><CS:changed-property name="SUMMARY"/></CS:changes></CS:recurrence>`, detail: "duplicate master or recurrence identifiers"},
		{name: "out-of-order", before: unchangedAddBefore, after: unchangedAddAfter, xml: `<CS:recurrence><CS:added/><CS:recurrenceid>20990202T090000Z</CS:recurrenceid></CS:recurrence>`, detail: "out-of-order"},
		{name: "unknown-child", before: unchangedAddBefore, after: unchangedAddAfter, xml: `<CS:recurrence><CS:recurrenceid>20990202T090000Z</CS:recurrenceid><CS:added/><CS:unknown/></CS:recurrence>`, detail: "unexpected or out-of-order"},
		{name: "empty", before: unchangedAddBefore, after: unchangedAddAfter, xml: ``, detail: "contains no recurrence"},
	} {
		t.Run("invalid_"+test.name, func(t *testing.T) {
			node := strictSharingRecurrenceTestXML(t, test.xml)
			err := strictSharingRecurrenceValidateCalendarChanges([]*strictXMLNode{node}, strictSharingRecurrenceTestTransition(test.before, test.after))
			if err == nil || !strings.Contains(err.Error(), test.detail) {
				t.Fatalf("error = %v, want substring %q", err, test.detail)
			}
		})
	}
}

func strictSharingRecurrenceFakeID(name, value string) string {
	return `<CS:` + name + `>` + value + `</CS:` + name + `>`
}

func strictSharingRecurrenceFakeChanges(property string) string {
	if property == "" {
		return ""
	}
	return `<CS:changes><CS:changed-property name="` + property + `"/></CS:changes>`
}

func (f *strictSharingNotificationFake) resourceNotificationDetails(objectPath, operation string, before, after []byte) string {
	if strings.HasPrefix(f.fault, "recurrence-") {
		return f.recurrenceDetails(objectPath, operation, before)
	}
	return f.resourceDetails(objectPath, operation)
}

func (f *strictSharingNotificationFake) recurrenceDetails(objectPath, operation string, before []byte) string {
	if operation != "updated" || f.fault == "recurrence-minimal" {
		return ""
	}
	stage := objectPath
	if index := strings.LastIndex(stage, "/"); index >= 0 {
		stage = stage[index+1:]
	}
	stage = strings.TrimSuffix(stage, ".ics")
	if f.fault == "recurrence-empty" {
		return `<CS:content/><CS:calendar-changes></CS:calendar-changes>`
	}
	identifierName := "recurrenceid"
	if f.fault == "recurrence-prose" {
		identifierName = "recurrence-id"
	}
	identifier := "20990202T090000Z"
	added := false
	removed := false
	property := ""
	masterProperty := ""
	switch stage {
	case "unchanged-add":
		added = true
	case "changed-add":
		identifier = "20990202T140000Z"
		added = true
		property = "SUMMARY"
	case "override-change":
		identifier = "20990202T090000"
		property = "SUMMARY"
	case "unchanged-remove":
		removed = true
	case "changed-remove":
		removed = true
		property = "SUMMARY"
	case "cancellation":
		removed = true
		masterProperty = "EXDATE"
	case "orphan-add":
		added = true
	case "orphan-change":
		property = "SUMMARY"
	case "orphan-remove":
		removed = true
	default:
		return ""
	}
	if stage == "orphan-change" || stage == "orphan-remove" {
		components, _ := strictSharingResourceChangeComponents(before)
		if len(components) == 0 {
			added = true
			removed = false
			property = ""
		}
	}
	switch f.fault {
	case "recurrence-id-wrong":
		if stage == "changed-add" {
			identifier = "20990203T140000Z"
		}
	case "recurrence-id-local":
		if stage == "changed-add" {
			identifier = "20990202T090000"
		}
	case "recurrence-flag-added":
		if stage == "unchanged-add" {
			added = false
			removed = true
		}
	case "recurrence-changes-missing":
		if stage == "changed-add" {
			property = ""
		}
	case "recurrence-changes-extra":
		if stage == "unchanged-add" {
			property = "SUMMARY"
		}
	case "recurrence-property-wrong":
		if stage == "override-change" {
			property = "DTSTART"
		}
	case "recurrence-remove-changes-missing":
		if stage == "changed-remove" {
			property = ""
		}
	case "recurrence-remove-changes-extra":
		if stage == "unchanged-remove" {
			property = "SUMMARY"
		}
	case "recurrence-orphan-add-changes":
		if stage == "orphan-add" {
			property = "SUMMARY"
		}
	case "recurrence-orphan-remove-changes":
		if stage == "orphan-remove" {
			property = "SUMMARY"
		}
	case "recurrence-cancellation-master":
		if stage == "cancellation" {
			masterProperty = "RRULE"
		}
	case "recurrence-cancellation-flag":
		if stage == "cancellation" {
			added = true
			removed = false
		}
	}
	identifierXML := strictSharingRecurrenceFakeID(identifierName, identifier)
	if f.fault == "recurrence-duplicate-identifier" && stage == "changed-add" {
		identifierXML += strictSharingRecurrenceFakeID("recurrence-id", identifier)
	}
	combined := f.fault == "recurrence-prose" && stage == "cancellation" || f.fault == "recurrence-master-and-id" && stage == "unchanged-add"
	entry := `<CS:recurrence>` + identifierXML
	if combined {
		entry += `<CS:master/>`
	}
	if added {
		entry += `<CS:added/>`
	}
	if removed {
		entry += `<CS:removed/>`
	}
	if combined && stage == "cancellation" {
		entry += strictSharingRecurrenceFakeChanges(masterProperty)
	} else {
		entry += strictSharingRecurrenceFakeChanges(property)
	}
	if f.fault == "recurrence-unknown-child" && stage == "unchanged-add" {
		entry += `<CS:unknown/>`
	}
	entry += `</CS:recurrence>`
	if stage == "cancellation" && !combined {
		entry += `<CS:recurrence><CS:master/>` + strictSharingRecurrenceFakeChanges(masterProperty) + `</CS:recurrence>`
	}
	return `<CS:content/><CS:calendar-changes>` + entry + `</CS:calendar-changes>`
}
