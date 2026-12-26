package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

const strictPreferencesCaseID = "19b.10-preference-duplicates-applied-vary"

type strictPreferPreference struct {
	name  string
	value string
}

type strictPreferDuplicate struct {
	name          string
	headers       []string
	first         strictPreferPreference
	second        strictPreferPreference
	unknownSecond bool
}

func strictPreferTokenRune(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}

func strictPreferSplitQuoted(input string, separator rune) ([]string, error) {
	var parts []string
	start := 0
	quoted := false
	escaped := false
	for index, r := range input {
		if escaped {
			escaped = false
			continue
		}
		if quoted && r == '\\' {
			escaped = true
			continue
		}
		if r == '"' {
			quoted = !quoted
			continue
		}
		if r == separator && !quoted {
			parts = append(parts, input[start:index])
			start = index + 1
		}
	}
	if quoted || escaped {
		return nil, fmt.Errorf("unterminated quoted-string")
	}
	parts = append(parts, input[start:])
	return parts, nil
}

func strictPreferWord(input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", fmt.Errorf("empty value")
	}
	if strings.HasPrefix(input, `"`) {
		value, err := strconv.Unquote(input)
		if err != nil {
			return "", err
		}
		return value, nil
	}
	for _, r := range input {
		if !strictPreferTokenRune(r) {
			return "", fmt.Errorf("invalid token value %q", input)
		}
	}
	return input, nil
}

func strictParsePreferenceApplied(headers http.Header) ([]strictPreferPreference, error) {
	values, present := headers[http.CanonicalHeaderKey("Preference-Applied")]
	if !present {
		return nil, nil
	}
	var applied []strictPreferPreference
	for _, line := range values {
		items, err := strictPreferSplitQuoted(line, ',')
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item == "" {
				return nil, fmt.Errorf("empty applied preference")
			}
			if parts, _ := strictPreferSplitQuoted(item, ';'); len(parts) != 1 {
				return nil, fmt.Errorf("parameters are forbidden in Preference-Applied")
			}
			parts, err := strictPreferSplitQuoted(item, '=')
			if err != nil {
				return nil, err
			}
			if len(parts) > 2 {
				return nil, fmt.Errorf("invalid applied preference %q", item)
			}
			name := strings.TrimSpace(parts[0])
			if name == "" {
				return nil, fmt.Errorf("empty preference name")
			}
			for _, r := range name {
				if !strictPreferTokenRune(r) {
					return nil, fmt.Errorf("invalid preference name %q", name)
				}
			}
			preference := strictPreferPreference{name: strings.ToLower(name)}
			if len(parts) == 2 {
				preference.value, err = strictPreferWord(parts[1])
				if err != nil {
					return nil, err
				}
			}
			applied = append(applied, preference)
		}
	}
	return applied, nil
}

func strictPreferMatches(applied strictPreferPreference, want strictPreferPreference) bool {
	return strings.EqualFold(applied.name, want.name) && applied.value == want.value
}

func strictPreferCheckApplied(t *harness.T, label string, resp *client.Response, allowed []strictPreferPreference) []strictPreferPreference {
	applied, err := strictParsePreferenceApplied(resp.Headers)
	if err != nil {
		t.Errorf("%s invalid Preference-Applied: %v", label, err)
		return nil
	}
	for _, preference := range applied {
		permitted := false
		for _, candidate := range allowed {
			if strictPreferMatches(preference, candidate) {
				permitted = true
				break
			}
		}
		if !permitted {
			t.Errorf("%s reported unrequested or unknown Preference-Applied token %s=%q", label, preference.name, preference.value)
		}
	}
	return applied
}

func strictPreferPUT(ctx context.Context, t *harness.T, path, body string, prefer []string) (*client.Response, error) {
	headers := map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	if len(prefer) <= 1 {
		if len(prefer) == 1 {
			headers["Prefer"] = prefer[0]
		}
		return t.Fixtures.Request(ctx, "PUT", path, []byte(body), headers)
	}
	adds := make([]string, 0, len(prefer))
	for _, value := range prefer {
		adds = append(adds, "Prefer: "+value)
	}
	return t.Client.Do(ctx, client.Request{Method: "PUT", Path: "/" + path, Body: []byte(body), Headers: headers, HeaderAdds: adds})
}

func strictPreferSuccess(t *harness.T, label string, resp *client.Response) bool {
	strictNoteStatus(t, label, resp)
	if resp.Status >= 200 && resp.Status < 300 {
		return true
	}
	t.Errorf("%s returned HTTP %d, want successful normal processing", label, resp.Status)
	return false
}

func strictPreferStoredBody(ctx context.Context, t *harness.T, path, want, label string) (string, bool) {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Errorf("%s GET: %v", label, err)
		return "", false
	}
	if resp.Status != 200 {
		t.Errorf("%s GET returned HTTP %d, want 200", label, resp.Status)
		return "", false
	}
	if string(resp.Body) != want {
		t.Errorf("%s stored body = %q, want %q", label, resp.Body, want)
		return string(resp.Body), false
	}
	return string(resp.Body), true
}

func strictPreferBodyKind(resp *client.Response) string {
	if len(resp.Body) == 0 {
		return "minimal"
	}
	return "representation"
}

func strictPreferResponseKind(t *harness.T, label string, resp *client.Response, stored string, storedOK bool) string {
	kind := strictPreferBodyKind(resp)
	if kind == "representation" && (!storedOK || string(resp.Body) != stored) {
		t.Errorf("%s representation body does not match the current stored representation", label)
		return "invalid"
	}
	return kind
}

func strictPreferRequireVary(t *harness.T, label string, resp *client.Response) {
	if !strictHeaderToken(resp.Headers, "Vary", "Prefer") && !strictHeaderToken(resp.Headers, "Vary", "*") {
		t.Errorf("%s supported cache-varying preference omitted Vary: Prefer or Vary: *", label)
	}
}

func strictPreferSetup(ctx context.Context, t *harness.T, root, name string) (string, error) {
	path := root + "/" + name + ".txt"
	if err := putText(ctx, t, path, "seed"); err != nil {
		return path, err
	}
	return path, nil
}

func strictPreferRunUnknown(ctx context.Context, t *harness.T, root string) error {
	path, err := strictPreferSetup(ctx, t, root, "unknown-only")
	if err != nil {
		return err
	}
	resp, err := strictPreferPUT(ctx, t, path, "unknown", []string{"caldavtest-unknown, caldavtest-unknown=value"})
	if err != nil {
		return err
	}
	strictPreferSuccess(t, "unknown-only", resp)
	strictPreferCheckApplied(t, "unknown-only", resp, nil)
	_, _ = strictPreferStoredBody(ctx, t, path, "unknown", "unknown-only")
	return nil
}

func strictPreferRunSupport(ctx context.Context, t *harness.T, root, value string) (bool, error) {
	name := "support-" + value
	path, err := strictPreferSetup(ctx, t, root, name)
	if err != nil {
		return false, err
	}
	want := strictPreferPreference{name: "return", value: value}
	baseline, err := strictPreferPUT(ctx, t, path, "baseline", nil)
	if err != nil {
		return false, err
	}
	strictPreferSuccess(t, name+" baseline", baseline)
	strictPreferCheckApplied(t, name+" baseline", baseline, nil)
	preferred, err := strictPreferPUT(ctx, t, path, "preferred", []string{"return=" + value + ", caldavtest-unknown"})
	if err != nil {
		return false, err
	}
	strictPreferSuccess(t, name+" preferred", preferred)
	stored, storedOK := strictPreferStoredBody(ctx, t, path, "preferred", name+" preferred")
	applied := strictPreferCheckApplied(t, name+" preferred", preferred, []strictPreferPreference{want})
	appliedWant := false
	for _, preference := range applied {
		if strictPreferMatches(preference, want) {
			appliedWant = true
		}
	}
	kind := strictPreferResponseKind(t, name+" preferred", preferred, stored, storedOK)
	baselineKind := strictPreferBodyKind(baseline)
	if appliedWant && kind != value {
		t.Errorf("%s reported return=%s but response behavior was %s", name, value, kind)
	}
	supported := kind == value && (appliedWant || kind != baselineKind)
	if kind == value && !supported {
		t.Notef("reduced coverage: %s behavior matches the default and Preference-Applied is absent", name)
	}
	if kind != value && !appliedWant {
		t.Notef("%s was ignored; servers MAY ignore preferences", name)
	}
	after, err := strictPreferPUT(ctx, t, path, "after", nil)
	if err != nil {
		return supported, err
	}
	strictPreferSuccess(t, name+" no-Prefer after", after)
	strictPreferCheckApplied(t, name+" no-Prefer after", after, nil)
	unknownAfter, err := strictPreferPUT(ctx, t, path, "unknown-after", []string{"caldavtest-unknown"})
	if err != nil {
		return supported, err
	}
	strictPreferSuccess(t, name+" unknown-after", unknownAfter)
	strictPreferCheckApplied(t, name+" unknown-after", unknownAfter, nil)
	_, _ = strictPreferStoredBody(ctx, t, path, "unknown-after", name+" unknown-after")
	if supported {
		for _, check := range []struct {
			label string
			resp  *client.Response
		}{{"baseline", baseline}, {"preferred", preferred}, {"no-Prefer after", after}, {"unknown-after", unknownAfter}} {
			strictPreferRequireVary(t, name+" "+check.label, check.resp)
		}
	} else {
		t.Notef("reduced coverage: %s support was not established; Vary is not asserted", name)
	}
	return supported, nil
}

func strictPreferDuplicates() []strictPreferDuplicate {
	minimal := strictPreferPreference{name: "return", value: "minimal"}
	representation := strictPreferPreference{name: "return", value: "representation"}
	return []strictPreferDuplicate{
		{name: "duplicate-minimal-first", headers: []string{"return=minimal, return=representation"}, first: minimal, second: representation},
		{name: "duplicate-representation-first", headers: []string{"return=representation, return=minimal"}, first: representation, second: minimal},
		{name: "duplicate-lines-minimal", headers: []string{"return=minimal", "return=representation"}, first: minimal, second: representation},
		{name: "duplicate-lines-representation", headers: []string{"return=representation", "return=minimal"}, first: representation, second: minimal},
		{name: "duplicate-case-name", headers: []string{"return=minimal, RETURN=representation"}, first: minimal, second: representation},
		{name: "duplicate-case-value", headers: []string{"return=minimal, return=MINIMAL"}, first: minimal, second: strictPreferPreference{name: "return", value: "MINIMAL"}, unknownSecond: true},
	}
}

func strictPreferRunDuplicate(ctx context.Context, t *harness.T, root string, probe strictPreferDuplicate, supported map[string]bool) (string, error) {
	path, err := strictPreferSetup(ctx, t, root, probe.name)
	if err != nil {
		return "", err
	}
	baseline, err := strictPreferPUT(ctx, t, path, "baseline", nil)
	if err != nil {
		return "", err
	}
	strictPreferSuccess(t, probe.name+" baseline", baseline)
	strictPreferCheckApplied(t, probe.name+" baseline", baseline, nil)
	resp, err := strictPreferPUT(ctx, t, path, "duplicate", probe.headers)
	if err != nil {
		return "", err
	}
	strictPreferSuccess(t, probe.name, resp)
	stored, storedOK := strictPreferStoredBody(ctx, t, path, "duplicate", probe.name)
	allowed := []strictPreferPreference{probe.first, probe.second}
	if probe.unknownSecond {
		allowed = []strictPreferPreference{probe.first}
	}
	applied := strictPreferCheckApplied(t, probe.name, resp, allowed)
	firstApplied, secondApplied := false, false
	for _, preference := range applied {
		if strictPreferMatches(preference, probe.first) {
			firstApplied = true
		}
		if strictPreferMatches(preference, probe.second) {
			secondApplied = true
		}
	}
	if firstApplied && secondApplied {
		t.Errorf("%s reported conflicting duplicate preferences as both applied", probe.name)
	}
	kind := strictPreferResponseKind(t, probe.name, resp, stored, storedOK)
	baselineKind := strictPreferBodyKind(baseline)
	if firstApplied && kind != probe.first.value {
		t.Errorf("%s reported first preference return=%s but behavior was %s", probe.name, probe.first.value, kind)
	}
	if secondApplied && kind != probe.second.value {
		t.Errorf("%s reported later preference return=%s but behavior was %s", probe.name, probe.second.value, kind)
	}
	firstEvidence := firstApplied && kind == probe.first.value
	laterEvidence := secondApplied && kind == probe.second.value
	if kind != baselineKind {
		if kind == probe.first.value {
			firstEvidence = true
		}
		if !probe.unknownSecond && kind == probe.second.value {
			laterEvidence = true
		}
		if probe.unknownSecond && kind != probe.first.value {
			t.Errorf("%s unknown case-sensitive preference value altered processing", probe.name)
		}
	}
	evidence := "unconfirmed"
	if laterEvidence {
		evidence = "later"
		t.Notef("SHOULD: %s honored a later duplicate instead of ignoring it", probe.name)
	} else if firstEvidence {
		evidence = "first"
	} else {
		t.Notef("reduced coverage: %s default behavior does not establish which duplicate was considered", probe.name)
	}
	varyRequired := supported[probe.first.value] || supported[probe.second.value] || firstEvidence || laterEvidence
	if varyRequired {
		strictPreferRequireVary(t, probe.name+" baseline", baseline)
		strictPreferRequireVary(t, probe.name, resp)
	} else {
		t.Notef("reduced coverage: %s support was not established; Vary is not asserted", probe.name)
	}
	return evidence, nil
}

func runStrictPreferences(ctx context.Context, t *harness.T) (runErr error) {
	state := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-10")}
	state.sentinel = state.root + "/sentinel.txt"
	defer func() {
		runErr = errors.Join(runErr, strictAlreadyCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, state.root); err != nil {
		return err
	}
	state.rootCreated = true
	if err := putText(ctx, t, state.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	state.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, state.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	state.baseline, err = strictAlreadyCapture(ctx, t, state.root, state.sentinel)
	if err != nil {
		return err
	}
	for _, name := range []string{"unknown-only", "support-minimal", "support-representation"} {
		state.generated = append(state.generated, state.root+"/"+name+".txt")
	}
	if err := strictPreferRunUnknown(ctx, t, state.root); err != nil {
		return err
	}
	supported := map[string]bool{}
	for _, value := range []string{"minimal", "representation"} {
		supported[value], err = strictPreferRunSupport(ctx, t, state.root, value)
		if err != nil {
			return err
		}
	}
	evidence := map[string]int{}
	for _, probe := range strictPreferDuplicates() {
		state.generated = append(state.generated, state.root+"/"+probe.name+".txt")
		result, err := strictPreferRunDuplicate(ctx, t, state.root, probe, supported)
		if err != nil {
			return err
		}
		evidence[result]++
	}
	t.Notef("preference support minimal=%t representation=%t; duplicate evidence first=%d later=%d unconfirmed=%d", supported["minimal"], supported["representation"], evidence["first"], evidence["later"], evidence["unconfirmed"])
	return nil
}
