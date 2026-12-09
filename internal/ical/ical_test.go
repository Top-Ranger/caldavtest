package ical

import "testing"

func TestValidateValid(t *testing.T) {
	data := Serialize([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "END:VCALENDAR"})
	if err := Validate(data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateViolations(t *testing.T) {
	cases := map[string][]byte{
		"empty":    {},
		"bare LF":  []byte("BEGIN:VCALENDAR\nEND:VCALENDAR\n"),
		"line >75": append(Serialize([]string{"BEGIN:VEVENT"}), []byte("X-LONG:"+string(make([]byte, 100))+"\r\n")...),
	}
	for name, data := range cases {
		if err := Validate(data); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestSerializeUsesCRLF(t *testing.T) {
	out := Serialize([]string{"A", "B"})
	if string(out) != "A\r\nB\r\n" {
		t.Errorf("got %q", out)
	}
}
