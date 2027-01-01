package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictFiltersFakeCalendar struct {
	timezone string
}

type strictFiltersFake struct {
	mu                         sync.Mutex
	calendars                  map[string]strictFiltersFakeCalendar
	objects                    map[string][]byte
	reports                    int
	rejectCalendar             bool
	ignoreRequestZone          bool
	utcFloating                bool
	overrideExplicitZone       bool
	extraHref                  bool
	duplicateHref              bool
	absoluteHrefs              bool
	cdata                      bool
	rejectFreeBusy             bool
	ignoreParamFilters         bool
	absentPropertyMatchesParam bool
	ignoreFreeBusyLimit        bool
	ignoreFreeBusyFilter       bool
	rejectOptional             map[string]bool
	optionalMode               string
	optionalStatus             int
	openEndedMode              string
	ignoreRangeValidation      bool
	rangeErrorStatus           int
	rangeErrorPrecondition     string
	rejectExtensionPUT         bool
}

func newStrictFiltersFake() *strictFiltersFake {
	return &strictFiltersFake{calendars: map[string]strictFiltersFakeCalendar{}, objects: map[string][]byte{}}
}

func strictFakeOffset(value string) int {
	value = strings.TrimSpace(value)
	if len(value) != 5 || value[0] != '+' && value[0] != '-' {
		return 0
	}
	hours, hourErr := strconv.Atoi(value[1:3])
	minutes, minuteErr := strconv.Atoi(value[3:5])
	if hourErr != nil || minuteErr != nil {
		return 0
	}
	offset := hours*3600 + minutes*60
	if value[0] == '-' {
		offset = -offset
	}
	return offset
}

func strictFakeZoneOffsets(document string) map[string]int {
	offsets := map[string]int{}
	inZone := false
	tzid := ""
	offset := ""
	for _, line := range ical.Unfold(document) {
		line = strings.TrimSpace(line)
		switch line {
		case "BEGIN:VTIMEZONE":
			inZone = true
			tzid = ""
			offset = ""
			continue
		case "END:VTIMEZONE":
			if tzid != "" && offset != "" {
				offsets[strings.ToUpper(tzid)] = strictFakeOffset(offset)
			}
			inZone = false
			continue
		}
		if !inZone {
			continue
		}
		if value, ok := strings.CutPrefix(line, "TZID:"); ok {
			tzid = strings.TrimSpace(value)
		}
		if value, ok := strings.CutPrefix(line, "TZOFFSETTO:"); ok {
			offset = strings.TrimSpace(value)
		}
	}
	return offsets
}

func strictFakeFirstOffset(document string) int {
	for _, offset := range strictFakeZoneOffsets(document) {
		return offset
	}
	return 0
}

func strictFakeEventTime(property strictICalProperty, floatingOffset int, zoneOffsets map[string]int, overrideExplicit bool) (time.Time, error) {
	value := strings.TrimSpace(property.Value)
	utc := strings.HasSuffix(value, "Z")
	value = strings.TrimSuffix(value, "Z")
	parsed, err := time.Parse("20060102T150405", value)
	if err != nil {
		return time.Time{}, err
	}
	if utc {
		return parsed, nil
	}
	offset := floatingOffset
	if zone := property.Parameters["TZID"]; zone != "" && !overrideExplicit {
		offset = zoneOffsets[strings.ToUpper(zone)]
	}
	return parsed.Add(-time.Duration(offset) * time.Second), nil
}

func strictFakeEventMatches(body []byte, calendarTimezone, requestTimezone string, start, end time.Time, fake *strictFiltersFake) (bool, error) {
	floatingOffset := strictFakeFirstOffset(calendarTimezone)
	if fake.utcFloating {
		floatingOffset = 0
	}
	if requestTimezone != "" && !fake.ignoreRequestZone {
		floatingOffset = strictFakeFirstOffset(requestTimezone)
	}
	zoneOffsets := strictFakeZoneOffsets(string(body))
	var startProperty, endProperty *strictICalProperty
	for _, property := range strictICalProperties(body, "DTSTART") {
		if property.Component == "VEVENT" {
			propertyCopy := property
			startProperty = &propertyCopy
			break
		}
	}
	for _, property := range strictICalProperties(body, "DTEND") {
		if property.Component == "VEVENT" {
			propertyCopy := property
			endProperty = &propertyCopy
			break
		}
	}
	if startProperty == nil || endProperty == nil {
		return false, fmt.Errorf("VEVENT lacks DTSTART or DTEND")
	}
	eventStart, err := strictFakeEventTime(*startProperty, floatingOffset, zoneOffsets, fake.overrideExplicitZone)
	if err != nil {
		return false, err
	}
	eventEnd, err := strictFakeEventTime(*endProperty, floatingOffset, zoneOffsets, fake.overrideExplicitZone)
	if err != nil {
		return false, err
	}
	return start.Before(eventEnd) && end.After(eventStart), nil
}

func strictFakeHasComponent(body []byte, component string) bool {
	for _, line := range ical.Unfold(string(body)) {
		if strings.EqualFold(strings.TrimSpace(line), "BEGIN:"+component) {
			return true
		}
	}
	return false
}

func strictFakePeriodMatches(period strictFreeBusyPeriod, start, end time.Time) (bool, error) {
	parts := strings.Split(period.Value, "/")
	if len(parts) != 2 {
		return false, fmt.Errorf("invalid FREEBUSY period %q", period.Value)
	}
	periodStart, err := time.Parse("20060102T150405Z", strings.TrimSpace(parts[0]))
	if err != nil {
		return false, err
	}
	periodEnd, err := time.Parse("20060102T150405Z", strings.TrimSpace(parts[1]))
	if err != nil {
		return false, err
	}
	return start.Before(periodEnd) && end.After(periodStart), nil
}

func strictFakeFreeBusyMatches(body []byte, start, end time.Time) (bool, error) {
	for _, period := range strictFreeBusyPeriods(string(body)) {
		matches, err := strictFakePeriodMatches(period, start, end)
		if err != nil {
			return false, err
		}
		if matches {
			return true, nil
		}
	}
	return false, nil
}

func strictFakeParamFilterMatches(property strictICalProperty, filter *strictXMLNode) bool {
	name := strings.ToUpper(strictXMLAttr(filter, "", "name"))
	value, exists := property.Parameters[name]
	if strictXMLFirst(filter, caldavNamespace, "is-not-defined") != nil {
		return !exists
	}
	textMatch := strictXMLFirst(filter, caldavNamespace, "text-match")
	if textMatch == nil {
		return exists
	}
	matches := strings.Contains(strings.ToLower(value), strings.ToLower(strictXMLText(textMatch)))
	if strings.EqualFold(strictXMLAttr(textMatch, "", "negate-condition"), "yes") {
		matches = !matches
	}
	return matches
}

func strictFakePropFilterMatches(body []byte, component string, filter *strictXMLNode, fake *strictFiltersFake) bool {
	name := strings.ToUpper(strictXMLAttr(filter, "", "name"))
	var properties []strictICalProperty
	for _, property := range strictICalProperties(body, name) {
		if property.Component == component {
			properties = append(properties, property)
		}
	}
	if strictXMLFirst(filter, caldavNamespace, "is-not-defined") != nil {
		return len(properties) == 0
	}
	paramFilters := strictXMLChildren(filter, caldavNamespace, "param-filter")
	if len(properties) == 0 {
		if fake.absentPropertyMatchesParam {
			for _, paramFilter := range paramFilters {
				if strictXMLFirst(paramFilter, caldavNamespace, "is-not-defined") != nil {
					return true
				}
			}
		}
		return false
	}
	for _, property := range properties {
		if timeRange := strictXMLFirst(filter, caldavNamespace, "time-range"); timeRange != nil {
			start, end, err := strictFakeTimeRange(timeRange, fake.openEndedMode)
			if err != nil {
				return false
			}
			value, err := time.Parse("20060102T150405Z", strings.TrimSpace(property.Value))
			if err != nil || value.Before(start) || !value.Before(end) {
				continue
			}
		}
		matches := true
		if !fake.ignoreParamFilters {
			for _, paramFilter := range paramFilters {
				matches = matches && strictFakeParamFilterMatches(property, paramFilter)
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func strictFakeTimeRange(filter *strictXMLNode, mode string) (time.Time, time.Time, error) {
	start := time.Time{}
	end := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	startValue := strictXMLAttr(filter, "", "start")
	endValue := strictXMLAttr(filter, "", "end")
	if startValue == "" && endValue == "" || mode == "require-both" && (startValue == "" || endValue == "") {
		return start, end, fmt.Errorf("invalid open time-range")
	}
	var err error
	if startValue != "" {
		start, err = time.Parse("20060102T150405Z", startValue)
		if err != nil {
			return start, end, err
		}
	}
	if endValue != "" {
		end, err = time.Parse("20060102T150405Z", endValue)
		if err != nil {
			return start, end, err
		}
	}
	if startValue != "" && endValue != "" && !end.After(start) {
		return start, end, fmt.Errorf("time-range end is not after start")
	}
	if mode == "ignore-start" {
		start = time.Time{}
	}
	if mode == "ignore-end" {
		end = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	return start, end, nil
}

func strictFakeFilterMatches(body []byte, filter *strictXMLNode, calendarTimezone, requestTimezone string, fake *strictFiltersFake) (bool, error) {
	component := strings.ToUpper(strictXMLAttr(filter, "", "name"))
	if !strictFakeHasComponent(body, component) {
		return false, nil
	}
	if timeRange := strictXMLFirst(filter, caldavNamespace, "time-range"); timeRange != nil {
		start, end, err := strictFakeTimeRange(timeRange, fake.openEndedMode)
		if err != nil {
			return false, err
		}
		matches := false
		switch component {
		case "VEVENT":
			matches, err = strictFakeEventMatches(body, calendarTimezone, requestTimezone, start, end, fake)
		case "VFREEBUSY":
			if !fake.ignoreFreeBusyFilter {
				matches, err = strictFakeFreeBusyMatches(body, start, end)
			} else {
				matches = true
			}
		default:
			return false, fmt.Errorf("unsupported component filter %s", component)
		}
		if err != nil || !matches {
			return false, err
		}
	}
	for _, propFilter := range strictXMLChildren(filter, caldavNamespace, "prop-filter") {
		if !strictFakePropFilterMatches(body, component, propFilter, fake) {
			return false, nil
		}
	}
	return true, nil
}

func strictFakeLimitFreeBusy(data string, start, end time.Time) (string, error) {
	var output []string
	component := ""
	for _, line := range ical.Unfold(data) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "BEGIN:") {
			component = strings.TrimSpace(line[len("BEGIN:"):])
			output = append(output, line)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			component = ""
			output = append(output, line)
			continue
		}
		if component == "VFREEBUSY" && strings.HasPrefix(upper, "FREEBUSY") {
			properties := strictICalProperties([]byte(line), "FREEBUSY")
			if len(properties) != 1 {
				return "", fmt.Errorf("invalid FREEBUSY line %q", line)
			}
			var retained []string
			for _, value := range strings.Split(properties[0].Value, ",") {
				value = strings.TrimSpace(value)
				matches, err := strictFakePeriodMatches(strictFreeBusyPeriod{Value: value}, start, end)
				if err != nil {
					return "", err
				}
				if matches {
					retained = append(retained, value)
				}
			}
			if len(retained) == 0 {
				continue
			}
			parts := strictICalSplitUnquoted(line, ':')
			output = append(output, parts[0]+":"+strings.Join(retained, ","))
			continue
		}
		output = append(output, line)
	}
	return strings.Join(output, "\r\n") + "\r\n", nil
}

func strictFakeResponseData(body []byte, includeData bool, limit *strictXMLNode, fake *strictFiltersFake) (string, error) {
	if !includeData {
		return "", nil
	}
	if limit == nil || fake.ignoreFreeBusyLimit {
		return string(body), nil
	}
	start, startErr := time.Parse("20060102T150405Z", strictXMLAttr(limit, "", "start"))
	end, endErr := time.Parse("20060102T150405Z", strictXMLAttr(limit, "", "end"))
	if startErr != nil || endErr != nil {
		return "", fmt.Errorf("invalid limit-freebusy-set")
	}
	return strictFakeLimitFreeBusy(string(body), start, end)
}

func (f *strictFiltersFake) writeReportResponse(w http.ResponseWriter, r *http.Request, path, data string, includeData bool) {
	href := path
	if f.absoluteHrefs {
		href = "  http://" + r.Host + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"strict-filter"</D:getetag>`, xmlEsc(href))
	if includeData {
		if f.cdata {
			_, _ = fmt.Fprintf(w, `<C:calendar-data><![CDATA[%s]]></C:calendar-data>`, data)
		} else {
			_, _ = fmt.Fprintf(w, `<C:calendar-data>%s</C:calendar-data>`, xmlEsc(data))
		}
	}
	_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func strictFakeOptionalFilter(inner *strictXMLNode) (string, string, string, bool) {
	name := strictXMLAttr(inner, "", "name")
	if strings.HasPrefix(strings.ToUpper(name), "X-") {
		return "component", "comp-filter", name, true
	}
	for _, propFilter := range strictXMLChildren(inner, caldavNamespace, "prop-filter") {
		propertyName := strictXMLAttr(propFilter, "", "name")
		if strings.HasPrefix(strings.ToUpper(propertyName), "X-") {
			return "property", "prop-filter", propertyName, true
		}
		for _, paramFilter := range strictXMLChildren(propFilter, caldavNamespace, "param-filter") {
			parameterName := strictXMLAttr(paramFilter, "", "name")
			if strings.HasPrefix(strings.ToUpper(parameterName), "X-") {
				return "parameter", "param-filter", parameterName, true
			}
		}
	}
	return "", "", "", false
}

func (f *strictFiltersFake) writeOptionalFilterError(w http.ResponseWriter, element, name string) {
	precondition := "supported-filter"
	if f.optionalMode == "wrong-precondition" {
		precondition = "valid-filter"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	status := f.optionalStatus
	if status == 0 {
		status = 403
	}
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s>`, precondition)
	if precondition == "supported-filter" && f.optionalMode != "omit-name" {
		if f.optionalMode == "wrong-name" {
			name = "X-CALDAVTEST-WRONG"
		}
		_, _ = fmt.Fprintf(w, `<C:%s name="%s"/>`, element, xmlEsc(name))
	}
	_, _ = fmt.Fprintf(w, `</C:%s></D:error>`, precondition)
}

func strictFakeXMLDescendants(node *strictXMLNode, space, local string) []*strictXMLNode {
	if node == nil {
		return nil
	}
	var matches []*strictXMLNode
	if node.Name.Space == space && node.Name.Local == local {
		matches = append(matches, node)
	}
	for _, child := range node.Children {
		matches = append(matches, strictFakeXMLDescendants(child, space, local)...)
	}
	return matches
}

func (f *strictFiltersFake) validRangeRequest(w http.ResponseWriter, root *strictXMLNode) bool {
	if f.ignoreRangeValidation {
		return true
	}
	valid := true
	for _, timeRange := range strictFakeXMLDescendants(root, caldavNamespace, "time-range") {
		if _, _, err := strictFakeTimeRange(timeRange, ""); err != nil {
			valid = false
		}
	}
	for _, local := range []string{"expand", "limit-recurrence-set", "limit-freebusy-set"} {
		for _, element := range strictFakeXMLDescendants(root, caldavNamespace, local) {
			if _, _, err := strictFakeTimeRange(element, "require-both"); err != nil {
				valid = false
			}
		}
	}
	if valid {
		return true
	}
	status := f.rangeErrorStatus
	if status == 0 {
		status = 403
	}
	precondition := f.rangeErrorPrecondition
	if precondition == "" {
		precondition = "valid-filter"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
	return false
}

func (f *strictFiltersFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		if f.rejectCalendar {
			w.WriteHeader(403)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if f.optionalMode == "reject-component-set" && strings.Contains(string(payload), strictOptionalComponent) {
			w.WriteHeader(409)
			return
		}
		if f.rejectFreeBusy && strings.Contains(string(payload), "VFREEBUSY") {
			w.WriteHeader(403)
			return
		}
		var request struct {
			Set struct {
				Prop struct {
					Timezone string `xml:"calendar-timezone"`
				} `xml:"prop"`
			} `xml:"set"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		f.calendars[path] = strictFiltersFakeCalendar{timezone: request.Set.Prop.Timezone}
		w.WriteHeader(201)
	case "PUT":
		parent := path[:strings.LastIndex(path, "/")]
		if _, ok := f.calendars[parent]; !ok {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if f.rejectExtensionPUT && strings.Contains(string(payload), "X-CALDAVTEST-FILTER") {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = append([]byte(nil), payload...)
		w.WriteHeader(201)
	case "PROPFIND":
		calendar, ok := f.calendars[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href><D:propstat><D:prop><C:calendar-timezone>`, path)
		if f.cdata {
			_, _ = fmt.Fprintf(w, `<![CDATA[%s]]>`, calendar.timezone)
		} else {
			_, _ = fmt.Fprint(w, xmlEsc(calendar.timezone))
		}
		_, _ = fmt.Fprint(w, `</C:calendar-timezone></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "REPORT":
		f.reports++
		calendar, ok := f.calendars[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if !f.validRangeRequest(w, root) {
			return
		}
		filter := strictXMLFirst(root, caldavNamespace, "filter")
		outer := strictXMLFirst(filter, caldavNamespace, "comp-filter")
		inner := strictXMLFirst(outer, caldavNamespace, "comp-filter")
		if inner == nil {
			w.WriteHeader(400)
			return
		}
		optionalKind, optionalElement, optionalName, optional := strictFakeOptionalFilter(inner)
		if optional && f.optionalMode == "empty" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			return
		}
		if optional && f.rejectOptional[optionalKind] {
			f.writeOptionalFilterError(w, optionalElement, optionalName)
			return
		}
		requestTimezone := strictXMLText(strictXMLFirst(root, caldavNamespace, "timezone"))
		includeData := strictXMLDescendant(root, caldavNamespace, "calendar-data") != nil
		limit := strictXMLDescendant(root, caldavNamespace, "limit-freebusy-set")
		var matched []string
		for objectPath, body := range f.objects {
			parent := objectPath[:strings.LastIndex(objectPath, "/")]
			if parent != path {
				continue
			}
			matches := optional && f.optionalMode == "ignore"
			if !matches {
				var err error
				matches, err = strictFakeFilterMatches(body, inner, calendar.timezone, requestTimezone, f)
				if err != nil {
					w.WriteHeader(400)
					return
				}
			}
			if matches {
				matched = append(matched, objectPath)
			}
		}
		sort.Strings(matched)
		responseData := map[string]string{}
		for _, objectPath := range matched {
			data, err := strictFakeResponseData(f.objects[objectPath], includeData, limit, f)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			responseData[objectPath] = data
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		for _, objectPath := range matched {
			f.writeReportResponse(w, r, objectPath, responseData[objectPath], includeData)
		}
		if len(matched) > 0 && f.duplicateHref {
			f.writeReportResponse(w, r, matched[0], responseData[matched[0]], includeData)
		}
		if f.extraHref {
			f.writeReportResponse(w, r, "/calendars/extra.ics", "", false)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "GET":
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "DELETE":
		delete(f.calendars, path)
		prefix := path + "/"
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, prefix) {
				delete(f.objects, objectPath)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictFiltersFakeCase(t *testing.T, id string, setups ...func(*strictFiltersFake)) (*strictFiltersFake, []harness.Result) {
	t.Helper()
	fake := newStrictFiltersFake()
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens:    map[string]bool{"calendar-access": true},
		Allow:        map[string]bool{"MKCALENDAR": true},
		HasCalendar:  true,
		CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictFilters(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictFilterMatrixEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictFiltersFake)
		want        harness.Status
		wantReports int
		wantNote    string
	}{
		{name: "compliant", want: harness.StatusPass, wantReports: 5},
		{name: "absolute href whitespace and CDATA calendar data", setup: func(fake *strictFiltersFake) {
			fake.absoluteHrefs = true
			fake.cdata = true
		}, want: harness.StatusPass, wantReports: 5},
		{name: "parameter filters ignored", setup: func(fake *strictFiltersFake) {
			fake.ignoreParamFilters = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "absent property incorrectly matches absent parameter", setup: func(fake *strictFiltersFake) {
			fake.absentPropertyMatchesParam = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "freebusy data not limited", setup: func(fake *strictFiltersFake) {
			fake.ignoreFreeBusyLimit = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "freebusy href filter ignored", setup: func(fake *strictFiltersFake) {
			fake.ignoreFreeBusyFilter = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "VFREEBUSY unavailable skips only variant", setup: func(fake *strictFiltersFake) {
			fake.rejectFreeBusy = true
		}, want: harness.StatusPass, wantReports: 4, wantNote: "VFREEBUSY variant skipped"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictFiltersFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictFiltersFakeCase(t, "19d.9-filter-presence-freebusy", setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Fatalf("filter matrix result = %+v, want %s containing %q", items, probe.want, probe.wantNote)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("filter-matrix fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictFloatingTimeFilteringEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictFiltersFake)
		want        harness.Status
		wantReports int
	}{
		{name: "compliant escaped and CDATA requests", want: harness.StatusPass, wantReports: 5},
		{name: "absolute href whitespace and CDATA property", setup: func(fake *strictFiltersFake) {
			fake.absoluteHrefs = true
			fake.cdata = true
		}, want: harness.StatusPass, wantReports: 5},
		{name: "request timezone ignored", setup: func(fake *strictFiltersFake) {
			fake.ignoreRequestZone = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "calendar fallback ignored", setup: func(fake *strictFiltersFake) {
			fake.utcFloating = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "explicit zones incorrectly overridden", setup: func(fake *strictFiltersFake) {
			fake.overrideExplicitZone = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "extra response href", setup: func(fake *strictFiltersFake) {
			fake.extraHref = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "duplicate response href", setup: func(fake *strictFiltersFake) {
			fake.duplicateHref = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "timezone fixture unavailable", setup: func(fake *strictFiltersFake) {
			fake.rejectCalendar = true
		}, want: harness.StatusSkip},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictFiltersFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictFiltersFakeCase(t, "19d.8-floating-time-filter-timezone", setups...)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("floating-time result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("floating-filter fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictFakeEventTimeZones(t *testing.T) {
	body := strictFloatingEvent("uid", strictFallbackZone, "20260601T120000", "20260601T130000")
	property := strictICalProperty{}
	for _, candidate := range strictICalProperties(body, "DTSTART") {
		if candidate.Component == "VEVENT" {
			property = candidate
		}
	}
	for _, probe := range []struct {
		name             string
		floatingOffset   int
		overrideExplicit bool
		wantHour         int
	}{
		{name: "explicit zone remains plus two", floatingOffset: -5 * 3600, wantHour: 10},
		{name: "noncompliant explicit zone override", floatingOffset: -5 * 3600, overrideExplicit: true, wantHour: 17},
	} {
		t.Run(probe.name, func(t *testing.T) {
			got, err := strictFakeEventTime(property, probe.floatingOffset, strictFakeZoneOffsets(string(body)), probe.overrideExplicit)
			if err != nil {
				t.Fatal(err)
			}
			if got.Hour() != probe.wantHour || got.Location() != time.UTC {
				t.Fatalf("event time = %s, want hour %d in UTC", got, probe.wantHour)
			}
		})
	}
}

func TestStrictFilterObjectPaths(t *testing.T) {
	fixture := &strictFilterMatrixFixture{Objects: map[string]string{
		"absolute": "/calendars/alice/absolute.ics",
		"relative": "calendars/alice/relative.ics",
		"double":   "//calendars/alice/double.ics",
	}}
	got := strings.Join(strictFilterObjectPaths(fixture, "absolute", "relative", "double"), "\n")
	want := "/calendars/alice/absolute.ics\n/calendars/alice/relative.ics\n/calendars/alice/double.ics"
	if got != want {
		t.Fatalf("object paths = %q, want %q", got, want)
	}
}
