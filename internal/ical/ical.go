package ical

import (
	"bytes"
	"regexp"
)

type Component struct {
	Name  string
	Props map[string]string
}

var bareLF = regexp.MustCompile(`[^\r]\n`)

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
