package report

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func WriteLogFile(path string, results *harness.Results, feats *discovery.Features, cfg *config.Config, exchanges []client.LoggedExchange) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := func(format string, args ...any) {
		fmt.Fprintf(f, format+"\n", args...)
	}
	w("# caldavtest run log %s", time.Now().UTC().Format(time.RFC3339))
	w("server: %s", cfg.Client.Server)
	w("user: %s", cfg.Client.User)
	w("seed: %d", cfg.Seed)
	w("")
	w("## features")
	tokens := make([]string, 0, len(feats.DAVTokens))
	for t := range feats.DAVTokens {
		tokens = append(tokens, t)
	}
	sort.Strings(tokens)
	w("DAV: %s", strings.Join(tokens, ", "))
	w("current-user-principal: %s", feats.CurrentPrincipal)
	w("calendar-home-set: %s", strings.Join(feats.CalendarHomeSet, ", "))
	w("addressbook-home-set: %s", strings.Join(feats.AddressbookHomeSet, ", "))
	w("schedule-inbox: %s", feats.ScheduleInboxURL)
	w("schedule-outbox: %s", feats.ScheduleOutboxURL)
	w("")
	w("## results")
	for _, r := range results.Snapshot() {
		line := fmt.Sprintf("%-5s %-10s %s", r.Status, r.Case.Group, r.Case.ID)
		if r.Detail != "" {
			line += " — " + strings.ReplaceAll(r.Detail, "\n", " ")
		}
		w("%s (%s)", line, r.Duration.Round(time.Millisecond))
	}
	if cleanupErrors := results.CleanupErrors(); len(cleanupErrors) != 0 {
		w("")
		w("## cleanup errors")
		for _, cleanupErr := range cleanupErrors {
			w("%s", cleanupErr)
		}
	}
	w("")
	w("## http exchanges (sanitized)")
	for i, ex := range exchanges {
		w("--- exchange %d", i+1)
		w("%s %s", ex.Request.Method, ex.Request.Path)
		keys := make([]string, 0, len(ex.Request.Headers))
		for k := range ex.Request.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			w("  > %s", sanitizeHeader(k+": "+ex.Request.Headers[k]))
		}
		if len(ex.Request.Body) > 0 {
			w("  > body: %d bytes", len(ex.Request.Body))
		}
		w("  < HTTP %d", ex.Response.Status)
		keys = keys[:0]
		for k := range ex.Response.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, v := range ex.Response.Headers[k] {
				w("  < %s", sanitizeHeader(k+": "+v))
			}
		}
	}
	return nil
}
