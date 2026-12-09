package testdata

import "testing"

func TestMustGetGoldenFiles(t *testing.T) {
	for _, name := range []string{
		"ical/valid/event.ics",
		"ical/invalid/bare-lf.ics",
		"vcard/valid/vcard40.vcf",
		"itip/valid/request.ics",
	} {
		if b := MustGet(name); len(b) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}

func TestGetMissing(t *testing.T) {
	if _, err := Get("nope.ics"); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestList(t *testing.T) {
	ics := List("ical/")
	if len(ics) < 5 {
		t.Errorf("List(ical/) = %v, want at least 5 entries", ics)
	}
}
