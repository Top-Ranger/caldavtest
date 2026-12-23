package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAvailabilityPeriod struct {
	start time.Time
	end   time.Time
	kind  string
}

func strictAvailabilityRequired(f *discovery.Features) bool {
	return calRequired(f) && f.Requires("calendar-availability")
}

func strictAvailabilityPropertyRequired(f *discovery.Features) bool {
	return strictAvailabilityRequired(f) && f.Requires("calendar-auto-schedule") && f.ScheduleInboxURL != ""
}

func strictAvailabilityDocument(uid string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//EN",
		"BEGIN:VAVAILABILITY",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260202T000000Z",
		"DTEND:20260203T000000Z",
		"BUSYTYPE:BUSY-UNAVAILABLE",
		"BEGIN:AVAILABLE",
		"UID:" + uid + "-available",
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260202T090000Z",
		"DTEND:20260202T170000Z",
		"END:AVAILABLE",
		"END:VAVAILABILITY",
		"END:VCALENDAR",
	}
	return ical.Serialize(lines)
}

type strictAvailabilityContentProperty struct {
	name       string
	value      string
	parameters map[string]string
}

type strictAvailabilityComponent struct {
	name       string
	properties []strictAvailabilityContentProperty
	children   []*strictAvailabilityComponent
}

func strictAvailabilityParseComponent(body []byte) (*strictAvailabilityComponent, error) {
	var roots []*strictAvailabilityComponent
	var stack []*strictAvailabilityComponent
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			if name == "" {
				return nil, fmt.Errorf("empty component name")
			}
			component := &strictAvailabilityComponent{name: name}
			if len(stack) == 0 {
				roots = append(roots, component)
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, component)
			}
			stack = append(stack, component)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("END:"):]))
			if len(stack) == 0 || stack[len(stack)-1].name != name {
				return nil, fmt.Errorf("unmatched END:%s", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) == 0 {
			return nil, fmt.Errorf("content outside VCALENDAR")
		}
		parts := strictICalSplitUnquoted(trimmed, ':')
		if len(parts) < 2 {
			return nil, fmt.Errorf("invalid content line %q", trimmed)
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		name := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
		if name == "" {
			return nil, fmt.Errorf("empty property name")
		}
		property := strictAvailabilityContentProperty{name: name, value: strings.Join(parts[1:], ":"), parameters: map[string]string{}}
		for _, encoded := range nameAndParameters[1:] {
			parameterName, parameterValue, ok := strings.Cut(encoded, "=")
			if !ok || strings.TrimSpace(parameterName) == "" {
				return nil, fmt.Errorf("invalid parameter on %s", name)
			}
			property.parameters[strings.ToUpper(strings.TrimSpace(parameterName))] = strings.ToUpper(strings.Trim(strings.TrimSpace(parameterValue), `"`))
		}
		component := stack[len(stack)-1]
		component.properties = append(component.properties, property)
	}
	if len(stack) != 0 || len(roots) != 1 || roots[0].name != "VCALENDAR" {
		return nil, fmt.Errorf("invalid VCALENDAR framing")
	}
	return roots[0], nil
}

func strictAvailabilityProperties(component *strictAvailabilityComponent, name string) []strictAvailabilityContentProperty {
	var properties []strictAvailabilityContentProperty
	for _, property := range component.properties {
		if property.name == strings.ToUpper(name) {
			properties = append(properties, property)
		}
	}
	return properties
}

func strictAvailabilityCheckProperties(component *strictAvailabilityComponent, required, optional []string) error {
	for _, name := range required {
		properties := strictAvailabilityProperties(component, name)
		if len(properties) != 1 || strings.TrimSpace(properties[0].value) == "" {
			return fmt.Errorf("%s %s count = %d, want one nonempty value", component.name, name, len(properties))
		}
	}
	for _, name := range optional {
		if properties := strictAvailabilityProperties(component, name); len(properties) > 1 {
			return fmt.Errorf("%s %s count = %d, want at most one", component.name, name, len(properties))
		}
	}
	return nil
}

func strictAvailabilityValidateComponent(component *strictAvailabilityComponent, parent, mode string) error {
	switch component.name {
	case "VCALENDAR":
		if parent != "" {
			return fmt.Errorf("nested VCALENDAR component")
		}
		if err := strictAvailabilityCheckProperties(component, []string{"VERSION", "PRODID"}, []string{"CALSCALE", "METHOD"}); err != nil {
			return err
		}
		if values := strictAvailabilityProperties(component, "VERSION"); strings.TrimSpace(values[0].value) != "2.0" {
			return fmt.Errorf("VERSION = %q, want 2.0", values[0].value)
		}
		if mode == "availability" && len(strictAvailabilityProperties(component, "METHOD")) != 0 {
			return fmt.Errorf("calendar object contains METHOD")
		}
		for _, child := range component.children {
			if mode == "availability" && child.name != "VAVAILABILITY" && child.name != "VTIMEZONE" || mode == "freebusy" && child.name != "VFREEBUSY" && child.name != "VTIMEZONE" {
				return fmt.Errorf("unexpected top-level component %s", child.name)
			}
			if err := strictAvailabilityValidateComponent(child, component.name, mode); err != nil {
				return err
			}
		}
	case "VAVAILABILITY":
		if parent != "VCALENDAR" || mode != "availability" {
			return fmt.Errorf("VAVAILABILITY has invalid parent %s", parent)
		}
		if err := strictAvailabilityCheckProperties(component, []string{"UID", "DTSTAMP"}, []string{"DTSTART", "DTEND", "DURATION", "BUSYTYPE", "PRIORITY"}); err != nil {
			return err
		}
		if len(strictAvailabilityProperties(component, "DTEND")) != 0 && len(strictAvailabilityProperties(component, "DURATION")) != 0 {
			return fmt.Errorf("VAVAILABILITY contains both DTEND and DURATION")
		}
		if len(strictAvailabilityProperties(component, "DURATION")) != 0 && len(strictAvailabilityProperties(component, "DTSTART")) == 0 {
			return fmt.Errorf("VAVAILABILITY DURATION requires DTSTART")
		}
		for _, child := range component.children {
			if child.name != "AVAILABLE" {
				return fmt.Errorf("unexpected VAVAILABILITY child %s", child.name)
			}
			if err := strictAvailabilityValidateComponent(child, component.name, mode); err != nil {
				return err
			}
		}
	case "AVAILABLE":
		if parent != "VAVAILABILITY" {
			return fmt.Errorf("AVAILABLE has invalid parent %s", parent)
		}
		if err := strictAvailabilityCheckProperties(component, []string{"UID", "DTSTAMP", "DTSTART"}, []string{"DTEND", "DURATION"}); err != nil {
			return err
		}
		if len(strictAvailabilityProperties(component, "DTEND")) != 0 && len(strictAvailabilityProperties(component, "DURATION")) != 0 {
			return fmt.Errorf("AVAILABLE contains both DTEND and DURATION")
		}
		if len(component.children) != 0 {
			return fmt.Errorf("AVAILABLE contains nested components")
		}
	case "VFREEBUSY":
		if parent != "VCALENDAR" || mode != "freebusy" {
			return fmt.Errorf("VFREEBUSY has invalid parent %s", parent)
		}
		if err := strictAvailabilityCheckProperties(component, []string{"UID", "DTSTAMP"}, []string{"DTSTART", "DTEND", "DURATION"}); err != nil {
			return err
		}
		if len(component.children) != 0 {
			return fmt.Errorf("VFREEBUSY contains nested components")
		}
	case "VTIMEZONE":
		if parent != "VCALENDAR" {
			return fmt.Errorf("VTIMEZONE has invalid parent %s", parent)
		}
		for _, child := range component.children {
			if child.name != "STANDARD" && child.name != "DAYLIGHT" {
				return fmt.Errorf("unexpected VTIMEZONE child %s", child.name)
			}
			if err := strictAvailabilityValidateComponent(child, component.name, mode); err != nil {
				return err
			}
		}
	case "STANDARD", "DAYLIGHT":
		if parent != "VTIMEZONE" {
			return fmt.Errorf("%s has invalid parent %s", component.name, parent)
		}
		if len(component.children) != 0 {
			return fmt.Errorf("%s contains nested components", component.name)
		}
	default:
		return fmt.Errorf("unexpected component %s", component.name)
	}
	return nil
}

func strictAvailabilityComponentCounts(body []byte) (map[string]int, error) {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, child := range root.children {
		counts[child.name]++
	}
	return counts, nil
}

func strictAvailabilityValidateDocument(body []byte, availability int) error {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return err
	}
	if err := strictAvailabilityValidateComponent(root, "", "availability"); err != nil {
		return err
	}
	counts, err := strictAvailabilityComponentCounts(body)
	if err != nil {
		return err
	}
	if counts["VAVAILABILITY"] != availability {
		return fmt.Errorf("VAVAILABILITY count = %d, want %d", counts["VAVAILABILITY"], availability)
	}
	return nil
}

func strictAvailabilityValidateFreeBusy(body []byte) error {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return err
	}
	if err := strictAvailabilityValidateComponent(root, "", "freebusy"); err != nil {
		return err
	}
	counts, err := strictAvailabilityComponentCounts(body)
	if err != nil {
		return err
	}
	if counts["VFREEBUSY"] != 1 {
		return fmt.Errorf("VFREEBUSY count = %d, want 1", counts["VFREEBUSY"])
	}
	return nil
}

func strictAvailabilitySameDocument(a, b []byte) bool {
	return strictTimezoneSemanticEqual(string(a), string(b))
}

func strictAvailabilityPreflightAbsent(ctx context.Context, t *harness.T, requestPath, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", requestPath, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" preflight", response)
	if response.Status == http.StatusNotFound {
		return nil
	}
	if response.Status == http.StatusMethodNotAllowed {
		probe, probeErr := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", requestPath, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
		if probeErr != nil {
			return probeErr
		}
		if probe.Status == http.StatusNotFound {
			return nil
		}
		t.Errorf("%s preflight returned GET HTTP %d and PROPFIND HTTP %d", label, response.Status, probe.Status)
		return fmt.Errorf("%s preflight did not prove absence", label)
	}
	t.Errorf("%s preflight returned HTTP %d, want 404", label, response.Status)
	return fmt.Errorf("%s fixture path is not new", label)
}

func strictAvailabilityCalendar(ctx context.Context, t *harness.T, name string, components ...string) (string, error) {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, name), "/")
	if len(components) == 0 {
		components = []string{"VAVAILABILITY"}
	}
	if err := strictAvailabilityPreflightAbsent(ctx, t, calendar, "availability MKCALENDAR "+calendar); err != nil {
		return "", err
	}
	t.Fixtures.Track(calendar)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCALENDAR", calendar, dav.MkcalendarBody("availability", components...), nil)
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, "availability MKCALENDAR "+calendar, response)
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnsupportedMediaType:
		return "", fmt.Errorf("availability MKCALENDAR returned HTTP %d: %w", response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("availability MKCALENDAR returned HTTP %d, want 201", response.Status)
		return "", fmt.Errorf("availability MKCALENDAR returned HTTP %d", response.Status)
	}
	return calendar, nil
}

func strictAvailabilityPut(ctx context.Context, t *harness.T, requestPath string, body []byte, label string) error {
	if err := strictAvailabilityPreflightAbsent(ctx, t, requestPath, label); err != nil {
		return err
	}
	t.Fixtures.Track(requestPath)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", requestPath, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return fmt.Errorf("%s PUT returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s PUT returned HTTP %d, want 201", label, response.Status)
		return fmt.Errorf("%s PUT returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictAvailabilityGet(ctx context.Context, t *harness.T, path, label string) ([]byte, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", path, nil, nil)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s GET returned HTTP %d", label, response.Status)
	}
	return response.Body, nil
}

func strictAvailabilityParseTime(value string) (time.Time, error) {
	return time.Parse("20060102T150405Z", strings.TrimSpace(value))
}

var strictAvailabilityDurationPattern = regexp.MustCompile(`^([+-])?P(?:(\d+)W|(?:(\d+)D(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?|T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?))$`)

func strictAvailabilityDuration(value string) (time.Duration, error) {
	matches := strictAvailabilityDurationPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(value)))
	if matches == nil {
		return 0, fmt.Errorf("invalid duration %q", value)
	}
	values := make([]int64, 5)
	present := false
	for index := 2; index <= 9; index++ {
		if matches[index] == "" {
			continue
		}
		present = true
		parsed, err := strconv.ParseInt(matches[index], 10, 64)
		if err != nil {
			return 0, err
		}
		switch index {
		case 2:
			values[0] = parsed
		case 3:
			values[1] = parsed
		case 4, 7:
			values[2] += parsed
		case 5, 8:
			values[3] += parsed
		case 6, 9:
			values[4] += parsed
		}
	}
	if !present || strings.HasSuffix(strings.ToUpper(strings.TrimSpace(value)), "T") {
		return 0, fmt.Errorf("empty duration %q", value)
	}
	duration := time.Duration(values[0]*7*24)*time.Hour + time.Duration(values[1]*24)*time.Hour + time.Duration(values[2])*time.Hour + time.Duration(values[3])*time.Minute + time.Duration(values[4])*time.Second
	if matches[1] == "-" {
		duration = -duration
	}
	return duration, nil
}

func strictAvailabilityDurationEnd(value string) (time.Duration, bool, error) {
	upper := strings.ToUpper(strings.TrimSpace(value))
	if !strings.HasPrefix(upper, "P") && !strings.HasPrefix(upper, "+P") && !strings.HasPrefix(upper, "-P") {
		return 0, false, nil
	}
	duration, err := strictAvailabilityDuration(value)
	return duration, true, err
}

func strictAvailabilityPeriods(body []byte) ([]strictAvailabilityPeriod, error) {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return nil, err
	}
	var freeBusy *strictAvailabilityComponent
	for _, child := range root.children {
		if child.name == "VFREEBUSY" {
			if freeBusy != nil {
				return nil, fmt.Errorf("multiple VFREEBUSY components")
			}
			freeBusy = child
		}
	}
	if freeBusy == nil {
		return nil, fmt.Errorf("VFREEBUSY component is missing")
	}
	var periods []strictAvailabilityPeriod
	for _, property := range strictAvailabilityProperties(freeBusy, "FREEBUSY") {
		kind := property.parameters["FBTYPE"]
		if kind == "" {
			kind = "BUSY"
		}
		switch kind {
		case "FREE", "BUSY", "BUSY-UNAVAILABLE", "BUSY-TENTATIVE":
		default:
			return nil, fmt.Errorf("invalid FBTYPE %q", kind)
		}
		for _, value := range strictICalSplitUnquoted(property.value, ',') {
			parts := strings.Split(strings.TrimSpace(value), "/")
			if len(parts) != 2 {
				return nil, fmt.Errorf("invalid FREEBUSY period %q", value)
			}
			start, err := strictAvailabilityParseTime(parts[0])
			if err != nil {
				return nil, err
			}
			var end time.Time
			duration, durationForm, durationErr := strictAvailabilityDurationEnd(parts[1])
			if durationErr != nil {
				return nil, durationErr
			}
			if durationForm {
				if duration <= 0 {
					return nil, fmt.Errorf("nonpositive FREEBUSY duration %q", parts[1])
				}
				end = start.Add(duration)
			} else {
				end, err = strictAvailabilityParseTime(parts[1])
				if err != nil {
					return nil, err
				}
			}
			if !end.After(start) {
				return nil, fmt.Errorf("FREEBUSY period %q does not advance", value)
			}
			periods = append(periods, strictAvailabilityPeriod{start: start, end: end, kind: kind})
		}
	}
	sort.Slice(periods, func(i, j int) bool {
		if !periods[i].start.Equal(periods[j].start) {
			return periods[i].start.Before(periods[j].start)
		}
		if !periods[i].end.Equal(periods[j].end) {
			return periods[i].end.Before(periods[j].end)
		}
		return periods[i].kind < periods[j].kind
	})
	return periods, nil
}

func strictAvailabilityCanonicalPeriods(periods []strictAvailabilityPeriod) []strictAvailabilityPeriod {
	byKind := map[string][]strictAvailabilityPeriod{}
	for _, period := range periods {
		byKind[period.kind] = append(byKind[period.kind], period)
	}
	var canonical []strictAvailabilityPeriod
	for kind, group := range byKind {
		sort.Slice(group, func(i, j int) bool {
			if !group[i].start.Equal(group[j].start) {
				return group[i].start.Before(group[j].start)
			}
			return group[i].end.Before(group[j].end)
		})
		for _, period := range group {
			if len(canonical) != 0 {
				last := &canonical[len(canonical)-1]
				if last.kind == kind && !period.start.After(last.end) {
					if period.end.After(last.end) {
						last.end = period.end
					}
					continue
				}
			}
			canonical = append(canonical, period)
		}
	}
	sort.Slice(canonical, func(i, j int) bool {
		if !canonical[i].start.Equal(canonical[j].start) {
			return canonical[i].start.Before(canonical[j].start)
		}
		if !canonical[i].end.Equal(canonical[j].end) {
			return canonical[i].end.Before(canonical[j].end)
		}
		return canonical[i].kind < canonical[j].kind
	})
	return canonical
}

func strictAvailabilityMustPeriod(start, end, kind string) strictAvailabilityPeriod {
	parsedStart, err := strictAvailabilityParseTime(start)
	if err != nil {
		panic(err)
	}
	parsedEnd, err := strictAvailabilityParseTime(end)
	if err != nil {
		panic(err)
	}
	return strictAvailabilityPeriod{start: parsedStart, end: parsedEnd, kind: kind}
}

func strictAvailabilityExpectPeriods(t *harness.T, label string, body []byte, want []strictAvailabilityPeriod) bool {
	if err := strictAvailabilityValidateFreeBusy(body); err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	got, err := strictAvailabilityPeriods(body)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	got = strictAvailabilityCanonicalPeriods(got)
	want = strictAvailabilityCanonicalPeriods(append([]strictAvailabilityPeriod(nil), want...))
	valid := len(got) == len(want)
	if !valid {
		t.Errorf("%s periods = %+v, want %+v", label, got, want)
		return false
	}
	for index := range got {
		if !got[index].start.Equal(want[index].start) || !got[index].end.Equal(want[index].end) || got[index].kind != want[index].kind {
			t.Errorf("%s period %d = %+v, want %+v", label, index, got[index], want[index])
			valid = false
		}
	}
	return valid
}

func strictAvailabilityNormalizePeriods(body []byte) ([]byte, error) {
	if _, err := strictAvailabilityPeriods(body); err != nil {
		return nil, err
	}
	lines := ical.Unfold(string(body))
	output := make([]string, 0, len(lines))
	var stack []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			stack = append(stack, strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):])))
			output = append(output, line)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if len(stack) != 0 {
				stack = stack[:len(stack)-1]
			}
			output = append(output, line)
			continue
		}
		if len(stack) == 0 || stack[len(stack)-1] != "VFREEBUSY" {
			output = append(output, line)
			continue
		}
		parts := strictICalSplitUnquoted(trimmed, ':')
		if len(parts) < 2 {
			output = append(output, line)
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		if !strings.EqualFold(strings.TrimSpace(nameAndParameters[0]), "FREEBUSY") {
			output = append(output, line)
			continue
		}
		values := strictICalSplitUnquoted(strings.Join(parts[1:], ":"), ',')
		for index, value := range values {
			startValue, endValue, found := strings.Cut(strings.TrimSpace(value), "/")
			if !found {
				continue
			}
			duration, durationForm, err := strictAvailabilityDurationEnd(endValue)
			if err != nil {
				return nil, err
			}
			if !durationForm {
				continue
			}
			start, err := strictAvailabilityParseTime(startValue)
			if err != nil {
				return nil, err
			}
			values[index] = startValue + "/" + start.Add(duration).Format("20060102T150405Z")
		}
		output = append(output, parts[0]+":"+strings.Join(values, ","))
	}
	return ical.Serialize(output), nil
}

func strictAvailabilityReport(ctx context.Context, t *harness.T, calendar, start, end, label string, want []strictAvailabilityPeriod) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "REPORT", calendar, dav.FreeBusyQueryBody(start, end), nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" REPORT", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s REPORT returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s REPORT returned HTTP %d", label, response.Status)
	}
	root, err := strictAvailabilityParseComponent(response.Body)
	if err == nil && len(strictAvailabilityProperties(root, "METHOD")) != 0 {
		t.Errorf("%s REPORT contains a METHOD property", label)
		return fmt.Errorf("%s REPORT contains METHOD", label)
	}
	if !strictAvailabilityExpectPeriods(t, label, response.Body, want) {
		return fmt.Errorf("%s free-busy response differs", label)
	}
	return nil
}

func strictAvailabilityOrigin(value *url.URL) string {
	scheme := strings.ToLower(value.Scheme)
	host := strings.ToLower(value.Hostname())
	port := value.Port()
	if port == "" {
		if scheme == "http" {
			port = "80"
		} else if scheme == "https" {
			port = "443"
		}
	}
	return scheme + "://" + host + ":" + port
}

func strictAvailabilityURLPath(value *url.URL) (string, string, error) {
	if value.RawQuery != "" || value.Fragment != "" || value.User != nil {
		return "", "", fmt.Errorf("URL contains unsupported components")
	}
	escaped := value.EscapedPath()
	lower := strings.ToLower(escaped)
	for _, encoded := range []string{"%2f", "%5c", "%2e", "%25"} {
		if strings.Contains(lower, encoded) {
			return "", "", fmt.Errorf("URL contains encoded path delimiters")
		}
	}
	decoded, err := url.PathUnescape(escaped)
	if err != nil {
		return "", "", err
	}
	if decoded == "" {
		decoded = "/"
	}
	if !strings.HasPrefix(decoded, "/") || strings.Contains(decoded, `\`) {
		return "", "", fmt.Errorf("URL path is not absolute")
	}
	clean := path.Clean(decoded)
	if clean != decoded && !(strings.HasSuffix(decoded, "/") && clean+"/" == decoded) {
		return "", "", fmt.Errorf("URL path contains dot or duplicate segments")
	}
	return decoded, escaped, nil
}

func strictAvailabilitySecondPath(t *harness.T, home, candidate string) (string, error) {
	if t.Client2 == nil {
		return "", fmt.Errorf("second-user client is unavailable")
	}
	root, err := url.Parse(t.Client2.Root())
	if err != nil {
		return "", err
	}
	homeURL, err := url.Parse(strings.TrimSpace(home))
	if err != nil {
		return "", err
	}
	candidateURL, err := url.Parse(strings.TrimSpace(candidate))
	if err != nil {
		return "", err
	}
	if homeURL.Host != "" && !homeURL.IsAbs() || candidateURL.Host != "" && !candidateURL.IsAbs() {
		return "", fmt.Errorf("second-user URL has no scheme")
	}
	origin := root
	if homeURL.IsAbs() {
		origin = homeURL
	}
	if origin.Scheme != "http" && origin.Scheme != "https" || origin.Host == "" || strictAvailabilityOrigin(origin) != strictAvailabilityOrigin(root) {
		return "", fmt.Errorf("second-user home crosses origin")
	}
	if candidateURL.IsAbs() && (candidateURL.Scheme != "http" && candidateURL.Scheme != "https" || candidateURL.Host == "" || strictAvailabilityOrigin(candidateURL) != strictAvailabilityOrigin(root)) {
		return "", fmt.Errorf("second-user path crosses origin")
	}
	homePath, _, err := strictAvailabilityURLPath(homeURL)
	if err != nil {
		return "", fmt.Errorf("invalid second-user home: %w", err)
	}
	candidatePath, escaped, err := strictAvailabilityURLPath(candidateURL)
	if err != nil {
		return "", fmt.Errorf("invalid second-user path: %w", err)
	}
	homePrefix := strings.TrimSuffix(homePath, "/")
	candidateClean := strings.TrimSuffix(candidatePath, "/")
	if homePrefix != "" && candidateClean != homePrefix && !strings.HasPrefix(candidateClean, homePrefix+"/") || homePrefix == "" && !strings.HasPrefix(candidatePath, "/") {
		return "", fmt.Errorf("second-user path %q is outside home", candidatePath)
	}
	if escaped == "" {
		escaped = "/"
	}
	return escaped, nil
}

func strictAvailabilitySecondRequest(ctx context.Context, t *harness.T, home, method, requestPath string, body []byte) (*client.Response, error) {
	clean, err := strictAvailabilitySecondPath(t, home, requestPath)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	if body != nil {
		headers["Content-Type"] = "text/calendar; charset=utf-8"
		if method == "MKCALENDAR" || method == "PROPFIND" || method == "PROPPATCH" || method == "REPORT" {
			headers["Content-Type"] = "application/xml; charset=utf-8"
		}
	}
	if method == "PROPFIND" {
		headers["Depth"] = "0"
	}
	return t.Client2.Do(ctx, client.Request{Method: method, Path: clean, Body: body, Headers: headers, NoRedirect: true})
}

func strictAvailabilitySecondPrincipal(ctx context.Context, t *harness.T) (string, error) {
	response, err := strictAvailabilitySecondRequest(ctx, t, "/", "PROPFIND", "/", dav.PropfindBody(false, "<D:current-user-principal/>"))
	if err != nil {
		return "", err
	}
	if response.Status != http.StatusMultiStatus {
		return "", fmt.Errorf("second-user principal discovery returned HTTP %d", response.Status)
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return "", err
	}
	for index := range multistatus.Responses {
		if property := multistatus.Responses[index].Prop(); property != nil && property.CurrentUserPrincipal.Href != "" {
			return strings.TrimSpace(property.CurrentUserPrincipal.Href), nil
		}
	}
	return "", nil
}

func strictAvailabilitySecondDiscovery(ctx context.Context, t *harness.T) (string, string, error) {
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil || principal == "" {
		return "", "", err
	}
	principalPath, err := strictAvailabilitySecondPath(t, "/", principal)
	if err != nil {
		return "", "", err
	}
	response, err := strictAvailabilitySecondRequest(ctx, t, principalPath, "PROPFIND", principalPath, dav.PropfindBody(false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`))
	if err != nil {
		return "", "", err
	}
	if response.Status != http.StatusMultiStatus {
		return "", "", fmt.Errorf("second-user address discovery returned HTTP %d", response.Status)
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return "", "", err
	}
	recipient := ""
	for index := range multistatus.Responses {
		if property := multistatus.Responses[index].Prop(); property != nil && len(property.CalendarUserAddressSet.Hrefs) > 0 {
			recipient = strings.TrimSpace(property.CalendarUserAddressSet.Hrefs[0])
			break
		}
	}
	response, err = strictAvailabilitySecondRequest(ctx, t, principalPath, "PROPFIND", principalPath, dav.PropfindBody(false, `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`))
	if err != nil {
		return "", "", err
	}
	if response.Status != http.StatusMultiStatus {
		return "", "", fmt.Errorf("second-user home discovery returned HTTP %d", response.Status)
	}
	multistatus, err = dav.ParseMultistatus(response.Body)
	if err != nil {
		return "", "", err
	}
	home := ""
	for index := range multistatus.Responses {
		if property := multistatus.Responses[index].Prop(); property != nil && len(property.CalendarHomeSet.Hrefs) > 0 {
			home = strings.TrimSpace(property.CalendarHomeSet.Hrefs[0])
			break
		}
	}
	return recipient, home, nil
}

func strictAvailabilitySecondAbsent(ctx context.Context, t *harness.T, home, requestPath string) error {
	response, err := strictAvailabilitySecondRequest(ctx, t, home, "GET", requestPath, nil)
	if err != nil {
		return err
	}
	if response.Status == http.StatusNotFound {
		return nil
	}
	switch response.Status {
	case http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusNotImplemented:
	default:
		return fmt.Errorf("GET %s returned HTTP %d", requestPath, response.Status)
	}
	probe, err := strictAvailabilitySecondRequest(ctx, t, home, "PROPFIND", requestPath, dav.PropfindBody(false, "<D:resourcetype/>"))
	if err != nil {
		return err
	}
	if probe.Status != http.StatusNotFound {
		return fmt.Errorf("absence check %s returned GET HTTP %d and PROPFIND HTTP %d", requestPath, response.Status, probe.Status)
	}
	return nil
}

func strictAvailabilityITIPProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.9 iTIP aggregation"
	if !t.Feats.HasSecondUser || t.Client2 == nil {
		t.Notef("%s profile skipped: second user is not available", label)
		return false, nil
	}
	if !t.Feats.Requires("calendar-auto-schedule") {
		t.Notef("%s profile skipped: calendar-auto-schedule is not available", label)
		return false, nil
	}
	if t.Feats.ScheduleOutboxURL == "" {
		t.Errorf("%s: scheduling Outbox is missing while calendar-auto-schedule is advertised", label)
		return false, fmt.Errorf("%s scheduling Outbox is missing", label)
	}
	if len(t.Feats.CalendarUserAddresses) == 0 {
		t.Errorf("%s: organizer address is missing", label)
		return false, fmt.Errorf("%s organizer address is missing", label)
	}
	organizer := t.Feats.CalendarUserAddresses[0]
	recipient, home, err := strictAvailabilitySecondDiscovery(ctx, t)
	if err != nil {
		return false, err
	}
	if recipient == "" || home == "" {
		t.Errorf("%s: second-user address or calendar home is missing", label)
		return false, fmt.Errorf("%s second-user discovery is incomplete", label)
	}
	calendar, err := strictAvailabilitySecondPath(t, home, fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path("strict-availability-itip")))
	if err != nil {
		return false, err
	}
	object, err := strictAvailabilitySecondPath(t, home, fixtures.JoinPath(calendar, "availability.ics"))
	if err != nil {
		return false, err
	}
	for _, candidate := range []string{calendar, object} {
		response, err := strictAvailabilitySecondRequest(ctx, t, home, "GET", candidate, nil)
		if err != nil {
			return false, err
		}
		if response.Status != http.StatusNotFound {
			t.Errorf("%s preflight %s returned HTTP %d, want 404", label, candidate, response.Status)
			return false, fmt.Errorf("%s fixture path is not new", label)
		}
	}
	tracked := []string{calendar, object}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for index := len(tracked) - 1; index >= 0; index-- {
			candidate := tracked[index]
			response, err := strictAvailabilitySecondRequest(cleanupCtx, t, home, "DELETE", candidate, nil)
			if err != nil {
				t.Errorf("%s cleanup DELETE %s: %v", label, candidate, err)
			} else if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
				t.Errorf("%s cleanup DELETE %s returned HTTP %d", label, candidate, response.Status)
			}
			if err := strictAvailabilitySecondAbsent(cleanupCtx, t, home, candidate); err != nil {
				t.Errorf("%s cleanup verification %s: %v", label, candidate, err)
			}
		}
	}()
	response, err := strictAvailabilitySecondRequest(ctx, t, home, "MKCALENDAR", calendar, dav.MkcalendarBody("availability", "VAVAILABILITY"))
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" second-user MKCALENDAR", response)
	if response.Status != http.StatusCreated {
		t.Errorf("%s second-user MKCALENDAR returned HTTP %d, want 201", label, response.Status)
		return false, fmt.Errorf("%s second-user MKCALENDAR returned HTTP %d", label, response.Status)
	}
	uid := fmt.Sprintf("availability-itip-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	document := strictAvailabilityDocument(uid)
	response, err = strictAvailabilitySecondRequest(ctx, t, home, "PUT", object, document)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" second-user PUT", response)
	if response.Status != http.StatusCreated {
		t.Errorf("%s second-user PUT returned HTTP %d, want 201", label, response.Status)
		return false, fmt.Errorf("%s second-user PUT returned HTTP %d", label, response.Status)
	}
	response, err = strictAvailabilitySecondRequest(ctx, t, home, "GET", object, nil)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" second-user GET", response)
	if response.Status != http.StatusOK || !strictAvailabilitySameDocument(document, response.Body) {
		t.Errorf("%s second-user stored object differs", label)
		return false, fmt.Errorf("%s second-user stored object differs", label)
	}
	if err := strictAvailabilityValidateDocument(response.Body, 1); err != nil {
		t.Errorf("%s second-user stored object: %v", label, err)
		return false, err
	}
	request := strictFreeBusyRequestBody(uid, organizer, recipient)
	response, err = t.Fixtures.RequestNoRedirect(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleOutboxURL, "/"), request, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" POST", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s POST returned HTTP %d, want 200", label, response.Status)
		return false, fmt.Errorf("%s POST returned HTTP %d", label, response.Status)
	}
	results := strictFreeBusyParseRecipientResults(t, label, response)
	var result strictFreeBusyRecipientResult
	found := false
	for href, candidate := range results {
		if href == recipient || strictSameHref(href, recipient) {
			if found {
				t.Errorf("%s recipient response is duplicated", label)
				return false, fmt.Errorf("%s recipient response is duplicated", label)
			}
			result = candidate
			found = true
		}
	}
	if !found || len(results) != 1 || result.class != '2' || !result.hasData {
		t.Errorf("%s recipient response is missing successful calendar-data", label)
		return false, fmt.Errorf("%s recipient response is invalid", label)
	}
	want := []strictAvailabilityPeriod{
		strictAvailabilityMustPeriod("20260202T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE"),
		strictAvailabilityMustPeriod("20260202T170000Z", "20260203T000000Z", "BUSY-UNAVAILABLE"),
	}
	if !strictAvailabilityExpectPeriods(t, label+" reply", result.data, want) {
		return false, fmt.Errorf("%s availability was not aggregated", label)
	}
	normalized, err := strictAvailabilityNormalizePeriods(result.data)
	if err != nil {
		t.Errorf("%s reply normalization: %v", label, err)
		return false, err
	}
	if !strictFreeBusyVerifyReplyBody(t, label+" reply structure", normalized, uid, organizer, recipient) {
		return false, fmt.Errorf("%s reply body is invalid", label)
	}
	return true, nil
}

func strictAvailabilityDiscoveryRun(ctx context.Context, t *harness.T) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-discovery")
	if err != nil {
		return err
	}
	options, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", calendar, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.9 calendar OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 || !strictHeaderToken(options.Headers, "DAV", "calendar-availability") {
		t.Errorf("19g.9 calendar OPTIONS returned HTTP %d without calendar-availability", options.Status)
		return fmt.Errorf("19g.9 calendar availability token is missing")
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !present || !components["VAVAILABILITY"] {
		t.Errorf("19g.9 supported-calendar-component-set lacks VAVAILABILITY")
		return fmt.Errorf("19g.9 VAVAILABILITY is not advertised")
	}
	uid := fmt.Sprintf("availability-report-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	document := strictAvailabilityDocument(uid)
	object := calendar + "/availability.ics"
	if err := strictAvailabilityPut(ctx, t, object, document, "19g.9 availability"); err != nil {
		return err
	}
	stored, err := strictAvailabilityGet(ctx, t, object, "19g.9 availability")
	if err != nil {
		return err
	}
	if !strictAvailabilitySameDocument(document, stored) {
		t.Errorf("19g.9 stored availability differs from the fixture")
		return fmt.Errorf("19g.9 stored availability differs")
	}
	if err := strictAvailabilityValidateDocument(stored, 1); err != nil {
		t.Errorf("19g.9 stored availability: %v", err)
		return err
	}
	want := []strictAvailabilityPeriod{
		strictAvailabilityMustPeriod("20260202T080000Z", "20260202T090000Z", "BUSY-UNAVAILABLE"),
		strictAvailabilityMustPeriod("20260202T170000Z", "20260202T200000Z", "BUSY-UNAVAILABLE"),
	}
	if err := strictAvailabilityReport(ctx, t, calendar, "20260202T080000Z", "20260202T200000Z", "19g.9 clipped report", want); err != nil {
		return err
	}
	if err := strictAvailabilityReport(ctx, t, calendar, "20260202T100000Z", "20260202T110000Z", "19g.9 available control", nil); err != nil {
		return err
	}
	_, err = strictAvailabilityITIPProfile(ctx, t)
	return err
}

func strictAvailabilityProperty(value string) string {
	return `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(value) + `</C:calendar-availability>`
}

func strictAvailabilityWriteProperty(ctx context.Context, t *harness.T, inbox string, value *string) (*client.Response, error) {
	path := strings.TrimPrefix(strictReportPath(inbox), "/")
	if value == nil {
		return t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", path, dav.PropPatchRemoveBody(`<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), nil)
	}
	return t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", path, dav.PropPatchSetBody(strictAvailabilityProperty(*value)), nil)
}

func strictAvailabilityPropertyPatch(t *harness.T, label, inbox string, response *client.Response) string {
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusMultiStatus {
		multistatus, err := dav.ParseMultistatus(response.Body)
		if err != nil {
			t.Errorf("%s: malformed multistatus: %v", label, err)
			return "failure"
		}
		target := strictResponse(t, multistatus, inbox, label)
		if target == nil {
			return "failure"
		}
		propstat := strictPropstat(target, caldavNamespace, "calendar-availability")
		if propstat == nil {
			t.Errorf("%s: missing calendar-availability propstat", label)
			return "failure"
		}
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return "failure"
		}
		if code >= 200 && code < 300 {
			valid := strictExpectPropstat(t, label, target, caldavNamespace, "calendar-availability", 200)
			for _, other := range target.Propstats {
				otherCode, otherErr := dav.StatusCode(other.Status)
				if otherErr == nil && (otherCode < 200 || otherCode >= 300) {
					t.Errorf("%s: successful update contains failing propstat %d", label, otherCode)
					valid = false
				}
			}
			if valid {
				return "success"
			}
			return "failure"
		}
		strictExpectFailedPropstat(t, label, target, caldavNamespace, "calendar-availability", 403)
		strictExpectNo200Propstats(t, label, target)
	} else if response.Status < 400 || response.Status >= 500 {
		t.Errorf("%s: HTTP %d, want 207 or a high-level 4xx rejection", label, response.Status)
		return "failure"
	}
	protected, err := strictHasXMLElement(response.Body, davNamespace, "cannot-modify-protected-property")
	if err != nil {
		t.Errorf("%s: malformed error XML: %v", label, err)
		return "failure"
	}
	if !protected {
		t.Errorf("%s: refusal lacks DAV:cannot-modify-protected-property", label)
		return "failure"
	}
	t.Notef("%s: property is protected with DAV:cannot-modify-protected-property", label)
	return "protected"
}

func strictAvailabilityRestoreProperty(ctx context.Context, t *harness.T, inbox string, original string, present bool) error {
	label := "19g.9 restore calendar-availability"
	var value *string
	if present {
		value = &original
	}
	response, err := strictAvailabilityWriteProperty(ctx, t, inbox, value)
	if err != nil {
		return err
	}
	if outcome := strictAvailabilityPropertyPatch(t, label, inbox, response); outcome != "success" {
		return fmt.Errorf("%s returned %s", label, outcome)
	}
	got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
	if err != nil {
		return err
	}
	if found != present {
		t.Errorf("%s presence = %v, want %v", label, found, present)
		return fmt.Errorf("%s presence differs", label)
	}
	if present && !strictTimezoneSemanticEqual(got, original) {
		t.Errorf("%s did not restore the original value", label)
		return fmt.Errorf("%s value differs", label)
	}
	return nil
}

func strictAvailabilityPropertyRun(ctx context.Context, t *harness.T) error {
	inbox := t.Feats.ScheduleInboxURL
	original, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
	if err != nil {
		return err
	}
	value := string(strictAvailabilityDocument(fmt.Sprintf("availability-property-%x@caldavtest.local", t.Fixtures.RNG().Uint64())))
	dirty := false
	defer func() {
		if !dirty {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictAvailabilityRestoreProperty(cleanupCtx, t, inbox, original, present); err != nil {
			t.Errorf("19g.9 deferred property restoration: %v", err)
		}
	}()
	dirty = true
	response, err := strictAvailabilityWriteProperty(ctx, t, inbox, &value)
	if err != nil {
		return err
	}
	outcome := strictAvailabilityPropertyPatch(t, "19g.9 calendar-availability PROPPATCH", inbox, response)
	if outcome == "failure" {
		return fmt.Errorf("19g.9 calendar-availability PROPPATCH failed")
	}
	if outcome == "protected" {
		got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if err != nil {
			return err
		}
		if found != present || present && !strictTimezoneSemanticEqual(got, original) {
			t.Errorf("19g.9 protected PROPPATCH changed the original property")
			return fmt.Errorf("19g.9 protected property changed")
		}
		dirty = false
	} else {
		got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if err != nil {
			return err
		}
		if !found {
			t.Errorf("19g.9 calendar-availability was not stored")
			return fmt.Errorf("19g.9 calendar-availability is missing after PROPPATCH")
		}
		if !strictTimezoneSemanticEqual(value, got) {
			t.Errorf("19g.9 calendar-availability round trip differs")
			return fmt.Errorf("19g.9 calendar-availability round trip differs")
		}
		if err := strictAvailabilityValidateDocument([]byte(got), 1); err != nil {
			t.Errorf("19g.9 calendar-availability: %v", err)
			return err
		}
	}
	allprop, err := strictReportPropfind(ctx, t, inbox, true)
	if err != nil {
		return err
	}
	if strictXMLProperty(allprop, caldavNamespace, "calendar-availability", 200) != nil {
		t.Notef("SHOULD NOT: calendar-availability was returned by DAV:allprop")
	}
	if dirty {
		if err := strictAvailabilityRestoreProperty(ctx, t, inbox, original, present); err != nil {
			return err
		}
		dirty = false
	}
	return nil
}

func strictAvailabilityComplexityDocument(prefix string, count int) []byte {
	return strictAvailabilityDocument(fmt.Sprintf("%s-%d@caldavtest.local", prefix, count))
}

func strictAvailabilityComplexityVerifyStored(ctx context.Context, t *harness.T, requestPath string, body []byte, label string) error {
	stored, err := strictAvailabilityGet(ctx, t, requestPath, label)
	if err != nil {
		return err
	}
	if !strictAvailabilitySameDocument(body, stored) {
		t.Errorf("%s storage differs", label)
		return fmt.Errorf("%s storage differs", label)
	}
	if err := strictAvailabilityValidateDocument(stored, 1); err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	return nil
}

func strictAvailabilityComplexityVerifyAll(ctx context.Context, t *harness.T, paths []string, bodies [][]byte) error {
	for index, requestPath := range paths {
		if err := strictAvailabilityComplexityVerifyStored(ctx, t, requestPath, bodies[index], "19g.9 complexity preserved object"); err != nil {
			return err
		}
	}
	return nil
}

func strictAvailabilityComplexityRun(ctx context.Context, t *harness.T) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-complexity")
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-complexity-%x", t.Fixtures.RNG().Uint64())
	control := calendar + "/complexity-control.ics"
	controlBody := strictAvailabilityComplexityDocument(prefix+"-control", 0)
	if err := strictAvailabilityPut(ctx, t, control, controlBody, "19g.9 complexity control"); err != nil {
		return err
	}
	if err := strictAvailabilityComplexityVerifyStored(ctx, t, control, controlBody, "19g.9 complexity control"); err != nil {
		return err
	}
	storedPaths := []string{control}
	storedBodies := [][]byte{controlBody}
	for count := 2; count <= 8; count++ {
		candidate := fmt.Sprintf("%s/complexity-%d.ics", calendar, count)
		body := strictAvailabilityComplexityDocument(prefix, count)
		if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, fmt.Sprintf("19g.9 complexity %d", count)); err != nil {
			return err
		}
		t.Fixtures.Track(candidate)
		response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", candidate, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, fmt.Sprintf("19g.9 complexity %d PUT", count), response)
		if response.Status == http.StatusCreated {
			if err := strictAvailabilityComplexityVerifyStored(ctx, t, candidate, body, fmt.Sprintf("19g.9 complexity %d", count)); err != nil {
				return err
			}
			storedPaths = append(storedPaths, candidate)
			storedBodies = append(storedBodies, body)
			if err := strictAvailabilityComplexityVerifyAll(ctx, t, storedPaths, storedBodies); err != nil {
				return err
			}
			t.Notef("19g.9 accepted %d stored VAVAILABILITY components; limit not yet established", count)
			continue
		}
		if response.Status < 400 || response.Status >= 500 || response.Status == http.StatusUnauthorized {
			t.Errorf("19g.9 complexity %d returned HTTP %d", count, response.Status)
			return fmt.Errorf("19g.9 complexity probe returned HTTP %d", response.Status)
		}
		if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, "19g.9 refused complexity candidate"); err != nil {
			return err
		}
		if err := strictAvailabilityComplexityVerifyAll(ctx, t, storedPaths, storedBodies); err != nil {
			return err
		}
		if response.Status == http.StatusRequestEntityTooLarge || response.Status == http.StatusInsufficientStorage {
			t.Notef("19g.9 storage-limit evidence: HTTP %d at %d stored VAVAILABILITY components", response.Status, count)
			return nil
		}
		return harness.NotApplicablef("19g.9 complexity limit not established: inconclusive HTTP %d at %d stored VAVAILABILITY components", response.Status, count)
	}
	return harness.NotApplicablef("19g.9 complexity limit not established through 8 VAVAILABILITY components")
}

func registerStrictAvailability(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-availability",
		Cases: []harness.Case{
			{
				ID: "19g.9-discovery-aggregation", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityDiscoveryRun,
			},
			{
				ID: "19g.9-inbox-property", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityPropertyRequired,
				SkipDetail: "calendar-availability with calendar-auto-schedule and a scheduling Inbox is not advertised",
				Run:        strictAvailabilityPropertyRun,
			},
			{
				ID: "19g.9-complexity-limit", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityComplexityRun,
			},
			{
				ID: "19g.9a-priority-busytype", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityPriorityRun,
			},
			{
				ID: "19g.9b-time-range-recurrence", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityRangeRun,
			},
			{
				ID: "19g.9c-overlay-report", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityOverlayReportRun,
			},
			{
				ID: "19g.9c-overlay-itip", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityOverlayITIPRequired,
				SkipDetail: "second-user iTIP free-busy is not available",
				Run:        strictAvailabilityOverlayITIPRun,
			},
			{
				ID: "19g.9c-inbox-overlay", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityOverlayITIPRequired,
				SkipDetail: "second-user iTIP free-busy is not available",
				Run:        strictAvailabilityOverlayInboxRun,
			},
			{
				ID: "19g.10-invalid-availability", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityInvalidStoredRun,
			},
			{
				ID: "19g.10-invalid-property", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityPropertyRequired,
				SkipDetail: "calendar-availability with calendar-auto-schedule and a scheduling Inbox is not advertised",
				Run:        strictAvailabilityInvalidPropertyRun,
			},
			{
				ID: "19g.10-complexity-limit", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityInvalidComplexityRun,
			},
			{
				ID: "19g.10-unauthorized-availability", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability", "acl"}, RequiresFunc: strictAvailabilityInvalidUnauthorizedRequired,
				SkipDetail: "calendar-availability with ACL and a second user is not available",
				Run:        strictAvailabilityInvalidUnauthorizedRun,
			},
			{
				ID: "19g.10a-object-removal", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityPrivacyObjectRun,
			},
			{
				ID: "19g.10a-property-removal", Group: "strict-availability", Kind: harness.Positive,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityPropertyRequired,
				SkipDetail: "calendar-availability with calendar-auto-schedule and a scheduling Inbox is not advertised",
				Run:        strictAvailabilityPrivacyPropertyRun,
			},
			{
				ID: "19g.10a-report-privacy", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability"}, RequiresFunc: strictAvailabilityRequired,
				SkipDetail: "calendar-availability is not advertised",
				Run:        strictAvailabilityPrivacyReportRun,
			},
			{
				ID: "19g.10a-itip-privacy", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityOverlayITIPRequired,
				SkipDetail: "second-user iTIP free-busy is not available",
				Run:        strictAvailabilityPrivacyITIPRun,
			},
			{
				ID: "19g.10a-inbox-privacy", Group: "strict-availability", Kind: harness.Negative,
				Requires: []string{"calendar-availability", "calendar-auto-schedule"}, RequiresFunc: strictAvailabilityOverlayITIPRequired,
				SkipDetail: "second-user iTIP free-busy is not available",
				Run:        strictAvailabilityPrivacyInboxRun,
			},
		},
	})
}
