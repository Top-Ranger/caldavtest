package groups

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictBootstrapCall struct {
	user string
	path string
}

type strictBootstrapProfile struct {
	name          string
	kind          discovery.ServiceKind
	address       string
	allowInsecure bool
	resolver      *strictServiceDNS
	statuses      map[string]int
	responseURL   string
	principal     string
	calls         *[]strictBootstrapCall
	wantDomain    string
	wantService   string
	wantURL       string
	wantUser      string
	wantPrincipal string
	wantAttempts  int
	wantErr       string
	wantCalls     []strictBootstrapCall
}

func strictBootstrapResolver(kind discovery.ServiceKind, domain, selectedService, target string, port uint16, path string) *strictServiceDNS {
	resolver := &strictServiceDNS{
		srv: map[string]strictServiceDNSResult{},
		txt: map[string]strictServiceDNSResult{},
	}
	for _, service := range []string{string(kind), string(kind) + "s"} {
		result := strictServiceDNSResult{err: strictServiceNoRecords(domain)}
		txtResult := strictServiceDNSResult{err: strictServiceNoRecords(domain)}
		if service == selectedService {
			result = strictServiceDNSResult{records: []*net.SRV{strictServiceSRV(0, 0, port, target)}}
			if path != "" {
				txtResult = strictServiceDNSResult{txt: []string{"path=" + path}}
			}
		}
		resolver.srv[strictServiceDNSKey(service, "tcp", domain)] = result
		resolver.txt[strictServiceDNSKey("_"+service+"._tcp."+domain)] = txtResult
	}
	return resolver
}

func strictBootstrapMultistatus(href string) []byte {
	return []byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:current-user-principal><D:href>` + href + `</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (p *strictBootstrapProfile) probe(_ context.Context, cl *client.Client, request client.Request) (*client.Response, error) {
	user, password := cl.Credentials()
	if password != "secret" {
		return nil, fmt.Errorf("unexpected bootstrap password")
	}
	*p.calls = append(*p.calls, strictBootstrapCall{user: user, path: request.Path})
	responseURL, err := url.Parse(p.responseURL)
	if err != nil {
		return nil, err
	}
	status := p.statuses[user]
	if status == 0 {
		status = http.StatusUnauthorized
	}
	response := &client.Response{Status: status, Headers: make(http.Header), URL: responseURL}
	if status == http.StatusMultiStatus {
		response.Body = strictBootstrapMultistatus(p.principal)
	}
	return response, nil
}

func strictBootstrapProfiles() []strictBootstrapProfile {
	profiles := []strictBootstrapProfile{
		{
			name: "CalDAV well-known mailbox", kind: discovery.ServiceCalDAV,
			address: "mailto:alice@cal.example.test", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "cal.example.test", "caldav", "cal.example.test.", 80, ""),
			statuses:    map[string]int{"alice@cal.example.test": http.StatusMultiStatus},
			responseURL: "http://cal.example.test:80/.well-known/caldav", principal: "/principals/alice/",
			wantDomain: "cal.example.test", wantService: "caldav",
			wantURL: "http://cal.example.test:80/.well-known/caldav", wantUser: "alice@cal.example.test",
			wantPrincipal: "http://cal.example.test:80/principals/alice/", wantAttempts: 1,
			wantCalls: []strictBootstrapCall{{user: "alice@cal.example.test", path: "http://cal.example.test:80/.well-known/caldav"}},
		},
		{
			name: "CardDAV well-known local fallback", kind: discovery.ServiceCardDAV,
			address: "bob@cards.example.test", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCardDAV, "cards.example.test", "carddav", "cards.example.test.", 8080, ""),
			statuses:    map[string]int{"bob@cards.example.test": http.StatusUnauthorized, "bob": http.StatusMultiStatus},
			responseURL: "http://cards.example.test:8080/.well-known/carddav", principal: "/principals/bob/",
			wantDomain: "cards.example.test", wantService: "carddav",
			wantURL: "http://cards.example.test:8080/.well-known/carddav", wantUser: "bob",
			wantPrincipal: "http://cards.example.test:8080/principals/bob/", wantAttempts: 2,
			wantCalls: []strictBootstrapCall{
				{user: "bob@cards.example.test", path: "http://cards.example.test:8080/.well-known/carddav"},
				{user: "bob", path: "http://cards.example.test:8080/.well-known/carddav"},
			},
		},
		{
			name: "CalDAV TXT path and final URL", kind: discovery.ServiceCalDAV,
			address: "mailto:carol@redirect.example.test", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "redirect.example.test", "caldav", "redirect.example.test.", 8080, "/dav/%7Ecal/"),
			statuses:    map[string]int{"carol@redirect.example.test": http.StatusMultiStatus},
			responseURL: "http://redirect.example.test:8080/dav/carol/", principal: "../principals/carol/",
			wantDomain: "redirect.example.test", wantService: "caldav",
			wantURL: "http://redirect.example.test:8080/dav/%7Ecal/", wantUser: "carol@redirect.example.test",
			wantPrincipal: "http://redirect.example.test:8080/dav/principals/carol/", wantAttempts: 1,
			wantCalls: []strictBootstrapCall{{user: "carol@redirect.example.test", path: "http://redirect.example.test:8080/dav/%7Ecal/"}},
		},
		{
			name: "HTTP userinfo success", kind: discovery.ServiceCalDAV,
			address: "http://dave@userinfo.example.test/start", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "userinfo.example.test", "caldav", "userinfo.example.test.", 80, ""),
			statuses:    map[string]int{"dave": http.StatusMultiStatus},
			responseURL: "http://userinfo.example.test:80/.well-known/caldav", principal: "/principals/dave/",
			wantDomain: "userinfo.example.test", wantService: "caldav",
			wantURL: "http://userinfo.example.test:80/.well-known/caldav", wantUser: "dave",
			wantPrincipal: "http://userinfo.example.test:80/principals/dave/", wantAttempts: 1,
			wantCalls: []strictBootstrapCall{{user: "dave", path: "http://userinfo.example.test:80/.well-known/caldav"}},
		},
		{
			name: "HTTP userinfo no fallback", kind: discovery.ServiceCalDAV,
			address: "http://erin@http-fail.example.test/", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "http-fail.example.test", "caldav", "http-fail.example.test.", 80, ""),
			statuses:    map[string]int{"erin": http.StatusUnauthorized},
			responseURL: "http://http-fail.example.test:80/.well-known/caldav",
			wantDomain:  "http-fail.example.test", wantService: "caldav", wantErr: "authentication failed",
			wantCalls: []strictBootstrapCall{{user: "erin", path: "http://http-fail.example.test:80/.well-known/caldav"}},
		},
		{
			name: "mailbox identifiers exhausted", kind: discovery.ServiceCalDAV,
			address: "mailto:fred@exhausted.example.test", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "exhausted.example.test", "caldav", "exhausted.example.test.", 80, ""),
			statuses:    map[string]int{"fred@exhausted.example.test": http.StatusUnauthorized, "fred": http.StatusUnauthorized},
			responseURL: "http://exhausted.example.test:80/.well-known/caldav",
			wantDomain:  "exhausted.example.test", wantService: "caldav", wantErr: "authentication failed",
			wantCalls: []strictBootstrapCall{
				{user: "fred@exhausted.example.test", path: "http://exhausted.example.test:80/.well-known/caldav"},
				{user: "fred", path: "http://exhausted.example.test:80/.well-known/caldav"},
			},
		},
		{
			name: "authorization failure no fallback", kind: discovery.ServiceCalDAV,
			address: "mailto:grace@forbidden.example.test", allowInsecure: true,
			resolver:    strictBootstrapResolver(discovery.ServiceCalDAV, "forbidden.example.test", "caldav", "forbidden.example.test.", 80, ""),
			statuses:    map[string]int{"grace@forbidden.example.test": http.StatusForbidden, "grace": http.StatusMultiStatus},
			responseURL: "http://forbidden.example.test:80/.well-known/caldav", principal: "/principals/grace/",
			wantDomain: "forbidden.example.test", wantService: "caldav", wantErr: "HTTP 403",
			wantCalls: []strictBootstrapCall{{user: "grace@forbidden.example.test", path: "http://forbidden.example.test:80/.well-known/caldav"}},
		},
	}
	for i := range profiles {
		profiles[i].calls = new([]strictBootstrapCall)
	}
	return profiles
}

func strictBootstrapRunWithProfiles(ctx context.Context, t *harness.T, profiles []strictBootstrapProfile) error {
	for i := range profiles {
		profile := &profiles[i]
		*profile.calls = nil
		result, err := discovery.BootstrapService(ctx, profile.kind, profile.address, "secret", profile.allowInsecure, discovery.BootstrapOptions{
			Resolver: profile.resolver,
			Random:   func(int) int { return 0 },
			Probe: func(ctx context.Context, cl *client.Client, request client.Request) (*client.Response, error) {
				if request.Method != "PROPFIND" || request.Headers["Depth"] != "0" || !bytes.Equal(request.Body, dav.PropfindBody(false, "<D:current-user-principal/>")) {
					t.Errorf("19f.17 %s generated an invalid bootstrap request", profile.name)
				}
				return profile.probe(ctx, cl, request)
			},
		})
		if profile.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), profile.wantErr) {
				t.Errorf("19f.17 %s error = %v, want substring %q", profile.name, err, profile.wantErr)
			}
		} else if err != nil {
			t.Errorf("19f.17 %s: %v", profile.name, err)
		} else {
			if result.Domain != profile.wantDomain || result.Endpoint.Service != profile.wantService || result.Endpoint.Scheme != "http" ||
				result.InitialURL != profile.wantURL || result.UserIdentifier != profile.wantUser ||
				result.Principal != profile.wantPrincipal || result.Attempts != profile.wantAttempts {
				t.Errorf("19f.17 %s result = %+v", profile.name, result)
			}
			t.Notef("19f.17 controlled %s attempts=%d principal=%t", profile.name, result.Attempts, result.Principal != "")
		}
		if !reflect.DeepEqual(*profile.calls, profile.wantCalls) {
			t.Errorf("19f.17 %s calls = %v, want %v", profile.name, *profile.calls, profile.wantCalls)
		}
	}
	t.Notef("19f.17 controlled profiles=%d", len(profiles))
	return nil
}

func strictBootstrapCase(profiles []strictBootstrapProfile) harness.Case {
	return harness.Case{
		ID: "19f.17-context-user-bootstrap", Group: "strict-service-discovery", Kind: harness.Positive,
		Run: func(ctx context.Context, t *harness.T) error {
			if profiles == nil {
				profiles = strictBootstrapProfiles()
			}
			return strictBootstrapRunWithProfiles(ctx, t, profiles)
		},
	}
}
