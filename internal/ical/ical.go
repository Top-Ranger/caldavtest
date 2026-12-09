package ical

import (
	"bytes"
	"regexp"
	"strings"
	"time"
)

type Property struct {
	Name   string
	Params string
	Value  string
}

func (p Property) line() string {
	if p.Params != "" {
		return p.Name + ";" + p.Params + ":" + p.Value
	}
	return p.Name + ":" + p.Value
}

var bareLF = regexp.MustCompile(`[^\r]\n`)

func Fold(line string) string {
	if len(line) <= 75 {
		return line
	}
	var out []string
	out = append(out, line[:75])
	line = line[75:]
	for len(line) > 74 {
		out = append(out, " "+line[:74])
		line = line[74:]
	}
	if line != "" {
		out = append(out, " "+line)
	}
	result := out[0]
	for _, l := range out[1:] {
		result += "\r\n" + l
	}
	return result
}

func Component(name string, props []Property) []byte {
	lines := []string{"BEGIN:" + name}
	for _, p := range props {
		lines = append(lines, Fold(p.line()))
	}
	lines = append(lines, "END:"+name)
	return Serialize(lines)
}

func Event(uid string, start, end time.Time, summary string) []byte {
	return EventAt(uid, start, end, summary, time.Now())
}

func EventAt(uid string, start, end time.Time, summary string, stamp time.Time) []byte {
	vevent := Component("VEVENT", []Property{
		{Name: "UID", Value: uid},
		{Name: "DTSTAMP", Value: stamp.UTC().Format("20060102T150405Z")},
		{Name: "DTSTART", Value: start.UTC().Format("20060102T150405Z")},
		{Name: "DTEND", Value: end.UTC().Format("20060102T150405Z")},
		{Name: "SUMMARY", Value: summary},
	})
	vcal := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	vcal = append(vcal, strings.Split(string(vevent), "\r\n")...)
	vcal = append(vcal, "END:VCALENDAR")
	return Serialize(vcal)
}

func Todo(uid string, summary string) []byte {
	vtodo := Component("VTODO", []Property{
		{Name: "UID", Value: uid},
		{Name: "DTSTAMP", Value: time.Now().UTC().Format("20060102T150405Z")},
		{Name: "SUMMARY", Value: summary},
	})
	vcal := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	vcal = append(vcal, strings.Split(string(vtodo), "\r\n")...)
	vcal = append(vcal, "END:VCALENDAR")
	return Serialize(vcal)
}

func Validate(data []byte) error {
	if len(data) == 0 {
		return errEmpty
	}
	if !bytes.Contains(data, []byte("\r\n")) {
		return errNoCRLF
	}
	if bareLF.Match(data) {
		return errBareLF
	}
	for _, line := range bytes.Split(data, []byte("\r\n")) {
		if len(line) > 75 {
			return errLineTooLong
		}
	}
	return nil
}

func Serialize(lines []string) []byte {
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	return b.Bytes()
}
