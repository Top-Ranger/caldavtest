package client

import (
	"fmt"
	"net/url"
	"strings"
)

type Link struct {
	Context         *url.URL
	Target          *url.URL
	TargetReference string
	Relation        string
	Parameters      map[string][]string
}

func (l Link) RelationEqual(candidate string) bool {
	return strings.EqualFold(l.Relation, candidate)
}

func cloneLinkURL(value *url.URL) *url.URL {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func linkTokenByte(value byte) bool {
	if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", rune(value))
}

func skipLinkOWS(value string, position int) int {
	for position < len(value) && (value[position] == ' ' || value[position] == '\t') {
		position++
	}
	return position
}

func splitLinkHeader(value string) ([]string, error) {
	var parts []string
	start := 0
	quoted := false
	escaped := false
	angle := false
	for i := 0; i < len(value); i++ {
		current := value[i]
		if quoted {
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current == '"' {
				quoted = false
			}
			continue
		}
		switch current {
		case '"':
			quoted = true
		case '<':
			if angle {
				return nil, fmt.Errorf("nested opening angle bracket at byte %d", i)
			}
			angle = true
		case '>':
			if !angle {
				return nil, fmt.Errorf("unexpected closing angle bracket at byte %d", i)
			}
			angle = false
		case ',':
			if !angle {
				parts = append(parts, value[start:i])
				start = i + 1
			}
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing quoted-pair escape")
	}
	if quoted {
		return nil, fmt.Errorf("unterminated quoted-string")
	}
	if angle {
		return nil, fmt.Errorf("unterminated target")
	}
	parts = append(parts, value[start:])
	return parts, nil
}

func parseLinkURIReference(value string) (*url.URL, error) {
	for i := 0; i < len(value); i++ {
		current := value[i]
		alphaNumeric := current >= 'a' && current <= 'z' || current >= 'A' && current <= 'Z' || current >= '0' && current <= '9'
		if !alphaNumeric && !strings.ContainsRune("-._~:/?#[]@!$&'()*+,;=%", rune(current)) {
			return nil, fmt.Errorf("invalid URI-reference byte 0x%x", current)
		}
	}
	reference, err := url.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("invalid URI-reference")
	}
	return reference, nil
}

func parseLinkQuoted(value string, position int) (string, int, error) {
	if position >= len(value) || value[position] != '"' {
		return "", position, fmt.Errorf("expected quoted-string at byte %d", position)
	}
	position++
	var result strings.Builder
	for position < len(value) {
		current := value[position]
		position++
		if current == '"' {
			return result.String(), position, nil
		}
		if current == '\\' {
			if position >= len(value) {
				return "", position, fmt.Errorf("trailing quoted-pair escape")
			}
			escaped := value[position]
			position++
			if escaped != '\t' && escaped != ' ' && escaped < 0x21 || escaped == 0x7f {
				return "", position, fmt.Errorf("invalid quoted-pair byte 0x%x", escaped)
			}
			result.WriteByte(escaped)
			continue
		}
		if current != '\t' && current < 0x20 || current == 0x7f {
			return "", position, fmt.Errorf("invalid quoted-string byte 0x%x", current)
		}
		result.WriteByte(current)
	}
	return "", position, fmt.Errorf("unterminated quoted-string")
}

func parseLinkParameters(value string, position int) (map[string][]string, error) {
	parameters := map[string][]string{}
	for {
		position = skipLinkOWS(value, position)
		if position == len(value) {
			return parameters, nil
		}
		if value[position] != ';' {
			return nil, fmt.Errorf("expected semicolon at byte %d", position)
		}
		position = skipLinkOWS(value, position+1)
		start := position
		for position < len(value) && linkTokenByte(value[position]) {
			position++
		}
		if start == position {
			return nil, fmt.Errorf("missing parameter name at byte %d", position)
		}
		name := strings.ToLower(value[start:position])
		position = skipLinkOWS(value, position)
		parameterValue := ""
		if position < len(value) && value[position] == '=' {
			position = skipLinkOWS(value, position+1)
			if position >= len(value) {
				return nil, fmt.Errorf("missing value for parameter %s", name)
			}
			if value[position] == '"' {
				var err error
				parameterValue, position, err = parseLinkQuoted(value, position)
				if err != nil {
					return nil, fmt.Errorf("parameter %s: %w", name, err)
				}
			} else {
				start = position
				for position < len(value) && linkTokenByte(value[position]) {
					position++
				}
				if start == position {
					return nil, fmt.Errorf("invalid token value for parameter %s at byte %d", name, position)
				}
				parameterValue = value[start:position]
			}
		}
		parameters[name] = append(parameters[name], parameterValue)
		position = skipLinkOWS(value, position)
		if position < len(value) && value[position] != ';' {
			return nil, fmt.Errorf("unexpected data at byte %d", position)
		}
	}
}

func parseLinkValue(value string, context *url.URL) ([]Link, error) {
	position := skipLinkOWS(value, 0)
	if position >= len(value) || value[position] != '<' {
		return nil, fmt.Errorf("expected target at byte %d", position)
	}
	end := strings.IndexByte(value[position+1:], '>')
	if end < 0 {
		return nil, fmt.Errorf("unterminated target")
	}
	end += position + 1
	targetReference := value[position+1 : end]
	target, err := parseLinkURIReference(targetReference)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	parameters, err := parseLinkParameters(value, end+1)
	if err != nil {
		return nil, err
	}
	relationValues := parameters["rel"]
	if len(relationValues) == 0 {
		return nil, fmt.Errorf("missing rel parameter")
	}
	relations, err := parseLinkRelations(relationValues[0])
	if err != nil {
		return nil, err
	}
	linkContext := cloneLinkURL(context)
	if anchors := parameters["anchor"]; len(anchors) != 0 {
		anchor, err := parseLinkURIReference(anchors[0])
		if err != nil {
			return nil, fmt.Errorf("anchor: %w", err)
		}
		linkContext = context.ResolveReference(anchor)
	}
	resolvedTarget := context.ResolveReference(target)
	links := make([]Link, 0, len(relations))
	for _, relation := range relations {
		links = append(links, Link{
			Context:         cloneLinkURL(linkContext),
			Target:          cloneLinkURL(resolvedTarget),
			TargetReference: targetReference,
			Relation:        relation,
			Parameters:      parameters,
		})
	}
	return links, nil
}

func parseLinkRelations(value string) ([]string, error) {
	if value == "" || strings.HasPrefix(value, " ") || strings.HasSuffix(value, " ") {
		return nil, fmt.Errorf("empty relation-type list")
	}
	parts := strings.Split(value, " ")
	relations := make([]string, 0, len(parts))
	for _, relation := range parts {
		if relation == "" {
			continue
		}
		registered := true
		for i := 0; i < len(relation); i++ {
			current := relation[i]
			lower := current >= 'a' && current <= 'z'
			upper := current >= 'A' && current <= 'Z'
			digit := current >= '0' && current <= '9'
			if i == 0 && !lower && !upper || i > 0 && !lower && !upper && !digit && current != '.' && current != '-' {
				registered = false
				break
			}
		}
		if registered {
			relations = append(relations, relation)
			continue
		}
		extension, err := parseLinkURIReference(relation)
		if err != nil || !extension.IsAbs() {
			return nil, fmt.Errorf("invalid relation type")
		}
		relations = append(relations, relation)
	}
	if len(relations) == 0 {
		return nil, fmt.Errorf("empty relation-type list")
	}
	return relations, nil
}

func ParseLinkHeaders(values []string, context *url.URL) ([]Link, error) {
	if context == nil || !context.IsAbs() {
		return nil, fmt.Errorf("absolute link context is required")
	}
	var links []Link
	for headerIndex, header := range values {
		parts, err := splitLinkHeader(header)
		if err != nil {
			return nil, fmt.Errorf("Link header %d: %w", headerIndex, err)
		}
		for valueIndex, part := range parts {
			if strings.TrimSpace(part) == "" {
				continue
			}
			parsed, err := parseLinkValue(part, context)
			if err != nil {
				return nil, fmt.Errorf("Link header %d value %d: %w", headerIndex, valueIndex, err)
			}
			links = append(links, parsed...)
		}
	}
	return links, nil
}
