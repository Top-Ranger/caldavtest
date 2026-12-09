package dav

import (
	"testing"
)

func TestHasResourcetype(t *testing.T) {
	ms, err := ParseMultistatus([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CR="urn:ietf:params:xml:ns:carddav">
<D:response><D:href>/cal/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>
<D:response><D:href>/ab/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/><CR:addressbook/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>
</D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	cal := ms.Find("/cal/").Prop()
	if !cal.HasResourcetype("calendar") || !cal.HasResourcetype("collection") {
		t.Error("calendar resourcetype not detected")
	}
	if cal.HasResourcetype("addressbook") {
		t.Error("false positive addressbook")
	}
	ab := ms.Find("/ab/").Prop()
	if !ab.HasResourcetype("addressbook") || ab.HasResourcetype("calendar") {
		t.Error("addressbook resourcetype wrong")
	}
	var nilProp *Prop
	if nilProp.HasResourcetype("collection") {
		t.Error("nil prop should be false")
	}
}
