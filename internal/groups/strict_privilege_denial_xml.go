package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
)

const strictPrivilegeDenialCaseID = "19c.10-method-privilege-denial-matrix"

func strictPrivilegeKey(local string) strictACEvaluationKey {
	return strictACEvaluationKey{space: davNamespace, local: local}
}

func strictPrivilegePair(resource, space, local string) string {
	return resource + "\x00" + space + "\x00" + local
}

func strictPrivilegeLeak(response *client.Response, secrets []string) error {
	for _, secret := range secrets {
		if secret != "" && bytes.Contains(response.Body, []byte(secret)) {
			return fmt.Errorf("error response exposed protected fixture marker %q", secret)
		}
	}
	return nil
}

func strictPrivilegeDenialError(response *client.Response, cl *client.Client, allowed map[string]bool, secrets []string) error {
	if err := strictPrivilegeLeak(response, secrets); err != nil {
		return err
	}
	if response.Status == http.StatusNotFound {
		return nil
	}
	if response.Status != http.StatusForbidden {
		return fmt.Errorf("returned HTTP %d, want 403 with DAV:need-privileges or existence-hiding 404", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed DAV:error XML: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return fmt.Errorf("response root is not DAV:error")
	}
	needs := strictXMLChildren(root, davNamespace, "need-privileges")
	if len(needs) != 1 {
		return fmt.Errorf("DAV:error contains %d direct DAV:need-privileges elements, want one", len(needs))
	}
	resources := strictXMLChildren(needs[0], davNamespace, "resource")
	if len(resources) == 0 {
		return fmt.Errorf("DAV:need-privileges contains no DAV:resource")
	}
	seen := map[string]bool{}
	for _, resource := range resources {
		if len(resource.Children) != 2 {
			return fmt.Errorf("DAV:resource has %d children, want exactly href and privilege", len(resource.Children))
		}
		hrefs := strictXMLChildren(resource, davNamespace, "href")
		privileges := strictXMLChildren(resource, davNamespace, "privilege")
		if len(hrefs) != 1 || len(privileges) != 1 || len(hrefs[0].Children) != 0 || strings.TrimSpace(hrefs[0].Text) == "" {
			return fmt.Errorf("DAV:resource requires one nonempty href and one privilege")
		}
		resolved, err := strictPrincipalSearchResolveResponse(cl, response, hrefs[0].Text)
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
		seen[pair] = true
		if !allowed[pair] {
			return fmt.Errorf("need-privileges returned unrelated pair %s %s", resolved, key.local)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("DAV:need-privileges contained no valid resource href and lacking privilege")
	}
	return nil
}
