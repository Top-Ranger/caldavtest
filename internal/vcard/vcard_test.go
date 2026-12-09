package vcard

import "testing"

func TestValidateValid(t *testing.T) {
	data := []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nFN:Test User\r\nEND:VCARD\r\n")
	if err := Validate(data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateViolations(t *testing.T) {
	cases := map[string][]byte{
		"empty":      {},
		"bare LF":    []byte("BEGIN:VCARD\nVERSION:4.0\nFN:X\nEND:VCARD\n"),
		"no VERSION": []byte("BEGIN:VCARD\r\nFN:X\r\nEND:VCARD\r\n"),
		"no FN":      []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nEND:VCARD\r\n"),
	}
	for name, data := range cases {
		if err := Validate(data); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}
