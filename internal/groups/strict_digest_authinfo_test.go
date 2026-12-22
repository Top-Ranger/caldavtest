package groups

import (
	"encoding/hex"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictDigestAuthInfoSteps(challenge, qop, firstMode, secondMode string, includeSecond bool) []strictDigestSessionStep {
	steps := append(strictDigestSessionPrefix(challenge),
		strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", authenticationInfoMode: firstMode, qop: qop},
	)
	if includeSecond {
		steps = append(steps, strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000002", opaque: "op1", authenticationInfoMode: secondMode, cnonceFrom: 3, qop: qop})
	}
	return steps
}

func strictDigestAuthInfoTrailerSteps(challenge, firstMode, secondMode string, includeSecond bool) []strictDigestSessionStep {
	steps := append(strictDigestSessionPrefix(challenge),
		strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", trailerMode: firstMode, qop: "auth"},
	)
	if includeSecond {
		steps = append(steps, strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000002", opaque: "op1", trailerMode: secondMode, cnonceFrom: 3, qop: "auth"})
	}
	return steps
}

func TestStrictDigestAuthenticationInfoEndToEnd(t *testing.T) {
	authChallenge := strictDigestSessionChallenge("abc123nonce", "op1")
	authIntChallenge := strictDigestSessionChallengeQop("abc123nonce", "op1", "auth-int")
	profiles := []struct {
		name       string
		steps      []strictDigestSessionStep
		want       harness.Status
		wantDetail string
	}{
		{
			name: "no challenge", steps: []strictDigestSessionStep{{scheme: "none", status: 207}},
			want: harness.StatusPass, wantDetail: "no authentication challenge",
		},
		{
			name: "Basic only", steps: []strictDigestSessionStep{{scheme: "none", status: 401, challenge: `Basic realm="dav"`}},
			want: harness.StatusPass, wantDetail: "no usable Digest challenge",
		},
		{
			name: "optional header absent", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "", "", true),
			want: harness.StatusPass, wantDetail: "optional Authentication-Info not emitted across 2 authenticated PROPFINDs",
		},
		{
			name: "valid auth", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "valid", "valid", true),
			want: harness.StatusPass, wantDetail: "validated 2 Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=0",
		},
		{
			name: "valid trailer", steps: strictDigestAuthInfoTrailerSteps(authChallenge, "valid", "valid", true),
			want: harness.StatusPass, wantDetail: "validated 2 Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=0",
		},
		{
			name: "invalid trailer", steps: strictDigestAuthInfoTrailerSteps(authChallenge, "bad-rspauth", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: rspauth mismatch",
		},
		{
			name: "valid auth int", steps: strictDigestAuthInfoSteps(authIntChallenge, "auth-int", "valid", "valid", true),
			want: harness.StatusPass, wantDetail: "validated 2 Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=0",
		},
		{
			name: "valid nextnonce",
			steps: append(strictDigestSessionPrefix(authChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", authenticationInfoMode: "valid-nextnonce", qop: "auth"},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000001", opaque: "op1", authenticationInfoMode: "valid", newCnonce: true, qop: "auth"},
			),
			want: harness.StatusPass, wantDetail: "validated 2 Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=0",
		},
		{
			name: "uppercase names and hexadecimal", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "uppercase", "uppercase", true),
			want: harness.StatusPass, wantDetail: "validated 2 Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=0",
		},
		{
			name: "qop mismatch warnings", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "warning-qop", "warning-qop", true),
			want: harness.StatusPass, wantDetail: "qop warnings=2",
		},
		{
			name: "missing rspauth", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "missing-rspauth", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: missing rspauth",
		},
		{
			name: "missing cnonce", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "missing-cnonce", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: missing cnonce",
		},
		{
			name: "missing nc", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "missing-nc", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: missing nc",
		},
		{
			name: "cnonce mismatch", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "bad-cnonce", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: cnonce mismatch",
		},
		{
			name: "nc mismatch", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "bad-nc", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: nc mismatch",
		},
		{
			name: "short nc", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "short-nc", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: invalid nc",
		},
		{
			name: "rspauth mismatch first response", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "bad-rspauth", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: rspauth mismatch",
		},
		{
			name: "rspauth mismatch second response", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "valid", "bad-rspauth", true),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 2: authentication-info: rspauth mismatch",
		},
		{
			name: "malformed", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "malformed", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: malformed parameters",
		},
		{
			name: "duplicate parameter", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "duplicate", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: malformed parameters",
		},
		{
			name: "unknown response qop", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "unknown-qop", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: invalid response qop",
		},
		{
			name: "nextnonce without required response parameters", steps: strictDigestAuthInfoSteps(authChallenge, "auth", "nextnonce-only", "", false),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1: authentication-info: missing rspauth",
		},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictDigestSessionFake{steps: profile.steps}
			items, exchanges := runStrictDigestFakeCaseID(t, fake, "19f.12a-digest-authentication-info")
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("Authentication-Info result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if len(exchanges) != len(profile.steps) {
				t.Fatalf("exchanges = %d, want %d: %+v", len(exchanges), len(profile.steps), exchanges)
			}
			body := ""
			for i, exchange := range exchanges {
				step := profile.steps[i]
				if exchange.scheme != step.scheme {
					t.Errorf("exchange %d scheme = %q, want %q", i+1, exchange.scheme, step.scheme)
				}
				if exchange.method != "PROPFIND" || exchange.path != "/cal/" || exchange.depth != "0" {
					t.Errorf("exchange %d = %+v", i+1, exchange)
				}
				if exchange.body == "" {
					t.Errorf("exchange %d has an empty body", i+1)
				}
				if i == 0 {
					body = exchange.body
				} else if exchange.body != body {
					t.Errorf("exchange %d body was not replayed", i+1)
				}
				if exchange.scheme != "digest" {
					continue
				}
				parameters := exchange.parameters
				qop := step.qop
				if qop == "" {
					qop = "auth"
				}
				expected := map[string]string{
					"username": "alice", "realm": "dav@example.com", "uri": "/cal/", "algorithm": "SHA-256", "qop": qop,
					"nonce": step.nonce, "nc": step.nc, "opaque": step.opaque,
				}
				for name, want := range expected {
					if parameters[name] != want {
						t.Errorf("exchange %d %s = %q, want %q", i+1, name, parameters[name], want)
					}
				}
				cnonce, err := hex.DecodeString(parameters["cnonce"])
				if err != nil || len(cnonce) != 16 {
					t.Errorf("exchange %d cnonce is not 16 random bytes: %q", i+1, parameters["cnonce"])
				}
				if got, want := parameters["response"], strictDigestSessionResponse(exchange); got != want {
					t.Errorf("exchange %d response = %q, want %q", i+1, got, want)
				}
				if step.cnonceFrom > 0 && parameters["cnonce"] != exchanges[step.cnonceFrom-1].parameters["cnonce"] {
					t.Errorf("exchange %d did not reuse cnonce from exchange %d", i+1, step.cnonceFrom)
				}
				if step.newCnonce && i > 0 && parameters["cnonce"] == exchanges[i-1].parameters["cnonce"] {
					t.Errorf("exchange %d did not rotate cnonce", i+1)
				}
			}
		})
	}
}
