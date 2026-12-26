package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictTestCard struct {
	Name       string
	FN         string
	Properties []strictCardFilterProperty
}

func strictTestCardParse(name string, body []byte) strictTestCard {
	card := strictTestCard{Name: name}
	for _, property := range strictExtensionContentProperties(body) {
		switch property.Name {
		case "VERSION", "UID", "N":
			continue
		case "FN":
			card.FN = property.Value
		}
		parameters := make([][2]string, 0, len(property.Parameters))
		for name, value := range property.Parameters {
			parameters = append(parameters, [2]string{name, value})
		}
		sort.Slice(parameters, func(i, j int) bool { return parameters[i][0] < parameters[j][0] })
		card.Properties = append(card.Properties, strictCardFilterProperty{
			Name: property.Name, Group: property.Group, Parameters: parameters, Value: property.Value,
		})
	}
	return card
}

func strictTestCardReferenceCards(version string) []strictTestCard {
	cards := strictCardFilterCards()
	parsed := make([]strictTestCard, 0, len(cards))
	for _, card := range cards {
		uid := "strict-test-" + card.Name + "@caldavtest.local"
		if version == "4.0" {
			uid = "urn:caldavtest:strict-test:" + card.Name
		}
		parsed = append(parsed, strictTestCardParse(card.Name, strictCardFilterCardBody(version, uid, card)))
	}
	return parsed
}

func strictTestCardConditionTest(node *strictXMLNode, fault string) string {
	test := strictXMLAttr(node, "", "test")
	if test == "" {
		test = "anyof"
		if fault == "wrong-default-test" {
			test = "allof"
		}
	}
	if fault == "anyof-always" {
		return "anyof"
	}
	if fault == "allof-always" {
		return "allof"
	}
	return test
}

func strictTestCardTextMatch(node *strictXMLNode, value, fault string) bool {
	matched := strictTestMatch(strictXMLAttr(node, "", "collation"), strictCollationUnicode, strictXMLAttr(node, "", "match-type"), strictXMLText(node), value)
	if strictXMLAttr(node, "", "negate-condition") == "yes" && fault != "ignore-negation" {
		matched = !matched
	}
	return matched
}

func strictTestCardParamMatch(property strictCardFilterProperty, filter *strictXMLNode, fault string) bool {
	name := strings.ToUpper(strictXMLAttr(filter, "", "name"))
	var values []string
	for _, parameter := range property.Parameters {
		if strings.EqualFold(parameter[0], name) {
			values = append(values, parameter[1])
		}
	}
	if strictXMLFirst(filter, carddavNamespace, "is-not-defined") != nil {
		return len(values) == 0
	}
	if len(values) == 0 {
		return false
	}
	textMatch := strictXMLFirst(filter, carddavNamespace, "text-match")
	if textMatch == nil {
		return true
	}
	for _, value := range values {
		if fault == "first-param-value" {
			value = strings.Split(value, ",")[0]
		}
		if strictTestCardTextMatch(textMatch, value, fault) {
			return true
		}
	}
	return false
}

func strictTestCardConditionMatch(property strictCardFilterProperty, condition *strictXMLNode, fault string) bool {
	if condition.Name.Local == "param-filter" {
		return strictTestCardParamMatch(property, condition, fault)
	}
	return strictTestCardTextMatch(condition, property.Value, fault)
}

func strictTestCardPropMatch(card strictTestCard, filter *strictXMLNode, fault string) bool {
	requested := strings.ToUpper(strictXMLAttr(filter, "", "name"))
	group := ""
	name := requested
	if dot := strings.Index(requested, "."); dot >= 0 {
		group = requested[:dot]
		name = requested[dot+1:]
	}
	if fault == "ignore-group" {
		group = ""
	}
	var properties []strictCardFilterProperty
	for _, property := range card.Properties {
		if property.Name != name {
			continue
		}
		if group != "" && property.Group != group {
			continue
		}
		if group == "" && fault == "group-undermatch" && property.Group != "" {
			continue
		}
		properties = append(properties, property)
	}
	if strictXMLFirst(filter, carddavNamespace, "is-not-defined") != nil {
		return len(properties) == 0
	}
	if len(properties) == 0 {
		if fault == "absent-parent-param-match" {
			for _, condition := range filter.Children {
				if condition.Name.Space == carddavNamespace && condition.Name.Local == "param-filter" && strictXMLFirst(condition, carddavNamespace, "is-not-defined") != nil {
					return true
				}
			}
		}
		return false
	}
	var conditions []*strictXMLNode
	for _, condition := range filter.Children {
		if condition.Name.Space == carddavNamespace && (condition.Name.Local == "text-match" || condition.Name.Local == "param-filter") {
			conditions = append(conditions, condition)
		}
	}
	if len(conditions) == 0 {
		return fault != "ignore-empty-filter"
	}
	test := strictTestCardConditionTest(filter, fault)
	if test == "allof" && fault == "mix-properties" {
		for _, condition := range conditions {
			matched := false
			for _, property := range properties {
				if strictTestCardConditionMatch(property, condition, fault) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	}
	for _, property := range properties {
		matched := test == "allof"
		for _, condition := range conditions {
			conditionMatched := strictTestCardConditionMatch(property, condition, fault)
			if test == "allof" {
				matched = matched && conditionMatched
			} else {
				matched = matched || conditionMatched
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func strictTestCardFilterMatch(card strictTestCard, filter *strictXMLNode, fault string) bool {
	properties := strictXMLChildren(filter, carddavNamespace, "prop-filter")
	if len(properties) == 0 {
		return false
	}
	test := strictTestCardConditionTest(filter, fault)
	matched := test == "allof"
	for _, property := range properties {
		propertyMatched := strictTestCardPropMatch(card, property, fault)
		if test == "allof" {
			matched = matched && propertyMatched
		} else {
			matched = matched || propertyMatched
		}
	}
	return matched
}

func strictTestCardProbeNames(cards []strictTestCard, probe strictCardFilterProbe, fault string) []string {
	root, err := strictParseXML(strictCardFilterQuery(probe.filter))
	if err != nil {
		panic(err)
	}
	filter := strictXMLDescendant(root, carddavNamespace, "filter")
	if filter == nil {
		panic("missing filter")
	}
	var names []string
	for _, card := range cards {
		if strictTestCardFilterMatch(card, filter, fault) {
			names = append(names, card.Name)
		}
	}
	sort.Strings(names)
	return names
}

func TestStrictCardFilterProbeVectors(t *testing.T) {
	probes := strictCardFilterProbes()
	for _, version := range []string{"3.0", "4.0"} {
		cards := strictTestCardReferenceCards(version)
		for _, probe := range probes {
			got := strictTestCardProbeNames(cards, probe, "")
			want := append([]string(nil), probe.want...)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("vCard %s %s: matches = %v, want %v", version, probe.name, got, want)
			}
		}
	}
}

func TestStrictCardFilterReferenceFixtureShape(t *testing.T) {
	cards := strictTestCardReferenceCards("3.0")
	if len(cards) != 5 {
		t.Fatalf("reference card count = %d, want 5", len(cards))
	}
	for _, card := range cards {
		if card.FN == "" {
			t.Errorf("%s has no parsed FN", card.Name)
		}
	}
	beta := strictTestCardProbeNames(cards, strictCardFilterProbe{filter: strictCardFilterProbes()[23].filter}, "")
	if !reflect.DeepEqual(beta, []string{"beta"}) {
		t.Fatalf("multi-value parameter matches = %v, want beta", beta)
	}
	if got := fmt.Sprint(strictTestCardProbeNames(cards, strictCardFilterProbes()[27], "")); got != "[epsilon]" {
		t.Fatalf("same-property allof matches = %s, want [epsilon]", got)
	}
}

type strictCardFilterFakeObject struct {
	body []byte
	card strictTestCard
}

type strictCardFilterFake struct {
	mu           sync.Mutex
	addressbooks map[string]bool
	objects      map[string]strictCardFilterFakeObject
	fault        string
	whitespace   bool
	puts         int
	reports      int
	depthErrors  int
}

func newStrictCardFilterFake() *strictCardFilterFake {
	return &strictCardFilterFake{addressbooks: map[string]bool{}, objects: map[string]strictCardFilterFakeObject{}}
}

func (f *strictCardFilterFake) writeAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, path)
}

func (f *strictCardFilterFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "supported-address-data") {
			f.writeAddressData(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		if !f.addressbooks[path[:strings.LastIndex(path, "/")]] {
			w.WriteHeader(404)
			return
		}
		body, _ := io.ReadAll(r.Body)
		card := strictTestCardParse("", body)
		if card.FN == "" {
			w.WriteHeader(400)
			return
		}
		f.objects[path] = strictCardFilterFakeObject{body: append([]byte(nil), body...), card: card}
		w.WriteHeader(201)
	case "GET":
		object, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(object.body)
	case "REPORT":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		f.reports++
		if r.Header.Get("Depth") != "1" {
			f.depthErrors++
		}
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		filter := strictXMLDescendant(root, carddavNamespace, "filter")
		if filter == nil {
			w.WriteHeader(400)
			return
		}
		var matched []string
		for objectPath, object := range f.objects {
			if !strings.HasPrefix(objectPath, path+"/") {
				continue
			}
			include := strictTestCardFilterMatch(object.card, filter, f.fault)
			if f.fault == "over-return" {
				include = true
			}
			if f.fault == "under-return" {
				include = false
			}
			if include {
				matched = append(matched, objectPath)
			}
		}
		sort.Strings(matched)
		if f.whitespace {
			for left, right := 0, len(matched)-1; left < right; left, right = left+1, right-1 {
				matched[left], matched[right] = matched[right], matched[left]
			}
		}
		if f.fault == "duplicate-response" && len(matched) > 0 {
			matched = append(matched, matched[0])
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
		for _, objectPath := range matched {
			object := f.objects[objectPath]
			href := objectPath
			if f.whitespace {
				href = "  http://" + r.Host + objectPath + "  "
			}
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, xmlEsc(string(object.body)))
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "DELETE":
		delete(f.objects, path)
		delete(f.addressbooks, path)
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

func runStrictCardFilterFakeCase(t *testing.T, fault string, whitespace bool) (*strictCardFilterFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardFilterFake()
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictCardFilters(runner)
	runner.RunSelected(context.Background(), []string{"19e.6-carddav-filter-semantics"})
	return fake, results.Snapshot()
}

func TestStrictCardFilterFaultCoverage(t *testing.T) {
	cards := strictTestCardReferenceCards("3.0")
	probes := strictCardFilterProbes()
	for _, fault := range []string{"ignore-negation", "anyof-always", "allof-always", "wrong-default-test", "mix-properties", "absent-parent-param-match", "ignore-group", "group-undermatch", "first-param-value", "ignore-empty-filter"} {
		changed := false
		for _, probe := range probes {
			baseline := strictTestCardProbeNames(cards, probe, "")
			faulted := strictTestCardProbeNames(cards, probe, fault)
			if !reflect.DeepEqual(baseline, faulted) {
				changed = true
				break
			}
		}
		if !changed {
			t.Errorf("fault %s does not change any expected filter result", fault)
		}
	}
}

func TestStrictCardFilterEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		fault      string
		whitespace bool
		want       harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "whitespace reordered absolute hrefs", whitespace: true, want: harness.StatusPass},
		{name: "ignored negation", fault: "ignore-negation", want: harness.StatusFail},
		{name: "anyof always", fault: "anyof-always", want: harness.StatusFail},
		{name: "allof always", fault: "allof-always", want: harness.StatusFail},
		{name: "wrong default test", fault: "wrong-default-test", want: harness.StatusFail},
		{name: "conditions mixed across properties", fault: "mix-properties", want: harness.StatusFail},
		{name: "absent parent satisfies param absence", fault: "absent-parent-param-match", want: harness.StatusFail},
		{name: "ignored exact group", fault: "ignore-group", want: harness.StatusFail},
		{name: "group undermatch", fault: "group-undermatch", want: harness.StatusFail},
		{name: "only first parameter value", fault: "first-param-value", want: harness.StatusFail},
		{name: "ignored empty filter", fault: "ignore-empty-filter", want: harness.StatusFail},
		{name: "over-return", fault: "over-return", want: harness.StatusFail},
		{name: "under-return", fault: "under-return", want: harness.StatusFail},
		{name: "duplicate response", fault: "duplicate-response", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardFilterFakeCase(t, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("CardDAV filter result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != 5 {
				t.Errorf("PUT count = %d, want 5", fake.puts)
			}
			if fake.reports != len(strictCardFilterProbes()) {
				t.Errorf("REPORT count = %d, want %d", fake.reports, len(strictCardFilterProbes()))
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV filter fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
