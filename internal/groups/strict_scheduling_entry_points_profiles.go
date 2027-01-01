package groups

import (
	"fmt"
	"strings"

	"caldavtest/internal/harness"
)

type strictEntryPointFreeBusyRejection struct {
	precondition string
	statuses     []int
}

type strictEntryPointFreeBusyProbe struct {
	name         string
	contentType  string
	precondition string
	statuses     []int
	alternatives []strictEntryPointFreeBusyRejection
	body         func(string) ([]byte, error)
}

func strictEntryPointFreeBusyMethodProbe(method, organizer, attendee string) strictEntryPointFreeBusyProbe {
	probe := strictEntryPointFreeBusyProbe{name: "METHOD " + method, precondition: "valid-scheduling-message", statuses: []int{400}, body: func(uid string) ([]byte, error) {
		body := strictFreeBusyRequestBody(uid, organizer, attendee)
		var err error
		if method == "PUBLISH" {
			body, err = strictFreeBusyEdit(body, "VFREEBUSY", "ATTENDEE", "remove", "")
			if err != nil {
				return nil, err
			}
		}
		return strictFreeBusyEdit(body, "VCALENDAR", "METHOD", "modify", method)
	}}
	if method == "REPLY" {
		probe.alternatives = []strictEntryPointFreeBusyRejection{
			{precondition: "valid-scheduling-message", statuses: []int{400}},
			{precondition: "valid-organizer", statuses: []int{403}},
		}
	}
	return probe
}

func strictEntryPointFreeBusyComponentProbe(component, organizer, attendee string) strictEntryPointFreeBusyProbe {
	return strictEntryPointFreeBusyProbe{name: "component " + component, precondition: "valid-scheduling-message", statuses: []int{400}, body: func(uid string) ([]byte, error) {
		if component == "VJOURNAL" {
			return []byte(strings.Join([]string{
				"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:REQUEST",
				"BEGIN:VJOURNAL", "UID:" + uid, "DTSTAMP:20260202T000000Z", "DTSTART;VALUE=DATE:20260202",
				"ORGANIZER:" + organizer, "ATTENDEE:" + attendee, "SUMMARY:Journal", "END:VJOURNAL", "END:VCALENDAR", "",
			}, "\r\n")), nil
		}
		if component == "VTIMEZONE" {
			return []byte(strings.Join([]string{
				"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:REQUEST",
				"BEGIN:VTIMEZONE", "TZID:America/New_York", "BEGIN:STANDARD", "DTSTART:20261101T020000",
				"TZOFFSETFROM:-0400", "TZOFFSETTO:-0500", "TZNAME:EST", "END:STANDARD", "END:VTIMEZONE", "END:VCALENDAR", "",
			}, "\r\n")), nil
		}
		body := strictSchedulingMatrixSourceBody(component, uid, organizer, attendee, "Wrong free-busy component")
		return strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REQUEST")
	}}
}

func strictEntryPointFreeBusyProbes(organizer, attendee string) []strictEntryPointFreeBusyProbe {
	probes := []strictEntryPointFreeBusyProbe{}
	for _, method := range []string{"REPLY", "PUBLISH", "CANCEL", "ADD", "COUNTER", "DECLINECOUNTER", "REFRESH"} {
		probes = append(probes, strictEntryPointFreeBusyMethodProbe(method, organizer, attendee))
	}
	for _, component := range []string{"VJOURNAL", "VTIMEZONE"} {
		probes = append(probes, strictEntryPointFreeBusyComponentProbe(component, organizer, attendee))
	}
	probes = append(probes,
		strictEntryPointFreeBusyProbe{name: "missing component", precondition: "valid-scheduling-message", statuses: []int{400}, body: func(uid string) ([]byte, error) {
			return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nMETHOD:REQUEST\r\nEND:VCALENDAR\r\n"), nil
		}},
		strictEntryPointFreeBusyProbe{name: "multiple VFREEBUSY", precondition: "valid-scheduling-message", statuses: []int{400}, body: func(uid string) ([]byte, error) {
			return strictFreeBusyDuplicateComponent(strictFreeBusyRequestBody(uid, organizer, attendee), "VFREEBUSY")
		}},
		strictEntryPointFreeBusyProbe{name: "mixed VEVENT", precondition: "valid-scheduling-message", statuses: []int{400}, body: func(uid string) ([]byte, error) {
			return strictAllowedChangeInsertComponent(strictFreeBusyRequestBody(uid, organizer, attendee), strictAllowedChangeTarget{component: "VCALENDAR"}, strictAllowedChangeTarget{component: "VEVENT"}, []string{
				"BEGIN:VEVENT", "UID:" + uid + "-event", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z",
				"ORGANIZER:" + organizer, "ATTENDEE:" + attendee, "SUMMARY:Other", "END:VEVENT",
			})
		}},
		strictEntryPointFreeBusyProbe{name: "malformed", precondition: "valid-scheduling-message", statuses: []int{400}, alternatives: []strictEntryPointFreeBusyRejection{
			{precondition: "valid-scheduling-message", statuses: []int{400}},
			{precondition: "valid-calendar-data", statuses: []int{403, 409}},
		}, body: func(uid string) ([]byte, error) {
			return []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nNOT-CLOSED"), nil
		}},
		strictEntryPointFreeBusyProbe{name: "unsupported media", contentType: "text/plain", precondition: "supported-calendar-data", statuses: []int{403, 409}, body: func(uid string) ([]byte, error) {
			return strictFreeBusyRequestBody(uid, organizer, attendee), nil
		}},
		strictEntryPointFreeBusyProbe{name: "wrong organizer", precondition: "valid-organizer", statuses: []int{403}, body: func(uid string) ([]byte, error) {
			body := strictFreeBusyRequestBody(uid, organizer, attendee)
			updated := strings.Replace(string(body), "ORGANIZER:"+organizer, "ORGANIZER:mailto:other@example.test", 1)
			if updated == string(body) {
				return nil, fmt.Errorf("organizer mutation did not apply")
			}
			return []byte(updated), nil
		}},
	)
	return probes
}

func registerStrictSchedulingEntryPoints(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling-entry-points",
		Cases: []harness.Case{
			{
				ID: strictEntryPointCaseID, Group: "strict-scheduling-entry-points", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictEntryPointRequired,
				Run: strictSchedulingDeliveryCase("19d.12", strictEntryPointRun),
			},
		},
	})
}
