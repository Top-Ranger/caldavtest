package groups

import (
	"context"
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
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictFakeCalendarNode struct {
	Name       string
	Properties []strictExtensionContentProperty
	Children   []*strictFakeCalendarNode
}

type strictNonstandardCalendarFake struct {
	mu         sync.Mutex
	calendars  map[string]bool
	objects    map[string][]byte
	fault      string
	whitespace bool
	reports    int
}

func newStrictNonstandardCalendarFake() *strictNonstandardCalendarFake {
	return &strictNonstandardCalendarFake{calendars: map[string]bool{}, objects: map[string][]byte{}}
}

func strictFakeCalendarParse(body []byte) *strictFakeCalendarNode {
	var root *strictFakeCalendarNode
	var stack []*strictFakeCalendarNode
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			node := &strictFakeCalendarNode{Name: strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))}
			if len(stack) == 0 {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if len(stack) == 0 {
			continue
		}
		properties := strictExtensionContentProperties([]byte(line))
		if len(properties) == 1 {
			parent := stack[len(stack)-1]
			parent.Properties = append(parent.Properties, properties[0])
		}
	}
	return root
}

func strictFakeCalendarClone(node *strictFakeCalendarNode) *strictFakeCalendarNode {
	if node == nil {
		return nil
	}
	clone := &strictFakeCalendarNode{Name: node.Name, Properties: append([]strictExtensionContentProperty(nil), node.Properties...)}
	for _, child := range node.Children {
		clone.Children = append(clone.Children, strictFakeCalendarClone(child))
	}
	return clone
}

func strictFakeCalendarSelect(node *strictFakeCalendarNode, selection *strictXMLNode, ignoreNovalue bool) *strictFakeCalendarNode {
	if node == nil {
		return nil
	}
	if selection == nil || len(selection.Children) == 0 {
		return strictFakeCalendarClone(node)
	}
	selected := &strictFakeCalendarNode{Name: node.Name}
	allProperties := false
	allComponents := false
	properties := map[string]bool{}
	novalue := map[string]bool{}
	var components []*strictXMLNode
	for _, child := range selection.Children {
		if child.Name.Space != caldavNamespace {
			continue
		}
		switch child.Name.Local {
		case "allprop":
			allProperties = true
		case "allcomp":
			allComponents = true
		case "prop":
			name := strings.ToUpper(strictXMLAttr(child, "", "name"))
			properties[name] = true
			novalue[name] = strings.EqualFold(strictXMLAttr(child, "", "novalue"), "yes")
		case "comp":
			components = append(components, child)
		}
	}
	for _, property := range node.Properties {
		if !allProperties && !properties[property.Name] {
			continue
		}
		if novalue[property.Name] && !ignoreNovalue {
			parts := strictICalSplitUnquoted(property.Raw, ':')
			property.Raw = parts[0] + ":"
			property.Value = ""
		}
		selected.Properties = append(selected.Properties, property)
	}
	if allComponents {
		for _, child := range node.Children {
			selected.Children = append(selected.Children, strictFakeCalendarClone(child))
		}
	} else {
		for _, componentSelection := range components {
			name := strings.ToUpper(strictXMLAttr(componentSelection, "", "name"))
			for _, child := range node.Children {
				if child.Name == name {
					selected.Children = append(selected.Children, strictFakeCalendarSelect(child, componentSelection, ignoreNovalue))
				}
			}
		}
	}
	return selected
}

func strictFakeCalendarSerialize(node *strictFakeCalendarNode, reverse bool) string {
	if node == nil {
		return ""
	}
	var body strings.Builder
	body.WriteString("BEGIN:" + node.Name + "\r\n")
	for i := range node.Properties {
		property := node.Properties[i]
		if reverse {
			property = node.Properties[len(node.Properties)-1-i]
		}
		body.WriteString(property.Raw + "\r\n")
	}
	for i := range node.Children {
		child := node.Children[i]
		if reverse {
			child = node.Children[len(node.Children)-1-i]
		}
		body.WriteString(strictFakeCalendarSerialize(child, reverse))
	}
	body.WriteString("END:" + node.Name + "\r\n")
	return body.String()
}

func strictFakeCalendarFold(body string) string {
	var folded strings.Builder
	for _, line := range ical.Unfold(body) {
		line = strings.TrimSuffix(line, "\r")
		for len(line) > 24 {
			folded.WriteString(line[:24] + "\r\n ")
			line = line[24:]
		}
		folded.WriteString(line + "\r\n")
	}
	return folded.String()
}

func strictFakeCalendarResponseBody(body []byte, data *strictXMLNode, reverse, fold, overReturn, ignoreNovalue bool) []byte {
	root := strictFakeCalendarParse(body)
	selected := root
	if !overReturn && data != nil {
		selection := strictXMLFirst(data, caldavNamespace, "comp")
		if selection != nil && root != nil && strings.EqualFold(strictXMLAttr(selection, "", "name"), root.Name) {
			selected = strictFakeCalendarSelect(root, selection, ignoreNovalue)
		}
	}
	serialized := strictFakeCalendarSerialize(selected, reverse)
	if fold {
		serialized = strictFakeCalendarFold(serialized)
	}
	return []byte(serialized)
}

func strictFakeCalendarDropExtensions(body []byte) []byte {
	var kept []string
	stack := []string{}
	drop := false
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			stack = append(stack, name)
			if strings.HasPrefix(name, "X-") {
				drop = true
			}
			if !drop {
				kept = append(kept, line)
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if !drop {
				kept = append(kept, line)
			}
			if len(stack) > 0 {
				name := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if strings.HasPrefix(name, "X-") {
					drop = false
				}
			}
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(strings.SplitN(trimmed, ":", 2)[0]))
		if !drop && !strings.HasPrefix(name, "X-") {
			kept = append(kept, line)
		}
	}
	return []byte(strings.Join(kept, "\r\n") + "\r\n")
}

func strictFakeCalendarDropParameters(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		kept := nameAndParameters[:1]
		for _, parameter := range nameAndParameters[1:] {
			name, _, _ := strings.Cut(parameter, "=")
			if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), "X-") {
				kept = append(kept, parameter)
			}
		}
		lines[i] = strings.Join(append(kept, strings.Join(parts[1:], ":")), ":")
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func (f *strictNonstandardCalendarFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		payload, _ := io.ReadAll(r.Body)
		if f.fault == "reject-component-set" && strings.Contains(string(payload), "supported-calendar-component-set") {
			w.WriteHeader(409)
			return
		}
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		if !f.calendars[path[:strings.LastIndex(path, "/")]] {
			w.WriteHeader(404)
			return
		}
		if f.fault == "reject-storage" {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if f.fault == "drop-extension" {
			body = strictFakeCalendarDropExtensions(body)
		}
		if f.fault == "drop-parameter" {
			body = strictFakeCalendarDropParameters(body)
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(201)
	case "GET":
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(strictFakeCalendarResponseBody(body, nil, f.whitespace, f.whitespace, false, false))
	case "REPORT":
		if !f.calendars[path] {
			w.WriteHeader(404)
			return
		}
		f.reports++
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		data := strictXMLDescendant(root, caldavNamespace, "calendar-data")
		objectPath := ""
		if root.Name.Local == "calendar-multiget" {
			objectPath = strictHrefPath(strictXMLText(strictXMLFirst(root, davNamespace, "href")))
		} else {
			filter := strictXMLFirst(root, caldavNamespace, "filter")
			outer := strictXMLFirst(filter, caldavNamespace, "comp-filter")
			prodidFilter := strictXMLFirst(outer, caldavNamespace, "prop-filter")
			prodid := strictXMLText(strictXMLFirst(prodidFilter, caldavNamespace, "text-match"))
			for candidate, body := range f.objects {
				if strings.HasPrefix(candidate, path+"/") && strings.Contains(string(body), "PRODID:"+prodid+"\r\n") {
					objectPath = candidate
					break
				}
			}
		}
		body, ok := f.objects[objectPath]
		if ok && strings.HasPrefix(objectPath, path+"/") {
			selected := strictFakeCalendarResponseBody(body, data, f.whitespace, f.whitespace, f.fault == "over-return", f.fault == "novalue-leak")
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>  %s  </D:href><D:propstat><D:prop><C:calendar-data>%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, objectPath, xmlEsc(string(selected)))
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
	case "DELETE":
		delete(f.objects, path)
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

func runStrictNonstandardCalendarFakeCase(t *testing.T, fault string, whitespace bool) (*strictNonstandardCalendarFake, []harness.Result) {
	t.Helper()
	fake := newStrictNonstandardCalendarFake()
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictNonstandard(runner)
	runner.RunSelected(context.Background(), []string{"19d.31a-caldav-nonstandard-selection"})
	return fake, results.Snapshot()
}

func TestStrictNonstandardCalendarFixturesAreSingleComponent(t *testing.T) {
	for _, test := range []struct {
		component string
		body      []byte
	}{
		{component: "VEVENT", body: strictNonstandardCalendarBody("single-component@caldavtest.local")},
		{component: strictExtensionComponent, body: strictNonstandardComponentBody()},
	} {
		root := strictFakeCalendarParse(test.body)
		if root == nil || len(root.Children) != 1 || root.Children[0].Name != test.component {
			t.Errorf("%s fixture has invalid component hierarchy: %+v", test.component, root)
		}
	}
}

func TestStrictNonstandardCalendarEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		fault       string
		whitespace  bool
		want        harness.Status
		wantReports int
	}{
		{name: "compliant", want: harness.StatusPass, wantReports: 18},
		{name: "explicit component set is not required", fault: "reject-component-set", want: harness.StatusPass, wantReports: 18},
		{name: "folded reordered whitespace responses", whitespace: true, want: harness.StatusPass, wantReports: 18},
		{name: "rejected storage", fault: "reject-storage", want: harness.StatusFail},
		{name: "dropped extension", fault: "drop-extension", want: harness.StatusFail, wantReports: 18},
		{name: "dropped parameter", fault: "drop-parameter", want: harness.StatusFail, wantReports: 18},
		{name: "partial selection over-return", fault: "over-return", want: harness.StatusFail, wantReports: 18},
		{name: "novalue value leakage", fault: "novalue-leak", want: harness.StatusFail, wantReports: 18},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictNonstandardCalendarFakeCase(t, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("non-standard calendar result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("non-standard calendar fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
