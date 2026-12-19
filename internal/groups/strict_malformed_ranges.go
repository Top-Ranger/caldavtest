package groups

import (
	"context"
	"errors"
	"fmt"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictRangeVariant struct {
	name  string
	attrs string
}

const strictValidRangeAttrs = ` start="20260601T090000Z" end="20260601T120000Z"`

func strictMalformedRangeVariants(required bool) []strictRangeVariant {
	variants := []strictRangeVariant{{name: "missing both attributes"}}
	if required {
		variants = append(variants,
			strictRangeVariant{name: "missing start", attrs: ` end="20260601T120000Z"`},
			strictRangeVariant{name: "missing end", attrs: ` start="20260601T090000Z"`},
		)
	}
	return append(variants,
		strictRangeVariant{name: "floating start", attrs: ` start="20260601T100000" end="20260601T120000Z"`},
		strictRangeVariant{name: "floating end", attrs: ` start="20260601T090000Z" end="20260601T100000"`},
		strictRangeVariant{name: "invalid start", attrs: ` start="not-a-date" end="20260601T120000Z"`},
		strictRangeVariant{name: "invalid end", attrs: ` start="20260601T090000Z" end="not-a-date"`},
		strictRangeVariant{name: "equal endpoints", attrs: ` start="20260601T100000Z" end="20260601T100000Z"`},
		strictRangeVariant{name: "reversed endpoints", attrs: ` start="20260601T120000Z" end="20260601T090000Z"`},
	)
}

func strictRangeQuery(dataElement, filter string) []byte {
	return []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data>` + dataElement + `</C:calendar-data></D:prop><C:filter>` + filter + `</C:filter></C:calendar-query>`)
}

func strictRangeComponentFilter(component, attrs string) string {
	return `<C:comp-filter name="VCALENDAR"><C:comp-filter name="` + component + `"><C:time-range` + attrs + `/></C:comp-filter></C:comp-filter>`
}

func strictExpectMalformedRangeReport(ctx context.Context, t *harness.T, calendar, label string, body []byte) error {
	resp, err := t.Fixtures.Request(ctx, "REPORT", calendar, body, map[string]string{"Depth": "1"})
	if err != nil {
		return err
	}
	strictExpectErrorIn(t, label, resp, caldavNamespace, "valid-filter", 403, 409)
	strictExpectNoReportResponses(t, label, resp.Body)
	return nil
}

func strictRunMalformedRangeFamily(ctx context.Context, t *harness.T, calendar, label string, required bool, dataElement, filter func(string) string) error {
	for _, variant := range strictMalformedRangeVariants(required) {
		body := strictRangeQuery(dataElement(variant.attrs), filter(variant.attrs))
		if err := strictExpectMalformedRangeReport(ctx, t, calendar, label+": "+variant.name, body); err != nil {
			return err
		}
	}
	return nil
}

func strictMalformedRecurringEvent(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDTEND:20260601T110000Z\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Recurring\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictMalformedRangeCase() harness.Case {
	return harness.Case{
		ID: "19d.27-malformed-range-xml", Group: "strict-filters", Kind: harness.Negative,
		Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
		Run: func(ctx context.Context, t *harness.T) error {
			recurringUID := fmt.Sprintf("strict-malformed-recurring-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			outsideUID := fmt.Sprintf("strict-malformed-outside-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			events, err := strictCreateFilterFixture(ctx, t, "strict-malformed-ranges", "VEVENT", []strictFilterObject{
				{name: "recurring", uid: recurringUID, body: strictMalformedRecurringEvent(recurringUID)},
				{name: "outside", uid: outsideUID, body: strictFloatingEvent(outsideUID, "", "20260701T100000Z", "20260701T110000Z")},
			})
			if err != nil {
				return err
			}
			validFilter := strictRangeComponentFilter("VEVENT", strictValidRangeAttrs)
			for _, control := range []struct {
				label  string
				body   []byte
				wanted []string
			}{
				{label: "valid start-only time-range", body: strictRangeQuery("", strictRangeComponentFilter("VEVENT", ` start="20260615T000000Z"`)), wanted: []string{"outside"}},
				{label: "valid end-only time-range", body: strictRangeQuery("", strictRangeComponentFilter("VEVENT", ` end="20260615T000000Z"`)), wanted: []string{"recurring"}},
				{label: "valid two-sided time-range", body: strictRangeQuery("", validFilter), wanted: []string{"recurring"}},
				{label: "valid expand", body: strictRangeQuery(`<C:expand`+strictValidRangeAttrs+`/>`, validFilter), wanted: []string{"recurring"}},
				{label: "valid limit-recurrence-set", body: strictRangeQuery(`<C:limit-recurrence-set`+strictValidRangeAttrs+`/>`, validFilter), wanted: []string{"recurring"}},
			} {
				if _, err := strictCalendarQueryResponses(ctx, t, events.Calendar, control.label, control.body, strictFilterObjectPaths(events, control.wanted...)); err != nil {
					return err
				}
			}
			ignoreAttrs := func(string) string { return "" }
			if err := strictRunMalformedRangeFamily(ctx, t, events.Calendar, "malformed time-range", false, ignoreAttrs, func(attrs string) string {
				return strictRangeComponentFilter("VEVENT", attrs)
			}); err != nil {
				return err
			}
			for _, family := range []struct {
				label   string
				element string
			}{
				{label: "malformed expand", element: "expand"},
				{label: "malformed limit-recurrence-set", element: "limit-recurrence-set"},
			} {
				if err := strictRunMalformedRangeFamily(ctx, t, events.Calendar, family.label, true, func(attrs string) string {
					return "<C:" + family.element + attrs + "/>"
				}, func(string) string { return validFilter }); err != nil {
					return err
				}
			}
			matchingUID := fmt.Sprintf("strict-malformed-freebusy-matching-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			outsideFreeBusyUID := fmt.Sprintf("strict-malformed-freebusy-outside-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			freeBusy, err := strictCreateFilterFixture(ctx, t, "strict-malformed-freebusy", "VFREEBUSY", []strictFilterObject{
				{name: "matching", uid: matchingUID, body: strictFilterFreeBusy(matchingUID, []string{"FREEBUSY;FBTYPE=BUSY:20260601T100000Z/20260601T110000Z"})},
				{name: "outside", uid: outsideFreeBusyUID, body: strictFilterFreeBusy(outsideFreeBusyUID, []string{"FREEBUSY;FBTYPE=BUSY:20260701T100000Z/20260701T110000Z"})},
			})
			if err != nil {
				if errors.Is(err, fixtures.ErrUnsupported) {
					t.Notef("VFREEBUSY variant skipped: %v", err)
					return nil
				}
				return err
			}
			validFreeBusyFilter := strictRangeComponentFilter("VFREEBUSY", strictValidRangeAttrs)
			validBody := strictRangeQuery(`<C:limit-freebusy-set`+strictValidRangeAttrs+`/>`, validFreeBusyFilter)
			if _, err := strictCalendarQueryResponses(ctx, t, freeBusy.Calendar, "valid limit-freebusy-set", validBody, strictFilterObjectPaths(freeBusy, "matching")); err != nil {
				return err
			}
			return strictRunMalformedRangeFamily(ctx, t, freeBusy.Calendar, "malformed limit-freebusy-set", true, func(attrs string) string {
				return "<C:limit-freebusy-set" + attrs + "/>"
			}, func(string) string { return validFreeBusyFilter })
		},
	}
}
