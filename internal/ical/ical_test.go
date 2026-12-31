package ical

import (
	"strings"
	"testing"
)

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

func TestValidateRejectsEmptyLine(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\n\r\nEND:VCALENDAR\r\n")
	if err := Validate(data); err == nil {
		t.Error("expected error for empty content line")
	}
}

func TestValidateDetectsLeadingBareLF(t *testing.T) {
	if err := Validate([]byte("\nBEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")); err == nil {
		t.Error("expected error for leading bare LF")
	}
}

func TestSplitLinesDropsTrailingEmpty(t *testing.T) {
	parts := SplitLines("A\r\nB\r\n")
	if len(parts) != 2 || parts[0] != "A" || parts[1] != "B" {
		t.Errorf("SplitLines = %q", parts)
	}
}

func TestUnfoldSerializeRoundTripDoesNotAddBlankLines(t *testing.T) {
	want := "A\r\nB\r\n"
	got := []byte(want)
	for i := 0; i < 3; i++ {
		got = Serialize(Unfold(string(got)))
	}
	if string(got) != want {
		t.Fatalf("round trip = %q, want %q", got, want)
	}
	if joined := strings.Join(Unfold(want), "\r\n"); joined != want {
		t.Fatalf("Join(Unfold()) = %q, want %q", joined, want)
	}
}
