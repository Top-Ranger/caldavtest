package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictDigestDualVariant struct {
	name      string
	starFirst bool
	mixedCase bool
	reverse   bool
}

var strictDigestDualVariants = []strictDigestDualVariant{
	{name: "username-first"},
	{name: "star-first", starFirst: true},
	{name: "reordered-mixed-case", starFirst: true, mixedCase: true, reverse: true},
}

type strictDigestDualCounts struct {
	probes   int
	statuses map[int]int
}

func (c *strictDigestDualCounts) record(status int) {
	c.probes++
	if c.statuses == nil {
		c.statuses = map[int]int{}
	}
	c.statuses[status]++
}

func strictDigestDualExtValue(value string) string {
	const hexadecimal = "0123456789ABCDEF"
	var result strings.Builder
	for i := 0; i < len(value); i++ {
		current := value[i]
		if current >= 'a' && current <= 'z' || current >= 'A' && current <= 'Z' || current >= '0' && current <= '9' || strings.ContainsRune("!#$&+-.^_`|~", rune(current)) {
			result.WriteByte(current)
			continue
		}
		result.WriteByte('%')
		result.WriteByte(hexadecimal[current>>4])
		result.WriteByte(hexadecimal[current&15])
	}
	return result.String()
}

func strictDigestDualAuthorization(value, user string, variant strictDigestDualVariant) (string, error) {
	if !utf8.ValidString(user) {
		return "", fmt.Errorf("username is not UTF-8")
	}
	header, err := strictDigestParseAuthHeader(value)
	if err != nil {
		return "", err
	}
	username, hasUsername := header.get("username")
	_, hasStar := header.get("username*")
	if hasUsername == hasStar {
		return "", fmt.Errorf("valid control must have exactly one username form")
	}
	userhash, _ := header.get("userhash")
	if strings.EqualFold(userhash, "true") && !hasUsername {
		return "", fmt.Errorf("hashed control has no username parameter")
	}
	usernameValue := user
	if strings.EqualFold(userhash, "true") {
		usernameValue = username
	}
	header.remove("username")
	header.remove("username*")
	if variant.reverse {
		for left, right := 0, len(header.parameters)-1; left < right; left, right = left+1, right-1 {
			header.parameters[left], header.parameters[right] = header.parameters[right], header.parameters[left]
		}
	}
	usernameName, starName := "username", "username*"
	if variant.mixedCase {
		usernameName, starName = "Username ", "USERNAME* "
	}
	usernameParameter := strictDigestAuthParameter{name: usernameName, value: usernameValue, quoted: true}
	starParameter := strictDigestAuthParameter{name: starName, value: "UTF-8''" + strictDigestDualExtValue(user), quoted: false}
	first, second := usernameParameter, starParameter
	if variant.starFirst {
		first, second = second, first
	}
	header.parameters = append([]strictDigestAuthParameter{first, second}, header.parameters...)
	dual := header.String()
	if variant.mixedCase {
		dual = strings.Replace(dual, usernameName+"=", usernameName+"= ", 1)
		dual = strings.Replace(dual, starName+"=", starName+"= ", 1)
	}
	return dual, nil
}

func strictDigestDualUser(user, charset string) (string, error) {
	if !utf8.ValidString(user) {
		return "", fmt.Errorf("configured username is not UTF-8")
	}
	if strings.Contains(user, ":") {
		return "", fmt.Errorf("configured username contains a colon")
	}
	if charset != "" {
		if !strings.EqualFold(charset, "UTF-8") {
			return "", fmt.Errorf("configured charset is not UTF-8")
		}
		user = norm.NFC.String(user)
	}
	return user, nil
}

func strictDigestDualDiscover(ctx context.Context, t *harness.T) (*client.Client, bool, error) {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return nil, false, err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return nil, false, harness.NotApplicablef("19f.14a no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return nil, false, harness.NotApplicablef("19f.14a no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return nil, false, err
	}
	return digestClient, true, nil
}

func strictDigestDualRaw(ctx context.Context, cl *client.Client, request client.Request, user string, variant strictDigestDualVariant) (*client.Response, error) {
	authorization := cl.DigestAuthorizationForRequest(request)
	if authorization == "" {
		return nil, fmt.Errorf("no Digest session for %s %s", request.Method, request.Path)
	}
	dual, err := strictDigestDualAuthorization(authorization, user, variant)
	if err != nil {
		return nil, err
	}
	request.RawAuth = dual
	return cl.Do(ctx, request)
}

func strictDigestDualProtectedData(response *client.Response, protected []byte) bool {
	if len(protected) != 0 && bytes.Contains(response.Body, protected) {
		return true
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	return err == nil && len(multistatus.Responses) != 0
}

func strictDigestDualExpect4xx(t *harness.T, label string, response *client.Response, protected []byte) bool {
	protectedData := strictDigestDualProtectedData(response, protected)
	t.Notef("%s status=%d protected-data=%t", label, response.Status, protectedData)
	valid := response.Status >= 400 && response.Status < 500
	if !valid {
		t.Errorf("%s returned HTTP %d, want an appropriate 4xx", label, response.Status)
	}
	if protectedData {
		t.Errorf("%s returned protected data", label)
	}
	return valid && !protectedData
}

func strictDigestDualPROPFIND(ctx context.Context, t *harness.T, cl *client.Client, user string) error {
	request := strictDigestRequest(t)
	request.NoAuth = false
	variant := strictDigestDualVariants[0]
	response, err := strictDigestDualRaw(ctx, cl, request, user, variant)
	if err != nil {
		return err
	}
	label := "19f.14a PROPFIND " + variant.name
	if !strictDigestDualExpect4xx(t, label, response, nil) {
		return fmt.Errorf("%s returned HTTP %d or protected data", label, response.Status)
	}
	return nil
}

func strictDigestDualPUT(ctx context.Context, t *harness.T, cl *client.Client, collection, user string) (*strictDigestDualCounts, error) {
	counts := &strictDigestDualCounts{}
	for _, variant := range strictDigestDualVariants {
		for _, overwrite := range []bool{false, true} {
			mode := "create"
			if overwrite {
				mode = "overwrite"
			}
			label := "19f.14a PUT " + variant.name + " " + mode
			path := fixtures.JoinPath(collection, "dual-"+variant.name+"-"+mode+".txt")
			t.Fixtures.Track(path)
			var baseline []byte
			baselineETag := ""
			var err error
			if overwrite {
				baseline, baselineETag, err = strictDigestWriteBaseline(ctx, cl, path, []byte("baseline-"+variant.name))
				if err != nil {
					return counts, err
				}
			}
			request := strictDigestWriteRequest(http.MethodPut, path, []byte("dual-"+variant.name+"-"+mode))
			response, err := strictDigestDualRaw(ctx, cl, request, user, variant)
			if err != nil {
				return counts, err
			}
			counts.record(response.Status)
			valid := strictDigestDualExpect4xx(t, label, response, baseline)
			if overwrite {
				err = strictDigestWriteExpectUnchanged(ctx, t, cl, label+" rollback", path, baseline, baselineETag)
			} else {
				err = strictDigestWriteExpectMissing(ctx, t, cl, label+" absent", path)
			}
			if err != nil {
				return counts, err
			}
			if !valid {
				return counts, fmt.Errorf("%s returned HTTP %d or protected data", label, response.Status)
			}
		}
	}
	return counts, nil
}

func strictDigestDualTrackLocation(t *harness.T, response *client.Response) {
	if location := response.Headers.Get("Location"); location != "" {
		t.Fixtures.Track(strictDefaultCalendarRequestPath(location))
	}
}

func strictDigestDualPOSTControl(ctx context.Context, t *harness.T, cl *client.Client, collection string, body []byte, final bool) (bool, error) {
	collectionHref := strictDigestWriteCollectionHref(collection)
	before, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	response, err := cl.Do(ctx, strictDigestWriteRequest(http.MethodPost, collectionHref, body))
	if err != nil {
		return false, err
	}
	strictDigestDualTrackLocation(t, response)
	after, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	added, changed, removed := strictDigestWriteChanges(before, after)
	strictDigestWriteTrackMembers(t, collection, added)
	if response.Status < 200 || response.Status >= 300 {
		if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
			return false, fmt.Errorf("19f.14a rejected POST control changed state: added=%q changed=%q removed=%q", added, changed, removed)
		}
		if response.Status == http.StatusUnauthorized || response.Status >= 500 {
			return false, fmt.Errorf("19f.14a POST control returned HTTP %d", response.Status)
		}
		t.Notef("19f.14a POST control returned HTTP %d; POST dual probes not exercised", response.Status)
		return false, nil
	}
	if len(changed) != 0 || len(removed) != 0 {
		return false, fmt.Errorf("19f.14a POST control changed existing members: changed=%q removed=%q", changed, removed)
	}
	if len(added) == 0 {
		if final {
			return false, fmt.Errorf("19f.14a final POST control produced no observable member")
		}
		t.Notef("19f.14a POST control produced no observable member; POST dual probes not exercised")
		return false, nil
	}
	if len(added) != 1 || !bytes.Equal(after[added[0]].body, body) {
		return false, fmt.Errorf("19f.14a POST control did not add exactly one expected member: added=%q", added)
	}
	return true, nil
}

func strictDigestDualPOST(ctx context.Context, t *harness.T, cl *client.Client, collection, user string) (*strictDigestDualCounts, bool, error) {
	counts := &strictDigestDualCounts{}
	applicable, err := strictDigestDualPOSTControl(ctx, t, cl, collection, []byte("valid-post-control"), false)
	if err != nil || !applicable {
		return counts, false, err
	}
	collectionHref := strictDigestWriteCollectionHref(collection)
	for _, variant := range strictDigestDualVariants {
		label := "19f.14a POST " + variant.name
		before, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return counts, true, err
		}
		request := strictDigestWriteRequest(http.MethodPost, collectionHref, []byte("dual-post-"+variant.name))
		response, err := strictDigestDualRaw(ctx, cl, request, user, variant)
		if err != nil {
			return counts, true, err
		}
		strictDigestDualTrackLocation(t, response)
		counts.record(response.Status)
		valid := strictDigestDualExpect4xx(t, label, response, nil)
		after, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return counts, true, err
		}
		added, changed, removed := strictDigestWriteChanges(before, after)
		strictDigestWriteTrackMembers(t, collection, added)
		if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
			t.Errorf("%s changed collection state: added=%q changed=%q removed=%q", label, added, changed, removed)
			valid = false
		}
		if !valid {
			return counts, true, fmt.Errorf("%s returned HTTP %d, protected data, or changed state", label, response.Status)
		}
	}
	applicable, err = strictDigestDualPOSTControl(ctx, t, cl, collection, []byte("valid-post-final-control"), true)
	if err != nil {
		return counts, true, err
	}
	if !applicable {
		return counts, true, fmt.Errorf("19f.14a final POST control was not applicable")
	}
	return counts, true, nil
}

func strictDigestDualRun(ctx context.Context, t *harness.T) error {
	cl, applicable, err := strictDigestDualDiscover(ctx, t)
	if err != nil || !applicable {
		return err
	}
	collection := davCol(t, "strict-digest-dual")
	if err := t.Fixtures.MKCOL(ctx, collection); err != nil {
		return err
	}
	controlPath := fixtures.JoinPath(collection, "valid-control.txt")
	t.Fixtures.Track(controlPath)
	if err := strictDigestWriteValidPUT(ctx, cl, controlPath, []byte("valid-control")); err != nil {
		return err
	}
	charset, _, ok := cl.DigestAuthorizationInternationalization()
	if !ok {
		return fmt.Errorf("19f.14a no established Digest session")
	}
	user, _ := t.Client.Credentials()
	user, err = strictDigestDualUser(user, charset)
	if err != nil {
		return harness.NotApplicablef("19f.14a %v; duplicate-username vector not exercised", err)
	}
	if err := strictDigestDualPROPFIND(ctx, t, cl, user); err != nil {
		return err
	}
	putCounts, err := strictDigestDualPUT(ctx, t, cl, collection, user)
	t.Notef("19f.14a PUT probes=%d statuses=%v", putCounts.probes, putCounts.statuses)
	if err != nil {
		return err
	}
	qop, session := cl.DigestAuthorizationFeatures()
	if qop == "" && !session {
		t.Notef("19f.14a POST dual probes not exercised without a nonce count to distinguish fresh controls from replays")
		return nil
	}
	postCollection := davCol(t, "strict-digest-dual-post")
	if err := t.Fixtures.MKCOL(ctx, postCollection); err != nil {
		return err
	}
	postCounts, exercised, err := strictDigestDualPOST(ctx, t, cl, postCollection, user)
	if exercised || err != nil {
		t.Notef("19f.14a POST probes=%d statuses=%v", postCounts.probes, postCounts.statuses)
	}
	return err
}
