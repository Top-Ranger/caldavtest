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

type strictAvailabilityOverlayReferenceOptions struct {
	ignoreEvents      bool
	ignoreFreeBusy    bool
	transparentBusy   bool
	freeAsBusy        bool
	overlayFirst      bool
	ignoreInbox       bool
	includeInbox      bool
	inboxAvailability []byte
}

type strictAvailabilityOverlayReferenceMark struct {
	start time.Time
	end   time.Time
	kind  string
}

type strictAvailabilityOverlayReferenceState struct {
	queryStart time.Time
	queryEnd   time.Time
	bounds     map[int64]time.Time
	marks      []strictAvailabilityOverlayReferenceMark
}

type strictAvailabilityOverlayPropertyState struct {
	value   string
	present bool
}

type strictAvailabilityOverlayFake struct {
	mu              sync.Mutex
	fault           string
	calendars       map[string]map[string]bool
	objects         map[string][]byte
	properties      map[string]strictAvailabilityOverlayPropertyState
	requests        []string
	unexpected      []string
	patchCount      int
	mutationApplied bool
}

type strictAvailabilityOverlaySnapshot struct {
	requests   []string
	unexpected []string
	calendars  int
	objects    int
	properties map[string]strictAvailabilityOverlayPropertyState
	patches    int
}

func newStrictAvailabilityOverlayFake(fault string) *strictAvailabilityOverlayFake {
	original := strictAvailabilityOverlayDocuments("original-overlay", true)[0].body
	return &strictAvailabilityOverlayFake{
		fault:      fault,
		calendars:  map[string]map[string]bool{},
		objects:    map[string][]byte{},
		properties: map[string]strictAvailabilityOverlayPropertyState{"bob": {value: string(original), present: true}},
	}
}

func (f *strictAvailabilityOverlayFake) snapshot() strictAvailabilityOverlaySnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	properties := map[string]strictAvailabilityOverlayPropertyState{}
	for user, property := range f.properties {
		properties[user] = property
	}
	return strictAvailabilityOverlaySnapshot{
		requests:   append([]string(nil), f.requests...),
		unexpected: append([]string(nil), f.unexpected...),
		calendars:  len(f.calendars),
		objects:    len(f.objects),
		properties: properties,
		patches:    f.patchCount,
	}
}

func strictAvailabilityOverlayReferenceProperty(component *strictAvailabilityComponent, name string) (strictAvailabilityContentProperty, error) {
	properties := strictAvailabilityProperties(component, name)
	if len(properties) != 1 {
		return strictAvailabilityContentProperty{}, fmt.Errorf("%s %s count = %d", component.name, name, len(properties))
	}
	return properties[0], nil
}

func strictAvailabilityOverlayReferenceTime(component *strictAvailabilityComponent, name string) (time.Time, error) {
	property, err := strictAvailabilityOverlayReferenceProperty(component, name)
	if err != nil {
		return time.Time{}, err
	}
	return strictAvailabilityParseTime(property.value)
}

func newStrictAvailabilityOverlayReferenceState(start, end time.Time) *strictAvailabilityOverlayReferenceState {
	return &strictAvailabilityOverlayReferenceState{
		queryStart: start,
		queryEnd:   end,
		bounds:     map[int64]time.Time{start.UnixNano(): start, end.UnixNano(): end},
	}
}

func (s *strictAvailabilityOverlayReferenceState) mark(start, end time.Time, kind string) {
	if !start.Before(s.queryEnd) || !end.After(s.queryStart) {
		return
	}
	if start.Before(s.queryStart) {
		start = s.queryStart
	}
	if end.After(s.queryEnd) {
		end = s.queryEnd
	}
	if !start.Before(end) {
		return
	}
	s.bounds[start.UnixNano()] = start
	s.bounds[end.UnixNano()] = end
	s.marks = append(s.marks, strictAvailabilityOverlayReferenceMark{start: start, end: end, kind: kind})
}

func (s *strictAvailabilityOverlayReferenceState) periods() []strictAvailabilityPeriod {
	bounds := make([]time.Time, 0, len(s.bounds))
	for _, bound := range s.bounds {
		bounds = append(bounds, bound)
	}
	sort.Slice(bounds, func(i, j int) bool { return bounds[i].Before(bounds[j]) })
	var periods []strictAvailabilityPeriod
	for index := 0; index+1 < len(bounds); index++ {
		start := bounds[index]
		end := bounds[index+1]
		if !start.Before(end) {
			continue
		}
		kind := ""
		for _, mark := range s.marks {
			if mark.start.Before(end) && mark.end.After(start) {
				kind = mark.kind
			}
		}
		if kind == "" {
			continue
		}
		if len(periods) != 0 && periods[len(periods)-1].kind == kind && periods[len(periods)-1].end.Equal(start) {
			periods[len(periods)-1].end = end
			continue
		}
		periods = append(periods, strictAvailabilityPeriod{start: start, end: end, kind: kind})
	}
	return periods
}

func strictAvailabilityOverlayReferenceAvailability(state *strictAvailabilityOverlayReferenceState, bodies [][]byte) error {
	type parent struct {
		component *strictAvailabilityComponent
		priority  int
		start     time.Time
		end       time.Time
		busyType  string
	}
	var parents []parent
	for _, body := range bodies {
		root, err := strictAvailabilityParseComponent(body)
		if err != nil {
			return err
		}
		for _, component := range root.children {
			if component.name != "VAVAILABILITY" {
				continue
			}
			start, err := strictAvailabilityOverlayReferenceTime(component, "DTSTART")
			if err != nil {
				return err
			}
			end, err := strictAvailabilityOverlayReferenceTime(component, "DTEND")
			if err != nil {
				return err
			}
			priority := 0
			if properties := strictAvailabilityProperties(component, "PRIORITY"); len(properties) == 1 {
				priority, err = strconv.Atoi(strings.TrimSpace(properties[0].value))
				if err != nil {
					return err
				}
			}
			busyType := "BUSY-UNAVAILABLE"
			if properties := strictAvailabilityProperties(component, "BUSYTYPE"); len(properties) == 1 {
				busyType = strings.ToUpper(strings.TrimSpace(properties[0].value))
			}
			parents = append(parents, parent{component: component, priority: priority, start: start, end: end, busyType: busyType})
		}
	}
	sort.Slice(parents, func(i, j int) bool { return parents[i].priority < parents[j].priority })
	for _, parent := range parents {
		state.mark(parent.start, parent.end, parent.busyType)
	}
	for _, parent := range parents {
		for _, available := range parent.component.children {
			if available.name != "AVAILABLE" {
				continue
			}
			start, err := strictAvailabilityOverlayReferenceTime(available, "DTSTART")
			if err != nil {
				return err
			}
			end, err := strictAvailabilityOverlayReferenceTime(available, "DTEND")
			if err != nil {
				return err
			}
			if start.Before(parent.start) {
				start = parent.start
			}
			if end.After(parent.end) {
				end = parent.end
			}
			state.mark(start, end, "")
		}
	}
	return nil
}

func strictAvailabilityOverlayReferenceEvents(state *strictAvailabilityOverlayReferenceState, components []*strictAvailabilityComponent, options strictAvailabilityOverlayReferenceOptions) error {
	if options.ignoreEvents {
		return nil
	}
	for _, component := range components {
		transparency := "OPAQUE"
		if properties := strictAvailabilityProperties(component, "TRANSP"); len(properties) == 1 {
			transparency = strings.ToUpper(strings.TrimSpace(properties[0].value))
		}
		if transparency == "TRANSPARENT" && !options.transparentBusy {
			continue
		}
		start, err := strictAvailabilityOverlayReferenceTime(component, "DTSTART")
		if err != nil {
			return err
		}
		end, err := strictAvailabilityOverlayReferenceTime(component, "DTEND")
		if err != nil {
			return err
		}
		state.mark(start, end, "BUSY")
	}
	return nil
}

func strictAvailabilityOverlayReferenceFreeBusy(state *strictAvailabilityOverlayReferenceState, components []*strictAvailabilityComponent, options strictAvailabilityOverlayReferenceOptions) error {
	if options.ignoreFreeBusy {
		return nil
	}
	for _, component := range components {
		for _, property := range strictAvailabilityProperties(component, "FREEBUSY") {
			kind := property.parameters["FBTYPE"]
			if kind == "" {
				kind = "BUSY"
			}
			if kind == "FREE" {
				if !options.freeAsBusy {
					continue
				}
				kind = "BUSY"
			}
			for _, value := range strictICalSplitUnquoted(property.value, ',') {
				startValue, endValue, found := strings.Cut(strings.TrimSpace(value), "/")
				if !found {
					return fmt.Errorf("invalid FREEBUSY period %q", value)
				}
				start, err := strictAvailabilityParseTime(startValue)
				if err != nil {
					return err
				}
				var end time.Time
				duration, durationForm, err := strictAvailabilityDurationEnd(endValue)
				if err != nil {
					return err
				}
				if durationForm {
					end = start.Add(duration)
				} else {
					end, err = strictAvailabilityParseTime(endValue)
					if err != nil {
						return err
					}
				}
				state.mark(start, end, kind)
			}
		}
	}
	return nil
}

func strictAvailabilityOverlayReferencePeriods(objects map[string][]byte, prefix string, start, end time.Time, options strictAvailabilityOverlayReferenceOptions) ([]strictAvailabilityPeriod, error) {
	paths := make([]string, 0, len(objects))
	for path := range objects {
		if strings.HasPrefix(path, prefix) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var availability [][]byte
	var events []*strictAvailabilityComponent
	var freeBusy []*strictAvailabilityComponent
	for _, path := range paths {
		body := objects[path]
		root, err := strictAvailabilityParseComponent(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, component := range root.children {
			switch component.name {
			case "VAVAILABILITY":
				availability = append(availability, body)
			case "VEVENT":
				events = append(events, component)
			case "VFREEBUSY":
				freeBusy = append(freeBusy, component)
			}
		}
	}
	if options.includeInbox && !options.ignoreInbox && len(options.inboxAvailability) != 0 {
		availability = append(availability, options.inboxAvailability)
	}
	state := newStrictAvailabilityOverlayReferenceState(start, end)
	applyAvailability := func() error { return strictAvailabilityOverlayReferenceAvailability(state, availability) }
	applyOverlay := func() error {
		if err := strictAvailabilityOverlayReferenceEvents(state, events, options); err != nil {
			return err
		}
		return strictAvailabilityOverlayReferenceFreeBusy(state, freeBusy, options)
	}
	var err error
	if options.overlayFirst {
		err = applyOverlay()
		if err == nil {
			err = applyAvailability()
		}
	} else {
		err = applyAvailability()
		if err == nil {
			err = applyOverlay()
		}
	}
	if err != nil {
		return nil, err
	}
	return state.periods(), nil
}

func strictAvailabilityOverlayFakeComponents(body []byte) (map[string]bool, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return nil, err
	}
	property := strictXMLDescendant(root, caldavNamespace, "supported-calendar-component-set")
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	return components, nil
}

func strictAvailabilityOverlayFakeObjectComponent(body []byte) (string, error) {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return "", err
	}
	if len(root.children) != 1 {
		return "", fmt.Errorf("object component count = %d", len(root.children))
	}
	return root.children[0].name, nil
}

func (f *strictAvailabilityOverlayFake) referenceOptions() strictAvailabilityOverlayReferenceOptions {
	return strictAvailabilityOverlayReferenceOptions{
		ignoreEvents:    f.fault == "ignore-events" || f.fault == "entrypoint-diverge",
		ignoreFreeBusy:  f.fault == "ignore-freebusy",
		transparentBusy: f.fault == "transparent-busy",
		freeAsBusy:      f.fault == "free-as-busy",
		overlayFirst:    f.fault == "overlay-first",
		ignoreInbox:     f.fault == "ignore-inbox",
	}
}

func (f *strictAvailabilityOverlayFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictAvailabilityFakePath(r.URL.Path)
	user := strictAvailabilityFakeUser(r)
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, r.Method+" "+path+" "+user)
	if r.Method == "PROPFIND" && (path == "/" || path == "/principals/alice" || path == "/principals/bob") {
		principalUser := user
		if path != "/" {
			principalUser = strings.TrimPrefix(path, "/principals/")
		}
		strictAvailabilityFakePrincipal(w, principalUser, string(body))
		return
	}
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2, calendar-access, calendar-availability, calendar-auto-schedule")
		w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCALENDAR, PROPFIND, PROPPATCH, REPORT, POST")
		w.WriteHeader(http.StatusOK)
	case "MKCALENDAR":
		if !strings.HasPrefix(path, "/calendars/"+user+"/") {
			f.unexpected = append(f.unexpected, "cross-home MKCALENDAR "+path+" "+user)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "fixture-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		components, err := strictAvailabilityOverlayFakeComponents(body)
		if err != nil || len(components) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.fault == "missing-component" {
			delete(components, "VFREEBUSY")
		}
		f.calendars[path] = components
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		index := strings.LastIndex(path, "/")
		if index <= 0 || f.calendars[path[:index]] == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		component, err := strictAvailabilityOverlayFakeObjectComponent(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !f.calendars[path[:index]][component] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, exists := f.objects[path]
		if f.fault == "removal-refused" && exists {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "storage-mutation" && strings.HasSuffix(path, "/event-busy.ics") {
			body = []byte(strings.Replace(string(body), "DTEND:20260202T140000Z", "DTEND:20260202T130000Z", 1))
		}
		f.objects[path] = append([]byte(nil), body...)
		if exists {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case "GET":
		if body, ok := f.objects[path]; ok {
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
		if f.calendars[path] != nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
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
	case "PROPFIND":
		f.servePropfind(w, path, user, body)
	case "PROPPATCH":
		f.serveProppatch(w, path, user, body)
	case "REPORT":
		f.serveReport(w, path, user, body)
	case "POST":
		f.servePost(w, path, user, body)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+path+" "+user)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictAvailabilityOverlayFake) servePropfind(w http.ResponseWriter, path, user string, body []byte) {
	if components := f.calendars[path]; components != nil && strings.Contains(string(body), "supported-calendar-component-set") {
		var property strings.Builder
		property.WriteString(`<C:supported-calendar-component-set>`)
		names := make([]string, 0, len(components))
		for name := range components {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			_, _ = fmt.Fprintf(&property, `<C:comp name="%s"/>`, name)
		}
		property.WriteString(`</C:supported-calendar-component-set>`)
		strictAvailabilityFakeMultistatus(w, path, property.String(), 200, "")
		return
	}
	if path == "/inbox/"+user {
		property := f.properties[user]
		value := `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
		code := 404
		if property.present {
			value = strictAvailabilityProperty(property.value)
			code = 200
		}
		strictAvailabilityFakeMultistatus(w, path+"/", value, code, "")
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictAvailabilityOverlayFake) serveProppatch(w http.ResponseWriter, path, user string, body []byte) {
	if path != "/inbox/"+user {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.patchCount++
	property := `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
	if f.fault == "property-removal-refused" && f.patchCount == 2 {
		strictAvailabilityFakeMultistatus(w, path+"/", property, 403, "")
		return
	}
	if f.fault == "property-protected" || f.fault == "restore-failure" && f.patchCount > 1 {
		precondition := ""
		if f.fault == "property-protected" {
			precondition = "cannot-modify-protected-property"
		}
		strictAvailabilityFakeMultistatus(w, path+"/", property, 403, precondition)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	state := f.properties[user]
	if strictXMLDescendant(root, davNamespace, "remove") != nil {
		state.value = ""
		state.present = false
	} else {
		node := strictXMLDescendant(root, caldavNamespace, "calendar-availability")
		if node == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		state.value = strictXMLText(node)
		state.present = true
	}
	f.properties[user] = state
	strictAvailabilityFakeMultistatus(w, path+"/", property, 200, "")
}

func (f *strictAvailabilityOverlayFake) serveReport(w http.ResponseWriter, path, user string, body []byte) {
	if f.calendars[path] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	start, end, ok := strictAvailabilityFakeQuery(body)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	options := f.referenceOptions()
	if f.fault == "entrypoint-diverge" {
		options.ignoreEvents = false
	}
	periods, err := strictAvailabilityOverlayReferencePeriods(f.objects, path+"/", start, end, options)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.fault == "ignore-report" {
		periods = nil
	}
	reply := strictAvailabilityFakeFreeBusy(start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), periods, "")
	text := string(reply)
	if f.fault == "privacy-leak-report" {
		text = strings.Replace(text, "END:VFREEBUSY", "SUMMARY:Private generated summary\r\nEND:VFREEBUSY", 1)
	}
	if f.fault == "privacy-copy-uid-report" {
		if uid := strictAvailabilityOverlayFakeSourceUID(f.objects); uid != "" {
			text = strings.Replace(text, "UID:availability-freebusy@caldavtest.local", "UID:"+uid, 1)
		}
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text))
}

func strictAvailabilityOverlayFakeSourceUID(objects map[string][]byte) string {
	for path, body := range objects {
		if !strings.HasSuffix(path, "/availability.ics") {
			continue
		}
		root, err := strictAvailabilityParseComponent(body)
		if err != nil || len(root.children) != 1 {
			continue
		}
		values := strictAvailabilityProperties(root.children[0], "UID")
		if len(values) == 1 {
			return strings.TrimSpace(values[0].value)
		}
	}
	return ""
}

func strictAvailabilityOverlayFakeValue(body []byte, name string) string {
	properties := strictSchedulingMatrixProperties(body, "VFREEBUSY", name)
	if len(properties) != 1 {
		return ""
	}
	return strings.TrimSpace(properties[0].Value)
}

func (f *strictAvailabilityOverlayFake) servePost(w http.ResponseWriter, path, user string, body []byte) {
	if path != "/outbox/"+user || user != "alice" {
		f.unexpected = append(f.unexpected, "unexpected POST "+path+" "+user)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "itip-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	uid := strictAvailabilityOverlayFakeValue(body, "UID")
	organizer := strictAvailabilityOverlayFakeValue(body, "ORGANIZER")
	recipient := strictAvailabilityOverlayFakeValue(body, "ATTENDEE")
	startValue := strictAvailabilityOverlayFakeValue(body, "DTSTART")
	endValue := strictAvailabilityOverlayFakeValue(body, "DTEND")
	start, startErr := strictAvailabilityParseTime(startValue)
	end, endErr := strictAvailabilityParseTime(endValue)
	if uid == "" || organizer == "" || recipient == "" || startErr != nil || endErr != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	recipientUser := "alice"
	if strings.Contains(recipient, "bob@") {
		recipientUser = "bob"
	}
	property := f.properties[recipientUser]
	options := f.referenceOptions()
	options.includeInbox = property.present
	options.inboxAvailability = []byte(property.value)
	periods, err := strictAvailabilityOverlayReferencePeriods(f.objects, "/calendars/"+recipientUser+"/", start, end, options)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.fault == "ignore-itip" {
		periods = nil
	}
	if f.fault == "post-mutation" && endValue == "20260202T153000Z" && !f.mutationApplied {
		for objectPath, objectBody := range f.objects {
			if strings.HasSuffix(objectPath, "/event-busy.ics") {
				f.objects[objectPath] = []byte(strings.Replace(string(objectBody), "DTEND:20260202T140000Z", "DTEND:20260202T130000Z", 1))
				f.mutationApplied = true
			}
		}
	}
	reply := strictAvailabilityFakeFreeBusy(startValue, endValue, periods, "REPLY")
	text := string(reply)
	replyUID := uid
	if f.fault == "privacy-copy-uid-itip" {
		if sourceUID := strictAvailabilityOverlayFakeSourceUID(f.objects); sourceUID != "" {
			replyUID = sourceUID
		}
	}
	text = strings.Replace(text, "UID:availability-freebusy@caldavtest.local", "UID:"+replyUID, 1)
	text = strings.Replace(text, "END:VFREEBUSY", "ORGANIZER:"+organizer+"\r\nATTENDEE:"+recipient+"\r\nEND:VFREEBUSY", 1)
	if f.fault == "privacy-leak-itip" {
		text = strings.Replace(text, "END:VFREEBUSY", "DESCRIPTION:Private generated description\r\nEND:VFREEBUSY", 1)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>2.0;Success</C:request-status><C:calendar-data>%s</C:calendar-data></C:response></C:schedule-response>`, xmlEsc(recipient), xmlEsc(text))
}
