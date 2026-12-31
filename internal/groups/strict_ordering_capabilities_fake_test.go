package groups

import (
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
)

type strictCapabilityFakeCollection struct {
	ordering        string
	orderingPresent bool
	members         []string
}

type strictCapabilityFake struct {
	mu                 sync.Mutex
	collections        map[string]*strictCapabilityFakeCollection
	objects            map[string][]byte
	locks              map[string]bool
	requests           []string
	unexpected         []string
	fault              string
	nullResource       bool
	reverseUnspecified bool
}

type strictCapabilityFakeSnapshot struct {
	requests    []string
	unexpected  []string
	collections int
	objects     int
	rootMembers int
	locks       int
}

func newStrictCapabilityFake(fault string) *strictCapabilityFake {
	return &strictCapabilityFake{
		collections: map[string]*strictCapabilityFakeCollection{"/dav": {ordering: "DAV:unordered", orderingPresent: true}},
		objects:     map[string][]byte{},
		locks:       map[string]bool{},
		fault:       fault,
	}
}

func strictCapabilityFakeIndex(members []string, segment string) int {
	for index, candidate := range members {
		if candidate == segment {
			return index
		}
	}
	return -1
}

func strictCapabilityFakeRemove(members []string, index int) []string {
	out := make([]string, 0, len(members)-1)
	out = append(out, members[:index]...)
	out = append(out, members[index+1:]...)
	return out
}

func strictCapabilityFakeInsert(members []string, index int, segment string) []string {
	members = append(members, "")
	copy(members[index+1:], members[index:])
	members[index] = segment
	return members
}

func (f *strictCapabilityFake) addMember(collection *strictCapabilityFakeCollection, segment string) {
	if strictCapabilityFakeIndex(collection.members, segment) >= 0 {
		return
	}
	if f.fault == "ordered-member-reorder" && collection.orderingPresent && collection.ordering != "DAV:unordered" {
		collection.members = strictCapabilityFakeInsert(collection.members, 0, segment)
		return
	}
	collection.members = append(collection.members, segment)
}

func (f *strictCapabilityFake) removeMember(collectionPath, segment string) {
	collection := f.collections[collectionPath]
	if collection == nil {
		return
	}
	if index := strictCapabilityFakeIndex(collection.members, segment); index >= 0 {
		collection.members = strictCapabilityFakeRemove(collection.members, index)
	}
}

func (f *strictCapabilityFake) mkcol(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "mkcol-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parent := f.collections[path.Dir(requestPath)]
	if parent == nil || f.collections[requestPath] != nil || f.objects[requestPath] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	ordering := r.Header.Get("Ordering-Type")
	if ordering != "" && ordering != "DAV:unordered" && ordering != "DAV:custom" && f.fault == "absolute-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	collection := &strictCapabilityFakeCollection{ordering: ordering, orderingPresent: ordering != ""}
	if ordering == "" {
		collection.ordering = "DAV:unordered"
		if f.fault == "default-wrong-ordering" {
			collection.ordering = "DAV:custom"
			collection.orderingPresent = true
		}
	}
	if ordering == "DAV:unordered" && f.fault == "unordered-missing-property" {
		collection.orderingPresent = false
	}
	if ordering == "DAV:custom" && f.fault == "custom-wrong-ordering" {
		collection.ordering = "DAV:unordered"
	}
	if ordering != "" && ordering != "DAV:unordered" && ordering != "DAV:custom" && f.fault == "absolute-wrong-ordering" {
		collection.ordering = "DAV:custom"
	}
	f.collections[requestPath] = collection
	f.addMember(parent, path.Base(requestPath))
	w.WriteHeader(http.StatusCreated)
}

func (f *strictCapabilityFake) put(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parent := f.collections[path.Dir(requestPath)]
	if parent == nil || f.collections[requestPath] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	_, exists := f.objects[requestPath]
	f.objects[requestPath] = append([]byte(nil), body...)
	if !exists {
		f.addMember(parent, path.Base(requestPath))
	}
	if exists {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func strictCapabilityFakePropstat(properties string, status int) string {
	text := "HTTP/1.1 200 OK"
	if status == 404 {
		text = "HTTP/1.1 404 Not Found"
	}
	return `<D:propstat><D:prop>` + properties + `</D:prop><D:status>` + text + `</D:status></D:propstat>`
}

func strictCapabilityFakeResponse(href string, propstats ...string) string {
	return `<D:response><D:href>` + strictOrderXMLEscape(href) + `</D:href>` + strings.Join(propstats, "") + `</D:response>`
}

func strictCapabilityFakeResourceType(collection bool, wrong bool) string {
	if collection && !wrong {
		return `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	return `<D:resourcetype/>`
}

func (f *strictCapabilityFake) collectionResponse(requestPath string, collection *strictCapabilityFakeCollection, body string, allprop bool) string {
	wants := func(name string) bool {
		return allprop || strings.Contains(body, name)
	}
	var success string
	var missing string
	if wants("resourcetype") {
		wrong := f.fault == "capability-wrong-resource-type" && strings.Contains(requestPath, "strict-ordering-capability")
		success += strictCapabilityFakeResourceType(true, wrong)
	}
	if collection.orderingPresent && (!allprop && wants("ordering-type") || allprop && f.fault == "allprop-includes-ordering") {
		ordering := collection.ordering
		if f.fault == "capability-wrong-ordering" && strings.Contains(requestPath, "strict-ordering-capability") {
			ordering = "DAV:unordered"
		}
		success += `<D:ordering-type><D:href>` + strictOrderXMLEscape(ordering) + `</D:href></D:ordering-type>`
	} else if !allprop && wants("ordering-type") {
		missing += `<D:ordering-type/>`
	}
	if !allprop && wants("supported-method-set") {
		if f.fault == "capability-missing-sets" {
			missing += `<D:supported-method-set/>`
		} else {
			methods := `<D:supported-method name="GET"/><D:supported-method name="PROPFIND"/><D:supported-method name="MKCOL"/>`
			if f.fault != "method-set-missing-orderpatch" {
				methods += `<D:supported-method name="ORDERPATCH"/>`
			}
			success += `<D:supported-method-set>` + methods + `</D:supported-method-set>`
		}
	}
	if !allprop && wants("supported-live-property-set") {
		if f.fault == "capability-missing-sets" {
			missing += `<D:supported-live-property-set/>`
		} else {
			properties := `<D:supported-live-property><D:prop><D:resourcetype/></D:prop></D:supported-live-property>`
			if f.fault != "live-set-missing-ordering" {
				properties += `<D:supported-live-property><D:prop><D:ordering-type/></D:prop></D:supported-live-property>`
			}
			success += `<D:supported-live-property-set>` + properties + `</D:supported-live-property-set>`
		}
	}
	var propstats []string
	if success != "" {
		propstats = append(propstats, strictCapabilityFakePropstat(success, 200))
	}
	if missing != "" {
		propstats = append(propstats, strictCapabilityFakePropstat(missing, 404))
	}
	return strictCapabilityFakeResponse(requestPath, propstats...)
}

func (f *strictCapabilityFake) objectResponse(requestPath string, body string, allprop bool) string {
	var success string
	var missing string
	if allprop || strings.Contains(body, "resourcetype") {
		success += `<D:resourcetype/>`
	}
	if !allprop && strings.Contains(body, "ordering-type") {
		missing += `<D:ordering-type/>`
	}
	if !allprop && strings.Contains(body, "supported-method-set") {
		missing += `<D:supported-method-set/>`
	}
	if !allprop && strings.Contains(body, "supported-live-property-set") {
		missing += `<D:supported-live-property-set/>`
	}
	var propstats []string
	if success != "" {
		propstats = append(propstats, strictCapabilityFakePropstat(success, 200))
	}
	if missing != "" {
		propstats = append(propstats, strictCapabilityFakePropstat(missing, 404))
	}
	return strictCapabilityFakeResponse(requestPath, propstats...)
}

func (f *strictCapabilityFake) propfind(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	depth := r.Header.Get("Depth")
	allprop := strings.Contains(string(body), "allprop")
	collection := f.collections[requestPath]
	if collection == nil {
		if _, ok := f.objects[requestPath]; !ok && !f.locks[requestPath] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		response := f.objectResponse(requestPath, string(body), allprop)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">` + response + `</D:multistatus>`))
		return
	}
	var responses strings.Builder
	responses.WriteString(f.collectionResponse(requestPath, collection, string(body), allprop))
	if depth == "1" {
		for index, segment := range collection.members {
			memberPath := requestPath + "/" + segment
			if f.collections[memberPath] != nil {
				responses.WriteString(f.collectionResponse(memberPath, f.collections[memberPath], string(body), allprop))
			} else {
				responses.WriteString(f.objectResponse(memberPath, string(body), allprop))
			}
			if f.fault == "duplicate-member" && index == 0 {
				responses.WriteString(f.objectResponse(memberPath, string(body), allprop))
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">` + responses.String() + `</D:multistatus>`))
}

func (f *strictCapabilityFake) applyInstruction(collection *strictCapabilityFakeCollection, instruction *strictXMLNode) error {
	segment := strictXMLText(strictXMLFirst(instruction, davNamespace, "segment"))
	position := strictXMLFirst(instruction, davNamespace, "position")
	if segment == "" || position == nil {
		return fmt.Errorf("invalid order-member")
	}
	index := strictCapabilityFakeIndex(collection.members, segment)
	if index < 0 {
		return fmt.Errorf("unknown segment")
	}
	collection.members = strictCapabilityFakeRemove(collection.members, index)
	insertAt := 0
	switch {
	case strictXMLFirst(position, davNamespace, "first") != nil:
		insertAt = 0
	case strictXMLFirst(position, davNamespace, "last") != nil:
		insertAt = len(collection.members)
	case strictXMLFirst(position, davNamespace, "before") != nil:
		reference := strictXMLText(strictXMLFirst(position, davNamespace, "before"))
		insertAt = strictCapabilityFakeIndex(collection.members, reference)
	case strictXMLFirst(position, davNamespace, "after") != nil:
		reference := strictXMLText(strictXMLFirst(position, davNamespace, "after"))
		insertAt = strictCapabilityFakeIndex(collection.members, reference)
		if insertAt >= 0 {
			insertAt++
		}
	default:
		return fmt.Errorf("unknown position")
	}
	if insertAt < 0 {
		return fmt.Errorf("unknown reference")
	}
	collection.members = strictCapabilityFakeInsert(collection.members, insertAt, segment)
	return nil
}

func (f *strictCapabilityFake) orderpatch(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	collection := f.collections[requestPath]
	if collection == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "orderpatch" {
		f.unexpected = append(f.unexpected, "invalid ORDERPATCH body")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	orderingNode := strictXMLFirst(root, davNamespace, "ordering-type")
	ordering := ""
	if orderingNode != nil {
		ordering = strictXMLText(strictXMLFirst(orderingNode, davNamespace, "href"))
	}
	if f.fault == "absolute-orderpatch-refused" && strings.Contains(ordering, ".invalid") || f.fault == "unordered-orderpatch-refused" && ordering == "DAV:unordered" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	instructions := strictXMLChildren(root, davNamespace, "order-member")
	for _, instruction := range instructions {
		if err := f.applyInstruction(collection, instruction); err != nil {
			f.unexpected = append(f.unexpected, err.Error())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if f.fault == "orderpatch-interleave-unspecified" && len(instructions) == 2 {
		collection.members = []string{"one.html", "three.html", "two.html", "four.html"}
	}
	if f.fault == "orderpatch-wrong-complete-order" && len(instructions) == 4 {
		collection.members = []string{"one.html", "two.html", "four.html", "three.html"}
	}
	if f.reverseUnspecified && orderingNode != nil && ordering != "DAV:unordered" && len(instructions) == 2 && len(collection.members) == 4 {
		collection.members[2], collection.members[3] = collection.members[3], collection.members[2]
	}
	if orderingNode != nil && f.fault != "orderpatch-ignore-semantics" {
		collection.ordering = ordering
		collection.orderingPresent = true
		if f.fault == "unordered-wrong-ordering" && ordering == "DAV:unordered" {
			collection.ordering = "DAV:custom"
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictCapabilityFake) options(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	collection := f.collections[requestPath]
	_, object := f.objects[requestPath]
	locked := f.locks[requestPath]
	if collection == nil && !object && !locked {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	null := locked && f.nullResource
	advertised := false
	allow := "OPTIONS, GET, PUT, DELETE, PROPFIND, LOCK, UNLOCK"
	if collection != nil || null {
		allow = "OPTIONS, GET, PUT, DELETE, MKCOL, PROPFIND, ORDERPATCH, LOCK, UNLOCK"
		advertised = f.fault != "collection-token-absent" && f.fault != "null-token-absent"
	}
	if object && !null && f.fault == "ordinary-token" || object && locked && f.fault == "null-token" {
		advertised = true
	}
	if f.fault == "allow-missing-orderpatch" {
		allow = strings.Replace(allow, ", ORDERPATCH", "", 1)
	}
	w.Header().Set("Allow", allow)
	davHeader := "1, 2"
	if advertised {
		davHeader += ", ordered-collections"
	}
	w.Header().Set("DAV", davHeader)
	w.WriteHeader(http.StatusOK)
}

func (f *strictCapabilityFake) lock(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "lock-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parent := f.collections[path.Dir(requestPath)]
	if parent == nil || f.collections[requestPath] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	f.locks[requestPath] = true
	if !f.nullResource {
		f.objects[requestPath] = []byte{}
	}
	f.addMember(parent, path.Base(requestPath))
	w.Header().Set("Lock-Token", "<urn:uuid:strict-capability>")
	w.WriteHeader(http.StatusCreated)
}

func (f *strictCapabilityFake) unlock(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if f.locks[requestPath] && f.nullResource {
		f.removeMember(path.Dir(requestPath), path.Base(requestPath))
	}
	delete(f.locks, requestPath)
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictCapabilityFake) delete(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if _, ok := f.objects[requestPath]; ok || f.locks[requestPath] {
		delete(f.objects, requestPath)
		delete(f.locks, requestPath)
		f.removeMember(path.Dir(requestPath), path.Base(requestPath))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if collection := f.collections[requestPath]; collection != nil && requestPath != "/dav" {
		for _, segment := range collection.members {
			memberPath := requestPath + "/" + segment
			delete(f.objects, memberPath)
			delete(f.locks, memberPath)
			delete(f.collections, memberPath)
		}
		delete(f.collections, requestPath)
		f.removeMember(path.Dir(requestPath), path.Base(requestPath))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictCapabilityFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := path.Clean(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	if strings.Contains(requestPath, ".invalid") {
		f.unexpected = append(f.unexpected, "dereferenced ordering definition "+requestPath)
	}
	switch r.Method {
	case "MKCOL":
		f.mkcol(w, r)
	case http.MethodPut:
		f.put(w, r, body)
	case http.MethodGet:
		if f.locks[requestPath] && f.nullResource {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if content, ok := f.objects[requestPath]; ok {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		if f.collections[requestPath] != nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "PROPFIND":
		f.propfind(w, r, body)
	case "ORDERPATCH":
		f.orderpatch(w, r, body)
	case http.MethodOptions:
		f.options(w, r)
	case "LOCK":
		f.lock(w, r)
	case "UNLOCK":
		f.unlock(w, r)
	case http.MethodDelete:
		f.delete(w, r)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictCapabilityFake) snapshot() strictCapabilityFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictCapabilityFakeSnapshot{
		requests:    append([]string(nil), f.requests...),
		unexpected:  append([]string(nil), f.unexpected...),
		collections: len(f.collections),
		objects:     len(f.objects),
		rootMembers: len(f.collections["/dav"].members),
		locks:       len(f.locks),
	}
}
