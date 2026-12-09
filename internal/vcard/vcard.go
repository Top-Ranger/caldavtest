package vcard

import (
	"bytes"
	"errors"
	"strings"
)

var (
	errEmpty     = errors.New("vcard: empty payload")
	errNoCRLF    = errors.New("vcard: missing CRLF line endings")
	errNoVersion = errors.New("vcard: missing VERSION")
	errNoFN      = errors.New("vcard: missing FN")
)

func Validate(data []byte) error {
	if len(data) == 0 {
		return errEmpty
	}
	if !bytes.Contains(data, []byte("\r\n")) {
		return errNoCRLF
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
