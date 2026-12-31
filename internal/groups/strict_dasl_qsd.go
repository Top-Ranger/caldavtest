package groups

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLQSDCaseID = "19f.5-dasl-query-schema-discovery"
const strictDASLXMLSchema = "http://www.w3.org/2001/XMLSchema"
const strictDASLXMLSchemaInstance = "http://www.w3.org/2001/XMLSchema-instance"
const strictDASLXMLNamespace = "http://www.w3.org/XML/1998/namespace"

type strictDASLProperty struct {
	name       strictPrincipalSearchProperty
	datatype   *strictXMLNode
	searchable bool
	selectable bool
	sortable   bool
	caseless   bool
	anyOther   bool
}

type strictDASLOperator struct {
	name        strictPrincipalSearchProperty
	operands    []string
	allowPCData bool
}

type strictDASLSchema struct {
	properties []strictDASLProperty
	operators  []strictDASLOperator
}

type strictDASLValue struct {
	status int
	node   *strictXMLNode
}

type strictDASLFixture struct {
	path   string
	body   string
	values map[string]strictDASLValue
}

type strictDASLResult struct {
	order     []string
	responses map[string]*strictXMLNode
}

type strictDASLRun struct {
	t          *harness.T
	root       string
	fixtures   []strictDASLFixture
	properties []strictDASLProperty
	full       int
	reduced    int
}

func strictDASLPropertyKey(space, local string) string {
	return strictPrincipalSearchKey(space, local)
}

func strictDASLPath(path string) string {
	href := strictHrefPath(path)
	if !strings.HasPrefix(href, "/") {
		href = "/" + href
	}
	return href
}

func strictDASLPropertyName(node *strictXMLNode) strictPrincipalSearchProperty {
	prefix := "X"
	if node.Name.Space == davNamespace {
		prefix = "D"
	}
	return strictPrincipalSearchProperty{space: node.Name.Space, local: node.Name.Local, prefix: prefix}
}

func strictDASLPropertyXML(property strictDASLProperty) string {
	return `<D:prop>` + strictPrincipalSearchEmptyProperty(property.name) + `</D:prop>`
}

func strictDASLHeaderGrammars(values []string) ([]string, error) {
	seen := map[string]bool{}
	var grammars []string
	for _, value := range values {
		for index := 0; index < len(value); {
			for index < len(value) && (value[index] == ' ' || value[index] == '\t' || value[index] == ',') {
				index++
			}
			if index == len(value) {
				break
			}
			if value[index] != '<' {
				return nil, fmt.Errorf("DASL header expects coded URLs")
			}
			end := strings.IndexByte(value[index+1:], '>')
			if end < 0 {
				return nil, fmt.Errorf("DASL header has an unterminated coded URL")
			}
			end += index + 1
			raw := strings.TrimSpace(value[index+1 : end])
			parsed, err := url.Parse(raw)
			if raw == "" || err != nil || !parsed.IsAbs() || strings.ContainsAny(raw, " \t\r\n") {
				return nil, fmt.Errorf("DASL header contains an invalid grammar URI")
			}
			if !seen[raw] {
				seen[raw] = true
				grammars = append(grammars, raw)
			}
			index = end + 1
			for index < len(value) && (value[index] == ' ' || value[index] == '\t') {
				index++
			}
			if index < len(value) && value[index] != ',' {
				return nil, fmt.Errorf("DASL header has data outside coded URLs")
			}
		}
	}
	return grammars, nil
}

func strictDASLResolveHREF(cl *client.Client, response *client.Response, raw string) (string, error) {
	base := cl.Base()
	if response.URL != nil {
		base = response.URL.String()
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	reference, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	resolved := baseURL.ResolveReference(reference)
	rootURL, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(resolved.Scheme, rootURL.Scheme) || !strings.EqualFold(resolved.Host, rootURL.Host) {
		return "", fmt.Errorf("cross-origin response href was not dereferenced: %w", fixtures.ErrUnsupported)
	}
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.User != nil || resolved.RawQuery != "" || resolved.ForceQuery || resolved.Fragment != "" || resolved.Path == "" {
		return "", fmt.Errorf("unsafe response href")
	}
	return resolved.EscapedPath(), nil
}

func strictDASLSingleResponse(cl *client.Client, response *client.Response, path string) (*strictXMLNode, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("response root is not DAV:multistatus")
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return nil, fmt.Errorf("response count = %d, want exactly one", len(responses))
	}
	target := responses[0]
	hrefs := strictXMLChildren(target, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return nil, fmt.Errorf("response requires one nonempty DAV:href")
	}
	resolved, err := strictDASLResolveHREF(cl, response, strictXMLText(hrefs[0]))
	if err != nil {
		return nil, err
	}
	if strictDASLPath(resolved) != strictDASLPath(path) {
		return nil, fmt.Errorf("response href %q does not match %q", resolved, path)
	}
	return target, nil
}

func strictDASLParseGrammarSet(target *strictXMLNode) (bool, bool, error) {
	grammarSet := strictXMLProperty(target, davNamespace, "supported-query-grammar-set", http.StatusOK)
	methodSet := strictXMLProperty(target, davNamespace, "supported-method-set", http.StatusOK)
	basic := false
	search := false
	if grammarSet != nil {
		for _, supported := range strictXMLChildren(grammarSet, davNamespace, "supported-query-grammar") {
			grammar := strictXMLFirst(supported, davNamespace, "grammar")
			if grammar == nil || len(grammar.Children) == 0 {
				return false, false, fmt.Errorf("supported-query-grammar requires a grammar element")
			}
			for _, child := range grammar.Children[1:] {
				if child.Name.Space == davNamespace {
					return false, false, fmt.Errorf("grammar has an invalid DAV child %s", child.Name.Local)
				}
			}
			name := grammar.Children[0].Name
			if name.Space == davNamespace && name.Local == "basicsearch" {
				basic = true
			}
		}
	}
	if methodSet != nil {
		for _, method := range strictXMLChildren(methodSet, davNamespace, "supported-method") {
			for _, attr := range method.Attr {
				if attr.Name.Space == "" && attr.Name.Local == "name" && strings.EqualFold(attr.Value, "SEARCH") {
					search = true
				}
			}
		}
	}
	return basic, search, nil
}

func strictDASLLiteralEmptyXML(node *strictXMLNode) bool {
	return node != nil && len(node.Children) == 0 && strings.TrimSpace(node.Text) == ""
}

func strictDASLEmptyXML(node *strictXMLNode) bool {
	if node == nil || strings.TrimSpace(node.Text) != "" {
		return false
	}
	for _, child := range node.Children {
		if child.Name.Space == davNamespace {
			return false
		}
	}
	return true
}

func strictDASLParsePropdesc(node *strictXMLNode) ([]strictDASLProperty, error) {
	counts := map[string]int{}
	for _, child := range node.Children {
		if child.Name.Space != davNamespace {
			continue
		}
		switch child.Name.Local {
		case "prop", "any-other-property", "datatype", "searchable", "selectable", "sortable", "caseless":
			counts[child.Name.Local]++
		default:
			return nil, fmt.Errorf("propdesc has unknown DAV element %s", child.Name.Local)
		}
	}
	for _, name := range []string{"prop", "any-other-property", "datatype", "searchable", "selectable", "sortable", "caseless"} {
		if counts[name] > 1 {
			return nil, fmt.Errorf("propdesc contains %d %s descriptions", counts[name], name)
		}
	}
	if counts["prop"]+counts["any-other-property"] != 1 {
		return nil, fmt.Errorf("propdesc requires exactly one prop or any-other-property")
	}
	for _, name := range []string{"searchable", "selectable", "sortable", "caseless"} {
		if counts[name] == 1 && !strictDASLEmptyXML(strictXMLFirst(node, davNamespace, name)) {
			return nil, fmt.Errorf("propdesc %s must be empty", name)
		}
	}
	var datatype *strictXMLNode
	if counts["datatype"] == 1 {
		datatype = strictXMLFirst(node, davNamespace, "datatype")
		if len(datatype.Children) == 0 {
			return nil, fmt.Errorf("datatype requires an XML element")
		}
		for _, child := range datatype.Children {
			if child.Name.Space == davNamespace {
				return nil, fmt.Errorf("datatype has an invalid DAV child %s", child.Name.Local)
			}
		}
	}
	capability := func(name string) bool { return counts[name] == 1 }
	if counts["any-other-property"] == 1 {
		if !strictDASLEmptyXML(strictXMLFirst(node, davNamespace, "any-other-property")) {
			return nil, fmt.Errorf("any-other-property must be empty")
		}
		return []strictDASLProperty{{datatype: datatype, searchable: capability("searchable"), selectable: capability("selectable"), sortable: capability("sortable"), caseless: capability("caseless"), anyOther: true}}, nil
	}
	prop := strictXMLFirst(node, davNamespace, "prop")
	var properties []strictDASLProperty
	for _, child := range prop.Children {
		if !strictDASLLiteralEmptyXML(child) {
			return nil, fmt.Errorf("propdesc property %s must be empty", child.Name.Local)
		}
		properties = append(properties, strictDASLProperty{
			name: strictDASLPropertyName(child), datatype: datatype, searchable: capability("searchable"),
			selectable: capability("selectable"), sortable: capability("sortable"), caseless: capability("caseless"),
		})
	}
	if len(properties) == 0 {
		return nil, fmt.Errorf("propdesc prop is empty")
	}
	return properties, nil
}

func strictDASLParseOperator(node *strictXMLNode) (strictDASLOperator, error) {
	if len(node.Children) == 0 {
		return strictDASLOperator{}, fmt.Errorf("opdesc omitted its operator")
	}
	operator := node.Children[0]
	if !strictDASLLiteralEmptyXML(operator) {
		return strictDASLOperator{}, fmt.Errorf("opdesc operator must be empty")
	}
	if operator.Name.Space == davNamespace && strings.HasPrefix(operator.Name.Local, "operand-") {
		return strictDASLOperator{}, fmt.Errorf("opdesc omitted its operator")
	}
	result := strictDASLOperator{name: strictDASLPropertyName(operator)}
	for _, attr := range node.Attr {
		if attr.Name.Space != "" || attr.Name.Local != "allow-pcdata" {
			continue
		}
		switch attr.Value {
		case "yes":
			result.allowPCData = true
		case "no":
		default:
			return strictDASLOperator{}, fmt.Errorf("opdesc has invalid allow-pcdata %q", attr.Value)
		}
	}
	for _, operand := range node.Children[1:] {
		if operand.Name.Space != davNamespace {
			continue
		}
		if !strictDASLEmptyXML(operand) {
			return strictDASLOperator{}, fmt.Errorf("opdesc has an invalid operand")
		}
		switch operand.Name.Local {
		case "operand-property", "operand-literal", "operand-typed-literal":
			result.operands = append(result.operands, operand.Name.Local)
		default:
			return strictDASLOperator{}, fmt.Errorf("opdesc has unknown operand %s", operand.Name.Local)
		}
	}
	return result, nil
}

func strictDASLParseSchema(target *strictXMLNode) (strictDASLSchema, error) {
	querySchemas := strictXMLChildren(target, davNamespace, "query-schema")
	if len(querySchemas) != 1 {
		return strictDASLSchema{}, fmt.Errorf("QSD response requires exactly one DAV:query-schema")
	}
	querySchema := querySchemas[0]
	var schemas []*strictXMLNode
	for _, child := range querySchema.Children {
		if child.Name.Space != davNamespace {
			continue
		}
		if child.Name.Local != "basicsearchschema" {
			return strictDASLSchema{}, fmt.Errorf("query-schema has unknown DAV element %s", child.Name.Local)
		}
		schemas = append(schemas, child)
	}
	if len(schemas) != 1 {
		return strictDASLSchema{}, fmt.Errorf("QSD response requires exactly one basicsearchschema")
	}
	var sections []string
	for _, child := range schemas[0].Children {
		if child.Name.Space != davNamespace {
			continue
		}
		switch child.Name.Local {
		case "properties", "operators":
			sections = append(sections, child.Name.Local)
		default:
			return strictDASLSchema{}, fmt.Errorf("basicsearchschema has unknown DAV element %s", child.Name.Local)
		}
	}
	if len(sections) != 2 || sections[0] != "properties" || sections[1] != "operators" {
		return strictDASLSchema{}, fmt.Errorf("basicsearchschema requires ordered properties and operators elements")
	}
	propertiesNode := strictXMLFirst(schemas[0], davNamespace, "properties")
	operatorsNode := strictXMLFirst(schemas[0], davNamespace, "operators")
	var schema strictDASLSchema
	for _, node := range propertiesNode.Children {
		if node.Name.Space != davNamespace {
			continue
		}
		if node.Name.Local != "propdesc" {
			return strictDASLSchema{}, fmt.Errorf("properties has unknown DAV element %s", node.Name.Local)
		}
		properties, err := strictDASLParsePropdesc(node)
		if err != nil {
			return strictDASLSchema{}, err
		}
		schema.properties = append(schema.properties, properties...)
	}
	for _, node := range operatorsNode.Children {
		if node.Name.Space != davNamespace {
			continue
		}
		if node.Name.Local != "opdesc" {
			return strictDASLSchema{}, fmt.Errorf("operators has unknown DAV element %s", node.Name.Local)
		}
		operator, err := strictDASLParseOperator(node)
		if err != nil {
			return strictDASLSchema{}, err
		}
		schema.operators = append(schema.operators, operator)
	}
	return schema, nil
}

func strictDASLQuerySchemaBody(root string) []byte {
	href := strictDASLPath(root)
	if !strings.HasPrefix(href, "/") {
		href = "/" + href
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:query-schema-discovery xmlns:D="DAV:"><D:basicsearch><D:from><D:scope><D:href>` + xmlEsc(href) + `</D:href><D:depth>infinity</D:depth></D:scope></D:from></D:basicsearch></D:query-schema-discovery>`)
}

func strictDASLErrorHas(body []byte, local string) bool {
	root, err := strictParseXML(body)
	return err == nil && root != nil && root.Name.Space == davNamespace && root.Name.Local == "error" && strictXMLFirst(root, davNamespace, local) != nil
}

func strictDASLDiscover(ctx context.Context, t *harness.T, root string) (strictDASLSchema, bool, error) {
	label := "19f.5 discovery"
	options, err := t.Fixtures.Options(ctx, root)
	if err != nil {
		return strictDASLSchema{}, false, err
	}
	if options.Status < 200 || options.Status >= 300 {
		t.Errorf("%s OPTIONS returned HTTP %d", label, options.Status)
	}
	if !strictHeaderToken(options.Headers, "Allow", "SEARCH") {
		t.Errorf("%s OPTIONS omitted SEARCH from Allow", label)
	}
	grammars, err := strictDASLHeaderGrammars(options.Headers.Values("DASL"))
	if err != nil {
		t.Errorf("%s: %v", label, err)
	}
	basicHeader := false
	for _, grammar := range grammars {
		if grammar == "DAV:basicsearch" {
			basicHeader = true
		}
	}
	if !basicHeader {
		t.Errorf("%s DASL omitted DAV:basicsearch", label)
	}
	props := []string{"<D:supported-query-grammar-set/>", "<D:supported-method-set/>"}
	response, err := t.Fixtures.Request(ctx, "PROPFIND", root, dav.PropfindBody(false, props...), map[string]string{"Depth": "0"})
	if err != nil {
		return strictDASLSchema{}, false, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLSchema{}, false, fmt.Errorf("grammar PROPFIND returned HTTP %d", response.Status)
	}
	target, err := strictDASLSingleResponse(t.Client, response, root)
	if err != nil {
		return strictDASLSchema{}, false, err
	}
	basicProperty, searchMethod, err := strictDASLParseGrammarSet(target)
	if err != nil {
		t.Errorf("%s: %v", label, err)
	}
	grammarProperty := strictXMLProperty(target, davNamespace, "supported-query-grammar-set", http.StatusOK)
	methodProperty := strictXMLProperty(target, davNamespace, "supported-method-set", http.StatusOK)
	requiredProperties := t.Feats.HasVersioning || t.Feats.HasACL
	if grammarProperty == nil {
		if requiredProperties {
			t.Errorf("%s omitted required supported-query-grammar-set", label)
		} else {
			t.Notef("%s supported-query-grammar-set is absent on a plain DASL resource", label)
		}
	} else if !basicProperty {
		t.Errorf("%s supported-query-grammar-set omitted DAV:basicsearch", label)
	}
	if methodProperty == nil {
		if requiredProperties {
			t.Errorf("%s omitted required supported-method-set", label)
		} else {
			t.Notef("%s supported-method-set is absent on a plain DASL resource", label)
		}
	} else if requiredProperties && !searchMethod {
		t.Errorf("%s supported-method-set omitted SEARCH", label)
	}
	qsd, err := t.Fixtures.Request(ctx, "SEARCH", root, strictDASLQuerySchemaBody(root), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictDASLSchema{}, false, err
	}
	if qsd.Status != http.StatusMultiStatus {
		if qsd.Status >= 400 && qsd.Status <= 599 && strictDASLErrorHas(qsd.Body, "search-grammar-discovery-supported") {
			return strictDASLSchema{}, false, nil
		}
		t.Errorf("%s QSD returned HTTP %d without search-grammar-discovery-supported", label, qsd.Status)
		return strictDASLSchema{}, false, nil
	}
	target, err = strictDASLSingleResponse(t.Client, qsd, root)
	if err != nil {
		return strictDASLSchema{}, false, err
	}
	status := strictXMLText(strictXMLFirst(target, davNamespace, "status"))
	if status == "" {
		t.Errorf("%s QSD response omitted DAV:status", label)
	} else if code, err := dav.StatusCode(status); err != nil || code != http.StatusOK {
		t.Errorf("%s QSD response status = %q, want 200", label, status)
	}
	schema, err := strictDASLParseSchema(target)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return strictDASLSchema{}, false, err
	}
	return schema, true, nil
}

func strictDASLResponseValue(target *strictXMLNode, property strictDASLProperty) (strictDASLValue, error) {
	var result strictDASLValue
	matches := 0
	for _, propstat := range strictXMLChildren(target, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if prop == nil {
			continue
		}
		for _, child := range prop.Children {
			if child.Name.Space != property.name.space || child.Name.Local != property.name.local {
				continue
			}
			matches++
			code, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
			if err != nil {
				return strictDASLValue{}, err
			}
			result = strictDASLValue{status: code, node: child}
		}
	}
	if matches != 1 {
		return strictDASLValue{}, fmt.Errorf("property %s occurred %d times, want exactly one", property.name.local, matches)
	}
	return result, nil
}

func strictDASLReadBaseline(ctx context.Context, t *harness.T, paths []string, bodies map[string]string, schema strictDASLSchema) ([]strictDASLFixture, error) {
	properties := map[string]strictDASLProperty{}
	for _, property := range schema.properties {
		if !property.anyOther {
			properties[strictPrincipalSearchPropertyKey(property.name)] = property
		}
	}
	for _, name := range []strictPrincipalSearchProperty{{space: davNamespace, local: "displayname", prefix: "D"}, {space: davNamespace, local: "getcontentlength", prefix: "D"}} {
		key := strictPrincipalSearchPropertyKey(name)
		if _, ok := properties[key]; !ok {
			properties[key] = strictDASLProperty{name: name}
		}
	}
	ordered := make([]strictDASLProperty, 0, len(properties))
	for _, property := range properties {
		ordered = append(ordered, property)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return strictPrincipalSearchPropertyKey(ordered[i].name) < strictPrincipalSearchPropertyKey(ordered[j].name)
	})
	var fixturesOut []strictDASLFixture
	for _, path := range paths {
		props := make([]string, 0, len(ordered))
		for _, property := range ordered {
			props = append(props, strictPrincipalSearchEmptyProperty(property.name))
		}
		response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props...), map[string]string{"Depth": "0"})
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusMultiStatus {
			return nil, fmt.Errorf("baseline PROPFIND %s returned HTTP %d", path, response.Status)
		}
		target, err := strictDASLSingleResponse(t.Client, response, path)
		if err != nil {
			return nil, err
		}
		fixture := strictDASLFixture{path: strictDASLPath(path), body: bodies[path], values: map[string]strictDASLValue{}}
		for _, property := range ordered {
			value, err := strictDASLResponseValue(target, property)
			if err != nil {
				return nil, fmt.Errorf("baseline %s: %w", path, err)
			}
			fixture.values[strictPrincipalSearchPropertyKey(property.name)] = value
			if property.name.space == davNamespace && property.name.local == "getcontentlength" {
				if value.status != http.StatusOK || strictXMLText(value.node) != strconv.Itoa(len(fixture.body)) {
					return nil, fmt.Errorf("baseline %s getcontentlength does not match its %d-byte body", path, len(fixture.body))
				}
			}
		}
		fixturesOut = append(fixturesOut, fixture)
	}
	return fixturesOut, nil
}

func strictDASLPatchDisplayname(ctx context.Context, t *harness.T, path, value string) (bool, error) {
	property := `<D:displayname xmlns:D="DAV:" xml:lang="en">` + xmlEsc(value) + `</D:displayname>`
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", path, dav.PropPatchSetBody(property), nil)
	if err != nil {
		return false, err
	}
	if response.Status >= 400 && response.Status < 500 {
		t.Notef("19f.5 displayname fixture on %s was refused with HTTP %d; string setup is reduced", path, response.Status)
		return false, nil
	}
	if response.Status == http.StatusMultiStatus {
		target, err := strictDASLSingleResponse(t.Client, response, path)
		if err != nil {
			return false, err
		}
		value, err := strictDASLResponseValue(target, strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: "displayname", prefix: "D"}})
		if err != nil {
			return false, err
		}
		if value.status >= 200 && value.status < 300 {
			return true, nil
		}
		if value.status >= 400 && value.status < 500 {
			t.Notef("19f.5 displayname fixture on %s was refused with propstat HTTP %d; string setup is reduced", path, value.status)
			return false, nil
		}
		return false, fmt.Errorf("displayname PROPPATCH propstat returned HTTP %d", value.status)
	}
	if response.Status >= 200 && response.Status < 300 {
		return true, nil
	}
	return false, fmt.Errorf("displayname PROPPATCH returned HTTP %d", response.Status)
}

func strictDASLFilesWhere(inner string) string {
	return `<D:and><D:not><D:is-collection/></D:not>` + inner + `</D:and>`
}

func strictDASLSearch(ctx context.Context, run *strictDASLRun, selectXML, where, orderby string) (strictDASLResult, error) {
	body := basicsearchSelect(selectXML, strings.TrimPrefix(run.root, "/"), where, orderby, 0)
	response, err := daslSend(ctx, run.t, run.root, body)
	if err != nil {
		return strictDASLResult{}, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLResult{}, fmt.Errorf("SEARCH returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLResult{}, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictDASLResult{}, fmt.Errorf("SEARCH response root is not DAV:multistatus")
	}
	result := strictDASLResult{responses: map[string]*strictXMLNode{}}
	for _, target := range strictXMLChildren(root, davNamespace, "response") {
		hrefs := strictXMLChildren(target, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return strictDASLResult{}, fmt.Errorf("SEARCH response requires one nonempty href")
		}
		resolved, err := strictDASLResolveHREF(run.t.Client, response, strictXMLText(hrefs[0]))
		if err != nil {
			return strictDASLResult{}, err
		}
		path := strictDASLPath(resolved)
		if result.responses[path] != nil {
			return strictDASLResult{}, fmt.Errorf("SEARCH returned duplicate href %s", path)
		}
		if status := strictXMLText(strictXMLFirst(target, davNamespace, "status")); status != "" {
			code, err := dav.StatusCode(status)
			if err != nil || code < 200 || code >= 300 {
				return strictDASLResult{}, fmt.Errorf("SEARCH response %s has status %q", path, status)
			}
		}
		result.order = append(result.order, path)
		result.responses[path] = target
	}
	return result, nil
}

func strictDASLRequireSet(result strictDASLResult, want map[string]bool) error {
	if len(result.responses) != len(want) {
		return fmt.Errorf("SEARCH returned %d responses, want %d", len(result.responses), len(want))
	}
	for path := range want {
		if result.responses[path] == nil {
			return fmt.Errorf("SEARCH omitted %s", path)
		}
	}
	for path := range result.responses {
		if !want[path] {
			return fmt.Errorf("SEARCH returned unexpected href %s", path)
		}
	}
	return nil
}

func strictDASLFixtureSet(fixtures []strictDASLFixture) map[string]bool {
	result := map[string]bool{}
	for _, fixture := range fixtures {
		result[fixture.path] = true
	}
	return result
}

func strictDASLValueOf(fixture strictDASLFixture, property strictDASLProperty) strictDASLValue {
	return fixture.values[strictPrincipalSearchPropertyKey(property.name)]
}

func strictDASLSimpleValues(fixtures []strictDASLFixture, property strictDASLProperty, nonempty bool) (map[string]string, bool) {
	values := map[string]string{}
	usable := true
	defined := 0
	for _, fixture := range fixtures {
		value := strictDASLValueOf(fixture, property)
		if value.status != http.StatusOK {
			continue
		}
		if value.node == nil || len(value.node.Children) != 0 {
			usable = false
			continue
		}
		text := strictXMLText(value.node)
		if nonempty && text == "" {
			usable = false
			continue
		}
		values[fixture.path] = text
		defined++
	}
	return values, usable && defined != 0
}

func strictDASLMatchingSet(fixtures []strictDASLFixture, values map[string]string, literal string, caseless bool) map[string]bool {
	result := map[string]bool{}
	for _, fixture := range fixtures {
		value, ok := values[fixture.path]
		if !ok {
			continue
		}
		if value == literal || caseless && strings.EqualFold(value, literal) {
			result[fixture.path] = true
		}
	}
	return result
}

func strictDASLDatatypeMatchingSet(fixtures []strictDASLFixture, values map[string]string, property strictDASLProperty, literal string) (map[string]bool, bool) {
	result := map[string]bool{}
	for _, fixture := range fixtures {
		value, ok := values[fixture.path]
		if !ok {
			continue
		}
		comparison, ok := strictDASLCompare(property, value, literal)
		if !ok {
			return nil, false
		}
		if comparison == 0 {
			result[fixture.path] = true
		}
	}
	return result, true
}

func strictDASLSwapCase(value string) string {
	upper := strings.ToUpper(value)
	if upper != value {
		return upper
	}
	return strings.ToLower(value)
}

func strictDASLASCII(value string) bool {
	for _, r := range value {
		if r > 127 {
			return false
		}
	}
	return true
}

func (run *strictDASLRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.5 reduced: "+format, args...)
}

func strictDASLDatatype(property strictDASLProperty) (string, string, bool) {
	if property.datatype == nil {
		return strictDASLXMLSchema, "string", false
	}
	datatype := property.datatype.Children[0]
	return datatype.Name.Space, datatype.Name.Local, true
}

func strictDASLIntegerType(local string) bool {
	switch local {
	case "integer", "nonNegativeInteger", "nonPositiveInteger", "negativeInteger", "positiveInteger", "unsignedLong", "unsignedInt", "unsignedShort", "unsignedByte", "long", "int", "short", "byte":
		return true
	}
	return false
}

func strictDASLStringType(space, local string, present bool) (bool, bool) {
	if !present {
		return true, true
	}
	if space != strictDASLXMLSchema {
		return false, false
	}
	switch local {
	case "string", "normalizedString", "token", "language", "Name", "NCName", "NMTOKEN", "NMTOKENS", "ID", "IDREF", "ENTITY":
		return true, true
	case "boolean", "decimal", "float", "double", "integer", "nonNegativeInteger", "nonPositiveInteger", "negativeInteger", "positiveInteger", "unsignedLong", "unsignedInt", "unsignedShort", "unsignedByte", "long", "int", "short", "byte", "date", "dateTime", "time", "duration", "gYear", "gYearMonth", "gMonth", "gMonthDay", "gDay":
		return false, true
	}
	return false, false
}

func strictDASLValidateDatatype(property strictDASLProperty) (bool, error) {
	space, local, present := strictDASLDatatype(property)
	stringType, known := strictDASLStringType(space, local, present)
	if property.caseless && present && known && !stringType {
		return false, fmt.Errorf("caseless is advertised for non-string datatype %s", local)
	}
	key := strictPrincipalSearchPropertyKey(property.name)
	if present && key == strictDASLPropertyKey(davNamespace, "getcontentlength") && (space != strictDASLXMLSchema || !strictDASLIntegerType(local)) {
		return false, fmt.Errorf("getcontentlength datatype hint %s does not match its integer values", local)
	}
	if present && key == strictDASLPropertyKey(davNamespace, "displayname") && known && !stringType {
		return false, fmt.Errorf("displayname datatype hint %s does not match its string values", local)
	}
	return !present || known, nil
}

func strictDASLCompare(property strictDASLProperty, left, right string) (int, bool) {
	key := strictPrincipalSearchPropertyKey(property.name)
	space, local, present := strictDASLDatatype(property)
	if key == strictDASLPropertyKey(davNamespace, "getcontentlength") {
		leftValue, leftOK := new(big.Int).SetString(left, 10)
		rightValue, rightOK := new(big.Int).SetString(right, 10)
		if !leftOK || !rightOK {
			return 0, false
		}
		return leftValue.Cmp(rightValue), true
	}
	if key != strictDASLPropertyKey(davNamespace, "displayname") && present {
		stringType, known := strictDASLStringType(space, local, present)
		if !known {
			return 0, false
		}
		if !stringType {
			switch {
			case strictDASLIntegerType(local), local == "decimal", local == "float", local == "double", local == "boolean", local == "dateTime", local == "date":
			default:
				return 0, false
			}
		}
	}
	if key != strictDASLPropertyKey(davNamespace, "displayname") && present && space == strictDASLXMLSchema {
		switch {
		case strictDASLIntegerType(local):
			leftValue, leftOK := new(big.Int).SetString(left, 10)
			rightValue, rightOK := new(big.Int).SetString(right, 10)
			if !leftOK || !rightOK {
				return 0, false
			}
			return leftValue.Cmp(rightValue), true
		case local == "decimal" || local == "float" || local == "double":
			leftValue, leftOK := new(big.Float).SetPrec(256).SetString(left)
			rightValue, rightOK := new(big.Float).SetPrec(256).SetString(right)
			if !leftOK || !rightOK {
				return 0, false
			}
			return leftValue.Cmp(rightValue), true
		case local == "boolean":
			values := map[string]int{"false": 0, "0": 0, "true": 1, "1": 1}
			leftValue, leftOK := values[left]
			rightValue, rightOK := values[right]
			if !leftOK || !rightOK {
				return 0, false
			}
			return leftValue - rightValue, true
		case local == "dateTime":
			leftValue, leftErr := time.Parse(time.RFC3339, left)
			rightValue, rightErr := time.Parse(time.RFC3339, right)
			if leftErr != nil || rightErr != nil {
				return 0, false
			}
			return leftValue.Compare(rightValue), true
		case local == "date":
			leftValue, leftErr := time.Parse("2006-01-02", left)
			rightValue, rightErr := time.Parse("2006-01-02", right)
			if leftErr != nil || rightErr != nil {
				return 0, false
			}
			return leftValue.Compare(rightValue), true
		}
	}
	if property.caseless {
		left = strings.ToLower(left)
		right = strings.ToLower(right)
	}
	return strings.Compare(left, right), true
}

func strictDASLProbeSearchable(ctx context.Context, run *strictDASLRun, property strictDASLProperty) error {
	values, ok := strictDASLSimpleValues(run.fixtures, property, true)
	if !ok {
		run.reduce("property %s has no simple nonempty searchable baseline", property.name.local)
		return nil
	}
	usable, err := strictDASLValidateDatatype(property)
	if err != nil {
		return err
	}
	if !usable {
		run.reduce("property %s has an unknown caseless datatype", property.name.local)
		return nil
	}
	var literal string
	for _, fixture := range run.fixtures {
		if value, ok := values[fixture.path]; ok {
			literal = value
			break
		}
	}
	if property.caseless {
		ascii := true
		for _, value := range values {
			ascii = ascii && strictDASLASCII(value)
		}
		if !ascii {
			run.reduce("property %s has non-ASCII caseless baselines", property.name.local)
			return nil
		}
		swapped := strictDASLSwapCase(literal)
		if swapped == literal {
			run.reduce("property %s has no case variation for a caseless probe", property.name.local)
		} else {
			literal = swapped
		}
	}
	where := `<D:eq>` + strictDASLPropertyXML(property) + `<D:literal>` + xmlEsc(literal) + `</D:literal></D:eq>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
	if err != nil {
		return err
	}
	want, comparable := strictDASLDatatypeMatchingSet(run.fixtures, values, property, literal)
	if !comparable {
		run.reduce("property %s datatype %s cannot compare its searchable baseline", property.name.local, strictDASLDatatypeName(property))
		return nil
	}
	if len(want) == 0 {
		return fmt.Errorf("searchable control for %s unexpectedly has an empty expected set", property.name.local)
	}
	if err := strictDASLRequireSet(result, want); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLProbeSelectable(ctx context.Context, run *strictDASLRun, property strictDASLProperty) error {
	if _, err := strictDASLValidateDatatype(property); err != nil {
		return err
	}
	defined := false
	for _, fixture := range run.fixtures {
		if strictDASLValueOf(fixture, property).status == http.StatusOK {
			defined = true
			break
		}
	}
	if !defined {
		run.reduce("property %s is undefined on every selectable fixture", property.name.local)
		return nil
	}
	result, err := strictDASLSearch(ctx, run, strictDASLPropertyXML(property), `<D:not><D:is-collection/></D:not>`, "")
	if err != nil {
		return err
	}
	if err := strictDASLRequireSet(result, strictDASLFixtureSet(run.fixtures)); err != nil {
		return err
	}
	for _, fixture := range run.fixtures {
		baseline := strictDASLValueOf(fixture, property)
		actual, err := strictDASLResponseValue(result.responses[fixture.path], property)
		if err != nil {
			return err
		}
		if actual.status != baseline.status {
			return fmt.Errorf("selectable %s on %s returned HTTP %d, baseline HTTP %d", property.name.local, fixture.path, actual.status, baseline.status)
		}
		if actual.status == http.StatusOK && !strictNotificationXMLEqual(actual.node, baseline.node) {
			return fmt.Errorf("selectable %s on %s changed value", property.name.local, fixture.path)
		}
	}
	run.full++
	return nil
}

func strictDASLProbeSortable(ctx context.Context, run *strictDASLRun, property strictDASLProperty) error {
	values, ok := strictDASLSimpleValues(run.fixtures, property, false)
	if !ok || len(values) != len(run.fixtures) {
		run.reduce("property %s has undefined or structured sortable baselines", property.name.local)
		return nil
	}
	usable, err := strictDASLValidateDatatype(property)
	if err != nil {
		return err
	}
	if !usable {
		run.reduce("property %s has an unknown caseless datatype", property.name.local)
		return nil
	}
	if property.caseless {
		for _, value := range values {
			if !strictDASLASCII(value) {
				run.reduce("property %s has non-ASCII caseless ordering", property.name.local)
				return nil
			}
		}
	}
	for _, fixture := range run.fixtures {
		for _, other := range run.fixtures {
			if _, ok := strictDASLCompare(property, values[fixture.path], values[other.path]); !ok {
				run.reduce("property %s datatype %s cannot order its baseline values", property.name.local, strictDASLDatatypeName(property))
				return nil
			}
		}
	}
	order := `<D:order>` + strictDASLPropertyXML(property) + `<D:ascending/></D:order>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, `<D:not><D:is-collection/></D:not>`, order)
	if err != nil {
		return err
	}
	if err := strictDASLRequireSet(result, strictDASLFixtureSet(run.fixtures)); err != nil {
		return err
	}
	for index := 1; index < len(result.order); index++ {
		left := values[result.order[index-1]]
		right := values[result.order[index]]
		comparison, ok := strictDASLCompare(property, left, right)
		if !ok {
			return fmt.Errorf("sortable %s returned values that cannot be compared", property.name.local)
		}
		if comparison > 0 {
			return fmt.Errorf("sortable %s returned descending values %q before %q", property.name.local, left, right)
		}
	}
	run.full++
	return nil
}

func strictDASLDatatypeName(property strictDASLProperty) string {
	space, local, _ := strictDASLDatatype(property)
	return space + local
}

func strictDASLBasisProperty(run *strictDASLRun, like bool) (strictDASLProperty, map[string]string, string, bool) {
	for _, property := range run.properties {
		if property.anyOther {
			continue
		}
		if like {
			space, local, present := strictDASLDatatype(property)
			stringType, known := strictDASLStringType(space, local, present)
			if !known || !stringType || strictPrincipalSearchPropertyKey(property.name) == strictDASLPropertyKey(davNamespace, "getcontentlength") {
				continue
			}
		}
		values, ok := strictDASLSimpleValues(run.fixtures, property, true)
		if !ok {
			continue
		}
		for _, fixture := range run.fixtures {
			literal, ok := values[fixture.path]
			if !ok || like && strings.ContainsAny(literal, "%_") {
				continue
			}
			return property, values, literal, true
		}
	}
	return strictDASLProperty{}, nil, "", false
}

func strictDASLTypedLiteral(property strictDASLProperty, value string) string {
	space, local, _ := strictDASLDatatype(property)
	prefix := "ns"
	if space == strictDASLXMLSchema {
		prefix = "xs"
	}
	return `<D:typed-literal xmlns:D="DAV:" xmlns:xsi="` + strictDASLXMLSchemaInstance + `" xmlns:` + prefix + `="` + xmlEsc(space) + `" xsi:type="` + prefix + `:` + xmlEsc(local) + `">` + xmlEsc(value) + `</D:typed-literal>`
}

func strictDASLProbeLike(ctx context.Context, run *strictDASLRun, operator strictDASLOperator) error {
	if len(operator.operands) != 2 || operator.operands[0] != "operand-property" || operator.operands[1] != "operand-literal" && operator.operands[1] != "operand-typed-literal" {
		return fmt.Errorf("like opdesc has unsupported operands %v", operator.operands)
	}
	property, values, literal, ok := strictDASLBasisProperty(run, true)
	if !ok {
		run.reduce("like has no simple literal baseline without pattern metacharacters")
		return nil
	}
	operand := `<D:literal>` + xmlEsc(literal) + `</D:literal>`
	if operator.operands[1] == "operand-typed-literal" {
		operand = strictDASLTypedLiteral(property, literal)
	}
	where := `<D:like>` + strictDASLPropertyXML(property) + operand + `</D:like>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
	if err != nil {
		return err
	}
	want := strictDASLMatchingSet(run.fixtures, values, literal, property.caseless)
	if len(want) == 0 {
		return fmt.Errorf("like control unexpectedly has an empty expected set")
	}
	if err := strictDASLRequireSet(result, want); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLProbeContains(ctx context.Context, run *strictDASLRun, operator strictDASLOperator) error {
	if !operator.allowPCData {
		return fmt.Errorf("contains opdesc does not allow its required character data")
	}
	if len(operator.operands) != 0 {
		return fmt.Errorf("contains opdesc has nonstandard operands %v", operator.operands)
	}
	var needle string
	want := map[string]bool{}
	for _, fixture := range run.fixtures {
		if fixture.body == "" {
			continue
		}
		unique := true
		for _, other := range run.fixtures {
			if other.path != fixture.path && strings.Contains(other.body, fixture.body) {
				unique = false
				break
			}
		}
		if unique {
			needle = fixture.body
			want[fixture.path] = true
			break
		}
	}
	if needle == "" {
		run.reduce("contains has no unique content baseline")
		return nil
	}
	where := `<D:contains>` + xmlEsc(needle) + `</D:contains>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
	if err != nil {
		return err
	}
	if err := strictDASLRequireSet(result, want); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLLanguageBasis(run *strictDASLRun) (strictDASLProperty, map[string]string, bool) {
	for _, property := range run.properties {
		if property.anyOther {
			continue
		}
		values := map[string]string{}
		for _, fixture := range run.fixtures {
			value := strictDASLValueOf(fixture, property)
			if value.status != http.StatusOK || value.node == nil {
				continue
			}
			if language := strictXMLAttr(value.node, strictDASLXMLNamespace, "lang"); language != "" {
				values[fixture.path] = language
			}
		}
		if len(values) != 0 {
			return property, values, true
		}
	}
	return strictDASLProperty{}, nil, false
}

func strictDASLProbeLanguageDefined(ctx context.Context, run *strictDASLRun, operator strictDASLOperator) error {
	if len(operator.operands) != 1 || operator.operands[0] != "operand-property" {
		return fmt.Errorf("language-defined opdesc has unsupported operands %v", operator.operands)
	}
	property, languages, ok := strictDASLLanguageBasis(run)
	if !ok {
		run.reduce("language-defined has no xml:lang baseline")
		return nil
	}
	where := `<D:language-defined>` + strictDASLPropertyXML(property) + `</D:language-defined>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for path := range languages {
		want[path] = true
	}
	if err := strictDASLRequireSet(result, want); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLProbeLanguageMatches(ctx context.Context, run *strictDASLRun, operator strictDASLOperator) error {
	if len(operator.operands) != 2 || operator.operands[0] != "operand-property" || operator.operands[1] != "operand-literal" && operator.operands[1] != "operand-typed-literal" {
		return fmt.Errorf("language-matches opdesc has unsupported operands %v", operator.operands)
	}
	property, languages, ok := strictDASLLanguageBasis(run)
	if !ok {
		run.reduce("language-matches has no xml:lang baseline")
		return nil
	}
	var literal string
	for _, fixture := range run.fixtures {
		if value, ok := languages[fixture.path]; ok {
			literal = value
			break
		}
	}
	operand := `<D:literal>` + xmlEsc(literal) + `</D:literal>`
	if operator.operands[1] == "operand-typed-literal" {
		usable, err := strictDASLValidateDatatype(property)
		if err != nil {
			return err
		}
		if !usable {
			run.reduce("language-matches property %s has an unknown datatype", property.name.local)
			return nil
		}
		operand = strictDASLTypedLiteral(property, literal)
	}
	where := `<D:language-matches>` + strictDASLPropertyXML(property) + operand + `</D:language-matches>`
	result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for path, language := range languages {
		if strings.EqualFold(language, literal) || strings.HasPrefix(strings.ToLower(language), strings.ToLower(literal)+"-") {
			want[path] = true
		}
	}
	if len(want) == 0 {
		return fmt.Errorf("language-matches control unexpectedly has an empty expected set")
	}
	if err := strictDASLRequireSet(result, want); err != nil {
		return err
	}
	run.full++
	return nil
}

func strictDASLProbeIsDefined(ctx context.Context, run *strictDASLRun, operator strictDASLOperator) error {
	if len(operator.operands) != 1 || operator.operands[0] != "operand-property" {
		return fmt.Errorf("is-defined opdesc has unsupported operands %v", operator.operands)
	}
	for _, property := range run.properties {
		want := map[string]bool{}
		for _, fixture := range run.fixtures {
			if strictDASLValueOf(fixture, property).status == http.StatusOK {
				want[fixture.path] = true
			}
		}
		if len(want) == 0 {
			continue
		}
		where := `<D:is-defined>` + strictDASLPropertyXML(property) + `</D:is-defined>`
		result, err := strictDASLSearch(ctx, run, `<D:allprop/>`, strictDASLFilesWhere(where), "")
		if err != nil {
			return err
		}
		if err := strictDASLRequireSet(result, want); err != nil {
			return err
		}
		run.full++
		return nil
	}
	run.reduce("is-defined has no defined property baseline")
	return nil
}

func strictDASLProbeOperators(ctx context.Context, run *strictDASLRun, operators []strictDASLOperator) error {
	for _, operator := range operators {
		if operator.name.space != davNamespace {
			run.reduce("extension operator %s requires implementation-specific semantics", operator.name.local)
			continue
		}
		var err error
		switch operator.name.local {
		case "like":
			err = strictDASLProbeLike(ctx, run, operator)
		case "contains":
			err = strictDASLProbeContains(ctx, run, operator)
		case "language-defined":
			err = strictDASLProbeLanguageDefined(ctx, run, operator)
		case "language-matches":
			err = strictDASLProbeLanguageMatches(ctx, run, operator)
		case "is-defined":
			err = strictDASLProbeIsDefined(ctx, run, operator)
		default:
			run.reduce("operator %s is assigned to the later basicsearch matrices", operator.name.local)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func strictDASLReduceError(err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return harness.NotApplicablef("19f.5 %v", err)
	}
	return err
}

func strictDASLProbeError(t *harness.T, label string, err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return harness.NotApplicablef("19f.5 %s: %v", label, err)
	}
	t.Errorf("%s: %v", label, err)
	return err
}

func strictDASLRunProperties(schema strictDASLSchema) []strictDASLProperty {
	properties := append([]strictDASLProperty(nil), schema.properties...)
	seen := map[string]bool{}
	for _, property := range properties {
		seen[strictPrincipalSearchPropertyKey(property.name)] = true
	}
	for _, name := range []strictPrincipalSearchProperty{{space: davNamespace, local: "displayname", prefix: "D"}, {space: davNamespace, local: "getcontentlength", prefix: "D"}} {
		if !seen[strictPrincipalSearchPropertyKey(name)] {
			properties = append(properties, strictDASLProperty{name: name})
		}
	}
	return properties
}

func strictDASLRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	baseline := strictLiveMembers(ctx, t, home, "19f.5 original home")
	if baseline == nil {
		return fmt.Errorf("19f.5 original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-qsd-sentinel.txt")
	sentinelBody := "strict-dasl-qsd-sentinel"
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.5 sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != sentinelBody {
				t.Errorf("19f.5 unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.5 explicit cleanup: %v", errs)
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.5 restored home"); !strictHrefSetEqual(members, baseline) {
			t.Errorf("19f.5 restored home members = %v, want original %v", members, baseline)
		}
	}()
	if err := putText(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	sentinelCreated = true
	root := mkDavCol(ctx, t, "strict-dasl-qsd")
	paths := []string{root + "/a.txt", root + "/b.txt"}
	bodies := map[string]string{paths[0]: "xx", paths[1]: "yyyyyyyyyy"}
	for _, path := range paths {
		if err := putText(ctx, t, path, bodies[path]); err != nil {
			return err
		}
		response, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if response.Status != http.StatusOK || string(response.Body) != bodies[path] {
			return fmt.Errorf("19f.5 fixture GET %s returned HTTP %d with changed content", path, response.Status)
		}
	}
	accepted := map[string]bool{}
	for index, path := range paths {
		value := "Beta"
		if index == 1 {
			value = "alpha"
		}
		ok, err := strictDASLPatchDisplayname(ctx, t, path, value)
		if err != nil {
			return err
		}
		accepted[path] = ok
	}
	expectedMembers := append(append([]string(nil), baseline...), strictDASLPath(sentinel), strictDASLPath(root))
	if members := strictLiveMembers(ctx, t, home, "19f.5 generated home"); !strictHrefSetEqual(members, expectedMembers) {
		t.Errorf("19f.5 generated home members = %v, want %v", members, expectedMembers)
		return fmt.Errorf("19f.5 generated home membership differs")
	}
	schema, supported, err := strictDASLDiscover(ctx, t, root)
	if err != nil {
		return strictDASLReduceError(err)
	}
	if !supported {
		return harness.NotApplicablef("19f.5 query schema discovery is not supported")
	}
	fixtureState, err := strictDASLReadBaseline(ctx, t, paths, bodies, schema)
	if err != nil {
		return strictDASLReduceError(err)
	}
	for index, fixture := range fixtureState {
		if !accepted[paths[index]] {
			continue
		}
		property := strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: "displayname", prefix: "D"}}
		value := strictDASLValueOf(fixture, property)
		want := "Beta"
		if index == 1 {
			want = "alpha"
		}
		if value.status != http.StatusOK || strictXMLText(value.node) != want || strictXMLAttr(value.node, strictDASLXMLNamespace, "lang") != "en" {
			t.Errorf("19f.5 accepted displayname patch on %s was not preserved", fixture.path)
			return fmt.Errorf("19f.5 displayname patch verification failed")
		}
	}
	run := &strictDASLRun{t: t, root: root, fixtures: fixtureState, properties: strictDASLRunProperties(schema)}
	for _, property := range schema.properties {
		if property.anyOther {
			run.reduce("any-other-property has no specific positive fixture")
			continue
		}
		label := "19f.5 property " + property.name.local
		if property.searchable {
			if err := strictDASLProbeSearchable(ctx, run, property); err != nil {
				return strictDASLProbeError(t, label+" searchable", err)
			}
		}
		if property.selectable {
			if err := strictDASLProbeSelectable(ctx, run, property); err != nil {
				return strictDASLProbeError(t, label+" selectable", err)
			}
		}
		if property.sortable {
			if err := strictDASLProbeSortable(ctx, run, property); err != nil {
				return strictDASLProbeError(t, label+" sortable", err)
			}
		}
		if property.caseless && !property.searchable && !property.sortable {
			t.Notef("19f.5 %s caseless has no advertised searchable or sortable section to probe", property.name.local)
		}
	}
	if err := strictDASLProbeOperators(ctx, run, schema.operators); err != nil {
		return strictDASLProbeError(t, "19f.5 operators", err)
	}
	if run.full == 0 {
		return harness.NotApplicablef("19f.5 no advertised capability had a usable positive fixture; %d reduced", run.reduced)
	}
	t.Notef("19f.5 verified %d capability/operator probes with %d reduced", run.full, run.reduced)
	return nil
}

func registerStrictDASL(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLQSDCaseID, Group: "strict-dasl", Kind: harness.Positive,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run:        strictDASLRunCase,
		}},
	})
}
