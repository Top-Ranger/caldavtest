package client

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type digestChallenge struct {
	parameters map[string]string
	algorithm  string
	session    bool
	newHash    func() hash.Hash
}

type digestSession struct {
	origin     string
	realm      string
	challenge  digestChallenge
	cnonce     string
	ha1Nonce   string
	ha1Cnonce  string
	nonceCount uint32
	generation uint64
	rank       int
	exhausted  bool
}

type digestRequestAuthorization struct {
	header     string
	origin     string
	realm      string
	nonce      string
	generation uint64
	rank       int
	session    digestSession
	uri        string
	qop        string
}

func digestTokenByte(value byte) bool {
	if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", rune(value))
}

func digestToken(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if !digestTokenByte(value[i]) {
			return false
		}
	}
	return true
}

func skipDigestOWS(value string, position int) int {
	for position < len(value) && (value[position] == ' ' || value[position] == '\t') {
		position++
	}
	return position
}

func digestChallengeStart(value string) bool {
	position := skipDigestOWS(value, 0)
	start := position
	for position < len(value) && digestTokenByte(value[position]) {
		position++
	}
	if start == position {
		return false
	}
	if position < len(value) && value[position] == '=' {
		return false
	}
	if position == len(value) || value[position] == ',' {
		return true
	}
	if value[position] != ' ' && value[position] != '\t' {
		return false
	}
	position = skipDigestOWS(value, position)
	return position == len(value) || value[position] != '='
}

func splitDigestHeader(value string, challenges bool) ([]string, error) {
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
			if challenges && !digestChallengeStart(value[i+1:]) {
				continue
			}
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing quoted-pair escape")
	}
	if quoted {
		return nil, fmt.Errorf("unterminated quoted-string")
	}
	parts = append(parts, value[start:])
	return parts, nil
}

func parseDigestQuoted(value string, position int) (string, int, error) {
	if position >= len(value) || value[position] != '"' {
		return "", position, fmt.Errorf("expected quoted-string")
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
				return "", position, fmt.Errorf("invalid quoted-pair")
			}
			result.WriteByte(escaped)
			continue
		}
		if current != '\t' && current < 0x20 || current == 0x7f {
			return "", position, fmt.Errorf("invalid quoted-string byte")
		}
		result.WriteByte(current)
	}
	return "", position, fmt.Errorf("unterminated quoted-string")
}

func parseDigestParameters(value string) (map[string]string, error) {
	parts, err := splitDigestHeader(value, false)
	if err != nil {
		return nil, err
	}
	parameters := map[string]string{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, raw, found := strings.Cut(part, "=")
		name = strings.TrimSpace(name)
		if !found || !digestToken(name) {
			return nil, fmt.Errorf("invalid authentication parameter")
		}
		name = strings.ToLower(name)
		if _, exists := parameters[name]; exists {
			return nil, fmt.Errorf("duplicate authentication parameter")
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil, fmt.Errorf("missing authentication parameter value")
		}
		parameterValue := ""
		if raw[0] == '"' {
			var position int
			parameterValue, position, err = parseDigestQuoted(raw, 0)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(raw[position:]) != "" {
				return nil, fmt.Errorf("unexpected data after quoted-string")
			}
		} else {
			for i := 0; i < len(raw); i++ {
				if raw[i] <= 0x20 || raw[i] == 0x7f || raw[i] == '"' || raw[i] == ',' {
					return nil, fmt.Errorf("invalid authentication parameter value")
				}
			}
			parameterValue = raw
		}
		parameters[name] = parameterValue
	}
	return parameters, nil
}

func digestHashForAlgorithm(algorithm string) (func() hash.Hash, bool, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(algorithm))
	session := strings.HasSuffix(normalized, "-SESS")
	base := normalized
	if session {
		base = strings.TrimSuffix(base, "-SESS")
	}
	switch base {
	case "MD5":
		return md5.New, session, true
	case "SHA-256", "SHA2-256":
		return sha256.New, session, true
	case "SHA-512-256", "SHA-512/256", "SHA2-512-256", "SHA2-512/256":
		return sha512.New512_256, session, true
	default:
		return nil, session, false
	}
}

func digestAlgorithmRank(algorithm string) int {
	normalized := strings.ToUpper(strings.TrimSpace(algorithm))
	normalized = strings.TrimSuffix(normalized, "-SESS")
	switch normalized {
	case "MD5":
		return 1
	case "SHA-256", "SHA2-256":
		return 2
	case "SHA-512-256", "SHA-512/256", "SHA2-512-256", "SHA2-512/256":
		return 3
	default:
		return 0
	}
}

func parseDigestChallenge(value string) (digestChallenge, error) {
	value = strings.TrimSpace(value)
	position := 0
	for position < len(value) && digestTokenByte(value[position]) {
		position++
	}
	if position == 0 || !strings.EqualFold(value[:position], "Digest") {
		return digestChallenge{}, fmt.Errorf("not a Digest challenge")
	}
	parameters, err := parseDigestParameters(value[position:])
	if err != nil {
		return digestChallenge{}, err
	}
	if parameters["realm"] == "" || parameters["nonce"] == "" {
		return digestChallenge{}, fmt.Errorf("missing realm or nonce")
	}
	algorithm, exists := parameters["algorithm"]
	if !exists {
		algorithm = "MD5"
	}
	if strings.TrimSpace(algorithm) == "" {
		return digestChallenge{}, fmt.Errorf("empty algorithm")
	}
	newHash, session, supported := digestHashForAlgorithm(algorithm)
	if !supported {
		newHash = nil
	}
	return digestChallenge{parameters: parameters, algorithm: algorithm, session: session, newHash: newHash}, nil
}

func parseDigestChallenges(values []string) []digestChallenge {
	var challenges []digestChallenge
	for _, value := range values {
		parts, err := splitDigestHeader(value, true)
		if err != nil {
			continue
		}
		for _, part := range parts {
			challenge, err := parseDigestChallenge(part)
			if err == nil {
				challenges = append(challenges, challenge)
			}
		}
	}
	return challenges
}

func digestHashHex(newHash func() hash.Hash, value string) string {
	hashValue := newHash()
	_, _ = hashValue.Write([]byte(value))
	return hex.EncodeToString(hashValue.Sum(nil))
}

func digestQuoted(value string) (string, bool) {
	var result strings.Builder
	result.WriteByte('"')
	for i := 0; i < len(value); i++ {
		current := value[i]
		if current < 0x20 || current == 0x7f {
			return "", false
		}
		if current == '\\' || current == '"' {
			result.WriteByte('\\')
		}
		result.WriteByte(current)
	}
	result.WriteByte('"')
	return result.String(), true
}

func digestSelectQop(offered string) (string, bool) {
	for _, candidate := range strings.Split(offered, ",") {
		if strings.EqualFold(strings.TrimSpace(candidate), "auth") {
			return "auth", true
		}
	}
	for _, candidate := range strings.Split(offered, ",") {
		if strings.EqualFold(strings.TrimSpace(candidate), "auth-int") {
			return "auth-int", true
		}
	}
	return "", false
}

func digestChallengeQop(challenge digestChallenge) string {
	offered, exists := challenge.parameters["qop"]
	if !exists {
		return ""
	}
	qop, _ := digestSelectQop(offered)
	return qop
}

func digestUserhashUnsupported(parameters map[string]string) bool {
	userhash, exists := parameters["userhash"]
	return exists && !strings.EqualFold(userhash, "true") && !strings.EqualFold(userhash, "false")
}

func digestNormalizedCredentials(challenge digestChallenge, user, pass string) (string, string, bool) {
	charset := challenge.parameters["charset"]
	if charset == "" {
		return user, pass, true
	}
	if !strings.EqualFold(charset, "UTF-8") || !utf8.ValidString(user) || !utf8.ValidString(pass) {
		return "", "", false
	}
	return norm.NFC.String(user), norm.NFC.String(pass), true
}

func digestUsernameStar(user string) bool {
	if !utf8.ValidString(user) {
		return false
	}
	for i := 0; i < len(user); i++ {
		if user[i] >= 0x80 {
			return true
		}
	}
	return false
}

func digestAttrChar(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' || strings.ContainsRune("!#$&+-.^_`|~", rune(value))
}

func digestExtValue(value string) string {
	const hexadecimal = "0123456789ABCDEF"
	var result strings.Builder
	for i := 0; i < len(value); i++ {
		current := value[i]
		if digestAttrChar(current) {
			result.WriteByte(current)
			continue
		}
		result.WriteByte('%')
		result.WriteByte(hexadecimal[current>>4])
		result.WriteByte(hexadecimal[current&15])
	}
	return result.String()
}

type digestUserhashOverride int

const (
	digestUserhashDefault digestUserhashOverride = iota
	digestUserhashTrue
	digestUserhashFalse
	digestUserhashOmit
)

func digestAuthorizationForChallenge(method, uri, user, pass string, challenge digestChallenge, cnonce string, body []byte) (string, bool) {
	return digestAuthorizationForChallengeCount(method, uri, user, pass, challenge, cnonce, 1, body)
}

func digestAuthorizationForChallengeCount(method, uri, user, pass string, challenge digestChallenge, cnonce string, nonceCount uint32, body []byte) (string, bool) {
	return digestAuthorizationForChallengeSessionCount(method, uri, user, pass, challenge, cnonce, nonceCount, challenge.parameters["nonce"], cnonce, body)
}

func digestAuthorizationForChallengeSessionCount(method, uri, user, pass string, challenge digestChallenge, cnonce string, nonceCount uint32, ha1Nonce, ha1Cnonce string, body []byte) (string, bool) {
	return digestAuthorizationForChallengeSessionCountUserhash(method, uri, user, pass, challenge, cnonce, nonceCount, ha1Nonce, ha1Cnonce, body, digestUserhashDefault)
}

func digestAuthorizationForChallengeSessionCountUserhash(method, uri, user, pass string, challenge digestChallenge, cnonce string, nonceCount uint32, ha1Nonce, ha1Cnonce string, body []byte, userhashOverride digestUserhashOverride) (string, bool) {
	if challenge.newHash == nil || nonceCount == 0 {
		return "", false
	}
	parameters := challenge.parameters
	if digestUserhashUnsupported(parameters) {
		return "", false
	}
	if charset := parameters["charset"]; charset != "" && !strings.EqualFold(charset, "UTF-8") {
		return "", false
	}
	normalizedUser, normalizedPass, credentialsOK := digestNormalizedCredentials(challenge, user, pass)
	if !credentialsOK {
		return "", false
	}
	user, pass = normalizedUser, normalizedPass
	userhashValue, userhashExists := parameters["userhash"]
	hashUsername := userhashExists && strings.EqualFold(userhashValue, "true")
	includeUserhash := userhashExists
	switch userhashOverride {
	case digestUserhashDefault:
	case digestUserhashTrue:
		hashUsername, includeUserhash = true, true
	case digestUserhashFalse:
		hashUsername, includeUserhash = false, true
	case digestUserhashOmit:
		includeUserhash = false
	default:
		return "", false
	}
	qop := ""
	if offered, exists := parameters["qop"]; exists {
		var ok bool
		qop, ok = digestSelectQop(offered)
		if !ok {
			return "", false
		}
	}
	if (qop != "" || challenge.session) && cnonce == "" || challenge.session && (ha1Nonce == "" || ha1Cnonce == "") {
		return "", false
	}
	hashValue := challenge.newHash
	ha1 := digestHashHex(hashValue, user+":"+parameters["realm"]+":"+pass)
	if challenge.session {
		ha1 = digestHashHex(hashValue, ha1+":"+ha1Nonce+":"+ha1Cnonce)
	}
	a2 := method + ":" + uri
	if qop == "auth-int" {
		a2 += ":" + digestHashHex(hashValue, string(body))
	}
	ha2 := digestHashHex(hashValue, a2)
	nc := fmt.Sprintf("%08x", nonceCount)
	response := ""
	if qop == "" {
		response = digestHashHex(hashValue, ha1+":"+parameters["nonce"]+":"+ha2)
	} else {
		response = digestHashHex(hashValue, ha1+":"+parameters["nonce"]+":"+nc+":"+cnonce+":"+qop+":"+ha2)
	}
	headerUsername := user
	if hashUsername {
		headerUsername = digestHashHex(hashValue, user+":"+parameters["realm"])
	}
	usernameStar := !hashUsername && digestUsernameStar(user)
	username, ok := digestQuoted(headerUsername)
	if !ok {
		return "", false
	}
	realm, ok := digestQuoted(parameters["realm"])
	if !ok {
		return "", false
	}
	uriValue, ok := digestQuoted(uri)
	if !ok {
		return "", false
	}
	nonce, ok := digestQuoted(parameters["nonce"])
	if !ok {
		return "", false
	}
	responseValue, ok := digestQuoted(response)
	if !ok {
		return "", false
	}
	algorithm := challenge.algorithm
	if !digestToken(algorithm) {
		algorithm, ok = digestQuoted(algorithm)
		if !ok {
			return "", false
		}
	}
	var header strings.Builder
	header.WriteString("Digest ")
	if usernameStar {
		header.WriteString("username*=UTF-8''")
		header.WriteString(digestExtValue(user))
	} else {
		fmt.Fprintf(&header, "username=%s", username)
	}
	fmt.Fprintf(&header, ", realm=%s, uri=%s, algorithm=%s, nonce=%s", realm, uriValue, algorithm, nonce)
	if qop != "" || challenge.session {
		cnonceValue, ok := digestQuoted(cnonce)
		if !ok {
			return "", false
		}
		fmt.Fprintf(&header, ", nc=%s, cnonce=%s", nc, cnonceValue)
	}
	if qop != "" {
		fmt.Fprintf(&header, ", qop=%s", qop)
	}
	fmt.Fprintf(&header, ", response=%s", responseValue)
	if opaque, exists := parameters["opaque"]; exists {
		opaqueValue, ok := digestQuoted(opaque)
		if !ok {
			return "", false
		}
		fmt.Fprintf(&header, ", opaque=%s", opaqueValue)
	}
	if includeUserhash {
		value := "false"
		if hashUsername {
			value = "true"
		}
		fmt.Fprintf(&header, ", userhash=%s", value)
	}
	return header.String(), true
}

type digestChallengeSupport int

const (
	digestChallengeSkip digestChallengeSupport = iota
	digestChallengeDeferred
	digestChallengeSupported
)

func digestSupport(challenge digestChallenge) digestChallengeSupport {
	if challenge.newHash == nil {
		return digestChallengeSkip
	}
	if offered, exists := challenge.parameters["qop"]; exists {
		if _, ok := digestSelectQop(offered); !ok {
			return digestChallengeSkip
		}
	}
	if digestUserhashUnsupported(challenge.parameters) {
		return digestChallengeDeferred
	}
	if charset := challenge.parameters["charset"]; charset != "" && !strings.EqualFold(charset, "UTF-8") {
		return digestChallengeDeferred
	}
	return digestChallengeSupported
}

func selectDigestChallenge(values []string) (digestChallenge, bool) {
	for _, challenge := range parseDigestChallenges(values) {
		switch digestSupport(challenge) {
		case digestChallengeSkip:
			continue
		case digestChallengeDeferred:
			return digestChallenge{}, false
		case digestChallengeSupported:
			return challenge, true
		}
	}
	return digestChallenge{}, false
}

func DigestChallengeSupported(values []string) bool {
	_, ok := selectDigestChallenge(values)
	return ok
}

func DigestChallengeValid(values []string) bool {
	for _, challenge := range parseDigestChallenges(values) {
		if digestUserhashUnsupported(challenge.parameters) {
			continue
		}
		if charset := challenge.parameters["charset"]; charset != "" && !strings.EqualFold(charset, "UTF-8") {
			continue
		}
		return true
	}
	return false
}

func DigestChallengeInternationalization(values []string) (string, string, bool) {
	challenge, ok := selectDigestChallenge(values)
	if !ok {
		return "", "", false
	}
	return challenge.parameters["charset"], challenge.parameters["userhash"], true
}

func digestRandomCnonce() (string, error) {
	cnonceBytes := make([]byte, 16)
	if _, err := rand.Read(cnonceBytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(cnonceBytes), nil
}

func digestAuthorizationForHeaders(method, uri, user, pass string, values []string, body []byte) string {
	challenge, ok := selectDigestChallenge(values)
	if !ok {
		return ""
	}
	cnonce, err := digestRandomCnonce()
	if err != nil {
		return ""
	}
	header, ok := digestAuthorizationForChallenge(method, uri, user, pass, challenge, cnonce, body)
	if !ok {
		return ""
	}
	return header
}

func digestAuthorization(method, uri, user, pass, challenge string) string {
	return digestAuthorizationForHeaders(method, uri, user, pass, []string{challenge}, nil)
}

func (c *Client) digestRequestEnabled(req Request) bool {
	return !req.NoAuth && req.RawAuth == "" && (c.scheme == "digest" || c.scheme == "auto")
}

func (c *Client) newDigestCnonce() (string, error) {
	if c.digestCnonce != nil {
		return c.digestCnonce()
	}
	return digestRandomCnonce()
}

func (c *Client) buildDigestAuthorizationLocked(req Request, origin string, challenge digestChallenge) (digestRequestAuthorization, bool) {
	return c.buildDigestAuthorizationLockedUserhash(req, origin, challenge, digestUserhashDefault)
}

func (c *Client) buildDigestAuthorizationLockedUserhash(req Request, origin string, challenge digestChallenge, userhashOverride digestUserhashOverride) (digestRequestAuthorization, bool) {
	current := c.digest
	realm := challenge.parameters["realm"]
	nonce := challenge.parameters["nonce"]
	rank := digestAlgorithmRank(challenge.algorithm)
	if rank == 0 {
		return digestRequestAuthorization{}, false
	}
	next := digestSession{}
	if current != nil && current.origin == origin && current.realm == realm && current.challenge.parameters["nonce"] == nonce {
		if current.exhausted {
			return digestRequestAuthorization{}, false
		}
		if current.nonceCount == ^uint32(0) {
			exhausted := *current
			exhausted.exhausted = true
			c.digest = &exhausted
			return digestRequestAuthorization{}, false
		}
		next = *current
		next.challenge = challenge
		next.nonceCount++
		next.rank = rank
	} else {
		cnonce, err := c.newDigestCnonce()
		if err != nil {
			return digestRequestAuthorization{}, false
		}
		generation := uint64(1)
		if current != nil && current.origin == origin && current.realm == realm {
			generation = current.generation + 1
		}
		next = digestSession{
			origin:     origin,
			realm:      realm,
			challenge:  challenge,
			cnonce:     cnonce,
			ha1Nonce:   nonce,
			ha1Cnonce:  cnonce,
			nonceCount: 1,
			generation: generation,
			rank:       rank,
		}
	}
	uri := c.requestURI(req.Path)
	header, ok := digestAuthorizationForChallengeSessionCountUserhash(req.Method, uri, c.user, c.pass, next.challenge, next.cnonce, next.nonceCount, next.ha1Nonce, next.ha1Cnonce, req.Body, userhashOverride)
	if !ok {
		return digestRequestAuthorization{}, false
	}
	c.digest = &next
	return digestRequestAuthorization{
		header:     header,
		origin:     origin,
		realm:      realm,
		nonce:      nonce,
		generation: next.generation,
		rank:       rank,
		session:    next,
		uri:        uri,
		qop:        digestChallengeQop(next.challenge),
	}, true
}

func (c *Client) DigestAuthorizationForRequest(req Request) string {
	req.Path = normalizePath(req.Path)
	return c.preemptiveDigestAuthorization(req).header
}

func (c *Client) DigestAuthorizationForRequestUserhash(req Request, mode string) (string, error) {
	override := digestUserhashDefault
	switch mode {
	case "default":
	case "true":
		override = digestUserhashTrue
	case "false":
		override = digestUserhashFalse
	case "omit":
		override = digestUserhashOmit
	default:
		return "", fmt.Errorf("unknown Digest userhash mode %q", mode)
	}
	req.Path = normalizePath(req.Path)
	authorization := c.preemptiveDigestAuthorizationUserhash(req, override)
	if authorization.header == "" {
		return "", fmt.Errorf("no Digest session for %s %s", req.Method, req.Path)
	}
	return authorization.header, nil
}

func (c *Client) DigestAuthorizationFeatures() (string, bool) {
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	if c.digest == nil {
		return "", false
	}
	return digestChallengeQop(c.digest.challenge), c.digest.challenge.session
}

func (c *Client) DigestAuthorizationInternationalization() (string, string, bool) {
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	if c.digest == nil {
		return "", "", false
	}
	return c.digest.challenge.parameters["charset"], c.digest.challenge.parameters["userhash"], true
}

func (c *Client) preemptiveDigestAuthorization(req Request) digestRequestAuthorization {
	return c.preemptiveDigestAuthorizationUserhash(req, digestUserhashDefault)
}

func (c *Client) preemptiveDigestAuthorizationUserhash(req Request, userhashOverride digestUserhashOverride) digestRequestAuthorization {
	if !c.digestRequestEnabled(req) {
		return digestRequestAuthorization{}
	}
	origin := c.requestOrigin(req.Path)
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	if c.digest == nil || c.digest.origin != origin || c.digest.exhausted {
		return digestRequestAuthorization{}
	}
	authorization, ok := c.buildDigestAuthorizationLockedUserhash(req, origin, c.digest.challenge, userhashOverride)
	if !ok {
		return digestRequestAuthorization{}
	}
	return authorization
}

func (c *Client) retryDigestAuthorization(req Request, challenge digestChallenge, prior digestRequestAuthorization) (digestRequestAuthorization, bool) {
	if !c.digestRequestEnabled(req) {
		return digestRequestAuthorization{}, false
	}
	origin := c.requestOrigin(req.Path)
	realm := challenge.parameters["realm"]
	nonce := challenge.parameters["nonce"]
	rank := digestAlgorithmRank(challenge.algorithm)
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	current := c.digest
	if prior.header != "" {
		if !strings.EqualFold(challenge.parameters["stale"], "true") || prior.origin != origin || prior.realm != realm || prior.nonce == nonce || rank < prior.rank {
			return digestRequestAuthorization{}, false
		}
		if current != nil && current.origin == prior.origin && current.realm == prior.realm && current.generation != prior.generation {
			return digestRequestAuthorization{}, false
		}
	}
	if current != nil && current.origin == origin && current.realm == realm && current.nonceCount > 0 && rank < current.rank {
		return digestRequestAuthorization{}, false
	}
	return c.buildDigestAuthorizationLocked(req, origin, challenge)
}

func digestNextNonce(values []string) (string, bool) {
	next := ""
	for _, value := range values {
		parameters, err := parseDigestParameters(value)
		if err != nil {
			continue
		}
		candidate, exists := parameters["nextnonce"]
		if !exists {
			continue
		}
		if candidate == "" || next != "" && next != candidate {
			return "", false
		}
		next = candidate
	}
	return next, next != ""
}

func (c *Client) invalidateDigestAuthorization(authorization digestRequestAuthorization) {
	if authorization.header == "" {
		return
	}
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	current := c.digest
	if current != nil && current.origin == authorization.origin && current.realm == authorization.realm && current.generation == authorization.generation && current.challenge.parameters["nonce"] == authorization.nonce {
		c.digest = nil
	}
}

func (c *Client) recordDigestNextNonce(resp *Response, authorization digestRequestAuthorization) {
	if authorization.header == "" {
		return
	}
	nextNonce, ok := digestNextNonce(resp.AuthenticationInfoValues())
	if !ok || nextNonce == authorization.nonce {
		return
	}
	c.digestMu.Lock()
	defer c.digestMu.Unlock()
	current := c.digest
	if current == nil || current.origin != authorization.origin || current.realm != authorization.realm || current.generation != authorization.generation || current.challenge.parameters["nonce"] != authorization.nonce {
		return
	}
	cnonce, err := c.newDigestCnonce()
	if err != nil {
		return
	}
	parameters := make(map[string]string, len(current.challenge.parameters)+1)
	for name, value := range current.challenge.parameters {
		parameters[name] = value
	}
	parameters["nonce"] = nextNonce
	next := *current
	next.challenge.parameters = parameters
	next.cnonce = cnonce
	next.nonceCount = 0
	next.generation++
	next.exhausted = false
	c.digest = &next
}
