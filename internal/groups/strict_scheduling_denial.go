package groups

import (
	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictSchedulingDenialCaseID = "19d.34e-scheduling-privilege-denial-matrix"

type strictSchedulingDenialCell struct {
	collection string
	component  string
	method     string
	allowed    []strictACEvaluationKey
	unrelated  []strictACEvaluationKey
}

type strictSchedulingDenialProfile struct {
	cell strictSchedulingDenialCell
}

func strictSchedulingDenialKey(local string) strictACEvaluationKey {
	return strictACEvaluationKey{space: caldavNamespace, local: local}
}

func strictSchedulingDenialDAVKey(local string) strictACEvaluationKey {
	return strictACEvaluationKey{space: davNamespace, local: local}
}

func strictSchedulingDenialBranch(collection string) strictACEvaluationKey {
	if collection == "inbox" {
		return strictSchedulingDenialKey("schedule-deliver")
	}
	return strictSchedulingDenialKey("schedule-send")
}

func strictSchedulingDenialApplicable(collection string) []strictACEvaluationKey {
	if collection == "inbox" {
		return []strictACEvaluationKey{
			strictSchedulingDenialKey("schedule-deliver"),
			strictSchedulingDenialKey("schedule-deliver-invite"),
			strictSchedulingDenialKey("schedule-deliver-reply"),
			strictSchedulingDenialKey("schedule-query-freebusy"),
		}
	}
	return []strictACEvaluationKey{
		strictSchedulingDenialKey("schedule-send"),
		strictSchedulingDenialKey("schedule-send-invite"),
		strictSchedulingDenialKey("schedule-send-reply"),
		strictSchedulingDenialKey("schedule-send-freebusy"),
	}
}

func strictSchedulingDenialCells() []strictSchedulingDenialCell {
	var cells []strictSchedulingDenialCell
	for _, collection := range []string{"inbox", "outbox"} {
		aggregate := strictSchedulingDenialBranch(collection)
		prefix := "schedule-deliver-"
		freebusy := "schedule-query-freebusy"
		if collection == "outbox" {
			prefix = "schedule-send-"
			freebusy = "schedule-send-freebusy"
		}
		invite := strictSchedulingDenialKey(prefix + "invite")
		reply := strictSchedulingDenialKey(prefix + "reply")
		for _, component := range []string{"VEVENT", "VTODO"} {
			for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
				leaf := invite
				if method == "REPLY" {
					leaf = reply
				}
				cells = append(cells, strictSchedulingDenialCell{collection: collection, component: component, method: method, allowed: []strictACEvaluationKey{aggregate, leaf}})
			}
		}
		cells = append(cells, strictSchedulingDenialCell{collection: collection, component: "VFREEBUSY", method: "REQUEST", allowed: []strictACEvaluationKey{aggregate, strictSchedulingDenialKey(freebusy)}})
	}
	for index := range cells {
		allowed := map[strictACEvaluationKey]bool{}
		for _, key := range cells[index].allowed {
			allowed[key] = true
		}
		for _, key := range strictSchedulingDenialApplicable(cells[index].collection) {
			if !allowed[key] {
				cells[index].unrelated = append(cells[index].unrelated, key)
			}
		}
	}
	return cells
}

func strictSchedulingDenialProfiles() []strictSchedulingDenialProfile {
	cells := strictSchedulingDenialCells()
	profiles := make([]strictSchedulingDenialProfile, 0, len(cells))
	for _, cell := range cells {
		profiles = append(profiles, strictSchedulingDenialProfile{cell: cell})
	}
	return profiles
}

func strictSchedulingDenialLabel(profile strictSchedulingDenialProfile) string {
	return profile.cell.collection + " " + profile.cell.component + " " + profile.cell.method
}

func strictSchedulingDenialRequired(f *discovery.Features) bool {
	return f.HasACL && f.Requires("calendar-access", "acl") && inboxRequired(f) && outboxRequired(f) && strictDefaultCalendarRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictSchedulingDenialExpectStatus(t *harness.T, label string, response *client.Response, codes ...int) bool {
	for _, code := range codes {
		if response.Status == code {
			return true
		}
	}
	t.Errorf("%s: status %d, want %v", label, response.Status, codes)
	return false
}

func strictSchedulingDenialResponse(t *harness.T, cl *client.Client, response *client.Response, path, label string) (*strictXMLNode, error) {
	return strictSchedulingPrivilegeResponse(t, cl, response, path, label)
}

func strictSchedulingDenialPairSet(path string, keys []strictACEvaluationKey) map[string]bool {
	pairs := map[string]bool{}
	canonical := strictPrincipalMatchPath(path)
	for _, key := range keys {
		pairs[strictPrivilegePair(canonical, key.space, key.local)] = true
	}
	return pairs
}

func registerStrictSchedulingDenial(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling-denial",
		Cases: []harness.Case{{
			ID: strictSchedulingDenialCaseID, Group: "strict-scheduling-denial", Kind: harness.Negative,
			Requires: []string{"calendar-access", "acl"}, RequiresFunc: strictSchedulingDenialRequired,
			Run: strictSchedulingDenialRunMatrix,
		}},
	})
}
