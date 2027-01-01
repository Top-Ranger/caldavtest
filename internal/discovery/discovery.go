package discovery

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
)

type CollectionInfo struct {
	Href          string
	Displayname   string
	IsCalendar    bool
	IsAddressbook bool
}

type Features struct {
	DAVTokens map[string]bool
	Allow     map[string]bool
	// DavBase is the server path that serves the DAV root: the
	// well-known redirect target when one exists (RFC 5785), else "/".
	DavBase                string
	HasCalendar            bool
	HasAddressbook         bool
	HasACL                 bool
	HasVersioning          bool
	HasCheckout            bool
	HasCheckin             bool
	HasCalendarProxy       bool
	HasSync                bool
	HasSyncLimit           bool
	HasDASL                bool
	HasBind                bool
	HasOrdered             bool
	HasRedirectRefs        bool
	HasQuota               bool
	CurrentPrincipal       string
	CalendarHomeSet        []string
	AddressbookHomeSet     []string
	ScheduleInboxURL       string
	ScheduleOutboxURL      string
	PrincipalCollections   []string
	CalendarUserAddresses  []string
	CalendarHome           string
	AddressbookHome        string
	PlainHome              string
	GenericHome            string
	CalendarCollections    []CollectionInfo
	AddressbookCollections []CollectionInfo
	SupportsJCal           bool
	SupportsXCard          bool
	HasWebUI               bool
	HasSecondUser          bool
	HasThirdUser           bool
	ServiceDomain          string
	HasRealDNS             bool
	HasTLS                 bool
	AllowInsecure          bool
	CalDAVService          *ServiceEndpoint
	CardDAVService         *ServiceEndpoint
}

func (f *Features) Requires(tokens ...string) bool {
	for _, t := range tokens {
		token := strings.ToLower(t)
		if token == "acl" {
			if !f.HasACL && !f.DAVTokens["access-control"] {
				return false
			}
			continue
		}
		if !f.DAVTokens[token] {
			return false
		}
	}
	return true
}

func (f *Features) HomeSetPaths() []string {
	out := append([]string{}, f.CalendarHomeSet...)
	out = append(out, f.AddressbookHomeSet...)
	if f.PlainHome != "" {
		out = append(out, f.PlainHome)
	}
	if f.GenericHome != "" {
		out = append(out, f.GenericHome)
	}
	out = append(out, f.PrincipalCollections...)
	if f.CurrentPrincipal != "" {
		out = append(out, f.CurrentPrincipal)
	}
	if f.ScheduleInboxURL != "" {
		out = append(out, f.ScheduleInboxURL)
	}
	if f.ScheduleOutboxURL != "" {
		out = append(out, f.ScheduleOutboxURL)
	}
	return out
}

func Discover(ctx context.Context, cl *client.Client, cfg config.DiscoveryConfig) (*Features, error) {
	f := &Features{
		DAVTokens: map[string]bool{},
		Allow:     map[string]bool{},
	}
	base := "/"
	if cfg.WellKnown {
		if loc := probeWellKnown(ctx, cl); loc != "" {
			base = loc
		}
	}
	f.DavBase = base

	// Collect compliance tokens from the DAV base. RFC 4918 §10.1 makes the
	// DAV header resource-specific, so also probe the principal once known and
	// union the tokens: a server may advertise calendar-access only on
	// calendar-supporting resources, not on the root.
	collectOptions := func(path string) {
		resp, err := cl.Do(ctx, client.Request{Method: "OPTIONS", Path: path})
		if err != nil {
			return
		}
		for _, v := range resp.Headers.Values("DAV") {
			for _, tok := range strings.Split(v, ",") {
				if tok = strings.ToLower(strings.TrimSpace(tok)); tok != "" {
					f.DAVTokens[tok] = true
				}
			}
		}
		for _, v := range resp.Headers.Values("Allow") {
			for _, m := range strings.Split(v, ",") {
				if m = strings.ToUpper(strings.TrimSpace(m)); m != "" {
					f.Allow[m] = true
				}
			}
		}
		// RFC 5323 §4.1: search grammars are advertised in the DASL header
		// (e.g. "DASL: <DAV:basicsearch>"), not in the DAV header.
		for _, v := range resp.Headers.Values("DASL") {
			for _, tok := range strings.Split(v, ",") {
				tok = strings.ToLower(strings.Trim(strings.TrimSpace(tok), "<>"))
				if tok != "" {
					f.DAVTokens[tok] = true
				}
			}
		}
	}
	collectOptions(base)

	principalHref := ""
	if ms, err := propfind(ctx, cl, base, false, "<D:current-user-principal/>"); err == nil {
		for _, r := range ms.Responses {
			if p := r.Prop(); p != nil && p.CurrentUserPrincipal.Href != "" {
				principalHref = p.CurrentUserPrincipal.Href
				break
			}
		}
	}
	if principalHref == "" {
		principalHref = base
	}
	if principalHref != base {
		collectOptions(principalHref)
	}
	f.HasCalendar = f.DAVTokens["calendar-access"]
	f.HasAddressbook = f.DAVTokens["addressbook"]
	f.HasACL = f.DAVTokens["access-control"]
	f.HasVersioning = f.DAVTokens["version-control"]
	f.HasCheckout = f.DAVTokens["checkout"]
	f.HasCheckin = f.DAVTokens["checkin"]
	f.HasCalendarProxy = f.DAVTokens["calendar-proxy"]
	f.HasSync = f.DAVTokens["sync-collection"]
	f.HasSyncLimit = f.DAVTokens["sync-report-limit"]
	f.HasDASL = f.DAVTokens["dav:basicsearch"]
	f.HasBind = f.DAVTokens["bind"]
	f.HasOrdered = f.DAVTokens["ordered-collections"]
	f.HasRedirectRefs = f.DAVTokens["redirectrefs"]
	f.HasQuota = f.DAVTokens["quota"]

	f.CurrentPrincipal = principalHref

	if ms, err := propfind(ctx, cl, principalHref, false,
		"<C:calendar-home-set xmlns:C=\"urn:ietf:params:xml:ns:caldav\"/>",
		"<A:addressbook-home-set xmlns:A=\"urn:ietf:params:xml:ns:carddav\"/>",
		"<C:schedule-inbox-URL xmlns:C=\"urn:ietf:params:xml:ns:caldav\"/>",
		"<C:schedule-outbox-URL xmlns:C=\"urn:ietf:params:xml:ns:caldav\"/>",
		"<D:principal-collection-set/>",
		"<C:calendar-user-address-set xmlns:C=\"urn:ietf:params:xml:ns:caldav\"/>",
	); err == nil {
		for _, r := range ms.Responses {
			p := r.Prop()
			if p == nil {
				continue
			}
			f.CalendarHomeSet = p.CalendarHomeSet.Hrefs
			f.AddressbookHomeSet = p.AddressbookHomeSet.Hrefs
			f.ScheduleInboxURL = p.ScheduleInboxURL.Href
			f.ScheduleOutboxURL = p.ScheduleOutboxURL.Href
			f.PrincipalCollections = p.PrincipalCollectionSet.Hrefs
			f.CalendarUserAddresses = p.CalendarUserAddressSet.Hrefs
		}
	}

	for _, home := range f.CalendarHomeSet {
		f.CalendarCollections = append(f.CalendarCollections, listCollections(ctx, cl, home, true)...)
	}
	for _, home := range f.AddressbookHomeSet {
		f.AddressbookCollections = append(f.AddressbookCollections, listCollections(ctx, cl, home, false)...)
	}
	if len(f.CalendarHomeSet) > 0 {
		f.CalendarHome = f.CalendarHomeSet[0]
	}
	if len(f.AddressbookHomeSet) > 0 {
		f.AddressbookHome = f.AddressbookHomeSet[0]
	}

	// Detect a web UI the way a browser would: an unauthenticated request to
	// the server root must yield a login page (200 + text/html) or a redirect
	// to one. An authenticated HTML response (e.g. a principal listing) does
	// not imply a login UI.
	if resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: cl.Root() + "/", NoAuth: true, NoRedirect: true}); err == nil {
		if resp.Status >= 300 && resp.Status < 400 {
			f.HasWebUI = true
		} else if resp.Status == 200 && strings.Contains(resp.Headers.Get("Content-Type"), "text/html") {
			f.HasWebUI = true
		}
	}
	f.PlainHome, f.GenericHome = probePlainHome(ctx, cl, f, cfg.FilesHome)
	if f.CalendarHome != "" {
		if resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: f.CalendarHome, Headers: map[string]string{"Accept": "application/calendar+json"}}); err == nil {
			if strings.Contains(resp.Headers.Get("Content-Type"), "calendar+json") {
				f.SupportsJCal = true
			}
		}
	}
	if f.AddressbookHome != "" {
		if resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: f.AddressbookHome, Headers: map[string]string{"Accept": "application/vcard+xml, application/xml"}}); err == nil {
			ct := resp.Headers.Get("Content-Type")
			if strings.Contains(ct, "vcard+xml") || strings.Contains(ct, "xcard") {
				f.SupportsXCard = true
			}
		}
	}
	discoverDeploymentServices(ctx, cl, f, nil)
	return f, nil
}

func plainHomeCandidates(f *Features, user, explicit string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		if !strings.HasSuffix(p, "/") {
			p += "/"
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	add(explicit)
	add(f.CalendarHome)
	add(f.AddressbookHome)
	escaped := url.PathEscape(user)
	for _, u := range []string{escaped, strings.ReplaceAll(escaped, "@", "%40")} {
		for _, pat := range []string{"/dav/file/%s/", "/dav/files/%s/", "/dav/drive/user/%s/", "/remote.php/dav/files/%s/", "/files/%s/"} {
			add(fmt.Sprintf(pat, u))
		}
	}
	return out
}

func probePlainHome(ctx context.Context, cl *client.Client, f *Features, explicit string) (string, string) {
	genericHome := ""
	for _, home := range plainHomeCandidates(f, cl.User(), explicit) {
		plain, generic := plainHomeWorks(ctx, cl, home)
		if plain {
			return home, home
		}
		if generic && genericHome == "" {
			genericHome = home
		}
	}
	return "", genericHome
}

func plainHomeWorks(ctx context.Context, cl *client.Client, home string) (bool, bool) {
	resp, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: home, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}})
	if err != nil || resp.Status != 207 {
		return false, false
	}
	col := strings.TrimSuffix(home, "/") + "/caldavtest-probe-plain"
	defer func() {
		cl.Do(ctx, client.Request{Method: "DELETE", Path: col + "/f.txt"})
		cl.Do(ctx, client.Request{Method: "DELETE", Path: col + "/"})
	}()
	resp, err = cl.Do(ctx, client.Request{Method: "MKCOL", Path: col + "/"})
	if err != nil || resp.Status != 201 {
		return false, false
	}
	resp, err = cl.Do(ctx, client.Request{Method: "PUT", Path: col + "/f.txt", Body: []byte("probe"), Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}})
	if err != nil || (resp.Status != 201 && resp.Status != 204) {
		return false, true
	}
	resp, err = cl.Do(ctx, client.Request{Method: "GET", Path: col + "/f.txt"})
	plain := err == nil && resp.Status == 200 && string(resp.Body) == "probe"
	return plain, true
}

// locationToPath converts a redirect Location header into a request path:
// absolute URLs are reduced to their path, relative references are resolved
// against the server root.
func locationToPath(loc string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		if u.Path == "" {
			return "/"
		}
		return u.EscapedPath()
	}
	if strings.HasPrefix(loc, "/") {
		return loc
	}
	return "/" + loc
}

func probeWellKnown(ctx context.Context, cl *client.Client) string {
	// RFC 5785 well-known URIs live at the server root, not under a subpath
	// deployment's base path.
	for _, wk := range []string{"/.well-known/caldav", "/.well-known/carddav"} {
		resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: cl.Root() + wk, NoRedirect: true})
		if err != nil {
			continue
		}
		if resp.Status >= 300 && resp.Status < 400 {
			if loc := resp.Headers.Get("Location"); loc != "" {
				if p := locationToPath(loc); p != "" {
					return p
				}
			}
		}
	}
	return ""
}

func propfind(ctx context.Context, cl *client.Client, path string, allprop bool, props ...string) (*dav.Multistatus, error) {
	resp, err := cl.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    path,
		Body:    dav.PropfindBody(allprop, props...),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s: status %d", path, resp.Status)
	}
	return dav.ParseMultistatus(resp.Body)
}

func listCollections(ctx context.Context, cl *client.Client, home string, calendar bool) []CollectionInfo {
	resp, err := cl.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    home,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:displayname/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil || resp.Status != 207 {
		return nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil
	}
	var out []CollectionInfo
	for _, r := range ms.Responses {
		p := r.Prop()
		if p == nil || p.Resourcetype.Collection == nil {
			continue
		}
		info := CollectionInfo{Href: r.Href, Displayname: p.Displayname}
		if calendar && p.Resourcetype.Calendar != nil {
			info.IsCalendar = true
		}
		if !calendar && p.Resourcetype.Addressbook != nil {
			info.IsAddressbook = true
		}
		if info.IsCalendar || info.IsAddressbook {
			out = append(out, info)
		}
	}
	return out
}
