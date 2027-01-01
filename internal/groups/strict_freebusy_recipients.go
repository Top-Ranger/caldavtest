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

const strictFreeBusyUnknownRecipient = "mailto:caldavtest-recipient@example.invalid"

type strictFreeBusyRecipientResult struct {
	status  string
	class   byte
	data    []byte
	hasData bool
}

func strictFreeBusyParseRecipientResults(t *harness.T, label string, resp *client.Response) map[string]strictFreeBusyRecipientResult {
	if !strictExpectStatus(t, label, resp, 200) {
		return nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed schedule-response: %v", label, err)
		return nil
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" {
		t.Errorf("%s: root is not CALDAV:schedule-response", label)
		return nil
	}
	results := map[string]strictFreeBusyRecipientResult{}
	valid := true
	for _, response := range strictXMLChildren(root, caldavNamespace, "response") {
		recipients := strictXMLChildren(response, caldavNamespace, "recipient")
		statuses := strictXMLChildren(response, caldavNamespace, "request-status")
		data := strictXMLChildren(response, caldavNamespace, "calendar-data")
		if len(recipients) != 1 || len(statuses) != 1 || len(data) > 1 {
			t.Errorf("%s: recipient/request-status/calendar-data counts = %d/%d/%d, want 1/1/0..1", label, len(recipients), len(statuses), len(data))
			valid = false
			continue
		}
		hrefs := strictXMLChildren(recipients[0], davNamespace, "href")
		if len(hrefs) != 1 {
			t.Errorf("%s: recipient href count = %d, want one", label, len(hrefs))
			valid = false
			continue
		}
		href := strings.TrimSpace(strictXMLText(hrefs[0]))
		if href == "" {
			t.Errorf("%s: empty recipient href", label)
			valid = false
			continue
		}
		if _, exists := results[href]; exists {
			t.Errorf("%s: duplicate recipient %q", label, href)
			valid = false
			continue
		}
		status := strings.TrimSpace(strictXMLText(statuses[0]))
		class, ok := strictITIPStatusClass(status)
		if !ok {
			t.Errorf("%s: recipient %s has invalid request-status %q", label, href, status)
			valid = false
			continue
		}
		result := strictFreeBusyRecipientResult{status: status, class: class}
		if len(data) == 1 {
			result.data = []byte(strictXMLText(data[0]))
			result.hasData = true
		}
		results[href] = result
	}
	if !valid {
		return nil
	}
	return results
}

func strictFreeBusyVerifyRecipientSet(t *harness.T, label string, resp *client.Response, uid, organizer string, recipients map[string]bool) bool {
	results := strictFreeBusyParseRecipientResults(t, label, resp)
	if results == nil {
		return false
	}
	valid := true
	if len(results) != len(recipients) {
		t.Errorf("%s: recipient response count = %d, want %d", label, len(results), len(recipients))
		valid = false
	}
	for href, wantSuccess := range recipients {
		result, exists := results[href]
		if !exists {
			t.Errorf("%s: missing response for recipient %s", label, href)
			valid = false
			continue
		}
		if wantSuccess {
			if result.class != '2' {
				t.Errorf("%s: recipient %s request-status = %q, want success", label, href, result.status)
				valid = false
			}
			if !result.hasData {
				t.Errorf("%s: successful recipient %s omitted calendar-data", label, href)
				valid = false
				continue
			}
			if !strictFreeBusyVerifyReplyBody(t, label+" "+href, result.data, uid, organizer, href) {
				valid = false
			}
			continue
		}
		code, _, _ := strings.Cut(result.status, ";")
		if strings.TrimSpace(code) != "3.7" {
			t.Errorf("%s: unknown recipient %s request-status = %q, want 3.7", label, href, result.status)
			valid = false
		}
		if result.hasData {
			t.Errorf("%s: unknown recipient %s returned calendar-data", label, href)
			valid = false
		}
	}
	for href := range results {
		if _, expected := recipients[href]; !expected {
			t.Errorf("%s: unexpected recipient %s", label, href)
			valid = false
		}
	}
	return valid
}

func strictFreeBusyRecipientExchange(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, label, uid, organizer string, body []byte, recipients map[string]bool, unknownOnly bool) error {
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
	if unknownOnly {
		if !strictImplicitFailureExpectUnchanged(t, label, endpoints, before, after) {
			return fmt.Errorf("%s changed calendar or inbox state", label)
		}
	} else if !strictFreeBusyControlState(t, label, endpoints, before, after) {
		return fmt.Errorf("%s changed calendar objects", label)
	}
	if !strictFreeBusyVerifyRecipientSet(t, label, resp, uid, organizer, recipients) {
		return fmt.Errorf("%s response is invalid", label)
	}
	return nil
}

func strictFreeBusyRecipientsRun(ctx context.Context, t *harness.T) error {
	organizer := t.Feats.CalendarUserAddresses[0]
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
					t.Errorf("second-user recipient cleanup %s: %v", secondObjects[i], err)
				}
			}
		}
		cleanupFirst := func() {
			created := t.Fixtures.Created()
			for i := len(created) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client, created[i]); err != nil {
					t.Errorf("first-user recipient cleanup %s: %v", created[i], err)
				}
			}
		}
		cleanupSecond()
		cleanupFirst()
		residual, residualErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if residualErr != nil {
			t.Errorf("recipient residual snapshot: %v", residualErr)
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
			t.Errorf("recipient final snapshot: %v", finalErr)
		} else {
			strictImplicitFailureExpectUnchanged(t, "19e.18b cleanup", endpoints, initial, final)
		}
	}()
	uid := fmt.Sprintf("strict-freebusy-recipients-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	knownUID := uid + "-known"
	knownBody := strictFreeBusyLexical(strictFreeBusyRequestBody(knownUID, organizer, recipient), 1)
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictFreeBusyPost(ctx, t, knownBody)
	if err != nil {
		return err
	}
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	if !strictFreeBusyControlState(t, "19e.18b known control", endpoints, before, after) {
		return fmt.Errorf("known control changed calendar objects")
	}
	if resp.Status != 200 {
		if resp.Status == 403 {
			validOrganizer, xmlErr := strictHasXMLElement(resp.Body, caldavNamespace, "valid-organizer")
			if xmlErr == nil && validOrganizer {
				t.Errorf("19e.18b known control organizer was rejected")
				return fmt.Errorf("known control returned valid-organizer")
			}
		}
		if resp.Status == 403 || resp.Status == 404 || resp.Status == 405 || resp.Status == 501 {
			return fmt.Errorf("free-busy POST returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("19e.18b known control returned HTTP %d, want 200", resp.Status)
		return fmt.Errorf("known free-busy control failed with HTTP %d", resp.Status)
	}
	if !strictFreeBusyVerifyRecipientSet(t, "19e.18b known control", resp, knownUID, organizer, map[string]bool{recipient: true}) {
		return fmt.Errorf("known control response is invalid")
	}
	unknownUID := uid + "-unknown"
	unknownBody := strictFreeBusyLexical(strictFreeBusyRequestBody(unknownUID, organizer, strictFreeBusyUnknownRecipient), 0)
	if err := strictFreeBusyRecipientExchange(ctx, t, endpoints, "19e.18b unknown recipient", unknownUID, organizer, unknownBody, map[string]bool{strictFreeBusyUnknownRecipient: false}, true); err != nil {
		return err
	}
	mixedUID := uid + "-mixed"
	mixedBase := strictFreeBusyRequestBody(mixedUID, organizer, recipient)
	mixedBase, err = strictFreeBusyDuplicate(mixedBase, "VFREEBUSY", "ATTENDEE", strictFreeBusyUnknownRecipient)
	if err != nil {
		return err
	}
	mixedBody := strictFreeBusyLexical(mixedBase, 1)
	return strictFreeBusyRecipientExchange(ctx, t, endpoints, "19e.18b mixed recipients", mixedUID, organizer, mixedBody, map[string]bool{recipient: true, strictFreeBusyUnknownRecipient: false}, false)
}

func registerStrictFreeBusyRecipients(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-freebusy-recipients",
		Cases: []harness.Case{
			{
				ID: "19e.18b-freebusy-recipients", Group: "strict-freebusy-recipients", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingMatrixRequired,
				Run: strictSchedulingDeliveryCase("19e.18b", strictFreeBusyRecipientsRun),
			},
		},
	})
}
