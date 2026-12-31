package ical

import (
	"bytes"
	"regexp"
	"sort"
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

// SplitLines splits a serialized component/event into content lines, dropping
// the empty element produced by the trailing CRLF.
func SplitLines(s string) []string {
	parts := strings.Split(s, "\r\n")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts
}

// Unfold reverses RFC 5545 §3.1 line folding: continuation lines (starting
// with a space or tab) are joined to their predecessor.
func Unfold(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(out) > 0 {
			out[len(out)-1] += line[1:]
			continue
		}
		out = append(out, line)
	}
	return out
}

// EqualUnordered reports whether two content-line documents (iCalendar or
// vCard) are semantically equal: same multiset of unfolded content lines.
// RFC 5545 §3.6 and RFC 6350 §3.3 do not assign significance to the order of
// properties or components, so a server may reorder them on storage.
func EqualUnordered(a, b []byte) bool {
	la := Unfold(string(a))
	lb := Unfold(string(b))
	if len(la) != len(lb) {
		return false
	}
	sort.Strings(la)
	sort.Strings(lb)
	for i := range la {
		if la[i] != lb[i] {
			return false
		}
	}
	return true
}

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

// Nest inserts complete child components inside a complete parent component
// (as returned by Component), before the parent's closing END line.
func Nest(parent []byte, children ...[]byte) []byte {
	lines := SplitLines(string(parent))
	if len(lines) == 0 {
		return parent
	}
	end := lines[len(lines)-1]
	out := append([]string{}, lines[:len(lines)-1]...)
	for _, c := range children {
		out = append(out, SplitLines(string(c))...)
	}
	return Serialize(append(out, end))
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
	vcal = append(vcal, SplitLines(string(vevent))...)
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
	vcal = append(vcal, SplitLines(string(vtodo))...)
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
	if bareLF.Match(data) || bytes.HasPrefix(data, []byte("\n")) {
		return errBareLF
	}
	trimmed := bytes.TrimSuffix(data, []byte("\r\n"))
	for _, line := range bytes.Split(trimmed, []byte("\r\n")) {
		if len(line) == 0 {
			return errEmptyLine
		}
		if len(line) > 75 {
			return errLineTooLong
		}
	}
	return nil
}

func Serialize(lines []string) []byte {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	return b.Bytes()
}
