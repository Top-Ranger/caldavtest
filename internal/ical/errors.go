package ical

import "errors"

var (
	errEmpty       = errors.New("ical: empty payload")
	errNoCRLF      = errors.New("ical: missing CRLF line endings")
	errBareLF      = errors.New("ical: bare LF line ending")
	errLineTooLong = errors.New("ical: content line exceeds 75 octets without folding")
	errEmptyLine   = errors.New("ical: empty content line")
)
