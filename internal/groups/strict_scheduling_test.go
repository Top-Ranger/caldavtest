package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictSchedulingFakeProperty struct {
	Hrefs []string `xml:"href"`
}

type strictSchedulingFakeInstruction struct {
	Prop struct {
		Default *strictSchedulingFakeProperty `xml:"schedule-default-calendar-URL"`
	} `xml:"prop"`
}

type strictSchedulingFakePatch struct {
	Set    *strictSchedulingFakeInstruction `xml:"set"`
	Remove *strictSchedulingFakeInstruction `xml:"remove"`
}

type strictSchedulingFake struct {
	mu                       sync.Mutex
	mutable                  bool
	state                    strictDefaultCalendarState
	calendars                map[string]bool
	plainCollections         map[string]bool
	objects                  map[string][]byte
	patches                  int
	defaultDeleteRefusals    int
	acceptInvalid            bool
	secondUser               bool
	deliveries               int
	emptyOnRemove            bool
	suppressDelivery         bool
	inboxDelivery            bool
	rejected                 int
	acceptSchedulingInvalid  bool
	disablePrivacy           bool
	suppressEXDATE           bool
	maxAttendees             int
	includeLimitAllprop      bool
	acceptLimitInvalid       bool
	forceSendModel           bool
	preserveForceCalendar    bool
	deliverInitialReply      bool
	preserveSchedulingParams bool
	omitUnknownStatus        bool
	deliverUnchanged         bool
	suppressForceDelivery    bool
	scheduleReplyModel       bool
	suppressScheduleReply    bool
	ignoreScheduleReplyF     bool
	copySendsScheduleReply   bool
	keepPartstatOnReply      bool
	ignoreAgentOnRemoval     bool
	movePreservesSource      bool
	deletePreservesSource    bool
	allowedChangesModel      bool
	rejectAllowedChange      string
	dropAllowedChange        string
	policyModel              bool
	rejectDuplicate          bool
	rejectOrganizerChange    bool
	rejectAttendeeChange     bool
	policyFault              string
	scheduleAgentModel       bool
	agentFault               string
	agentMessages            int
	matrixModel              bool
	matrixComponentsPresent  bool
	matrixComponents         map[string]map[string]bool
	matrixAdvertised         map[string]bool
	matrixAddAsAdd           bool
	matrixNormalize          bool
	matrixCalendarFault      string
	matrixFreeBusyFault      string
	matrixExtraFreeBusy      bool
	matrixTransparent        bool
	matrixPosts              int
	implicitFailureModel     bool
	implicitFault            string
	implicitMediaPresent     bool
	implicitMedia            []strictImplicitFailureReferenceMedia
	revisionModel            bool
	revisionFault            string
	revisionNormalize        bool
	revisionOrganizerPuts    int
	revisionAttendeePuts     int
	revisionOrganizerDeletes int
	revisionMessages         int
	freeBusyInvalidModel     bool
	freeBusyInvalidFault     string
	freeBusyInvalidNormalize bool
	freeBusyInvalidPosts     int

	freeBusyRecipientModel     bool
	freeBusyRecipientFault     string
	freeBusyRecipientNormalize bool
	freeBusyRecipientPosts     int

	freeBusyConsistencyModel     bool
	freeBusyConsistencyFault     string
	freeBusyConsistencyNormalize bool
	freeBusyConsistencyPosts     int
	freeBusyConsistencyAlternate bool
	entryPointModel              bool
	entryPointFault              string
	entryPointCrossOrigin        string
	entryPointRequests           map[string]int
	entryPointWire               []strictEntryPointWireRequest
	entryPointRejected           int
	itipMatrix                   *strictITIPFake
	valueMatrix                  *strictValueFake
	privateComments              *strictPrivateCommentsFake
}

const strictFreeBusyConsistencyAlternateAddress = "https://example.test/principals/alice/"

func newStrictSchedulingFake() *strictSchedulingFake {
	return &strictSchedulingFake{
		mutable:                 true,
		state:                   strictDefaultCalendarState{Present: true, Href: "https://example.test/calendars/original/"},
		calendars:               map[string]bool{"/calendars/original": true},
		plainCollections:        map[string]bool{},
		objects:                 map[string][]byte{},
		matrixComponentsPresent: true,
		matrixComponents: map[string]map[string]bool{
			"/calendars/original": {"VEVENT": true, "VTODO": true, "VFREEBUSY": true},
		},
	}
}

func (f *strictSchedulingFake) writeDefaultProperty(w http.ResponseWriter, code int, precondition strictDefaultCalendarPrecondition) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := fmt.Sprintf("HTTP/1.1 %d Status", code)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> /inbox/ </D:href><D:propstat><D:prop><C:schedule-default-calendar-URL/></D:prop><D:status>%s</D:status>`, status)
	if precondition.local != "" {
		if precondition.space == caldavNamespace {
			_, _ = fmt.Fprintf(w, `<D:error><C:%s/></D:error>`, precondition.local)
		} else {
			_, _ = fmt.Fprintf(w, `<D:error><D:%s/></D:error>`, precondition.local)
		}
	}
	_, _ = fmt.Fprint(w, `</D:propstat></D:response></D:multistatus>`)
}

func strictSchedulingImmediate(parent, candidate string) bool {
	prefix := strings.TrimSuffix(parent, "/") + "/"
	remainder := strings.TrimPrefix(candidate, prefix)
	return candidate != parent && strings.HasPrefix(candidate, prefix) && remainder != "" && !strings.Contains(remainder, "/")
}

func strictSchedulingWriteResource(w http.ResponseWriter, path string, collection, calendar bool) {
	_, _ = fmt.Fprintf(w, `<D:response><D:href> %s </D:href><D:propstat><D:prop><D:resourcetype>`, path)
	if collection {
		_, _ = fmt.Fprint(w, `<D:collection/>`)
	}
	if calendar {
		_, _ = fmt.Fprint(w, `<C:calendar/>`)
	}
	_, _ = fmt.Fprint(w, `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func strictSchedulingPayloadPrecondition(body []byte) strictDefaultCalendarPrecondition {
	organizers := strictICalProperties(body, "ORGANIZER")
	if len(organizers) > 0 {
		for _, organizer := range organizers[1:] {
			if organizer.Value != organizers[0].Value {
				return strictDefaultCalendarPrecondition{space: caldavNamespace, local: "same-organizer-in-all-components"}
			}
		}
		agent := strictICalScheduleAgent(organizers[0])
		for _, organizer := range organizers[1:] {
			if strictICalScheduleAgent(organizer) != agent {
				return strictDefaultCalendarPrecondition{space: caldavNamespace, local: "valid-calendar-data"}
			}
		}
	}
	attendeeAgents := map[string]string{}
	for _, attendee := range strictICalProperties(body, "ATTENDEE") {
		agent := strictICalScheduleAgent(attendee)
		if previous, exists := attendeeAgents[attendee.Value]; exists && previous != agent {
			return strictDefaultCalendarPrecondition{space: caldavNamespace, local: "valid-calendar-data"}
		}
		attendeeAgents[attendee.Value] = agent
	}
	return strictDefaultCalendarPrecondition{}
}

func strictSchedulingAttendeeLimitPrecondition(body []byte, limit int) strictDefaultCalendarPrecondition {
	if limit <= 0 {
		return strictDefaultCalendarPrecondition{}
	}
	counts := map[int]int{}
	for _, attendee := range strictICalProperties(body, "ATTENDEE") {
		counts[attendee.Instance]++
	}
	for _, count := range counts {
		if count > limit {
			return strictDefaultCalendarPrecondition{space: caldavNamespace, local: "max-attendees-per-instance"}
		}
	}
	return strictDefaultCalendarPrecondition{}
}

func strictSchedulingWritePutError(w http.ResponseWriter, precondition strictDefaultCalendarPrecondition) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(403)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition.local)
}

func (f *strictSchedulingFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	if f.valueMatrix != nil && f.valueMatrix.serveHTTP(f, w, r, path) {
		return
	}
	if f.itipMatrix != nil && f.itipMatrix.serveHTTP(f, w, r, path) {
		return
	}
	if f.entryPointModel {
		if f.entryPointRequests == nil {
			f.entryPointRequests = map[string]int{}
		}
		f.entryPointRequests[r.Method]++
		if f.strictEntryPointFakeServeHTTP(w, r, path) {
			return
		}
	}
	if f.privateComments != nil {
		f.privateComments.serveHTTP(f, w, r, path)
		return
	}
	switch r.Method {
	case "MKCALENDAR":
		payload, _ := io.ReadAll(r.Body)
		f.calendars[path] = true
		components := strictSchedulingMatrixFakeReadComponents(payload)
		if f.matrixAdvertised != nil {
			components = map[string]bool{}
			for name := range f.matrixAdvertised {
				components[name] = true
			}
		}
		if f.matrixComponents == nil {
			f.matrixComponents = map[string]map[string]bool{}
		}
		f.matrixComponents[path] = components
		w.WriteHeader(201)
	case "MKCOL":
		f.plainCollections[path] = true
		w.WriteHeader(201)
	case "PUT":
		payload, _ := io.ReadAll(r.Body)
		if f.revisionModel {
			f.strictRevisionFakePut(w, r, path, payload)
			return
		}
		if f.strictImplicitFailureFakePut(w, r, path, payload) {
			return
		}
		if precondition := strictSchedulingPayloadPrecondition(payload); precondition.local != "" && !f.acceptSchedulingInvalid {
			f.rejected++
			strictSchedulingWritePutError(w, precondition)
			return
		}
		if precondition := strictSchedulingAttendeeLimitPrecondition(payload, f.maxAttendees); precondition.local != "" && !f.acceptLimitInvalid {
			f.rejected++
			strictSchedulingWritePutError(w, precondition)
			return
		}
		storedPayload, forceRequest := strictForceSendRewrite(payload, false)
		forceReply := strictForceSendReplyRequested(payload)
		if f.preserveSchedulingParams {
			storedPayload = payload
		}
		if f.omitUnknownStatus {
			storedPayload, _ = strictForceSendRewrite(storedPayload, true)
		}
		previous, exists := f.objects[path]
		if exists && r.Header.Get("If-None-Match") == "*" {
			w.WriteHeader(412)
			return
		}
		username, _, _ := r.BasicAuth()
		if f.policyModel {
			if f.rejectDuplicate && f.strictPolicyDuplicate(username, path, storedPayload) {
				f.strictPolicyWriteRejection(w, "duplicate", "unique-scheduling-object-resource", path, storedPayload)
				return
			}
			if exists && f.rejectOrganizerChange && username == "bob" && strictPolicyOrganizerRestriction(previous, storedPayload) {
				f.strictPolicyWriteRejection(w, "organizer", "allowed-organizer-scheduling-object-change", path, storedPayload)
				return
			}
			if exists && f.rejectAttendeeChange && username == "alice" && strictPolicyAttendeeRestriction(previous, storedPayload) {
				f.strictPolicyWriteRejection(w, "attendee", "allowed-attendee-scheduling-object-change", path, storedPayload)
				return
			}
		}
		if f.allowedChangesModel && exists && username == "alice" {
			probeName := strictAllowedChangeProbeName(path)
			if probeName == f.rejectAllowedChange {
				f.rejected++
				strictSchedulingWritePutError(w, strictDefaultCalendarPrecondition{space: caldavNamespace, local: "allowed-attendee-scheduling-object-change"})
				return
			}
			if probeName == f.dropAllowedChange {
				w.WriteHeader(204)
				return
			}
		}
		changed := !exists || !strictForceSendSemanticEqual(previous, storedPayload)
		f.objects[path] = storedPayload
		organizerMatch := false
		organizerServer := false
		for _, organizer := range strictICalProperties(storedPayload, "ORGANIZER") {
			if organizer.Value == "mailto:bob@example.test" {
				organizerMatch = true
				organizerServer = organizerServer || strictICalScheduleAgent(organizer) == "SERVER"
			}
		}
		attendeeMatch := false
		for _, attendee := range strictICalProperties(storedPayload, "ATTENDEE") {
			attendeeMatch = attendeeMatch || attendee.Value == "mailto:alice@example.test" && strictICalScheduleAgent(attendee) == "SERVER"
		}
		forward := username == "bob" && organizerMatch && attendeeMatch
		reverse := f.forceSendModel && username == "alice" && organizerMatch && organizerServer && attendeeMatch
		shouldDeliver := forward || reverse
		if f.forceSendModel {
			if reverse {
				replyChange := exists && strictForceSendReplySignature(previous) != strictForceSendReplySignature(storedPayload)
				initialReply := !exists && f.deliverInitialReply
				shouldDeliver = shouldDeliver && (replyChange || initialReply || forceReply || f.deliverUnchanged)
			} else {
				shouldDeliver = shouldDeliver && (changed || forceRequest || f.deliverUnchanged)
			}
			if f.suppressForceDelivery && (forceRequest || forceReply) {
				shouldDeliver = false
			}
		}
		if f.scheduleAgentModel && username == "bob" {
			if method := f.strictAgentPutMethod(previous, exists, storedPayload); method != "" {
				f.strictAgentDeliver(method, storedPayload)
			}
		} else if f.scheduleAgentModel && username == "alice" {
			if method, partstat := f.strictAgentAttendeePutMethod(previous, exists, storedPayload); method != "" {
				f.strictAgentDeliverUser("alice", method, storedPayload, partstat)
			}
		} else if shouldDeliver {
			f.deliveries++
			target := "/calendars/original"
			if reverse {
				target = "/calendars/bob/replies"
				f.calendars[target] = true
			} else if f.state.Present && f.state.Href != "" {
				target = strictDefaultCalendarHref(f.state.Href)
			}
			if !f.suppressDelivery {
				deliveryBody := storedPayload
				if f.preserveSchedulingParams {
					deliveryBody = payload
				} else {
					deliveryBody, _ = strictForceSendRewrite(deliveryBody, true)
				}
				if !f.disablePrivacy {
					deliveryBody = strictSchedulingDeliveryBody(deliveryBody, "mailto:alice@example.test", !f.suppressEXDATE)
				}
				deliveryPath := strictSchedulingDeliveryPath(target, storedPayload)
				deliveryExisted := f.objects[deliveryPath] != nil
				if f.forceSendModel && deliveryExisted && !f.preserveForceCalendar {
					deliveryBody = strictForceSendNextDTSTAMP(deliveryBody)
				}
				f.objects[deliveryPath] = deliveryBody
				if f.inboxDelivery {
					inboxTarget := "/inbox"
					if reverse {
						inboxTarget = "/inbox-bob"
					}
					inboxPath := strictSchedulingDeliveryPath(inboxTarget, storedPayload)
					inboxBody := deliveryBody
					if f.forceSendModel && f.objects[inboxPath] != nil && (!deliveryExisted || f.preserveForceCalendar) {
						inboxBody = strictForceSendNextDTSTAMP(inboxBody)
					}
					f.objects[inboxPath] = inboxBody
				}
			}
		}
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "COPY", "MOVE":
		payload := f.objects[path]
		if payload == nil {
			w.WriteHeader(404)
			return
		}
		destination, ok := strictScheduleReplyDestination(r.Header.Get("Destination"))
		if !ok {
			w.WriteHeader(400)
			return
		}
		_, destinationExists := f.objects[destination]
		if destinationExists && r.Header.Get("Overwrite") == "F" {
			w.WriteHeader(412)
			return
		}
		username, _, _ := r.BasicAuth()
		if f.policyModel && f.rejectDuplicate && f.strictPolicyDuplicate(username, destination, payload) {
			f.strictPolicyWriteRejection(w, "duplicate", "unique-scheduling-object-resource", destination, payload)
			return
		}
		f.objects[destination] = payload
		sourceCalendar := f.calendars[strictScheduleReplyParent(path)]
		destinationPlain := f.plainCollections[strictScheduleReplyParent(destination)]
		if f.scheduleReplyModel && sourceCalendar && destinationPlain {
			if r.Method == "MOVE" {
				f.strictScheduleReplyRemoval(username, r.Header.Get("Schedule-Reply"), payload)
				if !f.movePreservesSource {
					delete(f.objects, path)
				}
			} else if f.copySendsScheduleReply {
				f.strictScheduleReplyRemoval(username, r.Header.Get("Schedule-Reply"), payload)
			}
		} else if r.Method == "MOVE" {
			delete(f.objects, path)
		}
		if destinationExists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		username, _, _ := r.BasicAuth()
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if f.strictImplicitFailureFakeProperty(w, path, payload) {
			return
		}
		if f.strictSchedulingMatrixFakeComponentProperty(w, path, payload) {
			return
		}
		if username == "bob" && (path == "" || path == "/principals/bob") {
			property := `<D:current-user-principal><D:href>/principals/bob/</D:href></D:current-user-principal>`
			if strings.Contains(string(payload), "calendar-user-address-set") {
				property = `<C:calendar-user-address-set><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>`
			} else if strings.Contains(string(payload), "calendar-home-set") {
				property = `<C:calendar-home-set><D:href>/calendars/bob/</D:href></C:calendar-home-set>`
			} else if strings.Contains(string(payload), "schedule-inbox-URL") {
				property = `<C:schedule-inbox-URL><D:href>/inbox-bob/</D:href></C:schedule-inbox-URL>`
				if f.agentFault == "no-inbox" {
					property = `<C:schedule-inbox-URL/>`
				}
			}
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/principals/bob/</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, property)
			return
		}
		if (f.scheduleAgentModel || f.inboxDelivery) && (path == "/inbox" || path == "/inbox-bob") && r.Header.Get("Depth") == "1" {
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
			strictSchedulingWriteResource(w, path, true, false)
			for candidate := range f.objects {
				if strictSchedulingImmediate(path, candidate) {
					strictSchedulingWriteResource(w, candidate, false, false)
				}
			}
			_, _ = fmt.Fprint(w, `</D:multistatus>`)
			return
		}
		if path == "/inbox" && !f.inboxDelivery {
			code := 404
			if f.state.Present {
				code = 200
			}
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> /inbox/ </D:href><D:propstat><D:prop><C:schedule-default-calendar-URL>`)
			if f.state.Present && f.state.Href != "" {
				_, _ = fmt.Fprintf(w, `<D:href> %s </D:href>`, f.state.Href)
			}
			_, _ = fmt.Fprintf(w, `</C:schedule-default-calendar-URL></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
			return
		}
		explicitLimit := strings.Contains(string(payload), "max-attendees-per-instance")
		allpropLimit := f.includeLimitAllprop && strings.Contains(string(payload), "allprop")
		if f.calendars[path] && (explicitLimit || allpropLimit) {
			code := 404
			if f.maxAttendees != 0 {
				code = 200
			}
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href><D:propstat><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><C:max-attendees-per-instance>`, path)
			if code == 200 {
				_, _ = fmt.Fprintf(w, `%d`, f.maxAttendees)
			}
			_, _ = fmt.Fprintf(w, `</C:max-attendees-per-instance></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
			return
		}
		home := path == "/calendars" || path == "/calendars/bob"
		if !home && !f.calendars[path] && !f.plainCollections[path] && f.objects[path] == nil {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		if home {
			strictSchedulingWriteResource(w, path, true, false)
			for candidate := range f.calendars {
				if strictSchedulingImmediate(path, candidate) {
					strictSchedulingWriteResource(w, candidate, true, true)
				}
			}
		} else if f.calendars[path] || f.plainCollections[path] {
			strictSchedulingWriteResource(w, path, true, f.calendars[path])
			if r.Header.Get("Depth") == "1" {
				for candidate := range f.objects {
					if strictSchedulingImmediate(path, candidate) {
						strictSchedulingWriteResource(w, candidate, false, false)
					}
				}
				for candidate := range f.calendars {
					if strictSchedulingImmediate(path, candidate) {
						strictSchedulingWriteResource(w, candidate, true, true)
					}
				}
			}
		} else {
			strictSchedulingWriteResource(w, path, false, false)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "PROPPATCH":
		f.patches++
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "max-attendees-per-instance") {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href><D:propstat><D:prop><C:max-attendees-per-instance/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:cannot-modify-protected-property/></D:error></D:propstat></D:response></D:multistatus>`, path)
			return
		}
		var patch strictSchedulingFakePatch
		if err := xml.Unmarshal(payload, &patch); err != nil {
			w.WriteHeader(400)
			return
		}
		if !f.mutable {
			f.writeDefaultProperty(w, 403, strictDefaultCalendarProtected)
			return
		}
		if patch.Remove != nil {
			f.state = strictDefaultCalendarState{}
			if f.emptyOnRemove {
				f.state.Present = true
			}
			f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
			return
		}
		if patch.Set == nil || patch.Set.Prop.Default == nil {
			w.WriteHeader(400)
			return
		}
		hrefs := patch.Set.Prop.Default.Hrefs
		if len(hrefs) == 0 {
			f.state = strictDefaultCalendarState{Present: true}
			f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
			return
		}
		href := strings.TrimSpace(hrefs[0])
		if len(hrefs) != 1 || !f.calendars[strictDefaultCalendarHref(href)] && !f.acceptInvalid {
			f.writeDefaultProperty(w, 403, strictDefaultCalendarValidURL)
			return
		}
		f.state = strictDefaultCalendarState{Present: true, Href: href}
		f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
	case "GET":
		if f.objects[path] == nil {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(f.objects[path])
	case "DELETE":
		if f.revisionModel {
			f.strictRevisionFakeDelete(w, r, path)
			return
		}
		if f.calendars[path] && f.state.Present && strictDefaultCalendarHref(f.state.Href) == strictDefaultCalendarHref(path) {
			f.defaultDeleteRefusals++
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(403)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:default-calendar-needed/></D:error>`)
			return
		}
		sourceCalendar := f.calendars[strictScheduleReplyParent(path)]
		username, _, _ := r.BasicAuth()
		payload := f.objects[path]
		if f.scheduleAgentModel && payload != nil && (!f.matrixModel || !strings.EqualFold(strings.TrimSpace(r.Header.Get("Schedule-Reply")), "F")) && (strings.Contains(path, "caldavtest-run-") || f.matrixModel && strings.HasPrefix(path, "/calendars/") && !strings.HasPrefix(path, "/calendars/bob/")) {
			if username == "bob" {
				if method := f.strictAgentDeleteMethod(payload); method != "" {
					f.strictAgentDeliver(method, payload)
				}
			} else if username == "alice" {
				if method := f.strictAgentAttendeeDeleteMethod(payload, r.Header.Get("Schedule-Reply")); method != "" {
					f.strictAgentDeliverUser("alice", method, payload, "DECLINED")
				}
			}
		}
		if payload != nil && sourceCalendar {
			f.strictScheduleReplyRemoval(username, r.Header.Get("Schedule-Reply"), payload)
		}
		delete(f.calendars, path)
		delete(f.plainCollections, path)
		if !f.deletePreservesSource || !sourceCalendar || username != "alice" {
			delete(f.objects, path)
		}
		prefix := path + "/"
		for candidate := range f.calendars {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.calendars, candidate)
			}
		}
		for candidate := range f.plainCollections {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.plainCollections, candidate)
			}
		}
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		w.WriteHeader(204)
	case "POST":
		payload, _ := io.ReadAll(r.Body)
		if f.freeBusyConsistencyModel {
			f.strictFreeBusyConsistencyFakePost(w, path, payload)
			return
		}
		if f.freeBusyRecipientModel {
			f.strictFreeBusyRecipientFakePost(w, path, payload)
			return
		}
		if f.freeBusyInvalidModel {
			f.strictFreeBusyInvalidFakePost(w, path, payload)
			return
		}
		if !f.strictSchedulingMatrixFakePost(w, path, payload) {
			w.WriteHeader(405)
		}
	default:
		w.WriteHeader(405)
	}
}

func runStrictSchedulingFakeCase(t *testing.T, id string, setups ...func(*strictSchedulingFake)) (*strictSchedulingFake, []harness.Result) {
	t.Helper()
	fake := newStrictSchedulingFake()
	for _, setup := range setups {
		setup(fake)
	}
	if fake.implicitFailureModel {
		fake.matrixModel = true
	}
	if fake.revisionModel {
		fake.matrixModel = true
	}
	if fake.freeBusyInvalidModel {
		fake.matrixModel = true
	}
	if fake.freeBusyRecipientModel {
		fake.matrixModel = true
	}
	if fake.freeBusyConsistencyModel {
		fake.matrixModel = true
	}
	if fake.entryPointModel {
		fake.matrixModel = true
		fake.state.Href = "/calendars/original/"
	}
	if fake.itipMatrix != nil {
		fake.matrixModel = true
		fake.secondUser = true
		fake.state.Href = "/calendars/original/"
	}
	if fake.valueMatrix != nil {
		fake.matrixModel = true
		fake.secondUser = true
		fake.state.Href = "/calendars/original/"
		if strictValueFakeNeedsSecondCalendar(fake.valueMatrix) {
			fake.calendars["/calendars/bob/base"] = true
		}
		for _, path := range []string{"/calendars/original/baseline.ics", "/inbox/baseline.ics", "/outbox/baseline.ics"} {
			fake.objects[path] = strictValueBaselineBody()
		}
	}
	if fake.matrixModel {
		fake.scheduleAgentModel = true
		fake.secondUser = true
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	calendarUserAddresses := []string{"mailto:alice@example.test"}
	if fake.freeBusyConsistencyAlternate {
		calendarUserAddresses = append(calendarUserAddresses, strictFreeBusyConsistencyAlternateAddress)
	}
	if fake.valueMatrix != nil {
		calendarUserAddresses = append(calendarUserAddresses, "mailto:alice-alias@example.test")
	}
	features := &discovery.Features{
		DAVTokens:             map[string]bool{"calendar-access": true},
		HasCalendar:           true,
		CalendarHome:          "/calendars/",
		CalendarHomeSet:       []string{"/calendars/"},
		PlainHome:             "/plain/",
		ScheduleInboxURL:      "/inbox/",
		ScheduleOutboxURL:     "/outbox/",
		CalendarUserAddresses: calendarUserAddresses,
	}
	if fake.entryPointModel && fake.entryPointFault == "registration-gate" || fake.itipMatrix != nil && fake.itipMatrix.fault == "registration-gate" || fake.valueMatrix != nil && fake.valueMatrix.fault == "registration-gate" {
		features.DAVTokens = map[string]bool{}
		features.HasCalendar = false
		features.CalendarHome = ""
		features.CalendarHomeSet = nil
		features.ScheduleInboxURL = ""
		features.ScheduleOutboxURL = ""
		features.CalendarUserAddresses = nil
		features.HasSecondUser = false
	}
	results := &harness.Results{}
	options := harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/inbox/", "/outbox/", "/plain/"},
	}
	if fake.secondUser {
		cl2, err := client.New(config.ClientConfig{Server: srv.URL, User: "bob", Password: "secret2"})
		if err != nil {
			t.Fatal(err)
		}
		options.Client2 = cl2
		features.HasSecondUser = true
	}
	runner := harness.New(options)
	registerStrictScheduling(runner)
	registerStrictSchedulingMatrix(runner)
	registerStrictSchedulingEntryPoints(runner)
	registerStrictRevision(runner)
	registerStrictImplicitFailures(runner)
	registerStrictFreeBusyInvalid(runner)
	registerStrictITIPMatrix(runner)
	if fake.valueMatrix != nil {
		registerStrictValueFake(runner, fake.valueMatrix)
	}
	registerStrictFreeBusyRecipients(runner)
	registerStrictFreeBusyConsistency(runner)
	registerStrictForceSend(runner)
	registerStrictScheduleReply(runner)
	registerStrictAllowedChanges(runner)
	registerStrictPolicy(runner)
	registerStrictAgent(runner)
	registerStrictAgentAttendee(runner)
	registerStrictRecurrence(runner)
	registerStrictLimits(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictDefaultCalendarPatchHarnessPrecedence(t *testing.T) {
	run := func(response *client.Response, allowed ...strictDefaultCalendarPrecondition) (harness.Result, strictDefaultCalendarPatchOutcome) {
		results := &harness.Results{}
		runner := harness.New(harness.Options{Features: &discovery.Features{}, Results: results})
		var outcome strictDefaultCalendarPatchOutcome
		runner.Register(harness.Group{Name: "patch", Cases: []harness.Case{{ID: "patch", Group: "patch", Run: func(_ context.Context, t *harness.T) error {
			outcome = strictDefaultCalendarPatch(t, "test patch", "/inbox/", response, allowed...)
			if !outcome.Success {
				return fixtures.ErrUnsupported
			}
			return nil
		}}}})
		runner.Run(context.Background())
		items := results.Snapshot()
		if len(items) != 1 {
			t.Fatalf("results = %+v", items)
		}
		return items[0], outcome
	}
	multistatus := func(status string, extra string) *client.Response {
		return &client.Response{Status: 207, Body: []byte(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/inbox/</D:href><D:propstat><D:prop><C:schedule-default-calendar-URL/></D:prop><D:status>` + status + `</D:status>` + extra + `</D:propstat>` + extra + `</D:response></D:multistatus>`)}
	}
	result, outcome := run(multistatus("HTTP/1.1 204 No Content", ""))
	if result.Status != harness.StatusPass || !outcome.Success {
		t.Errorf("204 restoration: result = %+v, outcome = %+v", result, outcome)
	}
	result, outcome = run(&client.Response{Status: 403})
	if result.Status != harness.StatusSkip || outcome.Success {
		t.Errorf("optional setup refusal: result = %+v, outcome = %+v", result, outcome)
	}
	result, _ = run(&client.Response{Status: 403, Body: []byte(`<D:error xmlns:D="DAV:"/>`)}, strictDefaultCalendarProtected)
	if result.Status != harness.StatusFail || !strings.Contains(result.Detail, "rejection lacks an allowed") {
		t.Errorf("negative precondition assertion was hidden: %+v", result)
	}
	failingPropstat := `<D:propstat><D:prop><C:other/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat>`
	response := &client.Response{Status: 207, Body: []byte(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/inbox/</D:href><D:propstat><D:prop><C:schedule-default-calendar-URL/></D:prop><D:status>HTTP/1.1 204 No Content</D:status></D:propstat>` + failingPropstat + `</D:response></D:multistatus>`)}
	result, outcome = run(response)
	if result.Status != harness.StatusFail || !outcome.Success || !strings.Contains(result.Detail, "failing propstat 403") {
		t.Errorf("independent propstat failure was hidden: result = %+v, outcome = %+v", result, outcome)
	}
}

func TestStrictDefaultCalendarInvalidAndDeleteEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		setup        func(*strictSchedulingFake)
		wantPatches  int
		wantRefusals int
		wantState    strictDefaultCalendarState
		wantNote     string
	}{
		{
			name:         "mutable",
			wantPatches:  5,
			wantRefusals: 1,
			wantState:    strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "protected with default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
			},
			wantPatches:  4,
			wantRefusals: 1,
			wantState:    strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "protected without default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
				fake.state = strictDefaultCalendarState{}
			},
			wantPatches: 4,
			wantState:   strictDefaultCalendarState{},
			wantNote:    "DELETE variant skipped",
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictSchedulingFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictSchedulingFakeCase(t, "19d.17-default-calendar-invalid-and-delete", setups...)
			if len(items) != 1 || items[0].Status != harness.StatusPass || probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Fatalf("default calendar result = %+v", items)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.patches != probe.wantPatches || fake.defaultDeleteRefusals != probe.wantRefusals || !strictDefaultCalendarSameState(fake.state, probe.wantState) {
				t.Fatalf("patches=%d refusals=%d state=%+v; want %d, %d, %+v", fake.patches, fake.defaultDeleteRefusals, fake.state, probe.wantPatches, probe.wantRefusals, probe.wantState)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("object fixture leaked: %s", path)
				}
			}
		})
	}
}

func TestStrictDefaultCalendarMutableRemovalEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictSchedulingFake)
		want        harness.Status
		wantPatches int
		wantState   strictDefaultCalendarState
	}{
		{
			name:        "mutable with default",
			want:        harness.StatusPass,
			wantPatches: 2,
			wantState:   strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "mutable empty property",
			setup: func(fake *strictSchedulingFake) {
				fake.emptyOnRemove = true
			},
			want:        harness.StatusPass,
			wantPatches: 2,
			wantState:   strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "protected with default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
			},
			want:        harness.StatusSkip,
			wantPatches: 1,
			wantState:   strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "mutable without default",
			setup: func(fake *strictSchedulingFake) {
				fake.state = strictDefaultCalendarState{}
			},
			want:        harness.StatusPass,
			wantPatches: 3,
			wantState:   strictDefaultCalendarState{},
		},
		{
			name: "protected without default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
				fake.state = strictDefaultCalendarState{}
			},
			want:        harness.StatusSkip,
			wantPatches: 1,
			wantState:   strictDefaultCalendarState{},
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictSchedulingFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictSchedulingFakeCase(t, "19d.17a-default-calendar-mutable-removal", setups...)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("mutable removal result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.patches != probe.wantPatches || !strictDefaultCalendarSameState(fake.state, probe.wantState) {
				t.Fatalf("patches=%d state=%+v; want %d and %+v", fake.patches, fake.state, probe.wantPatches, probe.wantState)
			}
		})
	}
}

func TestStrictSchedulingPayloadPrecondition(t *testing.T) {
	organizer := func(value, agent string) string { return strictSchedulingAgentProperty("ORGANIZER", value, agent) }
	attendee := func(value, agent string) string { return strictSchedulingAgentProperty("ATTENDEE", value, agent) }
	bobServer := organizer("mailto:bob@example.test", "SERVER")
	aliceServer := attendee("mailto:alice@example.test", "SERVER")
	aliceDefault := attendee("mailto:alice@example.test", "")
	for _, probe := range []struct {
		name string
		body []byte
		want string
	}{
		{name: "default and explicit SERVER agree", body: strictSchedulingRecurrenceBody("uid", bobServer, bobServer, aliceDefault, aliceServer)},
		{name: "different attendees may use different agents", body: strictSchedulingRecurrenceBody("uid", bobServer, bobServer, aliceServer, attendee("mailto:other@example.test", "CLIENT"))},
		{name: "unknown agents agree", body: strictSchedulingRecurrenceBody("uid", bobServer, bobServer, attendee("mailto:alice@example.test", "X-UNKNOWN"), attendee("mailto:alice@example.test", "X-UNKNOWN"))},
		{name: "matching attendee agents differ", body: strictSchedulingRecurrenceBody("uid", bobServer, bobServer, aliceServer, attendee("mailto:alice@example.test", "CLIENT")), want: "valid-calendar-data"},
		{name: "organizer values differ", body: strictSchedulingRecurrenceBody("uid", bobServer, organizer("mailto:other@example.test", "CLIENT"), aliceServer, aliceServer), want: "same-organizer-in-all-components"},
		{name: "folded default and explicit SERVER agree", body: bytes.Replace(strictSchedulingRecurrenceBody("uid", bobServer, bobServer, aliceDefault, aliceServer), []byte("ATTENDEE:mailto:alice@example.test"), []byte("ATTENDEE:\r\n mailto:alice@example.test"), 1)},
	} {
		t.Run(probe.name, func(t *testing.T) {
			precondition := strictSchedulingPayloadPrecondition(probe.body)
			if precondition.local != probe.want {
				t.Fatalf("precondition = %q, want %q", precondition.local, probe.want)
			}
		})
	}
}

func TestStrictInconsistentScheduleAgentEndToEnd(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.14a-inconsistent-schedule-agent", func(fake *strictSchedulingFake) {
		fake.secondUser = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("inconsistent SCHEDULE-AGENT result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.rejected != 4 || fake.deliveries != 1 {
		t.Fatalf("rejected=%d deliveries=%d; want four rejections and only the valid baseline delivery", fake.rejected, fake.deliveries)
	}
	if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
		t.Fatalf("scheduling fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictInconsistentScheduleAgentAccepted(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.14a-inconsistent-schedule-agent", func(fake *strictSchedulingFake) {
		fake.secondUser = true
		fake.acceptSchedulingInvalid = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusFail {
		t.Fatalf("accepted inconsistent SCHEDULE-AGENT result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.rejected != 0 || fake.deliveries != 5 {
		t.Fatalf("rejected=%d deliveries=%d; want zero rejections and five accepted writes", fake.rejected, fake.deliveries)
	}
	if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
		t.Fatalf("accepted-write fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictSameOrganizerInAllComponentsEndToEnd(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.13-same-organizer-in-all-components", func(fake *strictSchedulingFake) {
		fake.secondUser = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("same ORGANIZER result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.rejected != 2 || fake.deliveries != 1 {
		t.Fatalf("rejected=%d deliveries=%d; want two rejections and only the valid baseline delivery", fake.rejected, fake.deliveries)
	}
	if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
		t.Fatalf("scheduling fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictDefaultCalendarDeliveryAfterRemovalEndToEnd(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.17a-default-calendar-mutable-removal", func(fake *strictSchedulingFake) {
		fake.secondUser = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "server-chosen calendar") {
		t.Fatalf("default calendar delivery result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.deliveries != 1 || fake.patches != 2 || !strictDefaultCalendarSameState(fake.state, strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}) {
		t.Fatalf("deliveries=%d patches=%d state=%+v; want one delivery, two patches, and restored original state", fake.deliveries, fake.patches, fake.state)
	}
	if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
		t.Fatalf("delivery fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictDefaultCalendarDeliveryRequiredAfterRemoval(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.17a-default-calendar-mutable-removal", func(fake *strictSchedulingFake) {
		fake.secondUser = true
		fake.suppressDelivery = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusFail || !strings.Contains(items[0].Detail, "created 0 new calendar objects") {
		t.Fatalf("missing delivery result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.deliveries != 1 || fake.patches != 2 || !strictDefaultCalendarSameState(fake.state, strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}) {
		t.Fatalf("deliveries=%d patches=%d state=%+v; want one attempted delivery and restored state", fake.deliveries, fake.patches, fake.state)
	}
}

func TestStrictDefaultCalendarRejectsAcceptedInvalidTarget(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.17-default-calendar-invalid-and-delete", func(fake *strictSchedulingFake) {
		fake.acceptInvalid = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusFail || !strings.Contains(items[0].Detail, "was accepted") {
		t.Fatalf("accepted invalid target result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.patches != 8 || fake.defaultDeleteRefusals != 1 || !strictDefaultCalendarSameState(fake.state, strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}) {
		t.Fatalf("patches=%d refusals=%d state=%+v; want rollback with 8 patches, one refusal, and the original state", fake.patches, fake.defaultDeleteRefusals, fake.state)
	}
}
