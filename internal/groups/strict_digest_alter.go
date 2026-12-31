package groups

import (
	"errors"
	"fmt"
	"strings"
)

var errStrictDigestAlterationNotApplicable = errors.New("digest alteration not applicable")

type strictDigestAuthParameter struct {
	name   string
	value  string
	quoted bool
}

type strictDigestAuthHeader struct {
	parameters []strictDigestAuthParameter
}

func strictDigestAuthSplit(value string) ([]string, error) {
	var parts []string
	start := 0
	quoted := false
	escaped := false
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
		case ',':
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	if quoted || escaped {
		return nil, fmt.Errorf("unterminated quoted-string")
	}
	parts = append(parts, value[start:])
	return parts, nil
}

func strictDigestAuthValue(raw string) (string, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false, fmt.Errorf("empty parameter value")
	}
	if raw[0] != '"' {
		if strings.ContainsAny(raw, " \t\"") {
			return "", false, fmt.Errorf("invalid token value")
		}
		return raw, false, nil
	}
	var value strings.Builder
	escaped := false
	for i := 1; i < len(raw); i++ {
		current := raw[i]
		if escaped {
			value.WriteByte(current)
			escaped = false
			continue
		}
		if current == '\\' {
			escaped = true
			continue
		}
		if current == '"' {
			if strings.TrimSpace(raw[i+1:]) != "" {
				return "", false, fmt.Errorf("data after quoted-string")
			}
			return value.String(), true, nil
		}
		value.WriteByte(current)
	}
	return "", false, fmt.Errorf("unterminated quoted-string")
}

func strictDigestParseAuthHeader(value string) (*strictDigestAuthHeader, error) {
	value = strings.TrimSpace(value)
	if len(value) < 7 || !strings.EqualFold(value[:7], "Digest ") {
		return nil, fmt.Errorf("not a Digest Authorization header")
	}
	parts, err := strictDigestAuthSplit(value[7:])
	if err != nil {
		return nil, err
	}
	header := &strictDigestAuthHeader{}
	for _, part := range parts {
		name, raw, found := strings.Cut(strings.TrimSpace(part), "=")
		name = strings.ToLower(strings.TrimSpace(name))
		if !found || name == "" || strings.ContainsAny(name, " \t") {
			return nil, fmt.Errorf("invalid authorization parameter")
		}
		parameterValue, quoted, err := strictDigestAuthValue(raw)
		if err != nil {
			return nil, err
		}
		header.parameters = append(header.parameters, strictDigestAuthParameter{name: name, value: parameterValue, quoted: quoted})
	}
	return header, nil
}

func (h *strictDigestAuthHeader) get(name string) (string, bool) {
	for _, parameter := range h.parameters {
		if parameter.name == name {
			return parameter.value, true
		}
	}
	return "", false
}

func (h *strictDigestAuthHeader) set(name, value string) {
	quoted := name != "algorithm" && name != "qop" && name != "nc"
	for i := range h.parameters {
		if h.parameters[i].name == name {
			h.parameters[i].value = value
			h.parameters[i].quoted = quoted
			return
		}
	}
	h.parameters = append(h.parameters, strictDigestAuthParameter{name: name, value: value, quoted: quoted})
}

func (h *strictDigestAuthHeader) remove(name string) bool {
	removed := false
	kept := h.parameters[:0]
	for _, parameter := range h.parameters {
		if parameter.name == name {
			removed = true
			continue
		}
		kept = append(kept, parameter)
	}
	h.parameters = kept
	return removed
}

func strictDigestAuthQuote(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func (h *strictDigestAuthHeader) String() string {
	var result strings.Builder
	result.WriteString("Digest ")
	for i, parameter := range h.parameters {
		if i != 0 {
			result.WriteString(", ")
		}
		result.WriteString(parameter.name)
		result.WriteByte('=')
		if parameter.quoted {
			result.WriteString(strictDigestAuthQuote(parameter.value))
		} else {
			result.WriteString(parameter.value)
		}
	}
	return result.String()
}

func strictDigestAlterAuthorization(value, alteration, alternateURI string) (string, error) {
	header, err := strictDigestParseAuthHeader(value)
	if err != nil {
		return "", err
	}
	if alteration == "malformed" {
		return `Digest username="unterminated`, nil
	}
	if alteration == "reordered-valid" {
		for left, right := 0, len(header.parameters)-1; left < right; left, right = left+1, right-1 {
			header.parameters[left], header.parameters[right] = header.parameters[right], header.parameters[left]
		}
		return header.String(), nil
	}
	require := func(name string) (string, error) {
		parameterValue, exists := header.get(name)
		if !exists {
			return "", errStrictDigestAlterationNotApplicable
		}
		return parameterValue, nil
	}
	switch alteration {
	case "missing-username", "missing-nonce", "missing-uri", "missing-response", "missing-cnonce", "missing-nc", "missing-qop":
		name := strings.TrimPrefix(alteration, "missing-")
		if !header.remove(name) {
			return "", errStrictDigestAlterationNotApplicable
		}
	case "invalid-response":
		response, err := require("response")
		if err != nil {
			return "", err
		}
		if response == "" {
			return "", fmt.Errorf("empty response value")
		}
		replacement := "0"
		if response[0] == '0' {
			replacement = "1"
		}
		header.set("response", replacement+response[1:])
	case "altered-nonce":
		nonce, err := require("nonce")
		if err != nil {
			return "", err
		}
		header.set("nonce", nonce+"-altered")
	case "altered-opaque":
		opaque, exists := header.get("opaque")
		if exists {
			opaque += "-altered"
		} else {
			opaque = "altered"
		}
		header.set("opaque", opaque)
	case "altered-qop":
		qop, _ := header.get("qop")
		altered := "auth"
		if qop == "auth" {
			altered = "auth-int"
		}
		header.set("qop", altered)
	case "uri-mismatch":
		if alternateURI == "" {
			return "", errStrictDigestAlterationNotApplicable
		}
		header.set("uri", alternateURI)
	default:
		return "", fmt.Errorf("unknown digest alteration %q", alteration)
	}
	return header.String(), nil
}

var strictDigestAlterationNames = []string{
	"missing-username",
	"missing-nonce",
	"missing-uri",
	"missing-response",
	"missing-cnonce",
	"missing-nc",
	"missing-qop",
	"malformed",
	"invalid-response",
	"altered-nonce",
	"altered-opaque",
	"altered-qop",
	"uri-mismatch",
}
