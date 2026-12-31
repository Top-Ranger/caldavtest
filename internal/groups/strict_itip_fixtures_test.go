package groups

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"testing"
)

func strictITIPTestFingerprint() string {
	var lines []string
	for key, rules := range strictITIPRawRules {
		for _, rule := range rules {
			lines = append(lines, strings.Join([]string{key, rule.Path, rule.Presence, rule.Kind}, "|"))
		}
	}
	for key, pairs := range strictITIPRawExclusions {
		for _, pair := range pairs {
			lines = append(lines, strings.Join([]string{key, "EXCLUDE", pair[0], pair[1]}, "|"))
		}
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + "\n"))
	return fmt.Sprintf("%x", sum)
}

func TestStrictITIPTableFingerprint(t *testing.T) {
	t.Parallel()
	if got := strictITIPTestFingerprint(); got != "9da0e0983f15581430f2a7c43ee20c26ac77b4da35819e335a994a324b170a0f" {
		t.Fatalf("table fingerprint = %s", got)
	}
	rules := 0
	for _, values := range strictITIPRawRules {
		rules += len(values)
	}
	exclusions := 0
	for _, values := range strictITIPRawExclusions {
		exclusions += len(values)
	}
	if len(strictITIPRawRules) != 25 || rules != 870 || exclusions != 15 {
		t.Fatalf("table counts = %d/%d/%d", len(strictITIPRawRules), rules, exclusions)
	}
	tables, err := strictITIPTables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 22 {
		t.Fatalf("method/component tables = %d, want 22", len(tables))
	}
}

func TestStrictITIPFixtureMatrix(t *testing.T) {
	t.Parallel()
	tables, err := strictITIPTables()
	if err != nil {
		t.Fatal(err)
	}
	uid := "urn:caldavtest:itip:matrix"
	organizer := "mailto:organizer@example.test"
	attendee := "mailto:attendee@example.test"
	controls := 0
	mutations := 0
	for _, table := range tables {
		controls += 3
		mutations += len(strictITIPMutations(table))
		t.Run(table.Component+"/"+table.Method, func(t *testing.T) {
			base, err := strictITIPBuildBase(table, uid, organizer, attendee)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := strictITIPParse(strictITIPSerialize(base)); err != nil {
				t.Fatal(err)
			}
			for _, reverse := range []bool{false, true} {
				if _, err := strictITIPBuildExtended(table, uid, organizer, attendee, reverse); err != nil {
					t.Errorf("extended reverse=%v: %v", reverse, err)
				}
			}
			for _, mutation := range strictITIPMutations(table) {
				if mutation.Operation == "value" && mutation.Rule.Path == "METHOD" {
					for _, method := range strictITIPMethods {
						if mutation.Value == method {
							t.Errorf("METHOD mutation uses another valid method %q", mutation.Value)
						}
					}
				}
				if _, err := strictITIPMutationBody(table, mutation, uid, organizer, attendee); err != nil {
					t.Errorf("%s: %v", mutation.Name, err)
				}
			}
		})
	}
	if controls != 66 || mutations != 1320 {
		t.Fatalf("controls/mutations = %d/%d, want 66/1320", controls, mutations)
	}
	t.Logf("validated %d tables, %d controls, and %d mutations", len(tables), controls, mutations)
}

func TestStrictITIPMethodComponentCells(t *testing.T) {
	t.Parallel()
	valid := 0
	invalid := 0
	for _, component := range strictITIPComponents {
		for _, method := range strictITIPMethods {
			body, err := strictITIPCellBody(component, method, "urn:caldavtest:cell", "mailto:organizer@example.test", "mailto:attendee@example.test")
			if err != nil {
				t.Errorf("%s/%s: %v", component, method, err)
				continue
			}
			if _, err := strictITIPParse(body); err != nil {
				t.Errorf("%s/%s parse: %v", component, method, err)
			}
			if _, err := strictITIPTableFor(component, method); err == nil {
				valid++
			} else {
				invalid++
			}
		}
	}
	if valid != 22 || invalid != 10 {
		t.Fatalf("valid/invalid cells = %d/%d, want 22/10", valid, invalid)
	}
}
