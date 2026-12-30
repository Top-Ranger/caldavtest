package groups

import (
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
)

func strictSchedulingDenialNeedNode(node *strictXMLNode, response *client.Response, cl *client.Client, allowed map[string]bool) error {
	if node == nil || node.Name.Space != davNamespace || node.Name.Local != "need-privileges" {
		return fmt.Errorf("error element is not DAV:need-privileges")
	}
	resources := strictXMLChildren(node, davNamespace, "resource")
	if len(resources) == 0 || len(resources) != len(node.Children) {
		return fmt.Errorf("DAV:need-privileges must contain only DAV:resource children")
	}
	seen := map[string]bool{}
	for _, resource := range resources {
		if len(resource.Children) != 2 {
			return fmt.Errorf("DAV:resource has %d children, want href and privilege", len(resource.Children))
		}
		hrefs := strictXMLChildren(resource, davNamespace, "href")
		privileges := strictXMLChildren(resource, davNamespace, "privilege")
		if len(hrefs) != 1 || len(privileges) != 1 || len(hrefs[0].Children) != 0 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return fmt.Errorf("DAV:resource requires one nonempty href and one privilege")
		}
		resolved, err := strictEntryPointResolveHref(cl, response.URL, strictXMLText(hrefs[0]))
		if err != nil {
			return err
		}
		key, err := strictACEvaluationPrivilegeWrapper(privileges[0])
		if err != nil {
			return err
		}
		pair := strictPrivilegePair(strictPrincipalMatchPath(resolved), key.space, key.local)
		if seen[pair] {
			return fmt.Errorf("duplicate need-privileges pair %s %s", resolved, key.local)
		}
		if !allowed[pair] {
			return fmt.Errorf("need-privileges returned unrelated pair %s %s", resolved, key.local)
		}
		seen[pair] = true
	}
	return nil
}

func strictSchedulingDenialTopLevel(response *client.Response, cl *client.Client, path string, keys []strictACEvaluationKey) error {
	if response.Status != http.StatusForbidden {
		return fmt.Errorf("returned HTTP %d, want 403 with DAV:need-privileges", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed DAV:error XML: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" || len(root.Children) != 1 {
		return fmt.Errorf("response root is not one DAV:error precondition")
	}
	needs := strictXMLChildren(root, davNamespace, "need-privileges")
	if len(needs) != 1 {
		return fmt.Errorf("DAV:error contains %d direct DAV:need-privileges elements, want one", len(needs))
	}
	return strictSchedulingDenialNeedNode(needs[0], response, cl, strictSchedulingDenialPairSet(path, keys))
}

func strictSchedulingDenialFreeBusy(response *client.Response, cl *client.Client, attendee, inbox string, keys []strictACEvaluationKey) error {
	if response.Status != http.StatusOK {
		return fmt.Errorf("returned HTTP %d, want 200 schedule-response", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed schedule-response: %v", err)
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" || len(root.Children) != 1 {
		return fmt.Errorf("response root is not one CALDAV:schedule-response recipient")
	}
	responses := strictXMLChildren(root, caldavNamespace, "response")
	if len(responses) != 1 {
		return fmt.Errorf("schedule-response contains %d recipients, want one", len(responses))
	}
	recipientResponse := responses[0]
	recipients := strictXMLChildren(recipientResponse, caldavNamespace, "recipient")
	statuses := strictXMLChildren(recipientResponse, caldavNamespace, "request-status")
	data := strictXMLChildren(recipientResponse, caldavNamespace, "calendar-data")
	errors := strictXMLChildren(recipientResponse, davNamespace, "error")
	descriptions := strictXMLChildren(recipientResponse, davNamespace, "responsedescription")
	if len(recipients) != 1 || len(statuses) != 1 || len(data) != 0 || len(errors) > 1 || len(descriptions) > 1 {
		return fmt.Errorf("recipient/request-status/calendar-data/error/description counts = %d/%d/%d/%d/%d, want 1/1/0/0..1/0..1", len(recipients), len(statuses), len(data), len(errors), len(descriptions))
	}
	if len(recipientResponse.Children) != len(recipients)+len(statuses)+len(errors)+len(descriptions) {
		return fmt.Errorf("recipient response contains unexpected elements")
	}
	hrefs := strictXMLChildren(recipients[0], davNamespace, "href")
	if len(hrefs) != 1 || len(recipients[0].Children) != 1 || !strings.EqualFold(strings.TrimSpace(strictXMLText(hrefs[0])), strings.TrimSpace(attendee)) {
		return fmt.Errorf("recipient href does not match %s", attendee)
	}
	status := strings.TrimSpace(strictXMLText(statuses[0]))
	class, ok := strictITIPStatusClass(status)
	code, _, _ := strings.Cut(status, ";")
	if !ok || class != '3' || strings.TrimSpace(code) != "3.8" {
		return fmt.Errorf("request-status = %q, want 3.8", status)
	}
	if len(errors) == 1 {
		errorNode := errors[0]
		if errorNode.Name.Space != davNamespace || errorNode.Name.Local != "error" || len(errorNode.Children) != 1 {
			return fmt.Errorf("recipient DAV:error must contain one precondition")
		}
		needs := strictXMLChildren(errorNode, davNamespace, "need-privileges")
		if len(needs) != 1 {
			return fmt.Errorf("recipient DAV:error contains %d need-privileges elements, want one", len(needs))
		}
		if err := strictSchedulingDenialNeedNode(needs[0], response, cl, strictSchedulingDenialPairSet(inbox, keys)); err != nil {
			return err
		}
	}
	return nil
}
