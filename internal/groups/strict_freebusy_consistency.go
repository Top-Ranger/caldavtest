package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictFreeBusyConsistencyClassify(body []byte, outboxOrganizers []string) strictFreeBusyClassification {
	classification := strictFreeBusyClassifyAddresses(body, outboxOrganizers)
	if classification.status != 200 {
		return classification
	}
	invalid := strictFreeBusyClassification{status: 400, precondition: "valid-scheduling-message"}
	for _, name := range []string{"SEQUENCE", "RECURRENCE-ID"} {
		if len(strictSchedulingMatrixProperties(body, "VFREEBUSY", name)) != 0 {
			return invalid
		}
	}
	stamps := strictSchedulingMatrixProperties(body, "VFREEBUSY", "DTSTAMP")
	if len(stamps) == 1 {
		if _, exists := stamps[0].Parameters["TZID"]; exists {
			return invalid
		}
		if _, err := time.Parse("20060102T150405Z", strings.TrimSpace(stamps[0].Value)); err != nil {
			return invalid
		}
	}
	starts := strictFreeBusyValues(body, "VFREEBUSY", "DTSTART")
	ends := strictFreeBusyValues(body, "VFREEBUSY", "DTEND")
	if len(starts) != 1 || len(ends) != 1 {
		return invalid
	}
	start, startErr := time.Parse("20060102T150405Z", starts[0])
	end, endErr := time.Parse("20060102T150405Z", ends[0])
	if startErr != nil || endErr != nil || !start.Before(end) {
		return invalid
	}
	return classification
}

func strictFreeBusyConsistencyRequestBody(uid, organizer, attendee string) ([]byte, error) {
	body := strictFreeBusyRequestBody(uid, organizer, attendee)
	var err error
	for _, property := range []struct {
		name  string
		value string
	}{{"COMMENT", "folded and reordered control"}, {"CONTACT", "mailto:contacts@example.test"}, {"X-CUSTOM", "preserved"}} {
		body, err = strictFreeBusyEdit(body, "VFREEBUSY", property.name, "add", property.value)
		if err != nil {
			return nil, err
		}
	}
	for _, property := range []struct {
		name      string
		value     string
		parameter string
		want      string
	}{{"DTSTAMP", "20260202T000000Z", "X-CUSTOM", "allowed"}, {"DTSTART", "20260202T000000Z", "VALUE", "DATE-TIME"}, {"DTEND", "20260203T000000Z", "VALUE", "DATE-TIME"}} {
		body, err = strictForceSendSetParameter(body, property.name, property.value, property.parameter, property.want)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}

func strictFreeBusyConsistencyProbes() []strictFreeBusyProbe {
	probes := []strictFreeBusyProbe{
		strictFreeBusyPropertyProbe("forbidden SEQUENCE", "VFREEBUSY", "SEQUENCE", "add", "1"),
		strictFreeBusyPropertyProbe("forbidden RECURRENCE-ID", "VFREEBUSY", "RECURRENCE-ID", "add", "20260202T000000Z"),
		strictFreeBusyPropertyProbe("floating DTSTAMP", "VFREEBUSY", "DTSTAMP", "modify", "20260202T000000"),
		{name: "TZID DTSTAMP", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			return strictForceSendSetParameter(body, "DTSTAMP", "20260202T000000Z", "TZID", "America/New_York")
		}},
		strictFreeBusyPropertyProbe("DATE DTSTAMP", "VFREEBUSY", "DTSTAMP", "modify", "20260202"),
		strictFreeBusyPropertyProbe("malformed DTSTAMP", "VFREEBUSY", "DTSTAMP", "modify", "not-a-time"),
		strictFreeBusyPropertyProbe("malformed DTSTART", "VFREEBUSY", "DTSTART", "modify", "not-a-time"),
		strictFreeBusyPropertyProbe("malformed DTEND", "VFREEBUSY", "DTEND", "modify", "not-a-time"),
		strictFreeBusyPropertyProbe("equal DTSTART and DTEND", "VFREEBUSY", "DTEND", "modify", "20260202T000000Z"),
		strictFreeBusyPropertyProbe("reversed DTSTART and DTEND", "VFREEBUSY", "DTEND", "modify", "20260201T000000Z"),
	}
	return probes
}

func strictFreeBusyConsistencyVerifyReply(t *harness.T, label string, body []byte, started, ended time.Time) bool {
	valid := true
	if properties := strictSchedulingMatrixProperties(body, "VFREEBUSY", "RECURRENCE-ID"); len(properties) != 0 {
		t.Errorf("%s: REPLY contains forbidden RECURRENCE-ID", label)
		valid = false
	}
	stamps := strictSchedulingMatrixProperties(body, "VFREEBUSY", "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s: DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else if stamp, err := time.Parse("20060102T150405Z", strings.TrimSpace(stamps[0].Value)); err != nil {
		t.Errorf("%s: invalid UTC DTSTAMP %q", label, stamps[0].Value)
		valid = false
	} else if stamp.Before(started) || stamp.After(ended) {
		t.Errorf("%s: DTSTAMP = %s, want generation time in %s..%s", label, stamp.Format("20060102T150405Z"), started.Format("20060102T150405Z"), ended.Format("20060102T150405Z"))
		valid = false
	}
	starts := strictFreeBusyValues(body, "VFREEBUSY", "DTSTART")
	ends := strictFreeBusyValues(body, "VFREEBUSY", "DTEND")
	if len(starts) == 1 && len(ends) == 1 {
		start, startErr := time.Parse("20060102T150405Z", starts[0])
		end, endErr := time.Parse("20060102T150405Z", ends[0])
		if startErr != nil || endErr != nil || !start.Before(end) {
			t.Errorf("%s: invalid REPLY window %q..%q", label, starts[0], ends[0])
			valid = false
		}
	}
	return valid
}

func strictFreeBusyConsistencyVerifyControl(t *harness.T, label string, resp *client.Response, uid, organizer, recipient string, started, ended time.Time) bool {
	if !strictFreeBusyVerifyRecipientSet(t, label, resp, uid, organizer, map[string]bool{recipient: true}) {
		return false
	}
	results := strictFreeBusyParseRecipientResults(t, label, resp)
	result, exists := results[recipient]
	if !exists || !result.hasData {
		return false
	}
	return strictFreeBusyConsistencyVerifyReply(t, label+" calendar-data", result.data, started, ended)
}

func strictFreeBusyConsistencyControl(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, label, uid, organizer, recipient string, body []byte) error {
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	started := time.Now().UTC().Add(-time.Second)
	resp, err := strictFreeBusyPost(ctx, t, body)
	if err != nil {
		return err
	}
	ended := time.Now().UTC().Add(time.Second)
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	if !strictFreeBusyControlState(t, label, endpoints, before, after) {
		return fmt.Errorf("%s changed calendar objects", label)
	}
	if resp.Status != 200 {
		if resp.Status == 403 {
			validOrganizer, xmlErr := strictHasXMLElement(resp.Body, caldavNamespace, "valid-organizer")
			if xmlErr == nil && validOrganizer {
				t.Errorf("%s organizer was rejected", label)
				return fmt.Errorf("%s returned valid-organizer", label)
			}
		}
		if resp.Status == 403 || resp.Status == 404 || resp.Status == 405 || resp.Status == 501 {
			return fmt.Errorf("free-busy POST returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("%s returned HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s failed with HTTP %d", label, resp.Status)
	}
	if !strictFreeBusyConsistencyVerifyControl(t, label, resp, uid, organizer, recipient, started, ended) {
		return fmt.Errorf("%s response is invalid", label)
	}
	return nil
}

func strictFreeBusyConsistencyRunProbe(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, organizers []string, probe strictFreeBusyProbe, body []byte) error {
	classification := strictFreeBusyConsistencyClassify(body, organizers)
	if classification.status != probe.status || classification.precondition != probe.precondition {
		return fmt.Errorf("%s classifier returned %+v, want %d %s", probe.name, classification, probe.status, probe.precondition)
	}
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictFreeBusyPost(ctx, t, body)
	if err != nil {
		return err
	}
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	label := "19e.18c " + probe.name
	strictImplicitFailureExpectUnchanged(t, label, endpoints, before, after)
	strictExpectError(t, label+" rejection", resp, probe.status, caldavNamespace, probe.precondition)
	return nil
}

func strictFreeBusyConsistencyRun(ctx context.Context, t *harness.T) error {
	organizers := t.Feats.CalendarUserAddresses
	organizer := organizers[0]
	recipient, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	if recipient == "" {
		return fmt.Errorf("second-user calendar address is required: %w", fixtures.ErrUnsupported)
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if home == "" {
		return fmt.Errorf("second-user calendar home is required: %w", fixtures.ErrUnsupported)
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if inbox == "" {
		return fmt.Errorf("second-user scheduling inbox is required: %w", fixtures.ErrUnsupported)
	}
	secondSeen := map[string]bool{}
	var secondObjects []string
	trackSecond := func(href string) {
		canonical := strictDefaultCalendarHref(href)
		if canonical != "" && !secondSeen[canonical] {
			secondSeen[canonical] = true
			secondObjects = append(secondObjects, canonical)
		}
	}
	endpoints := &strictImplicitFailureEndpoints{
		organizer: &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL},
		recipient: &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond},
	}
	initial, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cleanupSecond := func() {
			for i := len(secondObjects) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client2, secondObjects[i]); err != nil {
					t.Errorf("second-user consistency cleanup %s: %v", secondObjects[i], err)
				}
			}
		}
		cleanupFirst := func() {
			created := t.Fixtures.Created()
			for i := len(created) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client, created[i]); err != nil {
					t.Errorf("first-user consistency cleanup %s: %v", created[i], err)
				}
			}
		}
		cleanupSecond()
		cleanupFirst()
		residual, residualErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if residualErr != nil {
			t.Errorf("consistency residual snapshot: %v", residualErr)
		} else {
			strictImplicitFailureDiff(t, endpoints.organizer, initial.organizer.calendar, residual.organizer.calendar)
			strictImplicitFailureDiff(t, endpoints.organizer, initial.organizer.inbox, residual.organizer.inbox)
			strictImplicitFailureDiff(t, endpoints.recipient, initial.recipient.calendar, residual.recipient.calendar)
			strictImplicitFailureDiff(t, endpoints.recipient, initial.recipient.inbox, residual.recipient.inbox)
		}
		cleanupSecond()
		cleanupFirst()
		final, finalErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if finalErr != nil {
			t.Errorf("consistency final snapshot: %v", finalErr)
		} else {
			strictImplicitFailureExpectUnchanged(t, "19e.18c cleanup", endpoints, initial, final)
		}
	}()
	uid := fmt.Sprintf("strict-freebusy-consistency-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	controlUID := uid + "-control"
	controlBody, err := strictFreeBusyConsistencyRequestBody(controlUID, organizer, recipient)
	if err != nil {
		return err
	}
	if err := strictFreeBusyConsistencyControl(ctx, t, endpoints, "19e.18c valid control", controlUID, organizer, recipient, strictFreeBusyLexical(controlBody, 1)); err != nil {
		return err
	}
	for i, alternate := range organizers[1:] {
		alternateUID := fmt.Sprintf("%s-alternate-%d", uid, i)
		alternateBody, err := strictFreeBusyConsistencyRequestBody(alternateUID, alternate, recipient)
		if err != nil {
			return err
		}
		if err := strictFreeBusyConsistencyControl(ctx, t, endpoints, "19e.18c alternate organizer", alternateUID, alternate, recipient, strictFreeBusyLexical(alternateBody, i%2)); err != nil {
			return err
		}
	}
	for i, probe := range strictFreeBusyConsistencyProbes() {
		base, err := strictFreeBusyConsistencyRequestBody(fmt.Sprintf("%s-%02d", uid, i), organizer, recipient)
		if err != nil {
			return fmt.Errorf("%s fixture: %w", probe.name, err)
		}
		mutated, err := probe.mutate(base)
		if err != nil {
			return fmt.Errorf("%s fixture: %w", probe.name, err)
		}
		body := strictFreeBusyLexical(mutated, i%2)
		if err := strictFreeBusyConsistencyRunProbe(ctx, t, endpoints, organizers, probe, body); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictFreeBusyConsistency(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-freebusy-consistency",
		Cases: []harness.Case{
			{
				ID: "19e.18c-freebusy-property-consistency", Group: "strict-freebusy-consistency", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingMatrixRequired,
				Run: strictSchedulingDeliveryCase("19e.18c", strictFreeBusyConsistencyRun),
			},
		},
	})
}
