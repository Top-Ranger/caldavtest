package client

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

func (r *Response) AuthenticationInfoValues() []string {
	if r == nil {
		return nil
	}
	values := r.Headers.Values("Authentication-Info")
	values = append(values, r.trailer.Values("Authentication-Info")...)
	return values
}

func parseDigestAuthenticationInfo(values []string) (map[string]string, error) {
	combined := map[string]string{}
	for _, value := range values {
		parameters, err := parseDigestParameters(value)
		if err != nil {
			return nil, err
		}
		for name, parameterValue := range parameters {
			if _, exists := combined[name]; exists {
				return nil, fmt.Errorf("duplicate authentication-info parameter %s", name)
			}
			combined[name] = parameterValue
		}
	}
	return combined, nil
}

func digestHexEqual(got, want string) bool {
	gotBytes, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	wantBytes, err := hex.DecodeString(want)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(gotBytes, wantBytes) == 1
}

func digestNCValid(value string) bool {
	if len(value) != 8 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] >= '0' && value[i] <= '9' || value[i] >= 'a' && value[i] <= 'f' || value[i] >= 'A' && value[i] <= 'F' {
			continue
		}
		return false
	}
	return true
}

func (c *Client) expectedDigestRspauth(authorization digestRequestAuthorization, body []byte) string {
	session := authorization.session
	challenge := session.challenge
	if challenge.newHash == nil {
		return ""
	}
	hashValue := challenge.newHash
	user, pass, ok := digestNormalizedCredentials(challenge, c.user, c.pass)
	if !ok {
		return ""
	}
	ha1 := digestHashHex(hashValue, user+":"+session.realm+":"+pass)
	if challenge.session {
		ha1 = digestHashHex(hashValue, ha1+":"+session.ha1Nonce+":"+session.ha1Cnonce)
	}
	a2 := ":" + authorization.uri
	if authorization.qop == "auth-int" {
		a2 += ":" + digestHashHex(hashValue, string(body))
	}
	ha2 := digestHashHex(hashValue, a2)
	if authorization.qop == "" {
		return digestHashHex(hashValue, ha1+":"+authorization.nonce+":"+ha2)
	}
	nc := fmt.Sprintf("%08x", session.nonceCount)
	return digestHashHex(hashValue, ha1+":"+authorization.nonce+":"+nc+":"+session.cnonce+":"+authorization.qop+":"+ha2)
}

func (c *Client) validateDigestAuthenticationInfo(resp *Response, authorization digestRequestAuthorization) {
	if resp == nil || authorization.header == "" {
		return
	}
	values := resp.AuthenticationInfoValues()
	if len(values) == 0 {
		return
	}
	parameters, err := parseDigestAuthenticationInfo(values)
	if err != nil {
		resp.digestError = "authentication-info: malformed parameters"
		return
	}
	requestQop := authorization.qop
	responseQop, hasResponseQop := parameters["qop"]
	if hasResponseQop && !strings.EqualFold(responseQop, "auth") && !strings.EqualFold(responseQop, "auth-int") {
		resp.digestError = "authentication-info: invalid response qop"
		return
	}
	if requestQop == "" && hasResponseQop || requestQop != "" && (!hasResponseQop || !strings.EqualFold(responseQop, requestQop)) {
		resp.digestWarning = "authentication-info: response qop does not match request qop"
	}
	if requestQop != "" || hasResponseQop {
		for _, name := range []string{"rspauth", "cnonce", "nc"} {
			if parameters[name] == "" {
				resp.digestError = "authentication-info: missing " + name
				return
			}
		}
	}
	if nc, exists := parameters["nc"]; exists {
		if !digestNCValid(nc) {
			resp.digestError = "authentication-info: invalid nc"
			return
		}
	}
	if cnonce, exists := parameters["cnonce"]; exists && cnonce != authorization.session.cnonce {
		resp.digestError = "authentication-info: cnonce mismatch"
		return
	}
	if nc, exists := parameters["nc"]; exists {
		expected := fmt.Sprintf("%08x", authorization.session.nonceCount)
		if !strings.EqualFold(nc, expected) {
			resp.digestError = "authentication-info: nc mismatch"
			return
		}
	}
	if rspauth, exists := parameters["rspauth"]; exists {
		expected := c.expectedDigestRspauth(authorization, resp.Body)
		if !digestHexEqual(rspauth, expected) {
			resp.digestError = "authentication-info: rspauth mismatch"
			return
		}
	}
}
