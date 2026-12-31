package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type strictAvailabilityRangeReferenceOptions struct {
	inclusiveBounds  bool
	zeroBoundary     bool
	ignoreRecurrence bool
	ignoreOverride   bool
	ignoreParentClip bool
	ignoreQueryClip  bool
	offsetDelta      int
}

type strictAvailabilityRangeReferenceInstance struct {
	start time.Time
	end   time.Time
}

type strictAvailabilityRangeReferenceComponent struct {
	uid         string
	rank        int
	busyRank    int
	busyType    string
	start       time.Time
	end         time.Time
	parentStart time.Time
	parentEnd   time.Time
	available   []strictAvailabilityPeriod
}

func strictAvailabilityRangeReferenceProperty(component *strictAvailabilityComponent, name string) (strictAvailabilityContentProperty, bool, error) {
	properties := strictAvailabilityProperties(component, name)
	if len(properties) > 1 {
		return strictAvailabilityContentProperty{}, false, fmt.Errorf("%s count = %d", name, len(properties))
	}
	if len(properties) == 0 {
		return strictAvailabilityContentProperty{}, false, nil
	}
	return properties[0], true, nil
}

func strictAvailabilityRangeReferenceZones(root *strictAvailabilityComponent, offsetDelta int) (map[string]int, error) {
	zones := map[string]int{}
	for _, child := range root.children {
		if child.name != "VTIMEZONE" {
			continue
		}
		tzidProperty, ok, err := strictAvailabilityRangeReferenceProperty(child, "TZID")
		if err != nil || !ok {
			return nil, fmt.Errorf("VTIMEZONE TZID is missing")
		}
		tzid := strings.ToUpper(strings.TrimSpace(tzidProperty.value))
		for _, observance := range child.children {
			offsetProperty, ok, err := strictAvailabilityRangeReferenceProperty(observance, "TZOFFSETTO")
			if err != nil || !ok {
				return nil, fmt.Errorf("VTIMEZONE %s TZOFFSETTO is missing", tzid)
			}
			offset, err := strictAvailabilityRangeOffsetSeconds(offsetProperty.value)
			if err != nil {
				return nil, err
			}
			if previous, exists := zones[tzid]; exists && previous != offset {
				return nil, fmt.Errorf("VTIMEZONE %s has multiple offsets", tzid)
			}
			zones[tzid] = offset + offsetDelta
		}
	}
	return zones, nil
}

func strictAvailabilityRangeReferenceTime(property strictAvailabilityContentProperty, zones map[string]int) (time.Time, error) {
	value := strings.TrimSpace(property.value)
	if strings.HasSuffix(value, "Z") {
		return time.Parse("20060102T150405Z", value)
	}
	tzid := strings.ToUpper(strings.TrimSpace(property.parameters["TZID"]))
	offset, ok := zones[tzid]
	if tzid == "" || !ok {
		return time.Time{}, fmt.Errorf("local time %q has no VTIMEZONE", value)
	}
	location := time.FixedZone(tzid, offset)
	return time.ParseInLocation("20060102T150405", value, location)
}

func strictAvailabilityRangeReferenceRuleTime(value string, zones map[string]int) (time.Time, error) {
	return strictAvailabilityRangeReferenceTime(strictAvailabilityContentProperty{value: value, parameters: map[string]string{}}, zones)
}

func strictAvailabilityRangeReferenceParent(component *strictAvailabilityComponent, zones map[string]int, queryStart, queryEnd time.Time, options strictAvailabilityRangeReferenceOptions) (strictAvailabilityRangeReferenceComponent, bool, error) {
	result := strictAvailabilityRangeReferenceComponent{}
	startProperty, hasStart, err := strictAvailabilityRangeReferenceProperty(component, "DTSTART")
	if err != nil {
		return result, false, err
	}
	endProperty, hasEnd, err := strictAvailabilityRangeReferenceProperty(component, "DTEND")
	if err != nil {
		return result, false, err
	}
	durationProperty, hasDuration, err := strictAvailabilityRangeReferenceProperty(component, "DURATION")
	if err != nil {
		return result, false, err
	}
	if hasEnd && hasDuration || hasDuration && !hasStart {
		return result, false, fmt.Errorf("invalid VAVAILABILITY range properties")
	}
	var start, end *time.Time
	if hasStart {
		value, err := strictAvailabilityRangeReferenceTime(startProperty, zones)
		if err != nil {
			return result, false, err
		}
		start = &value
	}
	if hasEnd {
		value, err := strictAvailabilityRangeReferenceTime(endProperty, zones)
		if err != nil {
			return result, false, err
		}
		end = &value
	}
	if hasDuration {
		duration, err := strictAvailabilityDuration(durationProperty.value)
		if err != nil || duration <= 0 {
			return result, false, fmt.Errorf("invalid VAVAILABILITY DURATION %q", durationProperty.value)
		}
		value := start.Add(duration)
		end = &value
	}
	if start != nil && end != nil && end.Before(*start) {
		return result, false, fmt.Errorf("VAVAILABILITY DTEND precedes DTSTART")
	}
	overlap := false
	switch {
	case start != nil && end != nil:
		if options.inclusiveBounds {
			overlap = !queryStart.After(*end) && !queryEnd.Before(*start)
		} else {
			overlap = queryStart.Before(*end) && queryEnd.After(*start)
		}
	case start != nil:
		if options.inclusiveBounds {
			overlap = !queryEnd.Before(*start)
		} else {
			overlap = queryEnd.After(*start)
		}
	case end != nil:
		if options.inclusiveBounds {
			overlap = !queryStart.After(*end)
		} else {
			overlap = queryStart.Before(*end)
		}
	default:
		overlap = true
	}
	if !overlap {
		return result, false, nil
	}
	parentStart := queryStart
	if start != nil {
		parentStart = *start
	}
	parentEnd := queryEnd
	if end != nil {
		parentEnd = *end
	}
	clippedStart := queryStart
	if start != nil && (options.ignoreQueryClip || start.After(queryStart)) {
		clippedStart = *start
	}
	clippedEnd := queryEnd
	if end != nil && (options.ignoreQueryClip || end.Before(queryEnd)) {
		clippedEnd = *end
	}
	result.parentStart = parentStart
	result.parentEnd = parentEnd
	result.start = clippedStart
	result.end = clippedEnd
	return result, true, nil
}

func strictAvailabilityRangeReferenceRuleParts(value string) (map[string]string, error) {
	parts := map[string]string{}
	for _, encoded := range strings.Split(value, ";") {
		name, partValue, ok := strings.Cut(encoded, "=")
		name = strings.ToUpper(strings.TrimSpace(name))
		if !ok || name == "" || partValue == "" {
			return nil, fmt.Errorf("invalid RRULE part %q", encoded)
		}
		if _, exists := parts[name]; exists {
			return nil, fmt.Errorf("duplicate RRULE part %s", name)
		}
		parts[name] = strings.ToUpper(strings.TrimSpace(partValue))
	}
	if parts["FREQ"] == "" {
		return nil, fmt.Errorf("RRULE lacks FREQ")
	}
	if parts["COUNT"] != "" && parts["UNTIL"] != "" {
		return nil, fmt.Errorf("RRULE contains COUNT and UNTIL")
	}
	return parts, nil
}

func strictAvailabilityRangeReferencePositive(value string, defaultValue int) (int, error) {
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid positive RRULE value %q", value)
	}
	return parsed, nil
}

func strictAvailabilityRangeReferenceWeekday(value string) (time.Weekday, bool) {
	days := map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}
	day, ok := days[strings.ToUpper(value)]
	return day, ok
}

func strictAvailabilityRangeReferenceWeekStart(start time.Time, weekStart time.Weekday) time.Time {
	date := time.Date(start.Year(), start.Month(), start.Day(), start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location())
	difference := (int(date.Weekday()) - int(weekStart) + 7) % 7
	return date.AddDate(0, 0, -difference)
}

func strictAvailabilityRangeReferenceCandidates(start time.Time, rule string, zones map[string]int) ([]time.Time, error) {
	parts, err := strictAvailabilityRangeReferenceRuleParts(rule)
	if err != nil {
		return nil, err
	}
	interval, err := strictAvailabilityRangeReferencePositive(parts["INTERVAL"], 1)
	if err != nil {
		return nil, err
	}
	count, err := strictAvailabilityRangeReferencePositive(parts["COUNT"], 0)
	if err != nil {
		return nil, err
	}
	var until *time.Time
	if parts["UNTIL"] != "" {
		value, err := strictAvailabilityRangeReferenceRuleTime(parts["UNTIL"], zones)
		if err != nil {
			return nil, err
		}
		until = &value
	}
	if count == 0 && until == nil {
		return nil, fmt.Errorf("unbounded RRULE is not supported by the reference fake")
	}
	frequency := parts["FREQ"]
	weekdays := map[time.Weekday]bool{}
	if parts["BYDAY"] != "" {
		if frequency != "WEEKLY" {
			return nil, fmt.Errorf("BYDAY is only supported for WEEKLY references")
		}
		for _, encoded := range strings.Split(parts["BYDAY"], ",") {
			day, ok := strictAvailabilityRangeReferenceWeekday(encoded)
			if !ok {
				return nil, fmt.Errorf("invalid BYDAY %q", encoded)
			}
			weekdays[day] = true
		}
	}
	weekStart := time.Monday
	if parts["WKST"] != "" {
		day, ok := strictAvailabilityRangeReferenceWeekday(parts["WKST"])
		if !ok {
			return nil, fmt.Errorf("invalid WKST %q", parts["WKST"])
		}
		weekStart = day
	}
	var candidates []time.Time
	for index := 0; index < 512; index++ {
		var current []time.Time
		switch frequency {
		case "DAILY":
			current = []time.Time{start.AddDate(0, 0, index*interval)}
		case "WEEKLY":
			if len(weekdays) == 0 {
				current = []time.Time{start.AddDate(0, 7*index*interval, 0)}
			} else {
				week := strictAvailabilityRangeReferenceWeekStart(start, weekStart).AddDate(0, 0, 7*index*interval)
				for offset := 0; offset < 7; offset++ {
					candidate := week.AddDate(0, 0, offset)
					if weekdays[candidate.Weekday()] && !candidate.Before(start) {
						current = append(current, candidate)
					}
				}
			}
		case "MONTHLY":
			current = []time.Time{start.AddDate(0, index*interval, 0)}
		case "YEARLY":
			current = []time.Time{start.AddDate(index*interval, 0, 0)}
		case "HOURLY":
			current = []time.Time{start.Add(time.Duration(index*interval) * time.Hour)}
		case "MINUTELY":
			current = []time.Time{start.Add(time.Duration(index*interval) * time.Minute)}
		case "SECONDLY":
			current = []time.Time{start.Add(time.Duration(index*interval) * time.Second)}
		default:
			return nil, fmt.Errorf("unsupported FREQ %q", frequency)
		}
		sort.Slice(current, func(i, j int) bool { return current[i].Before(current[j]) })
		for _, candidate := range current {
			if candidate.Before(start) {
				continue
			}
			if until != nil && candidate.After(*until) {
				return candidates, nil
			}
			candidates = append(candidates, candidate)
			if count != 0 && len(candidates) >= count {
				return candidates, nil
			}
		}
		if until != nil && len(current) != 0 && current[len(current)-1].After(*until) {
			return candidates, nil
		}
	}
	return nil, fmt.Errorf("RRULE exceeds the reference expansion cap")
}

func strictAvailabilityRangeReferenceExpand(available *strictAvailabilityComponent, zones map[string]int, options strictAvailabilityRangeReferenceOptions) ([]strictAvailabilityRangeReferenceInstance, error) {
	uidProperty, ok, err := strictAvailabilityRangeReferenceProperty(available, "UID")
	if err != nil || !ok {
		return nil, fmt.Errorf("AVAILABLE UID is missing")
	}
	_ = uidProperty
	startProperty, ok, err := strictAvailabilityRangeReferenceProperty(available, "DTSTART")
	if err != nil || !ok {
		return nil, fmt.Errorf("AVAILABLE DTSTART is missing")
	}
	start, err := strictAvailabilityRangeReferenceTime(startProperty, zones)
	if err != nil {
		return nil, err
	}
	endProperty, hasEnd, err := strictAvailabilityRangeReferenceProperty(available, "DTEND")
	if err != nil {
		return nil, err
	}
	durationProperty, hasDuration, err := strictAvailabilityRangeReferenceProperty(available, "DURATION")
	if err != nil {
		return nil, err
	}
	if hasEnd && hasDuration {
		return nil, fmt.Errorf("AVAILABLE contains DTEND and DURATION")
	}
	var end time.Time
	if hasEnd {
		end, err = strictAvailabilityRangeReferenceTime(endProperty, zones)
		if err != nil {
			return nil, err
		}
	} else if hasDuration {
		duration, err := strictAvailabilityDuration(durationProperty.value)
		if err != nil || duration <= 0 {
			return nil, fmt.Errorf("invalid AVAILABLE DURATION")
		}
		end = start.Add(duration)
	} else {
		return nil, fmt.Errorf("AVAILABLE end is missing")
	}
	if !end.After(start) {
		return nil, fmt.Errorf("AVAILABLE end does not advance")
	}
	duration := end.Sub(start)
	starts := []time.Time{start}
	rruleProperty, hasRule, err := strictAvailabilityRangeReferenceProperty(available, "RRULE")
	if err != nil {
		return nil, err
	}
	if hasRule && !options.ignoreRecurrence {
		starts, err = strictAvailabilityRangeReferenceCandidates(start, rruleProperty.value, zones)
		if err != nil {
			return nil, err
		}
	}
	if !options.ignoreRecurrence {
		for _, property := range strictAvailabilityProperties(available, "RDATE") {
			for _, value := range strings.Split(property.value, ",") {
				candidate := property
				candidate.value = value
				parsed, err := strictAvailabilityRangeReferenceTime(candidate, zones)
				if err != nil {
					return nil, err
				}
				starts = append(starts, parsed)
			}
		}
	}
	excluded := map[int64]bool{}
	if !options.ignoreRecurrence {
		for _, property := range strictAvailabilityProperties(available, "EXDATE") {
			for _, value := range strings.Split(property.value, ",") {
				candidate := property
				candidate.value = value
				parsed, err := strictAvailabilityRangeReferenceTime(candidate, zones)
				if err != nil {
					return nil, err
				}
				excluded[parsed.UnixNano()] = true
			}
		}
	}
	unique := map[int64]time.Time{}
	for _, candidate := range starts {
		if !excluded[candidate.UnixNano()] {
			unique[candidate.UnixNano()] = candidate
		}
	}
	starts = starts[:0]
	for _, candidate := range unique {
		starts = append(starts, candidate)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	instances := make([]strictAvailabilityRangeReferenceInstance, 0, len(starts))
	for _, candidate := range starts {
		instances = append(instances, strictAvailabilityRangeReferenceInstance{start: candidate, end: candidate.Add(duration)})
	}
	return instances, nil
}

func strictAvailabilityRangeReferenceAvailable(component *strictAvailabilityComponent, zones map[string]int, options strictAvailabilityRangeReferenceOptions) ([]strictAvailabilityRangeReferenceInstance, error) {
	groups := map[string][]*strictAvailabilityComponent{}
	for _, child := range component.children {
		if child.name != "AVAILABLE" {
			continue
		}
		uidProperty, ok, err := strictAvailabilityRangeReferenceProperty(child, "UID")
		if err != nil || !ok {
			return nil, fmt.Errorf("AVAILABLE UID is missing")
		}
		uid := strings.TrimSpace(uidProperty.value)
		groups[uid] = append(groups[uid], child)
	}
	var instances []strictAvailabilityRangeReferenceInstance
	for _, group := range groups {
		var master *strictAvailabilityComponent
		var overrides []*strictAvailabilityComponent
		for _, available := range group {
			_, overridden, err := strictAvailabilityRangeReferenceProperty(available, "RECURRENCE-ID")
			if err != nil {
				return nil, err
			}
			if overridden {
				overrides = append(overrides, available)
			} else {
				if master != nil {
					return nil, fmt.Errorf("duplicate AVAILABLE master")
				}
				master = available
			}
		}
		if master != nil {
			masterInstances, err := strictAvailabilityRangeReferenceExpand(master, zones, options)
			if err != nil {
				return nil, err
			}
			instances = append(instances, masterInstances...)
		}
		if !options.ignoreOverride {
			for _, override := range overrides {
				overrideInstances, err := strictAvailabilityRangeReferenceExpand(override, zones, strictAvailabilityRangeReferenceOptions{ignoreRecurrence: true})
				if err != nil {
					return nil, err
				}
				if len(overrideInstances) != 1 {
					return nil, fmt.Errorf("AVAILABLE override does not have one instance")
				}
				ridProperty, _, err := strictAvailabilityRangeReferenceProperty(override, "RECURRENCE-ID")
				if err != nil {
					return nil, err
				}
				rid, err := strictAvailabilityRangeReferenceTime(ridProperty, zones)
				if err != nil {
					return nil, err
				}
				replaced := false
				for index := range instances {
					if instances[index].start.Equal(rid) {
						instances[index] = overrideInstances[0]
						replaced = true
						break
					}
				}
				if !replaced {
					instances = append(instances, overrideInstances[0])
				}
			}
		}
	}
	return instances, nil
}

func strictAvailabilityRangeReferenceComponents(calendar string, objects map[string][]byte, queryStart, queryEnd time.Time, options strictAvailabilityRangeReferenceOptions) ([]strictAvailabilityRangeReferenceComponent, error) {
	var components []strictAvailabilityRangeReferenceComponent
	for objectPath, body := range objects {
		if !strings.HasPrefix(objectPath, calendar+"/") {
			continue
		}
		if err := strictAvailabilityValidateDocument(body, 1); err != nil {
			return nil, fmt.Errorf("%s: %w", objectPath, err)
		}
		if err := strictAvailabilityRangeValidateZones(body); err != nil {
			return nil, fmt.Errorf("%s: %w", objectPath, err)
		}
		root, err := strictAvailabilityParseComponent(body)
		if err != nil {
			return nil, err
		}
		zones, err := strictAvailabilityRangeReferenceZones(root, options.offsetDelta)
		if err != nil {
			return nil, err
		}
		for _, child := range root.children {
			if child.name != "VAVAILABILITY" {
				continue
			}
			component, overlaps, err := strictAvailabilityRangeReferenceParent(child, zones, queryStart, queryEnd, options)
			if err != nil {
				return nil, err
			}
			if !overlaps {
				continue
			}
			uidProperty, _, err := strictAvailabilityRangeReferenceProperty(child, "UID")
			if err != nil {
				return nil, err
			}
			component.uid = strings.TrimSpace(uidProperty.value)
			priorityProperty, _, err := strictAvailabilityRangeReferenceProperty(child, "PRIORITY")
			if err != nil {
				return nil, err
			}
			component.rank, err = strictAvailabilityPriorityReferenceRank(strings.TrimSpace(priorityProperty.value))
			if err != nil {
				return nil, err
			}
			busyProperty, _, err := strictAvailabilityRangeReferenceProperty(child, "BUSYTYPE")
			if err != nil {
				return nil, err
			}
			component.busyType = strings.TrimSpace(busyProperty.value)
			if component.busyType == "" {
				component.busyType = "BUSY-UNAVAILABLE"
			}
			component.busyRank, err = strictAvailabilityPriorityReferenceBusyRank(component.busyType)
			if err != nil {
				return nil, err
			}
			instances, err := strictAvailabilityRangeReferenceAvailable(child, zones, options)
			if err != nil {
				return nil, err
			}
			for _, instance := range instances {
				start := instance.start
				end := instance.end
				if !options.ignoreParentClip {
					if start.Before(component.parentStart) {
						start = component.parentStart
					}
					if end.After(component.parentEnd) {
						end = component.parentEnd
					}
				}
				if !options.ignoreQueryClip {
					if start.Before(queryStart) {
						start = queryStart
					}
					if end.After(queryEnd) {
						end = queryEnd
					}
				}
				if start.Before(end) {
					component.available = append(component.available, strictAvailabilityPeriod{start: start, end: end})
				}
			}
			components = append(components, component)
		}
	}
	sort.Slice(components, func(i, j int) bool {
		if components[i].rank != components[j].rank {
			return components[i].rank < components[j].rank
		}
		if components[i].busyRank != components[j].busyRank {
			return components[i].busyRank < components[j].busyRank
		}
		return components[i].uid < components[j].uid
	})
	return components, nil
}

func strictAvailabilityRangeReferencePeriods(calendar string, objects map[string][]byte, queryStart, queryEnd time.Time, options strictAvailabilityRangeReferenceOptions) ([]strictAvailabilityPeriod, error) {
	components, err := strictAvailabilityRangeReferenceComponents(calendar, objects, queryStart, queryEnd, options)
	if err != nil {
		return nil, err
	}
	bounds := []time.Time{queryStart, queryEnd}
	for _, component := range components {
		bounds = append(bounds, component.start, component.end)
		for _, available := range component.available {
			bounds = append(bounds, available.start, available.end)
		}
	}
	sort.Slice(bounds, func(i, j int) bool { return bounds[i].Before(bounds[j]) })
	unique := bounds[:0]
	for _, bound := range bounds {
		if len(unique) == 0 || !bound.Equal(unique[len(unique)-1]) {
			unique = append(unique, bound)
		}
	}
	bounds = unique
	states := make([]string, len(bounds)-1)
	elided := make([]bool, len(components))
	for index, component := range components {
		for _, higher := range components {
			if higher.rank > component.rank && !higher.start.After(component.start) && !higher.end.Before(component.end) {
				elided[index] = true
				break
			}
		}
	}
	mark := func(start, end time.Time, kind string) {
		for index := range states {
			if bounds[index].Before(end) && bounds[index+1].After(start) {
				states[index] = kind
			}
		}
	}
	active := make([]int, 0, len(components))
	for index, component := range components {
		if elided[index] {
			continue
		}
		mark(component.start, component.end, component.busyType)
		active = append(active, index)
	}
	for _, index := range active {
		for _, available := range components[index].available {
			mark(available.start, available.end, "")
		}
	}
	var periods []strictAvailabilityPeriod
	for index, kind := range states {
		if kind == "" {
			continue
		}
		period := strictAvailabilityPeriod{start: bounds[index], end: bounds[index+1], kind: kind}
		if len(periods) != 0 && periods[len(periods)-1].kind == kind && periods[len(periods)-1].end.Equal(period.start) {
			periods[len(periods)-1].end = period.end
			continue
		}
		periods = append(periods, period)
	}
	if options.zeroBoundary && len(periods) == 0 {
		for _, component := range components {
			if queryStart.Equal(component.end) || queryEnd.Equal(component.start) {
				return []strictAvailabilityPeriod{{start: queryStart, end: queryStart, kind: component.busyType}}, nil
			}
		}
	}
	return periods, nil
}

type strictAvailabilityRangeFake struct {
	mu         sync.Mutex
	fault      string
	calendars  map[string]bool
	objects    map[string][]byte
	requests   []string
	unexpected []string
}

type strictAvailabilityRangeSnapshot struct {
	requests   []string
	unexpected []string
	calendars  int
	objects    int
}

func newStrictAvailabilityRangeFake(fault string) *strictAvailabilityRangeFake {
	return &strictAvailabilityRangeFake{fault: fault, calendars: map[string]bool{}, objects: map[string][]byte{}}
}

func (f *strictAvailabilityRangeFake) snapshot() strictAvailabilityRangeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictAvailabilityRangeSnapshot{requests: append([]string(nil), f.requests...), unexpected: append([]string(nil), f.unexpected...), calendars: len(f.calendars), objects: len(f.objects)}
}

func (f *strictAvailabilityRangeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictAvailabilityFakePath(r.URL.Path)
	user := strictAvailabilityFakeUser(r)
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, r.Method+" "+path+" "+user)
	switch r.Method {
	case "MKCALENDAR":
		if !strings.HasPrefix(path, "/calendars/"+user+"/") {
			f.unexpected = append(f.unexpected, "cross-home MKCALENDAR "+path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "fixture-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		index := strings.LastIndex(path, "/")
		if index <= 0 || !f.calendars[path[:index]] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if f.fault == "storage-mutation" {
			body = []byte(strings.Replace(string(body), "RRULE:FREQ=DAILY;COUNT=3", "RRULE:FREQ=DAILY;COUNT=2", 1))
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(http.StatusCreated)
	case "GET":
		if body, ok := f.objects[path]; ok {
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
		if f.calendars[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "REPORT":
		if !f.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		start, end, ok := strictAvailabilityFakeQuery(body)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		options := strictAvailabilityRangeReferenceOptions{
			inclusiveBounds:  f.fault == "wrong-boundary",
			zeroBoundary:     f.fault == "wrong-boundary",
			ignoreRecurrence: f.fault == "ignore-recurrence" && strings.Contains(path, "recurrence-"),
			ignoreOverride:   f.fault == "ignore-override",
			ignoreParentClip: f.fault == "ignore-parent-clip",
			ignoreQueryClip:  f.fault == "ignore-query-clip" && strings.Contains(path, "recurrence-override"),
		}
		if f.fault == "wrong-offset" {
			options.offsetDelta = 3600
		}
		periods, err := strictAvailabilityRangeReferencePeriods(path, f.objects, start, end, options)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.fault == "ignore-report" {
			periods = nil
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(strictAvailabilityFakeFreeBusy(start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), periods, ""))
	case "DELETE":
		delete(f.objects, path)
		delete(f.calendars, path)
		prefix := path + "/"
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		for candidate := range f.calendars {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.calendars, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+path)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
