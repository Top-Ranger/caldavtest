package groups

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictSyncProfile struct {
	name string
	kind string
}

func strictSyncProfiles(f *discovery.Features) []strictSyncProfile {
	var profiles []strictSyncProfile
	if calRequired(f) {
		profiles = append(profiles, strictSyncProfile{name: "calendar", kind: "calendar"})
	}
	if abRequired(f) {
		profiles = append(profiles, strictSyncProfile{name: "addressbook", kind: "addressbook"})
	}
	if f.PlainHome != "" {
		profiles = append(profiles, strictSyncProfile{name: "plain", kind: "plain"})
	}
	return profiles
}

func strictCreateSyncCollection(ctx context.Context, t *harness.T, profile strictSyncProfile, suffix string) (string, error) {
	name := "sync-" + profile.name + "-" + suffix
	switch profile.kind {
	case "calendar":
		col := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, name), "/")
		if err := t.Fixtures.MKCALENDAR(ctx, col, name, "VEVENT"); err != nil {
			return "", err
		}
		return col, nil
	case "addressbook":
		col := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, name), "/")
		resp, err := t.Fixtures.Request(ctx, "MKCOL", col, dav.MkcolAddressbookBody(name), nil)
		if err != nil {
			return "", err
		}
		if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 {
			return "", fmt.Errorf("addressbook sync fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		if resp.Status != 201 {
			return "", fmt.Errorf("addressbook sync fixture returned HTTP %d", resp.Status)
		}
		t.Fixtures.Track(col)
		return col, nil
	case "plain":
		col := davCol(t, name)
		if err := t.Fixtures.MKCOL(ctx, col); err != nil {
			return "", err
		}
		return col, nil
	default:
		return "", fmt.Errorf("unknown sync profile %q", profile.kind)
	}
}

func strictValidSyncToken(token string) bool {
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return false
	}
	u, err := url.Parse(token)
	if err != nil || !u.IsAbs() || len(token) <= len(u.Scheme)+1 {
		return false
	}
	if u.Opaque == "" && u.Host == "" && u.Path == "" {
		return false
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Host == "" {
		return false
	}
	return true
}

func strictSyncToken(ctx context.Context, t *harness.T, label, path string) (string, bool, error) {
	ms, resp, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:supported-report-set/>", "<D:sync-token/>")
	if err != nil {
		return "", false, err
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", false, fmt.Errorf("%s: parse PROPFIND XML: %w", label, err)
	}
	xmlResponse := strictXMLResponse(root, path)
	if xmlResponse == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return "", false, nil
	}
	reports := strictXMLProperty(xmlResponse, davNamespace, "supported-report-set", 200)
	supported := reports != nil && strictXMLDescendant(reports, davNamespace, "sync-collection") != nil
	if !supported {
		return "", false, nil
	}
	r := strictResponse(t, ms, path, label)
	ps := strictPropstat(r, davNamespace, "sync-token", 200)
	if ps == nil {
		t.Errorf("%s: sync-collection is advertised but DAV:sync-token has no successful propstat", label)
		return "", true, nil
	}
	token, _ := strictPropText(ps, davNamespace, "sync-token")
	if !strictValidSyncToken(token) {
		t.Errorf("%s: DAV:sync-token %q is not a nonempty absolute URI without whitespace", label, token)
		return "", true, nil
	}
	return token, true, nil
}

func strictRunSyncProfiles(ctx context.Context, t *harness.T, suffix string, run func(context.Context, *harness.T, strictSyncProfile, string) error) error {
	completed := false
	for _, profile := range strictSyncProfiles(t.Feats) {
		col, err := strictCreateSyncCollection(ctx, t, profile, suffix)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("%s sync profile: %v", profile.name, err)
				continue
			}
			return err
		}
		_, supported, err := strictSyncToken(ctx, t, profile.name+" sync discovery", col)
		if err != nil {
			return err
		}
		if !supported {
			t.Notef("%s collection does not advertise sync-collection; profile skipped", profile.name)
			continue
		}
		if err := run(ctx, t, profile, col); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("%s sync profile: %v", profile.name, err)
				continue
			}
			return err
		}
		completed = true
	}
	if !completed {
		return fmt.Errorf("no sync-supporting collection profile: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictSync(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-sync",
		Cases: []harness.Case{
			{
				ID: "19d.34a-proppatch-sync-token-protected", Group: "strict-sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					return strictRunSyncProfiles(ctx, t, "protected", func(ctx context.Context, t *harness.T, profile strictSyncProfile, col string) error {
						for _, probe := range []struct {
							name string
							body []byte
						}{
							{name: "set", body: dav.PropPatchSetBody(`<D:sync-token xmlns:D="DAV:">urn:caldavtest:forged</D:sync-token>`)},
							{name: "remove", body: dav.PropPatchRemoveBody(`<D:sync-token xmlns:D="DAV:"/>`)},
						} {
							before, _, err := strictSyncToken(ctx, t, profile.name+" before protected "+probe.name, col)
							if err != nil {
								return err
							}
							resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, probe.body, nil)
							if err != nil {
								return err
							}
							label := profile.name + " protected sync-token " + probe.name
							r := strictProtectedPropupdateResponse(t, label, col, resp)
							if r != nil {
								strictExpectNo200Propstats(t, label, r)
								strictExpectFailedPropstat(t, label, r, davNamespace, "sync-token", 403)
							}
							strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
							after, _, err := strictSyncToken(ctx, t, label+" rollback", col)
							if err != nil {
								return err
							}
							if after != before {
								t.Errorf("%s: sync-token changed from %q to %q", label, before, after)
							}
						}
						if !strictSetDeadProperty(ctx, t, col, "before", "old") {
							return nil
						}
						before, _, err := strictSyncToken(ctx, t, profile.name+" before atomic protected patch", col)
						if err != nil {
							return err
						}
						body := []byte(`<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:set><D:prop><X:before>new</X:before></D:prop></D:set><D:set><D:prop><D:sync-token>urn:caldavtest:forged</D:sync-token></D:prop></D:set><D:set><D:prop><X:after>dependent</X:after></D:prop></D:set></D:propertyupdate>`)
						resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, body, nil)
						if err != nil {
							return err
						}
						label := profile.name + " atomic protected sync-token PROPPATCH"
						r := strictProtectedPropupdateResponse(t, label, col, resp)
						if r != nil {
							strictExpectNo200Propstats(t, label, r)
							strictExpectFailedPropstat(t, label, r, davNamespace, "sync-token", 403)
							strictExpectPropstat(t, label+" original dead property", r, testNamespace, "before", 424)
							strictExpectPropstat(t, label+" dependent dead property", r, testNamespace, "after", 424)
						}
						strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
						after, _, err := strictSyncToken(ctx, t, label+" token rollback", col)
						if err != nil {
							return err
						}
						if after != before {
							t.Errorf("%s: sync-token changed from %q to %q", label, before, after)
						}
						ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, `<X:before xmlns:X="urn:caldavtest:test"/>`, `<X:after xmlns:X="urn:caldavtest:test"/>`)
						if err != nil {
							return err
						}
						propertyResponse := strictResponse(t, ms, col, label+" property rollback")
						beforeProperty := strictPropstat(propertyResponse, testNamespace, "before", 200)
						value, _ := strictPropText(beforeProperty, testNamespace, "before")
						if beforeProperty == nil || value != "old" {
							t.Errorf("%s: original dead property = %q, want old", label, value)
						}
						strictExpectPropstat(t, label+" dependent property rollback", propertyResponse, testNamespace, "after", 404)
						return nil
					})
				},
			},
		},
	})
}
