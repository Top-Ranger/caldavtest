package groups

import (
	"fmt"
	"strings"

	"caldavtest/internal/ical"
)

const strictPrivateEventsRestrictedProdid = "-//caldavtest//strict restricted filtering//EN"

var strictPrivateEventsRestrictedAllowlist = func() map[string]map[string]bool {
	result := map[string]map[string]bool{}
	for component, allowed := range strictPrivateEventsConfidentialAllowlist {
		if allowed == nil {
			result[component] = nil
			continue
		}
		copied := map[string]bool{}
		for property := range allowed {
			copied[property] = true
		}
		result[component] = copied
	}
	for _, component := range []string{"VEVENT", "VTODO"} {
		result[component]["SUMMARY"] = true
		result[component]["LOCATION"] = true
	}
	result["VJOURNAL"]["SUMMARY"] = true
	return result
}()

func strictPrivateEventsRestrictedSummary(component string) string {
	return "Restricted " + component + " summary"
}

func strictPrivateEventsRestrictedLocation(component string) string {
	return "Restricted " + component + " location"
}

func strictPrivateEventsRestrictedDocument(component, uid, secret string) []byte {
	body := strictPrivateEventsConfidentialDocument(component, uid, "RESTRICTED", secret)
	lines := []string{}
	for _, line := range ical.Unfold(string(body)) {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "PRODID:") {
			line = "PRODID:" + strictPrivateEventsRestrictedProdid
		}
		if strings.HasPrefix(line, "SUMMARY;LANGUAGE=en:") {
			line = "SUMMARY;LANGUAGE=en:" + strictPrivateEventsRestrictedSummary(component)
			lines = append(lines, line)
			if component == "VEVENT" || component == "VTODO" {
				lines = append(lines, "LOCATION;LANGUAGE=en:"+strictPrivateEventsRestrictedLocation(component))
			}
			continue
		}
		if strings.HasPrefix(line, "DESCRIPTION:") {
			line = "DESCRIPTION;LANGUAGE=en:" + secret
		}
		if line == "END:"+component {
			switch component {
			case "VJOURNAL":
				lines = append(lines, "LOCATION;LANGUAGE=en:"+secret)
			case "VFREEBUSY":
				lines = append(lines, "SUMMARY;LANGUAGE=en:"+secret, "LOCATION;LANGUAGE=en:"+secret)
			}
		}
		lines = append(lines, line)
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsRestrictedComponentAllowed(component string) bool {
	_, ok := strictPrivateEventsRestrictedAllowlist[component]
	return ok
}

func strictPrivateEventsRestrictedPropertyAllowed(component, property string) bool {
	allowed, ok := strictPrivateEventsRestrictedAllowlist[component]
	if !ok {
		return false
	}
	return allowed == nil || allowed[property]
}

func strictPrivateEventsRestrictedFilterComponent(component *strictPrivateEventsComponent) *strictPrivateEventsComponent {
	if !strictPrivateEventsRestrictedComponentAllowed(component.name) {
		return nil
	}
	result := &strictPrivateEventsComponent{name: component.name}
	for _, line := range component.properties {
		name, _, _, ok := strictPrivateEventsProperty(line)
		if ok && strictPrivateEventsRestrictedPropertyAllowed(component.name, name) {
			result.properties = append(result.properties, line)
		}
	}
	for _, child := range component.children {
		if filtered := strictPrivateEventsRestrictedFilterComponent(child); filtered != nil {
			result.children = append(result.children, filtered)
		}
	}
	return result
}

func strictPrivateEventsRestrictedFiltered(body []byte) ([]byte, error) {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return nil, err
	}
	filtered := strictPrivateEventsRestrictedFilterComponent(root)
	if filtered == nil {
		return nil, fmt.Errorf("VCALENDAR root was filtered")
	}
	return []byte(strictPrivateEventsConfidentialRenderComponent(filtered)), nil
}

func strictPrivateEventsRestrictedValidateFiltered(body []byte, requireAccess bool) error {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return err
	}
	var walk func(*strictPrivateEventsComponent, string) error
	walk = func(component *strictPrivateEventsComponent, path string) error {
		current := path + "/" + component.name
		if !strictPrivateEventsRestrictedComponentAllowed(component.name) {
			return fmt.Errorf("%s is not an allowed component", current)
		}
		for _, line := range component.properties {
			name, _, _, ok := strictPrivateEventsProperty(line)
			if !ok {
				return fmt.Errorf("%s contains a malformed property", current)
			}
			if !strictPrivateEventsRestrictedPropertyAllowed(component.name, name) {
				return fmt.Errorf("%s contains non-allowlisted property %s", current, name)
			}
		}
		for _, child := range component.children {
			if err := walk(child, current); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return err
	}
	if requireAccess {
		return strictPrivateEventsCheckAccess(body, "RESTRICTED")
	}
	return nil
}
