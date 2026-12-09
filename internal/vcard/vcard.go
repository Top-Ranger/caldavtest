package vcard

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	errEmpty     = errors.New("vcard: empty payload")
	errNoCRLF    = errors.New("vcard: missing CRLF line endings")
	errBareLF    = errors.New("vcard: bare LF line ending")
	errNoVersion = errors.New("vcard: missing VERSION")
	errNoFN      = errors.New("vcard: missing FN")
)

var bareLF = regexp.MustCompile(`[^\r]\n`)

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
	text := string(data)
	if !strings.Contains(text, "VERSION:") {
		return errNoVersion
	}
	if !strings.Contains(text, "FN:") {
		return errNoFN
	}
	return nil
}

func Card(version, fn, email, uid string) []byte {
	if uid == "" {
		uid = fmt.Sprintf("%d@caldavtest.local", time.Now().UnixNano())
	}
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:" + version,
		"UID:" + uid,
		"FN:" + fn,
	}
	if email != "" {
		lines = append(lines, "EMAIL;TYPE=work:"+email)
	}
	lines = append(lines, "END:VCARD")
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	return b.Bytes()
}
