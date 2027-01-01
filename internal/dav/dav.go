package dav

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Empty struct{}

type Multistatus struct {
	XMLName   xml.Name   `xml:"DAV: multistatus"`
	Responses []Response `xml:"DAV: response"`
	SyncToken string     `xml:"DAV: sync-token"`
}

type Response struct {
	Href      string     `xml:"DAV: href"`
	Propstats []Propstat `xml:"DAV: propstat"`
	Status    string     `xml:"DAV: status"`
}

type Propstat struct {
	Prop   Prop   `xml:"DAV: prop"`
	Status string `xml:"DAV: status"`
}

type Resourcetype struct {
	Collection     *Empty `xml:"collection"`
	Calendar       *Empty `xml:"calendar"`
	Addressbook    *Empty `xml:"addressbook"`
	Principal      *Empty `xml:"principal"`
	ScheduleInbox  *Empty `xml:"schedule-inbox"`
	ScheduleOutbox *Empty `xml:"schedule-outbox"`
}

type Principal struct {
	Href string `xml:"href"`
}

type HomeSet struct {
	Hrefs []string `xml:"href"`
}

type ComponentSet struct {
	Comps []Comp `xml:"comp"`
}

type Comp struct {
	Name string `xml:"name,attr"`
}

type Prop struct {
	XMLName                       xml.Name     `xml:"DAV: prop"`
	InnerXML                      string       `xml:",innerxml"`
	ChildNames                    []xml.Name   `xml:"-"`
	ChildEmpty                    []bool       `xml:"-"`
	ChildTexts                    []string     `xml:"-"`
	Resourcetype                  Resourcetype `xml:"resourcetype"`
	Getetag                       string       `xml:"getetag"`
	Getcontenttype                string       `xml:"getcontenttype"`
	Getcontentlength              int64        `xml:"getcontentlength"`
	Getlastmodified               string       `xml:"getlastmodified"`
	Displayname                   string       `xml:"displayname"`
	SyncToken                     string       `xml:"sync-token"`
	CurrentUserPrincipal          Principal    `xml:"current-user-principal"`
	CalendarHomeSet               HomeSet      `xml:"calendar-home-set"`
	AddressbookHomeSet            HomeSet      `xml:"addressbook-home-set"`
	ScheduleInboxURL              Principal    `xml:"schedule-inbox-URL"`
	ScheduleOutboxURL             Principal    `xml:"schedule-outbox-URL"`
	PrincipalCollectionSet        HomeSet      `xml:"principal-collection-set"`
	CalendarUserAddressSet        HomeSet      `xml:"calendar-user-address-set"`
	SupportedCalendarComponentSet ComponentSet `xml:"supported-calendar-component-set"`
	MaxResourceSize               int64        `xml:"max-resource-size"`
	MinDateTime                   string       `xml:"min-date-time"`
	MaxDateTime                   string       `xml:"max-date-time"`
	MaxInstances                  int64        `xml:"max-instances"`
	CalendarTimezone              string       `xml:"calendar-timezone"`
	CalendarData                  string       `xml:"calendar-data"`
	AddressData                   string       `xml:"address-data"`
	Owner                         Principal    `xml:"owner"`
}

func ParseMultistatus(body []byte) (*Multistatus, error) {
	var ms Multistatus
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, fmt.Errorf("parse multistatus: %w", err)
	}
	root, err := parseXMLNames(body)
	if err != nil {
		return nil, fmt.Errorf("parse multistatus property names: %w", err)
	}
	for i, responseNode := range xmlChildren(root, "DAV:", "response") {
		if i >= len(ms.Responses) {
			break
		}
		for j, propstatNode := range xmlChildren(responseNode, "DAV:", "propstat") {
			if j >= len(ms.Responses[i].Propstats) {
				break
			}
			props := xmlChildren(propstatNode, "DAV:", "prop")
			if len(props) == 0 {
				continue
			}
			for _, child := range props[0].Children {
				ms.Responses[i].Propstats[j].Prop.ChildNames = append(ms.Responses[i].Propstats[j].Prop.ChildNames, child.Name)
				ms.Responses[i].Propstats[j].Prop.ChildEmpty = append(ms.Responses[i].Propstats[j].Prop.ChildEmpty, len(child.Children) == 0 && strings.TrimSpace(child.Text) == "")
				ms.Responses[i].Propstats[j].Prop.ChildTexts = append(ms.Responses[i].Propstats[j].Prop.ChildTexts, child.Text)
			}
		}
	}
	return &ms, nil
}

type xmlNameNode struct {
	Name     xml.Name
	Text     string
	Children []*xmlNameNode
}

func parseXMLNames(body []byte) (*xmlNameNode, error) {
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	var root *xmlNameNode
	var stack []*xmlNameNode
	for {
		tok, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				if len(stack) != 0 {
					return nil, io.ErrUnexpectedEOF
				}
				if root == nil {
					return nil, fmt.Errorf("empty XML document")
				}
				return root, nil
			}
			return nil, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			node := &xmlNameNode{Name: v.Name}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("multiple XML root elements")
				}
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(v)
			} else if strings.TrimSpace(string(v)) != "" {
				return nil, fmt.Errorf("character data outside the XML root")
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected XML end element")
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func xmlChildren(node *xmlNameNode, space, local string) []*xmlNameNode {
	if node == nil {
		return nil
	}
	var out []*xmlNameNode
	for _, child := range node.Children {
		if child.Name.Space == space && child.Name.Local == local {
			out = append(out, child)
		}
	}
	return out
}

func canonHref(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		s = d
	}
	for strings.Contains(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	return strings.TrimSuffix(s, "/")
}

func (ms *Multistatus) Find(href string) *Response {
	want := canonHref(href)
	for i := range ms.Responses {
		if ms.Responses[i].Href == href || canonHref(ms.Responses[i].Href) == want {
			return &ms.Responses[i]
		}
	}
	return nil
}

// FindHrefSuffix finds a response whose href ends with suffix. Percent-
// encoding differences, trailing slashes and duplicate slashes are ignored:
// collections are commonly listed with a trailing slash, fixture paths may
// contain "//", and servers escape characters such as "@" that the fixture
// path leaves literal (RFC 3986 §6.2.2.2).
func (ms *Multistatus) FindHrefSuffix(suffix string) *Response {
	want := canonHref(suffix)
	for i := range ms.Responses {
		if strings.HasSuffix(canonHref(ms.Responses[i].Href), want) {
			return &ms.Responses[i]
		}
	}
	return nil
}

func (p *Prop) HasResourcetype(name string) bool {
	if p == nil {
		return false
	}
	switch name {
	case "collection":
		return p.Resourcetype.Collection != nil
	case "calendar":
		return p.Resourcetype.Calendar != nil
	case "addressbook":
		return p.Resourcetype.Addressbook != nil
	case "principal":
		return p.Resourcetype.Principal != nil
	case "schedule-inbox":
		return p.Resourcetype.ScheduleInbox != nil
	case "schedule-outbox":
		return p.Resourcetype.ScheduleOutbox != nil
	}
	return false
}

var statusHTTPVersion = regexp.MustCompile(`^HTTP/[0-9]+(?:\.[0-9]+)?$`)

func StatusCode(status string) (int, error) {
	fields := strings.Fields(status)
	if len(fields) < 2 || !statusHTTPVersion.MatchString(fields[0]) || len(fields[1]) != 3 {
		return 0, fmt.Errorf("unparseable status line %q", status)
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil || code < 100 || code > 599 {
		return 0, fmt.Errorf("unparseable status line %q", status)
	}
	return code, nil
}

func (r *Response) Prop() *Prop {
	for i := range r.Propstats {
		code, err := StatusCode(r.Propstats[i].Status)
		if err == nil && code == 200 {
			return &r.Propstats[i].Prop
		}
	}
	return nil
}

func PropfindBody(allprop bool, props ...string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:" xmlns:D="DAV:">`)
	if allprop {
		b.WriteString(`<allprop/>`)
	} else {
		b.WriteString(`<prop>`)
		for _, p := range props {
			b.WriteString(p)
		}
		b.WriteString(`</prop>`)
	}
	b.WriteString(`</propfind>`)
	return []byte(b.String())
}

func MkcalendarBody(displayname string, components ...string) []byte {
	componentSet := ""
	if len(components) > 0 {
		comps := ""
		for _, c := range components {
			comps += `<C:comp name="` + c + `"/>`
		}
		componentSet = `<C:supported-calendar-component-set>` + comps + `</C:supported-calendar-component-set>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` +
		`<D:set><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype>` +
		`<D:displayname>` + xmlEscape(displayname) + `</D:displayname>` +
		componentSet +
		`</D:prop></D:set></C:mkcalendar>`)
}

func MkcolAddressbookBody(description string) []byte {
	desc := ""
	if description != "" {
		desc = `<C:addressbook-description>` + xmlEscape(description) + `</C:addressbook-description>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<mkcol xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` +
		`<set><prop><resourcetype><collection/><C:addressbook/></resourcetype>` +
		`<displayname>addrbook</displayname>` + desc + `</prop></set></mkcol>`)
}

func CalendarQueryBody(filter string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` +
		`<D:prop><D:getetag/><C:calendar-data/></D:prop>` +
		`<C:filter>` + filter + `</C:filter></C:calendar-query>`)
}

func CalendarQueryTimeRangeBody(start, end string) []byte {
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT">`
	if start != "" || end != "" {
		filter += `<C:time-range`
		if start != "" {
			filter += ` start="` + start + `"`
		}
		if end != "" {
			filter += ` end="` + end + `"`
		}
		filter += `/>`
	}
	filter += `</C:comp-filter></C:comp-filter>`
	return CalendarQueryBody(filter)
}

func FreeBusyQueryBody(start, end string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<C:free-busy-query xmlns:C="urn:ietf:params:xml:ns:caldav">` +
		`<C:time-range start="` + start + `" end="` + end + `"/></C:free-busy-query>`)
}

func MultigetBody(dataProp string, hrefs []string) []byte {
	return MultigetBodyVersion(dataProp, hrefs, "")
}

func MultigetBodyVersion(dataProp string, hrefs []string, vcardVersion string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	if dataProp == "address-data" {
		b.WriteString(`<C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	} else {
		b.WriteString(`<C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	}
	if dataProp == "address-data" && vcardVersion != "" {
		b.WriteString(`<D:prop><D:getetag/><C:address-data content-type="text/vcard" version="` + vcardVersion + `"/></D:prop>`)
	} else {
		b.WriteString(`<D:prop><D:getetag/><C:` + dataProp + `/></D:prop>`)
	}
	for _, h := range hrefs {
		b.WriteString(`<D:href>` + xmlEscape(h) + `</D:href>`)
	}
	if dataProp == "address-data" {
		b.WriteString(`</C:addressbook-multiget>`)
	} else {
		b.WriteString(`</C:calendar-multiget>`)
	}
	return []byte(b.String())
}

func AddressbookQueryBody(filter string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` +
		`<D:prop><D:getetag/><C:address-data/></D:prop>` +
		`<C:filter>` + filter + `</C:filter></C:addressbook-query>`)
}

func SyncCollectionBody(syncToken string, limit int) []byte {
	limitXML := ""
	if limit > 0 {
		limitXML = fmt.Sprintf(`<D:limit><D:nresults>%d</D:nresults></D:limit>`, limit)
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:sync-collection xmlns:D="DAV:">` +
		`<D:sync-token>` + xmlEscape(syncToken) + `</D:sync-token>` +
		`<D:sync-level>1</D:sync-level>` +
		`<D:prop><D:getetag/><D:resourcetype/></D:prop>` + limitXML +
		`</D:sync-collection>`)
}

func BasicsearchBody(where, orderby string, limit int) []byte {
	limitXML := ""
	if limit > 0 {
		limitXML = fmt.Sprintf(`<D:limit><D:nresults>%d</D:nresults></D:limit>`, limit)
	}
	orderXML := ""
	if orderby != "" {
		orderXML = `<D:orderby><D:order><D:prop><D:displayname/></D:prop><D:ascending/></D:order></D:orderby>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:basicsearch xmlns:D="DAV:">` +
		`<D:select><D:prop><D:displayname/><D:resourcetype/></D:prop></D:select>` +
		`<D:from><D:scope><D:href>/</D:href></D:scope></D:from>` +
		`<D:where>` + where + `</D:where>` + orderXML + limitXML +
		`</D:basicsearch>`)
}

func PropPatchSetBody(props ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<propertyupdate xmlns="DAV:" xmlns:D="DAV:"><set><prop>` + strings.Join(props, "") + `</prop></set></propertyupdate>`)
}

func PropPatchRemoveBody(props ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<propertyupdate xmlns="DAV:" xmlns:D="DAV:"><remove><prop>` + strings.Join(props, "") + `</prop></remove></propertyupdate>`)
}

func LockBody(owner string, timeout int) []byte {
	return lockBody(owner, timeout, "exclusive")
}

func LockBodyShared(owner string, timeout int) []byte {
	return lockBody(owner, timeout, "shared")
}

func lockBody(owner string, timeout int, scope string) []byte {
	// RFC 4918 §9.10.7: the requested timeout is carried in the Timeout
	// request header, not in the lockinfo body, so the parameter is unused.
	_ = timeout
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<lockinfo xmlns="DAV:"><lockscope><` + scope + `/></lockscope><locktype><write/></locktype>` +
		`<owner><href>` + xmlEscape(owner) + `</href></owner>` + `</lockinfo>`)
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

var lockTokenRe = regexp.MustCompile(`(?is)<(?:[A-Za-z0-9_.-]+:)?locktoken\s*>\s*<(?:[A-Za-z0-9_.-]+:)?href\s*>\s*([^<\s]+)\s*<`)

// LockToken extracts the first DAV:locktoken href from a LOCK response body.
// Any Coded-URL scheme is accepted (opaquelocktoken:, urn:uuid:, ...).
func LockToken(body []byte) string {
	m := lockTokenRe.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return string(m[1])
}
