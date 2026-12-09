package ical

import (
	"strings"
	"testing"
	"time"
)

func TestEventBuilder(t *testing.T) {
	start := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	data := Event("uid-1@caldavtest.local", start, end, "Test")
	if err := Validate(data); err != nil {
		t.Fatalf("built event invalid: %v", err)
	}
	for _, want := range []string{"UID:uid-1@caldavtest.local", "DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "SUMMARY:Test"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("event missing %q", want)
		}
	}
}

func TestFold(t *testing.T) {
	long := "X:" + strings.Repeat("a", 200)
	folded := Fold(long)
	for _, line := range strings.Split(folded, "\r\n") {
		if len(line) > 75 {
			t.Errorf("folded line too long: %d", len(line))
		}
	}
}

func TestEventAtDeterministic(t *testing.T) {
	start := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := EventAt("u@x", start, start.Add(time.Hour), "S", stamp)
	b := EventAt("u@x", start, start.Add(time.Hour), "S", stamp)
	if string(a) != string(b) {
		t.Error("EventAt with fixed stamp not deterministic")
	}
	if !strings.Contains(string(a), "DTSTAMP:20260101T000000Z") {
		t.Error("EventAt ignored stamp")
	}
}

func TestTodoBuilder(t *testing.T) {
	if err := Validate(Todo("t-1@caldavtest.local", "todo")); err != nil {
		t.Fatalf("built todo invalid: %v", err)
	}
}

func TestBuiltEventHasNoBlankLines(t *testing.T) {
	start := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	for _, data := range [][]byte{
		Event("u@x", start, start.Add(time.Hour), "S"),
		EventAt("u@x", start, start.Add(time.Hour), "S", start),
		Todo("u@x", "t"),
	} {
		if strings.Contains(string(data), "\r\n\r\n") {
			t.Errorf("built payload contains a blank line: %q", data)
		}
		if err := Validate(data); err != nil {
			t.Errorf("built payload does not validate: %v\n%q", err, data)
		}
	}
}
