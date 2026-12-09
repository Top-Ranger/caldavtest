package dav

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

type Multistatus struct {
	XMLName   xml.Name   `xml:"multistatus"`
	Responses []Response `xml:"response"`
}

type Response struct {
	Href      string     `xml:"href"`
	Propstats []Propstat `xml:"propstat"`
	Status    string     `xml:"status"`
}

type Propstat struct {
	Prop   Prop   `xml:"prop"`
	Status string `xml:"status"`
}

type Prop struct {
	XMLName  xml.Name `xml:"prop"`
	InnerXML string   `xml:",innerxml"`
}

func ParseMultistatus(body []byte) (*Multistatus, error) {
	var ms Multistatus
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, fmt.Errorf("parse multistatus: %w", err)
	}
	return &ms, nil
}

func PropfindBody(depth string, allprop bool, props ...string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:">`)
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

func CalendarQueryBody(filter string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` +
		`<D:prop><D:getetag/><C:calendar-data/></D:prop>` +
		`<C:filter>` + filter + `</C:filter></calendar-query>`)
}

func AddressbookQueryBody(filter string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` +
		`<D:prop><D:getetag/><C:address-data/></D:prop>` +
		`<C:filter>` + filter + `</C:filter></addressbook-query>`)
}

func SyncCollectionBody(syncToken string, limit int) []byte {
	limitXML := ""
	if limit > 0 {
		limitXML = fmt.Sprintf(`<D:limit><D:nresults>%d</D:nresults></D:limit>`, limit)
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<sync-collection xmlns:D="DAV:">` +
		`<D:sync-token>` + syncToken + `</D:sync-token>` +
		`<D:sync-level>1</D:sync-level>` +
		`<D:prop><D:getetag/><D:resourcetype/></D:prop>` + limitXML +
		`</sync-collection>`)
}

func ReadAll(r io.Reader) ([]byte, error) {
	return io.ReadAll(r)
}
