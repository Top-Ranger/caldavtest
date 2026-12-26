package groups

import (
	"context"
	"fmt"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

func strictOpenEndedTimeRangeCase() harness.Case {
	return harness.Case{
		ID: "19d.27a-open-ended-time-range", Group: "strict-filters", Kind: harness.Positive,
		Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
		Run: func(ctx context.Context, t *harness.T) error {
			objects := []struct {
				name       string
				start, end string
			}{
				{name: "early", start: "20260601T080000Z", end: "20260601T090000Z"},
				{name: "middle", start: "20260601T100000Z", end: "20260601T110000Z"},
				{name: "late", start: "20260601T120000Z", end: "20260601T130000Z"},
			}
			filterObjects := make([]strictFilterObject, 0, len(objects))
			for _, object := range objects {
				uid := fmt.Sprintf("strict-open-ended-%s-%x@caldavtest.local", object.name, t.Fixtures.RNG().Uint64())
				filterObjects = append(filterObjects, strictFilterObject{name: object.name, uid: uid, body: strictFloatingEvent(uid, "", object.start, object.end)})
			}
			fixture, err := strictCreateFilterFixture(ctx, t, "strict-open-ended-time-range", "VEVENT", filterObjects)
			if err != nil {
				return err
			}
			component := func(timeRange string) string {
				return `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT">` + timeRange + `</C:comp-filter></C:comp-filter>`
			}
			property := func(timeRange string) string {
				return `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="DTSTART">` + timeRange + `</C:prop-filter></C:comp-filter></C:comp-filter>`
			}
			for _, query := range []struct {
				label  string
				filter string
				want   []string
			}{
				{label: "component start-only excludes event ending at start", filter: component(`<C:time-range start="20260601T110000Z"/>`), want: []string{"late"}},
				{label: "component end-only excludes event starting at end", filter: component(`<C:time-range end="20260601T100000Z"/>`), want: []string{"early"}},
				{label: "component two-sided control", filter: component(`<C:time-range start="20260601T100000Z" end="20260601T110000Z"/>`), want: []string{"middle"}},
				{label: "property start-only", filter: property(`<C:time-range start="20260601T100000Z"/>`), want: []string{"middle", "late"}},
				{label: "property end-only", filter: property(`<C:time-range end="20260601T110000Z"/>`), want: []string{"early", "middle"}},
				{label: "property two-sided control", filter: property(`<C:time-range start="20260601T100000Z" end="20260601T110000Z"/>`), want: []string{"middle"}},
				{label: "touching ranges do not overlap", filter: component(`<C:time-range start="20260601T090000Z" end="20260601T100000Z"/>`)},
			} {
				if _, err := strictCalendarQueryResponses(ctx, t, fixture.Calendar, query.label, dav.CalendarQueryBody(query.filter), strictFilterObjectPaths(fixture, query.want...)); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
