package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictOrderInstruction struct {
	segment   string
	position  string
	reference string
}

type strictOrderProfile struct {
	name         string
	instructions []strictOrderInstruction
	want         []string
}

func strictOrderInitialMembers() []string {
	return []string{"three.html", "four.html", "one.html", "two.html"}
}

func strictOrderPositionProfiles() []strictOrderProfile {
	return []strictOrderProfile{
		{name: "first", instructions: []strictOrderInstruction{{segment: "two.html", position: "first"}}, want: []string{"two.html", "three.html", "four.html", "one.html"}},
		{name: "last", instructions: []strictOrderInstruction{{segment: "three.html", position: "last"}}, want: []string{"four.html", "one.html", "two.html", "three.html"}},
		{name: "before", instructions: []strictOrderInstruction{{segment: "two.html", position: "before", reference: "four.html"}}, want: []string{"three.html", "two.html", "four.html", "one.html"}},
		{name: "after", instructions: []strictOrderInstruction{{segment: "three.html", position: "after", reference: "one.html"}}, want: []string{"four.html", "one.html", "three.html", "two.html"}},
		{name: "no-op", instructions: []strictOrderInstruction{{segment: "three.html", position: "first"}, {segment: "four.html", position: "before", reference: "one.html"}, {segment: "two.html", position: "last"}, {segment: "four.html", position: "after", reference: "three.html"}}, want: strictOrderInitialMembers()},
		{name: "repeated-document-order", instructions: []strictOrderInstruction{{segment: "two.html", position: "first"}, {segment: "one.html", position: "first"}, {segment: "three.html", position: "last"}, {segment: "four.html", position: "last"}, {segment: "two.html", position: "after", reference: "four.html"}}, want: []string{"one.html", "three.html", "four.html", "two.html"}},
		{name: "repeated-same-member", instructions: []strictOrderInstruction{{segment: "three.html", position: "last"}, {segment: "three.html", position: "first"}, {segment: "three.html", position: "after", reference: "one.html"}}, want: []string{"four.html", "one.html", "three.html", "two.html"}},
		{name: "unspecified", instructions: []strictOrderInstruction{{segment: "four.html", position: "after", reference: "two.html"}}, want: []string{"three.html", "one.html", "two.html", "four.html"}},
	}
}

func strictOrderXMLEscape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

func strictOrderBody(instructions []strictOrderInstruction) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:">`)
	for _, instruction := range instructions {
		body.WriteString(`<D:order-member><D:segment>` + strictOrderXMLEscape(instruction.segment) + `</D:segment><D:position>`)
		switch instruction.position {
		case "first", "last":
			body.WriteString(`<D:` + instruction.position + `/>`)
		case "before", "after":
			body.WriteString(`<D:` + instruction.position + `>` + strictOrderXMLEscape(instruction.reference) + `</D:` + instruction.position + `>`)
		}
		body.WriteString(`</D:position></D:order-member>`)
	}
	body.WriteString(`</D:orderpatch>`)
	return []byte(body.String())
}

func strictOrderCreateCollection(ctx context.Context, t *harness.T, collection string) error {
	response, err := t.Fixtures.Request(ctx, "MKCOL", collection, nil, map[string]string{"Ordering-Type": "DAV:custom"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.5 ordered MKCOL "+collection, response)
	if response.Status == http.StatusCreated {
		t.Fixtures.Track(collection)
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return fmt.Errorf("19g.5 ordered collection fixture %s returned HTTP %d: %w", collection, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("19g.5 ordered MKCOL %s returned HTTP %d, want 201", collection, response.Status)
		return fmt.Errorf("19g.5 ordered MKCOL %s returned HTTP %d", collection, response.Status)
	}
}

func strictOrderSuccess(t *harness.T, label string, response *client.Response) error {
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want 2xx", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	body := bytes.TrimSpace(response.Body)
	if response.Status != http.StatusMultiStatus {
		if len(body) == 0 {
			return nil
		}
		root, err := strictParseXML(body)
		if err != nil {
			t.Errorf("%s returned malformed XML: %v", label, err)
			return fmt.Errorf("%s returned malformed XML: %w", label, err)
		}
		if root.Name.Space != davNamespace || root.Name.Local != "orderpatch-response" {
			t.Errorf("%s response root = {%s}%s, want DAV:orderpatch-response", label, root.Name.Space, root.Name.Local)
			return fmt.Errorf("%s returned the wrong success document root", label)
		}
		return nil
	}
	if len(body) == 0 {
		t.Errorf("%s returned an empty 207 response", label)
		return fmt.Errorf("%s returned an empty 207 response", label)
	}
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return fmt.Errorf("%s returned malformed XML: %w", label, err)
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
		return fmt.Errorf("%s returned the wrong multistatus document root", label)
	}
	if strictXMLDescendant(root, davNamespace, "error") != nil {
		t.Errorf("%s returned DAV:error in a successful ordering operation", label)
		return fmt.Errorf("%s returned DAV:error", label)
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) == 0 {
		t.Errorf("%s returned 207 without any DAV:response", label)
		return fmt.Errorf("%s returned 207 without any DAV:response", label)
	}
	for index, responseNode := range responses {
		statuses := strictXMLChildren(responseNode, davNamespace, "status")
		for _, propstat := range strictXMLChildren(responseNode, davNamespace, "propstat") {
			statuses = append(statuses, strictXMLFirst(propstat, davNamespace, "status"))
		}
		if len(statuses) == 0 {
			t.Errorf("%s response %d has no status", label, index)
			return fmt.Errorf("%s response %d has no status", label, index)
		}
		for _, statusNode := range statuses {
			if statusNode == nil {
				t.Errorf("%s response %d has a missing propstat status", label, index)
				return fmt.Errorf("%s response %d has a missing propstat status", label, index)
			}
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				t.Errorf("%s response %d has malformed status: %v", label, index, err)
				return fmt.Errorf("%s response %d has malformed status: %w", label, index, err)
			}
			if code >= 300 {
				t.Errorf("%s response %d contains failing HTTP %d", label, index, code)
				return fmt.Errorf("%s response %d contains failing HTTP %d", label, index, code)
			}
		}
	}
	return nil
}

func strictOrderPaths(collection string, segments []string) []string {
	paths := make([]string, 0, len(segments))
	for _, segment := range segments {
		paths = append(paths, strictHrefPath("/"+collection+"/"+segment))
	}
	return paths
}

func strictOrderExpectMembers(t *harness.T, label string, got, want []string) error {
	strictExpectMemberOrder(t, label, got, want...)
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		return fmt.Errorf("%s: member order differs", label)
	}
	return nil
}

func strictOrderRunProfile(ctx context.Context, t *harness.T, profile strictOrderProfile) error {
	collection := davCol(t, "strict-order-"+profile.name)
	if err := strictOrderCreateCollection(ctx, t, collection); err != nil {
		return err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := putText(ctx, t, collection+"/"+segment, segment); err != nil {
			return err
		}
	}
	before, ordering, err := strictOrderingSnapshot(ctx, t, collection)
	if err != nil {
		return err
	}
	if ordering != "DAV:custom" {
		t.Errorf("19g.5 %s initial ordering-type = %q, want DAV:custom", profile.name, ordering)
		return fmt.Errorf("19g.5 %s initial ordering-type differs", profile.name)
	}
	if err := strictOrderExpectMembers(t, "19g.5 "+profile.name+" initial order", before, strictOrderPaths(collection, initial)); err != nil {
		return err
	}
	response, err := t.Fixtures.Request(ctx, "ORDERPATCH", collection, strictOrderBody(profile.instructions), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictOrderSuccess(t, "19g.5 "+profile.name+" ORDERPATCH", response); err != nil {
		return err
	}
	after, ordering, err := strictOrderingSnapshot(ctx, t, collection)
	if err != nil {
		return err
	}
	if ordering != "DAV:custom" {
		t.Errorf("19g.5 %s final ordering-type = %q, want unchanged DAV:custom", profile.name, ordering)
		return fmt.Errorf("19g.5 %s changed ordering semantics", profile.name)
	}
	return strictOrderExpectMembers(t, "19g.5 "+profile.name+" final order", after, strictOrderPaths(collection, profile.want))
}

func strictOrderPositionsRun(ctx context.Context, t *harness.T) error {
	for _, profile := range strictOrderPositionProfiles() {
		if err := strictOrderRunProfile(ctx, t, profile); err != nil {
			return fmt.Errorf("19g.5 profile %s: %w", profile.name, err)
		}
	}
	return nil
}

func registerStrictOrdering(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-ordering",
		Cases: []harness.Case{
			{
				ID: "19g.5-orderpatch-positions", Group: "strict-ordering", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictOrderPositionsRun,
			},
		},
	})
}
