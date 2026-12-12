package report

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type Reporter interface {
	Write(results *harness.Results, feats *discovery.Features, cfg *config.Config) error
}

func Reporters(kind, out string) []Reporter {
	switch kind {
	case "junit":
		return []Reporter{junit{out: out}}
	case "json":
		return []Reporter{jsonReporter{out: out}}
	default:
		return []Reporter{console{out: out}}
	}
}

var sensitiveHeaders = regexp.MustCompile(`(?i)^(authorization|cookie|www-authenticate|proxy-authorization)$|(?i)(token|secret|api[-_]?key)`)

func sanitizeHeader(h string) string {
	if sensitiveHeaders.MatchString(h) {
		return h + ": <redacted>"
	}
	return h
}

func writer(out string) (io.Writer, func(), error) {
	if out == "" {
		return os.Stdout, func() {}, nil
	}
	f, err := os.Create(out)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { f.Close() }, nil
}

type console struct{ out string }

func (c console) Write(results *harness.Results, feats *discovery.Features, cfg *config.Config) error {
	w, closeFn, err := writer(c.out)
	if err != nil {
		return err
	}
	defer closeFn()
	fmt.Fprintf(w, "server: %s  features: %s\n\n", cfg.Client.Server, FormatFeatures(feats))
	counts := map[harness.Status]int{}
	for _, r := range results.Items {
		counts[r.Status]++
		line := fmt.Sprintf("%-4s %-8s %s", r.Status, r.Case.Group, r.Case.ID)
		if r.Detail != "" {
			line += " — " + strings.ReplaceAll(r.Detail, "\n", " ")
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "total=%d pass=%d fail=%d skip=%d error=%d\n",
		len(results.Items), counts[harness.StatusPass], counts[harness.StatusFail],
		counts[harness.StatusSkip], counts[harness.StatusError])
	return nil
}

type jsonReporter struct{ out string }

func (j jsonReporter) Write(results *harness.Results, feats *discovery.Features, cfg *config.Config) error {
	w, closeFn, err := writer(j.out)
	if err != nil {
		return err
	}
	defer closeFn()
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"results":  toResultJSON(results.Items),
		"features": feats,
	})
}

type junit struct{ out string }

func xmlEscapeString(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (j junit) Write(results *harness.Results, feats *discovery.Features, cfg *config.Config) error {
	w, closeFn, err := writer(j.out)
	if err != nil {
		return err
	}
	defer closeFn()
	fmt.Fprintln(w, `<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintf(w, "<testsuites tests=\"%d\">\n", len(results.Items))
	for _, r := range results.Items {
		fmt.Fprintf(w, "  <testcase classname=\"%s\" name=\"%s\">", xmlEscapeString(r.Case.Group), xmlEscapeString(r.Case.ID))
		switch r.Status {
		case harness.StatusFail:
			fmt.Fprintf(w, "<failure>%s</failure>", xmlEscapeString(r.Detail))
		case harness.StatusError:
			fmt.Fprintf(w, "<error>%s</error>", xmlEscapeString(r.Detail))
		case harness.StatusSkip:
			fmt.Fprintf(w, "<skipped>%s</skipped>", xmlEscapeString(r.Detail))
		}
		fmt.Fprintln(w, "</testcase>")
	}
	fmt.Fprintln(w, "</testsuites>")
	return nil
}
