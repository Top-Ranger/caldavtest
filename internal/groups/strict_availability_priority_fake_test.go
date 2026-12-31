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

type strictAvailabilityPriorityReferenceOptions struct {
	reversePriority  bool
	reverseTie       bool
	noElision        bool
	defaultTentative bool
}

type strictAvailabilityPriorityReferenceComponent struct {
	uid       string
	rank      int
	busyRank  int
	busyType  string
	start     time.Time
	end       time.Time
	available []strictAvailabilityPeriod
}

func strictAvailabilityPriorityReferenceRank(value string) (int, error) {
	if value == "" || value == "0" {
		return 0, nil
	}
	priority, err := strconv.Atoi(value)
	if err != nil || priority < 1 || priority > 9 {
		return 0, fmt.Errorf("invalid PRIORITY %q", value)
	}
	return 10 - priority, nil
}

func strictAvailabilityPriorityReferenceBusyRank(value string) (int, error) {
	switch value {
	case "BUSY-TENTATIVE":
		return 0, nil
	case "BUSY-UNAVAILABLE":
		return 1, nil
	case "BUSY":
		return 2, nil
	default:
		return 0, fmt.Errorf("invalid BUSYTYPE %q", value)
	}
}

func strictAvailabilityPriorityReferenceProperty(component *strictAvailabilityComponent, name string) (string, error) {
	properties := strictAvailabilityProperties(component, name)
	if len(properties) > 1 {
		return "", fmt.Errorf("%s count = %d", name, len(properties))
	}
	if len(properties) == 0 {
		return "", nil
	}
	return strings.TrimSpace(properties[0].value), nil
}

func strictAvailabilityPriorityReferenceComponents(calendar string, objects map[string][]byte, queryStart, queryEnd time.Time, options strictAvailabilityPriorityReferenceOptions) ([]strictAvailabilityPriorityReferenceComponent, error) {
	var components []strictAvailabilityPriorityReferenceComponent
	for objectPath, body := range objects {
		if !strings.HasPrefix(objectPath, calendar+"/") {
			continue
		}
		if err := strictAvailabilityValidateDocument(body, 1); err != nil {
			return nil, fmt.Errorf("%s: %w", objectPath, err)
		}
		root, err := strictAvailabilityParseComponent(body)
		if err != nil {
			return nil, err
		}
		for _, child := range root.children {
			if child.name != "VAVAILABILITY" {
				continue
			}
			uid, err := strictAvailabilityPriorityReferenceProperty(child, "UID")
			if err != nil {
				return nil, err
			}
			priority, err := strictAvailabilityPriorityReferenceProperty(child, "PRIORITY")
			if err != nil {
				return nil, err
			}
			rank, err := strictAvailabilityPriorityReferenceRank(priority)
			if err != nil {
				return nil, err
			}
			busyType, err := strictAvailabilityPriorityReferenceProperty(child, "BUSYTYPE")
			if err != nil {
				return nil, err
			}
			if busyType == "" {
				busyType = "BUSY-UNAVAILABLE"
				if options.defaultTentative {
					busyType = "BUSY-TENTATIVE"
				}
			}
			busyRank, err := strictAvailabilityPriorityReferenceBusyRank(busyType)
			if err != nil {
				return nil, err
			}
			if options.reverseTie {
				busyRank = 2 - busyRank
			}
			startText, err := strictAvailabilityPriorityReferenceProperty(child, "DTSTART")
			if err != nil {
				return nil, err
			}
			endText, err := strictAvailabilityPriorityReferenceProperty(child, "DTEND")
			if err != nil {
				return nil, err
			}
			start, err := strictAvailabilityParseTime(startText)
			if err != nil {
				return nil, err
			}
			end, err := strictAvailabilityParseTime(endText)
			if err != nil {
				return nil, err
			}
			if start.Before(queryStart) {
				start = queryStart
			}
			if end.After(queryEnd) {
				end = queryEnd
			}
			if !start.Before(end) {
				continue
			}
			component := strictAvailabilityPriorityReferenceComponent{uid: uid, rank: rank, busyRank: busyRank, busyType: busyType, start: start, end: end}
			for _, available := range child.children {
				if available.name != "AVAILABLE" {
					continue
				}
				availableStartText, err := strictAvailabilityPriorityReferenceProperty(available, "DTSTART")
				if err != nil {
					return nil, err
				}
				availableEndText, err := strictAvailabilityPriorityReferenceProperty(available, "DTEND")
				if err != nil {
					return nil, err
				}
				availableStart, err := strictAvailabilityParseTime(availableStartText)
				if err != nil {
					return nil, err
				}
				availableEnd, err := strictAvailabilityParseTime(availableEndText)
				if err != nil {
					return nil, err
				}
				if availableStart.Before(start) {
					availableStart = start
				}
				if availableEnd.After(end) {
					availableEnd = end
				}
				if availableStart.Before(availableEnd) {
					component.available = append(component.available, strictAvailabilityPeriod{start: availableStart, end: availableEnd})
				}
			}
			components = append(components, component)
		}
	}
	sort.Slice(components, func(i, j int) bool {
		if components[i].rank != components[j].rank {
			if options.reversePriority {
				return components[i].rank > components[j].rank
			}
			return components[i].rank < components[j].rank
		}
		if components[i].busyRank != components[j].busyRank {
			return components[i].busyRank < components[j].busyRank
		}
		return components[i].uid < components[j].uid
	})
	return components, nil
}

func strictAvailabilityPriorityReferencePeriods(calendar string, objects map[string][]byte, queryStart, queryEnd time.Time, options strictAvailabilityPriorityReferenceOptions) ([]strictAvailabilityPeriod, error) {
	components, err := strictAvailabilityPriorityReferenceComponents(calendar, objects, queryStart, queryEnd, options)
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
	if !options.noElision {
		for index, component := range components {
			for _, higher := range components {
				if higher.rank > component.rank && !higher.start.After(component.start) && !higher.end.Before(component.end) {
					elided[index] = true
					break
				}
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
	return periods, nil
}

type strictAvailabilityPriorityFake struct {
	mu         sync.Mutex
	fault      string
	calendars  map[string]bool
	objects    map[string][]byte
	requests   []string
	unexpected []string
}

type strictAvailabilityPrioritySnapshot struct {
	requests   []string
	unexpected []string
	calendars  int
	objects    int
}

func newStrictAvailabilityPriorityFake(fault string) *strictAvailabilityPriorityFake {
	return &strictAvailabilityPriorityFake{fault: fault, calendars: map[string]bool{}, objects: map[string][]byte{}}
}

func (f *strictAvailabilityPriorityFake) snapshot() strictAvailabilityPrioritySnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictAvailabilityPrioritySnapshot{requests: append([]string(nil), f.requests...), unexpected: append([]string(nil), f.unexpected...), calendars: len(f.calendars), objects: len(f.objects)}
}

func (f *strictAvailabilityPriorityFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
			body = []byte(strings.Replace(string(body), "BUSYTYPE:BUSY\r\n", "BUSYTYPE:BUSY-UNAVAILABLE\r\n", 1))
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
		options := strictAvailabilityPriorityReferenceOptions{
			reversePriority:  f.fault == "reverse-priority",
			reverseTie:       f.fault == "wrong-tie" && strings.Contains(path, "tie-"),
			noElision:        f.fault == "no-elision" && strings.Contains(path, "complete-override"),
			defaultTentative: f.fault == "default-busytype" && strings.Contains(path, "default"),
		}
		periods, err := strictAvailabilityPriorityReferencePeriods(path, f.objects, start, end, options)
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
