package discovery

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

type Features struct {
	DAVTokens             map[string]bool
	Allow                 map[string]bool
	HasCalendar           bool
	HasAddressbook        bool
	HasACL                bool
	HasVersioning         bool
	HasCheckout           bool
	HasCheckin            bool
	HasCalendarProxy      bool
	HasSync               bool
	HasDASL               bool
	HasBind               bool
	HasOrdered            bool
	HasRedirectRefs       bool
	HasQuota              bool
	CurrentPrincipal      string
	CalendarHomeSet       []string
	AddressbookHomeSet    []string
	ScheduleInboxURL      string
	ScheduleOutboxURL     string
	PrincipalCollections  []string
	CalendarUserAddresses []string
	SupportsJCal          bool
	SupportsXCard         bool
	HasWebUI              bool
}

func (f *Features) Requires(tokens ...string) bool {
	for _, t := range tokens {
		if !f.DAVTokens[t] {
			return false
		}
	}
	return true
}

func Discover(ctx context.Context, cl *client.Client, cfg config.DiscoveryConfig) (*Features, error) {
	f := &Features{
		DAVTokens: map[string]bool{},
		Allow:     map[string]bool{},
	}
	resp, err := cl.Do(ctx, client.Request{Method: "OPTIONS", Path: "/"})
	if err != nil {
		return nil, err
	}
	for _, tok := range strings.Split(resp.Headers.Get("DAV"), ",") {
		tok = strings.TrimSpace(tok)
		if tok != "" {
			f.DAVTokens[tok] = true
		}
	}
	for _, m := range strings.Split(resp.Headers.Get("Allow"), ",") {
		m = strings.ToUpper(strings.TrimSpace(m))
		if m != "" {
			f.Allow[m] = true
		}
	}
	f.HasCalendar = f.DAVTokens["calendar-access"]
	f.HasAddressbook = f.DAVTokens["addressbook"]
	f.HasACL = f.DAVTokens["acl"]
	f.HasVersioning = f.DAVTokens["version-control"]
	f.HasCheckout = f.DAVTokens["checkout"]
	f.HasCheckin = f.DAVTokens["checkin"]
	f.HasCalendarProxy = f.DAVTokens["calendar-proxy"]
	f.HasSync = f.DAVTokens["sync-collection"]
	f.HasDASL = f.DAVTokens["DAV:basicsearch"] || f.DAVTokens["basicsearch"]
	f.HasBind = f.DAVTokens["bind"]
	f.HasOrdered = f.DAVTokens["ordered-collections"]
	f.HasRedirectRefs = f.DAVTokens["redirectrefs"]
	f.HasQuota = f.DAVTokens["quota"]
	return f, nil
}
