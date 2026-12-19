package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictDefaultCalendarProperty = "schedule-default-calendar-URL"

type strictDefaultCalendarState struct {
	Present bool
	Href    string
}

type strictDefaultCalendarPrecondition struct {
	space string
	local string
}

type strictDefaultCalendarPatchOutcome struct {
	Success      bool
	Precondition strictDefaultCalendarPrecondition
}

var (
	strictDefaultCalendarValidURL  = strictDefaultCalendarPrecondition{space: caldavNamespace, local: "valid-schedule-default-calendar-URL"}
	strictDefaultCalendarNeeded    = strictDefaultCalendarPrecondition{space: caldavNamespace, local: "default-calendar-needed"}
	strictDefaultCalendarProtected = strictDefaultCalendarPrecondition{space: davNamespace, local: "cannot-modify-protected-property"}
)

func strictDefaultCalendarRequired(f *discovery.Features) bool {
	return inboxRequired(f) && calRequired(f)
}

func strictDefaultCalendarHref(href string) string {
	return strictHrefPath(strings.TrimSpace(href))
}

func strictDefaultCalendarRequestPath(href string) string {
	trimmed := strings.TrimSpace(href)
	path := strictDefaultCalendarHref(trimmed)
	if strings.HasSuffix(trimmed, "/") && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func strictDefaultCalendarSameState(a, b strictDefaultCalendarState) bool {
	return a.Present == b.Present && strictDefaultCalendarHref(a.Href) == strictDefaultCalendarHref(b.Href)
}

func strictExpectDefaultCalendarState(t *harness.T, label string, got, want strictDefaultCalendarState) {
	if !strictDefaultCalendarSameState(got, want) {
		t.Errorf("%s: default calendar state = %+v, want %+v", label, got, want)
	}
}

func strictReadDefaultCalendar(ctx context.Context, t *harness.T, label, inbox string) (strictDefaultCalendarState, error) {
	state := strictDefaultCalendarState{}
	_, resp, err := t.Fixtures.Propfind(ctx, inbox, "0", false, `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return state, err
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return state, nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed PROPFIND XML: %v", label, err)
		return state, nil
	}
	response := strictXMLResponse(root, inbox)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, inbox)
		return state, nil
	}
	found := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		property := strictXMLFirst(prop, caldavNamespace, strictDefaultCalendarProperty)
		if property == nil {
			continue
		}
		found++
		status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
		code, statusErr := dav.StatusCode(status)
		if statusErr != nil {
			t.Errorf("%s: invalid propstat status %q", label, status)
			continue
		}
		switch code {
		case 200:
			state.Present = true
			hrefs := strictXMLChildren(property, davNamespace, "href")
			if len(hrefs) > 1 {
				t.Errorf("%s: default calendar property has %d hrefs, want zero or one", label, len(hrefs))
			}
			if len(hrefs) == 1 {
				state.Href = strings.TrimSpace(strictXMLText(hrefs[0]))
				if state.Href == "" {
					t.Errorf("%s: default calendar property contains an empty DAV:href", label)
				}
			}
		case 404:
			state.Present = false
			state.Href = ""
		default:
			t.Errorf("%s: default calendar property returned HTTP %d", label, code)
		}
	}
	if found != 1 {
		t.Errorf("%s: found %d default calendar propstats, want exactly one", label, found)
	}
	return state, nil
}

func strictDefaultCalendarPatch(t *harness.T, label, inbox string, resp *client.Response, allowed ...strictDefaultCalendarPrecondition) strictDefaultCalendarPatchOutcome {
	outcome := strictDefaultCalendarPatchOutcome{}
	strictNoteStatus(t, label, resp)
	if resp.Status == 207 {
		ms := t.ExpectMultistatus(resp)
		response := strictResponse(t, ms, inbox, label)
		propstat := strictPropstat(response, caldavNamespace, strictDefaultCalendarProperty)
		if propstat == nil {
			t.Errorf("%s: missing default calendar propstat", label)
			return outcome
		}
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			t.Errorf("%s: invalid default calendar propstat status %q", label, propstat.Status)
			return outcome
		}
		if code >= 200 && code < 300 {
			for _, other := range response.Propstats {
				otherCode, otherErr := dav.StatusCode(other.Status)
				if otherErr == nil && (otherCode < 200 || otherCode >= 300) {
					t.Errorf("%s: successful property update contains failing propstat %d", label, otherCode)
				}
			}
			outcome.Success = true
			return outcome
		}
		strictExpectFailedPropstat(t, label, response, caldavNamespace, strictDefaultCalendarProperty, 403)
		strictExpectNo200Propstats(t, label, response)
	} else if resp.Status < 400 || resp.Status >= 500 {
		t.Errorf("%s: status %d, want 207 property result or high-level 4xx rejection", label, resp.Status)
		return outcome
	}
	for _, candidate := range allowed {
		found, err := strictHasXMLElement(resp.Body, candidate.space, candidate.local)
		if err != nil {
			t.Errorf("%s: malformed error XML: %v", label, err)
			return outcome
		}
		if found {
			outcome.Precondition = candidate
			return outcome
		}
	}
	t.Errorf("%s: rejection lacks an allowed default-calendar precondition", label)
	return outcome
}

func strictWriteDefaultCalendar(ctx context.Context, t *harness.T, inbox string, state strictDefaultCalendarState) (*client.Response, error) {
	if !state.Present {
		body := dav.PropPatchRemoveBody(`<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
		return t.Fixtures.Request(ctx, "PROPPATCH", inbox, body, nil)
	}
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
	if state.Href != "" {
		property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + xmlEsc(state.Href) + `</D:href></C:schedule-default-calendar-URL>`
	}
	return t.Fixtures.Request(ctx, "PROPPATCH", inbox, dav.PropPatchSetBody(property), nil)
}

func strictRestoreDefaultCalendar(ctx context.Context, t *harness.T, label, inbox string, state strictDefaultCalendarState) error {
	resp, err := strictWriteDefaultCalendar(ctx, t, inbox, state)
	if err != nil {
		return err
	}
	outcome := strictDefaultCalendarPatch(t, label, inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarNeeded, strictDefaultCalendarProtected)
	if !outcome.Success {
		return fmt.Errorf("restore rejected with HTTP %d", resp.Status)
	}
	return nil
}

func strictCalendarCollectionExists(ctx context.Context, t *harness.T, label, path string) (bool, error) {
	path = strictDefaultCalendarRequestPath(path)
	_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(path, "/"), "0", false, "<D:resourcetype/>")
	if err != nil {
		return false, err
	}
	if resp.Status == 404 {
		return false, nil
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return false, nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed PROPFIND XML: %v", label, err)
		return false, nil
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return false, nil
	}
	resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
	if resourcetype == nil {
		t.Errorf("%s: missing successful resourcetype propstat", label)
		return false, nil
	}
	return strictXMLFirst(resourcetype, davNamespace, "collection") != nil && strictXMLFirst(resourcetype, caldavNamespace, "calendar") != nil, nil
}

func strictCreateDefaultCalendarFixture(ctx context.Context, t *harness.T, suffix string) (string, error) {
	path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, suffix), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, path, suffix, "VEVENT"); err != nil {
		return "", err
	}
	return path, nil
}

func registerStrictScheduling(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling",
		Cases: []harness.Case{
			{
				ID: "19d.17-default-calendar-invalid-and-delete", Group: "strict-scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictDefaultCalendarRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					inbox := strings.TrimPrefix(strictDefaultCalendarRequestPath(t.Feats.ScheduleInboxURL), "/")
					original, err := strictReadDefaultCalendar(ctx, t, "default calendar original state", inbox)
					if err != nil {
						return err
					}
					if original.Present && original.Href != "" {
						exists, err := strictCalendarCollectionExists(ctx, t, "original default calendar", original.Href)
						if err != nil {
							return err
						}
						if !exists {
							t.Errorf("original default calendar %s is not a valid calendar collection", original.Href)
						}
					}
					fresh, err := strictCreateDefaultCalendarFixture(ctx, t, "strict-default")
					if err != nil {
						return err
					}
					restoreNeeded := false
					defer func() {
						if restoreNeeded {
							if err := strictRestoreDefaultCalendar(ctx, t, "restore original default calendar", inbox, original); err != nil {
								t.Errorf("restore original default calendar: %v", err)
							}
						}
					}()
					object := fresh + "/object.ics"
					if err := t.Fixtures.PUT(ctx, object, "text/calendar; charset=utf-8", icalEvent("strict-default-object@caldavtest.local", "20260202T090000Z", "20260202T100000Z", "Default calendar object")); err != nil {
						return err
					}
					freshHref := "/" + fresh
					resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: freshHref})
					if err != nil {
						return err
					}
					outcome := strictDefaultCalendarPatch(t, "set valid default calendar", inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarProtected)
					mutable := false
					currentDefault := original.Href
					if outcome.Success {
						mutable = true
						restoreNeeded = true
						currentDefault = freshHref
					} else {
						mutable = outcome.Precondition == strictDefaultCalendarValidURL
						if mutable {
							t.Errorf("valid calendar collection %s was rejected with valid-schedule-default-calendar-URL", freshHref)
						}
					}
					for _, probe := range []struct {
						name string
						href string
					}{
						{name: "missing collection", href: freshHref + "/missing.ics"},
						{name: "scheduling inbox", href: t.Feats.ScheduleInboxURL},
						{name: "calendar object", href: "/" + object},
					} {
						label := "invalid default calendar " + probe.name
						before, err := strictReadDefaultCalendar(ctx, t, label+" before", inbox)
						if err != nil {
							return err
						}
						resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: probe.href})
						if err != nil {
							return err
						}
						outcome := strictDefaultCalendarPatch(t, label, inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarProtected)
						if outcome.Success {
							t.Errorf("%s: invalid target %s was accepted", label, probe.href)
							if err := strictRestoreDefaultCalendar(ctx, t, label+" rollback", inbox, before); err != nil {
								return fmt.Errorf("%s rollback: %w", label, err)
							}
							continue
						}
						if mutable && outcome.Precondition != strictDefaultCalendarValidURL {
							t.Errorf("%s: mutable server returned %s, want valid-schedule-default-calendar-URL", label, outcome.Precondition.local)
						}
						after, err := strictReadDefaultCalendar(ctx, t, label+" after", inbox)
						if err != nil {
							return err
						}
						strictExpectDefaultCalendarState(t, label+" rollback", after, before)
					}
					if currentDefault == "" {
						t.Notef("default calendar DELETE variant skipped because no default calendar is configured")
						return nil
					}
					before, err := strictReadDefaultCalendar(ctx, t, "default calendar DELETE before", inbox)
					if err != nil {
						return err
					}
					if strictDefaultCalendarHref(before.Href) != strictDefaultCalendarHref(currentDefault) {
						t.Errorf("default calendar before DELETE = %q, want %q", before.Href, currentDefault)
					}
					resp, err = t.Fixtures.Request(ctx, "DELETE", strings.TrimPrefix(strictDefaultCalendarRequestPath(currentDefault), "/"), nil, nil)
					if err != nil {
						return err
					}
					strictExpectError(t, "DELETE default calendar", resp, 403, caldavNamespace, "default-calendar-needed")
					after, err := strictReadDefaultCalendar(ctx, t, "default calendar DELETE after", inbox)
					if err != nil {
						return err
					}
					strictExpectDefaultCalendarState(t, "default calendar DELETE rollback", after, before)
					exists, err := strictCalendarCollectionExists(ctx, t, "default calendar after DELETE", currentDefault)
					if err != nil {
						return err
					}
					if !exists {
						t.Errorf("default calendar %s no longer exists after rejected DELETE", currentDefault)
					}
					return nil
				},
			},
		},
	})
}
