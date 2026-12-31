package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictXMLExtensionCaseID = "19b.21-xml-extension-dtd-matrix"

type strictXMLExtensionResult int

const (
	strictXMLExtensionSuccess strictXMLExtensionResult = iota
	strictXMLExtensionReduced
	strictXMLExtensionFailure
)

type strictXMLExtensionContent struct {
	text  string
	child *strictXMLExtensionNode
}

type strictXMLExtensionNode struct {
	name    xml.Name
	attr    []xml.Attr
	content []strictXMLExtensionContent
}

type strictXMLExtensionState struct {
	base               *strictAlreadyRunState
	target             string
	probes             int
	displayname        string
	displaynamePresent bool
}

func strictXMLExtensionParseNode(dec *xml.Decoder, start xml.StartElement) (*strictXMLExtensionNode, error) {
	node := &strictXMLExtensionNode{name: start.Name, attr: append([]xml.Attr(nil), start.Attr...)}
	for {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			child, err := strictXMLExtensionParseNode(dec, value)
			if err != nil {
				return nil, err
			}
			node.content = append(node.content, strictXMLExtensionContent{child: child})
		case xml.CharData:
			node.content = append(node.content, strictXMLExtensionContent{text: string(value)})
		case xml.EndElement:
			return node, nil
		}
	}
}

func strictXMLExtensionParse(body []byte) (*strictXMLExtensionNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var root *strictXMLExtensionNode
	for {
		token, err := dec.Token()
		if err == io.EOF {
			if root == nil {
				return nil, fmt.Errorf("empty XML document")
			}
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			if root != nil {
				return nil, fmt.Errorf("multiple XML root elements")
			}
			root, err = strictXMLExtensionParseNode(dec, value)
			if err != nil {
				return nil, err
			}
		case xml.CharData:
			if strings.TrimSpace(string(value)) != "" {
				return nil, fmt.Errorf("character data outside the XML root")
			}
		}
	}
}

func strictXMLExtensionChildren(node *strictXMLExtensionNode, space, local string) []*strictXMLExtensionNode {
	if node == nil {
		return nil
	}
	var children []*strictXMLExtensionNode
	for _, content := range node.content {
		if content.child != nil && content.child.name.Space == space && content.child.name.Local == local {
			children = append(children, content.child)
		}
	}
	return children
}

func strictXMLExtensionFirst(node *strictXMLExtensionNode, space, local string) *strictXMLExtensionNode {
	children := strictXMLExtensionChildren(node, space, local)
	if len(children) == 0 {
		return nil
	}
	return children[0]
}

func strictXMLExtensionText(node *strictXMLExtensionNode) string {
	if node == nil {
		return ""
	}
	var out strings.Builder
	for _, content := range node.content {
		if content.child == nil {
			out.WriteString(content.text)
		}
	}
	return strings.TrimSpace(out.String())
}

func strictXMLExtensionHasChild(node *strictXMLExtensionNode) bool {
	if node == nil {
		return false
	}
	for _, content := range node.content {
		if content.child != nil {
			return true
		}
	}
	return false
}

func strictXMLExtensionCanonical(node *strictXMLExtensionNode) string {
	if node == nil {
		return ""
	}
	var out strings.Builder
	out.WriteString("<")
	out.WriteString(strconv.Quote(node.name.Space))
	out.WriteString(" ")
	out.WriteString(strconv.Quote(node.name.Local))
	attrs := make([]xml.Attr, 0, len(node.attr))
	for _, attr := range node.attr {
		if attr.Name.Space == "xmlns" || attr.Name.Space == "" && attr.Name.Local == "xmlns" {
			continue
		}
		attrs = append(attrs, attr)
	}
	sort.Slice(attrs, func(i, j int) bool {
		if attrs[i].Name.Space != attrs[j].Name.Space {
			return attrs[i].Name.Space < attrs[j].Name.Space
		}
		if attrs[i].Name.Local != attrs[j].Name.Local {
			return attrs[i].Name.Local < attrs[j].Name.Local
		}
		return attrs[i].Value < attrs[j].Value
	})
	for _, attr := range attrs {
		out.WriteString(" ")
		out.WriteString(strconv.Quote(attr.Name.Space))
		out.WriteString(" ")
		out.WriteString(strconv.Quote(attr.Name.Local))
		out.WriteString("=")
		out.WriteString(strconv.Quote(attr.Value))
	}
	out.WriteString(">")
	for _, content := range node.content {
		if content.child != nil {
			out.WriteString(strictXMLExtensionCanonical(content.child))
		} else if strings.TrimSpace(content.text) != "" {
			out.WriteString(strconv.Quote(content.text))
		}
	}
	out.WriteString(">")
	return out.String()
}

func strictXMLExtensionResponse(root *strictXMLExtensionNode, path string) *strictXMLExtensionNode {
	want := strictHrefPath(path)
	for _, response := range strictXMLExtensionChildren(root, davNamespace, "response") {
		got := strictHrefPath(strictXMLExtensionText(strictXMLExtensionFirst(response, davNamespace, "href")))
		if got == want || want != "" && strings.HasSuffix(got, "/"+strings.TrimPrefix(want, "/")) {
			return response
		}
	}
	return nil
}

func strictXMLExtensionPropertyRejected(response *strictXMLExtensionNode, space, local string) bool {
	found := false
	for _, propstat := range strictXMLExtensionChildren(response, davNamespace, "propstat") {
		prop := strictXMLExtensionFirst(propstat, davNamespace, "prop")
		if strictXMLExtensionFirst(prop, space, local) == nil {
			continue
		}
		found = true
		status, err := dav.StatusCode(strictXMLExtensionText(strictXMLExtensionFirst(propstat, davNamespace, "status")))
		if err != nil || status < 400 || status >= 500 {
			return false
		}
	}
	return found
}

func strictXMLExtensionProperty(response *strictXMLExtensionNode, space, local string, code int) *strictXMLExtensionNode {
	for _, propstat := range strictXMLExtensionChildren(response, davNamespace, "propstat") {
		status, err := dav.StatusCode(strictXMLExtensionText(strictXMLExtensionFirst(propstat, davNamespace, "status")))
		if err != nil || status != code {
			continue
		}
		prop := strictXMLExtensionFirst(propstat, davNamespace, "prop")
		if property := strictXMLExtensionFirst(prop, space, local); property != nil {
			return property
		}
	}
	return nil
}

func strictXMLExtensionParseResponse(t *harness.T, label string, response *client.Response) (*strictXMLExtensionNode, bool) {
	root, err := strictXMLExtensionParse(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return nil, false
	}
	if root.name.Space != davNamespace || root.name.Local != "multistatus" {
		t.Errorf("%s response root = {%s}%s, want DAV:multistatus", label, root.name.Space, root.name.Local)
		return nil, false
	}
	return root, true
}

func strictXMLExtensionTargetResponse(t *harness.T, label, path string, response *client.Response) (*strictXMLExtensionNode, bool) {
	root, ok := strictXMLExtensionParseResponse(t, label, response)
	if !ok {
		return nil, false
	}
	target := strictXMLExtensionResponse(root, path)
	if target == nil {
		t.Errorf("%s omitted the exact target response %s", label, path)
		return nil, false
	}
	return target, true
}

func strictXMLExtensionDeadProperty() string {
	return `<X:dead xmlns:X="` + testNamespace + `" xmlns:Y="urn:caldavtest:xml-extension" X:attr="root" plain="p">before<Y:child Y:attr="child">child-text<X:empty></X:empty><X:empty-self/></Y:child>after<X:wrapper><D:displayname>dead-child</D:displayname><Y:grandchild>grand</Y:grandchild></X:wrapper></X:dead>`
}

func strictXMLExtensionExpectedDead() (string, error) {
	root, err := strictXMLExtensionParse([]byte(`<D:wrapper xmlns:D="DAV:">` + strictXMLExtensionDeadProperty() + `</D:wrapper>`))
	if err != nil {
		return "", err
	}
	dead := strictXMLExtensionFirst(root, testNamespace, "dead")
	if dead == nil {
		return "", fmt.Errorf("dead property reference is missing")
	}
	return strictXMLExtensionCanonical(dead), nil
}

func strictXMLExtensionReadDead(ctx context.Context, state *strictXMLExtensionState) (string, strictXMLExtensionResult, error) {
	t := state.base.t
	body := dav.PropfindBody(false, `<D:resourcetype/>`, `<X:marker xmlns:X="`+testNamespace+`"/>`, `<X:dead xmlns:X="`+testNamespace+`"/>`, `<X:command-extension xmlns:X="`+testNamespace+`"/>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return "", strictXMLExtensionFailure, err
	}
	strictNoteStatus(t, "19b.21 dead-property readback", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.21 dead-property readback returned HTTP %d, want 207", response.Status)
		return "", strictXMLExtensionFailure, nil
	}
	target, ok := strictXMLExtensionTargetResponse(t, "19b.21 dead-property readback", state.target, response)
	if !ok {
		return "", strictXMLExtensionFailure, nil
	}
	marker := strictXMLExtensionProperty(target, testNamespace, "marker", 200)
	if marker == nil || strictXMLExtensionText(marker) != "stable" {
		t.Errorf("19b.21 command extension changed X:marker to %q, want stable", strictXMLExtensionText(marker))
		return "", strictXMLExtensionFailure, nil
	}
	if strictXMLExtensionProperty(target, davNamespace, "resourcetype", 200) == nil {
		t.Errorf("19b.21 dead-property readback omitted DAV:resourcetype")
		return "", strictXMLExtensionFailure, nil
	}
	if strictXMLExtensionProperty(target, testNamespace, "command-extension", 200) != nil {
		t.Errorf("19b.21 command extension was stored as a dead property")
		return "", strictXMLExtensionFailure, nil
	}
	dead := strictXMLExtensionProperty(target, testNamespace, "dead", 200)
	if dead == nil {
		t.Errorf("19b.21 dead-property readback omitted X:dead")
		return "", strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionCanonical(dead), strictXMLExtensionSuccess, nil
}

func strictXMLExtensionReadDisplayname(ctx context.Context, state *strictXMLExtensionState, probe string) (string, bool, bool, strictXMLExtensionResult, error) {
	t := state.base.t
	attribute := ""
	if probe != "" {
		attribute = ` X:probe="` + probe + `"`
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `"` + attribute + `><D:prop><D:displayname/></D:prop></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return "", false, false, strictXMLExtensionFailure, err
	}
	strictNoteStatus(t, "19b.21 displayname "+probe, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.21 displayname %s returned HTTP %d, want 207", probe, response.Status)
		return "", false, false, strictXMLExtensionFailure, nil
	}
	target, ok := strictXMLExtensionTargetResponse(t, "19b.21 displayname "+probe, state.target, response)
	if !ok {
		return "", false, false, strictXMLExtensionFailure, nil
	}
	property := strictXMLExtensionProperty(target, davNamespace, "displayname", 200)
	if property == nil {
		return "", false, false, strictXMLExtensionSuccess, nil
	}
	return strictXMLExtensionText(property), true, strictXMLExtensionHasChild(property), strictXMLExtensionSuccess, nil
}

func strictXMLExtensionPreserve(ctx context.Context, state *strictXMLExtensionState, label string, before strictAlreadyState) (strictXMLExtensionResult, error) {
	after, err := strictAlreadyCapture(ctx, state.base.t, state.base.root, state.target)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	if differences := strictAlreadyDiff(before, after); len(differences) != 0 {
		state.base.t.Errorf("19b.21 %s changed state: %s", label, strings.Join(differences, "; "))
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunCommand(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="command-extensions" X:command-attr="ignore"><D:set X:set-attr="ignore"><D:prop X:prop-attr="ignore"><X:marker>stable</X:marker>` + strictXMLExtensionDeadProperty() + `</D:prop></D:set><X:command-extension><D:remove><D:prop><X:marker/></D:prop></D:remove><D:set><D:prop><X:marker>contaminated</X:marker></D:prop></D:set></X:command-extension></D:propertyupdate>`)
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", state.target, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 command-extensions", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.21 command-extensions returned HTTP %d, want 207", response.Status)
		return strictXMLExtensionFailure, nil
	}
	target, ok := strictXMLExtensionTargetResponse(t, "19b.21 command-extensions", state.target, response)
	if !ok {
		return strictXMLExtensionFailure, nil
	}
	for _, property := range []struct {
		space string
		local string
	}{{testNamespace, "marker"}, {testNamespace, "dead"}} {
		if strictXMLExtensionProperty(target, property.space, property.local, 200) == nil {
			t.Errorf("19b.21 command-extensions omitted successful %s property", property.local)
			return strictXMLExtensionFailure, nil
		}
	}
	actual, result, err := strictXMLExtensionReadDead(ctx, state)
	if err != nil || result != strictXMLExtensionSuccess {
		return result, err
	}
	expected, err := strictXMLExtensionExpectedDead()
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	if actual != expected {
		t.Errorf("19b.21 dead property XML changed during command processing")
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunPropfind(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="propfind-extensions" X:command-attr="ignore"><D:prop X:prop-attr="ignore"><X:marker X:property-attr="ignore"/><D:resourcetype></D:resourcetype><D:allprop><D:displayname/></D:allprop></D:prop><X:command-extension><D:allprop/><D:prop><D:displayname/></D:prop></X:command-extension></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 propfind-extensions", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.21 propfind-extensions returned HTTP %d, want 207", response.Status)
		return strictXMLExtensionFailure, nil
	}
	target, ok := strictXMLExtensionTargetResponse(t, "19b.21 propfind-extensions", state.target, response)
	if !ok {
		return strictXMLExtensionFailure, nil
	}
	marker := strictXMLExtensionProperty(target, testNamespace, "marker", 200)
	if marker == nil || strictXMLExtensionText(marker) != "stable" {
		t.Errorf("19b.21 propfind-extensions marker = %q, want stable", strictXMLExtensionText(marker))
		return strictXMLExtensionFailure, nil
	}
	if strictXMLExtensionProperty(target, davNamespace, "resourcetype", 200) == nil {
		t.Errorf("19b.21 propfind-extensions omitted DAV:resourcetype")
		return strictXMLExtensionFailure, nil
	}
	if strictXMLExtensionProperty(target, davNamespace, "displayname", 200) != nil || strictXMLExtensionProperty(target, davNamespace, "allprop", 200) != nil {
		t.Errorf("19b.21 propfind-extensions processed unexpected elements or their children")
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunPropname(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="propname-extension"><D:propname/><X:leave-out>*marker*</X:leave-out></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 propname-extension", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.21 propname-extension returned HTTP %d, want 207", response.Status)
		return strictXMLExtensionFailure, nil
	}
	target, ok := strictXMLExtensionTargetResponse(t, "19b.21 propname-extension", state.target, response)
	if !ok {
		return strictXMLExtensionFailure, nil
	}
	for _, property := range []struct {
		space string
		local string
	}{{testNamespace, "marker"}, {davNamespace, "resourcetype"}} {
		node := strictXMLExtensionProperty(target, property.space, property.local, 200)
		if node == nil {
			t.Errorf("19b.21 propname-extension omitted %s", property.local)
			return strictXMLExtensionFailure, nil
		}
		if strictXMLExtensionText(node) != "" || strictXMLExtensionHasChild(node) {
			t.Errorf("19b.21 propname-extension returned a value for %s", property.local)
			return strictXMLExtensionFailure, nil
		}
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunEmpty(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	before, err := strictAlreadyCapture(ctx, t, state.base.root, state.target)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="empty-after-extension"><X:expired-props><D:propname/></X:expired-props></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 empty-after-extension", response)
	if response.Status != http.StatusBadRequest {
		t.Errorf("19b.21 empty-after-extension returned HTTP %d, want 400", response.Status)
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionPreserve(ctx, state, "empty-after-extension", before)
}

func strictXMLExtensionRunPI(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	before, err := strictAlreadyCapture(ctx, t, state.base.root, state.target)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="processing-instruction"><?caldavtest ignore?><D:prop><D:resourcetype/></D:prop></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 processing-instruction", response)
	switch response.Status {
	case http.StatusMultiStatus:
		target, ok := strictXMLExtensionTargetResponse(t, "19b.21 processing-instruction", state.target, response)
		if !ok {
			return strictXMLExtensionFailure, nil
		}
		if strictXMLExtensionProperty(target, davNamespace, "resourcetype", 200) == nil {
			t.Errorf("19b.21 processing-instruction omitted DAV:resourcetype")
			return strictXMLExtensionFailure, nil
		}
		t.Notef("19b.21 processing instruction was ignored")
	case http.StatusBadRequest, http.StatusForbidden:
		t.Notef("SHOULD: processing instruction was rejected with HTTP %d instead of being ignored", response.Status)
	default:
		t.Errorf("19b.21 processing-instruction returned HTTP %d", response.Status)
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionPreserve(ctx, state, "processing-instruction", before)
}

func strictXMLExtensionRunDTD(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	before, err := strictAlreadyCapture(ctx, t, state.base.root, state.target)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><!DOCTYPE D:propfind [<!ELEMENT D:propfind EMPTY><!ELEMENT D:prop (#PCDATA)>]><D:propfind xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="dynamic-dtd"><D:prop><D:resourcetype/></D:prop></D:propfind>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", state.target, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 dynamic-dtd", response)
	switch response.Status {
	case http.StatusMultiStatus:
		target, ok := strictXMLExtensionTargetResponse(t, "19b.21 dynamic-dtd", state.target, response)
		if !ok {
			return strictXMLExtensionFailure, nil
		}
		if strictXMLExtensionProperty(target, davNamespace, "resourcetype", 200) == nil {
			t.Errorf("19b.21 dynamic-dtd omitted DAV:resourcetype")
			return strictXMLExtensionFailure, nil
		}
		t.Notef("19b.21 dynamic DTD was not validated")
		return strictXMLExtensionPreserve(ctx, state, "dynamic-dtd", before)
	case http.StatusBadRequest, http.StatusForbidden, http.StatusUnsupportedMediaType:
		t.Notef("reduced coverage: request DTD was refused with HTTP %d; black-box validation cannot be distinguished from DTD rejection", response.Status)
		return strictXMLExtensionPreserve(ctx, state, "dynamic-dtd", before)
	default:
		t.Errorf("19b.21 dynamic-dtd returned HTTP %d", response.Status)
		return strictXMLExtensionFailure, nil
	}
}

func strictXMLExtensionRunIllegalDisplayname(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	before, err := strictAlreadyCapture(ctx, t, state.base.root, state.target)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	beforeName, beforePresent, _, result, err := strictXMLExtensionReadDisplayname(ctx, state, "illegal-before")
	if err != nil || result != strictXMLExtensionSuccess {
		return result, err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="` + testNamespace + `" X:probe="illegal-displayname"><D:set><D:prop><D:displayname>bad<X:child>contaminate</X:child>name</D:displayname></D:prop></D:set></D:propertyupdate>`)
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", state.target, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 illegal-displayname", response)
	if response.Status == http.StatusMultiStatus {
		target, ok := strictXMLExtensionTargetResponse(t, "19b.21 illegal-displayname", state.target, response)
		if !ok {
			return strictXMLExtensionFailure, nil
		}
		if !strictXMLExtensionPropertyRejected(target, davNamespace, "displayname") {
			t.Errorf("19b.21 illegal-displayname propstats do not consistently reject the property with 4xx")
			return strictXMLExtensionFailure, nil
		}
	} else if response.Status < 400 || response.Status >= 500 {
		t.Errorf("19b.21 illegal-displayname returned HTTP %d, want rejection", response.Status)
		return strictXMLExtensionFailure, nil
	}
	if result, err := strictXMLExtensionPreserve(ctx, state, "illegal-displayname", before); err != nil || result != strictXMLExtensionSuccess {
		return result, err
	}
	afterName, afterPresent, _, result, err := strictXMLExtensionReadDisplayname(ctx, state, "illegal-after")
	if err != nil || result != strictXMLExtensionSuccess {
		return result, err
	}
	if beforePresent != afterPresent || beforeName != afterName {
		t.Errorf("19b.21 illegal-displayname changed DAV:displayname from %q/%t to %q/%t", beforeName, beforePresent, afterName, afterPresent)
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunEntity(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	t := state.base.t
	path := state.base.root + "/entity.xml"
	state.base.generated = append(state.base.generated, path)
	t.Fixtures.Track(path)
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><X:document xmlns:X="` + testNamespace + `" xmlns:D="DAV:" X:attr="entity">before<D:propfind><D:allprop/></D:propfind><X:empty></X:empty><X:empty-self/>after</X:document>`)
	response, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	state.probes++
	strictNoteStatus(t, "19b.21 xml-entity", response)
	if response.Status != http.StatusCreated {
		switch response.Status {
		case http.StatusForbidden, http.StatusConflict, http.StatusUnsupportedMediaType:
			t.Notef("reduced coverage: XML entity PUT returned HTTP %d", response.Status)
			return strictXMLExtensionReduced, nil
		default:
			t.Errorf("19b.21 xml-entity PUT returned HTTP %d, want 201", response.Status)
			return strictXMLExtensionFailure, nil
		}
	}
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictXMLExtensionFailure, err
	}
	if get.Status != http.StatusOK || !bytes.Equal(get.Body, body) {
		t.Errorf("19b.21 xml-entity GET returned HTTP %d with changed XML entity body", get.Status)
		return strictXMLExtensionFailure, nil
	}
	mediaType, _, err := mime.ParseMediaType(get.Headers.Get("Content-Type"))
	if err != nil || mediaType != "application/xml" && mediaType != "text/xml" && !strings.HasSuffix(mediaType, "+xml") {
		t.Errorf("19b.21 xml-entity Content-Type = %q, want XML", get.Headers.Get("Content-Type"))
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func strictXMLExtensionRunResponseValue(ctx context.Context, state *strictXMLExtensionState) (strictXMLExtensionResult, error) {
	value, present, extended, result, err := strictXMLExtensionReadDisplayname(ctx, state, "response-value-final")
	if err != nil || result != strictXMLExtensionSuccess {
		return result, err
	}
	state.probes++
	if extended {
		state.base.t.Notef("SHOULD: unexpected DAV:displayname value content was ignored for client processing")
	}
	if present != state.displaynamePresent || value != state.displayname {
		state.base.t.Errorf("19b.21 response-value changed DAV:displayname from %q/%t to %q/%t", state.displayname, state.displaynamePresent, value, present)
		return strictXMLExtensionFailure, nil
	}
	return strictXMLExtensionSuccess, nil
}

func runStrictXMLExtension(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-21")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictXMLExtensionState{base: base}
	defer func() {
		runErr = errors.Join(runErr, strictAlreadyCleanup(ctx, base))
	}()
	if err := t.Fixtures.MKCOL(ctx, base.root); err != nil {
		return err
	}
	base.rootCreated = true
	if err := putText(ctx, t, base.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	base.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, base.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	base.baseline, err = strictAlreadyCapture(ctx, t, base.root, base.sentinel)
	if err != nil {
		return err
	}
	state.target = base.root + "/target.txt"
	if err := putText(ctx, t, state.target, "xml-target"); err != nil {
		return err
	}
	base.generated = append(base.generated, state.target)
	if !strictSetDeadProperty(ctx, t, state.target, "marker", "stable") {
		return fmt.Errorf("set target marker")
	}
	var result strictXMLExtensionResult
	state.displayname, state.displaynamePresent, _, result, err = strictXMLExtensionReadDisplayname(ctx, state, "baseline")
	if err != nil {
		return err
	}
	if result == strictXMLExtensionFailure {
		return nil
	}
	scenarios := []struct {
		label string
		run   func(context.Context, *strictXMLExtensionState) (strictXMLExtensionResult, error)
	}{
		{"command-extensions", strictXMLExtensionRunCommand},
		{"propfind-extensions", strictXMLExtensionRunPropfind},
		{"propname-extension", strictXMLExtensionRunPropname},
		{"empty-after-extension", strictXMLExtensionRunEmpty},
		{"processing-instruction", strictXMLExtensionRunPI},
		{"dynamic-dtd", strictXMLExtensionRunDTD},
		{"illegal-displayname", strictXMLExtensionRunIllegalDisplayname},
		{"xml-entity", strictXMLExtensionRunEntity},
		{"response-value", strictXMLExtensionRunResponseValue},
	}
	for _, scenario := range scenarios {
		result, err := scenario.run(ctx, state)
		if err != nil {
			return err
		}
		if result == strictXMLExtensionFailure {
			return nil
		}
		if result == strictXMLExtensionReduced {
			t.Notef("reduced coverage: %s scenario was not fully exercised", scenario.label)
		}
	}
	t.Notef("completed XML extension and DTD matrix with %d scenarios", state.probes)
	return nil
}
