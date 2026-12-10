# caldavtest: RFC conformance review of the test cases

Scope: static review of all 351 cases in `internal/groups/*.go`, the request builders in
`internal/dav`, `internal/fixtures` and the fixtures in `internal/testdata`, checked against the RFC text.
RFC 4791, 6578, 6638, 3744, 5323, 5546 and 6352 were fetched and grepped. RFC 4918, 3253, 5689 and 7240 were
checked from memory only.

Not done: the suite was **not** run against any server. Every finding below is a case where the test asserts
something the RFC does not say, or sends a request the RFC does not define. A server is not used as the oracle.

Baseline: `go build`, `go vet`, `go test -race ./...` and `gofmt` are all clean.
`internal/groups` has about 0.1% unit-test coverage, so none of the problems below are caught by the existing tests.

Confidence: **High** means confirmed against RFC text or by running code. **Medium** is a reasoned reading.
**Low** is a judgement call.

---

## 1. Systemic defects (affect many cases)

### S1. Undeclared `D:` namespace prefix in PROPFIND/PROPPATCH bodies. High
`dav.PropfindBody` (`internal/dav/dav.go:140`) wraps caller-supplied property fragments in
`<propfind xmlns="DAV:"><prop>…`. Callers pass `"<D:resourcetype/>"`, `"<D:getetag/>"` and similar, but `D` is never
declared. `PropPatchSetBody` and `PropPatchRemoveBody` do the same.

- I verified that Python's expat rejects this with `unbound prefix`.
- Go's `encoding/xml` accepts it, which is why the in-repo fake-server tests pass. The Go decoder yields namespace `"D"`.
- Namespace-aware servers (libxml2, expat, Java SAX, ElementTree) should answer 400, or fail to see the property.
- A static scan found at least **51 of 351 cases** that go through these helpers with `<D:…>` fragments. The scan is a lower bound.
  They include 0.3, 0.4, 0.5, 0.7, 1.1, 1.2, 1.4, 1.6, 1.9, 1.18, 1.19, 1.37, 1.40, 1.43, 1.53, 1.54, 1.57, 3.1, 3.2, 3.7,
  3.8, 3.13, 3.18, 3.22, 4.1, 5.1, 5.2, 5.7b, 5.9, 6.1, 6.16, 8.1, 8.2, 8.11b, 9.9, 10.10, 11.3, 11.4, 11.10–11.12, 12.1, 12.6, 12.8,
  12.9, 13.1, 16.1–16.3 and more.
- Fixture helpers such as `Fixtures.Propfind` and `Fixtures.MKCALENDAR` are also affected, so most setup paths depend on it.
- Fix: declare `xmlns:D="DAV:"` in the wrapper, or make `D:` the root prefix everywhere.

### S2. Test data is never un-locked, so cleanup leaks. High
No code path ever calls UNLOCK except cases 2.2 and 2.3. These cases LOCK a resource and leave it locked:
1.29, 1.40, 1.41, 1.50, 2.1, 2.4–2.8, 2.10–2.17.
`Fixtures.Cleanup` (`fixtures.go`) then DELETEs the file or collection with no `If:` token. RFC 4918 §9.10 and §7 require
423 Locked in that case.
This contradicts the README claim that all test data is cleaned up. Data stays until the lock timeout (60–600 s).
Fix: have `lockFixture` and the other lock sites register an UNLOCK, or add a lock-token map to `Fixtures`.

### S3. Lock-token extraction accepts only `opaquelocktoken:`. High
`lockTokenRe` in `webdav.go` is `opaquelocktoken:[0-9a-fA-F-]+`. RFC 4918 §6.5 no longer mandates that scheme, and its own
examples use `urn:uuid:`. Servers using `urn:uuid:` or bare tokens make `lockFixture` return `errNoToken`. That breaks 1.41,
2.1, and every case in section 2 that needs a token (2.2, 2.3, 2.5–2.8, 2.11, 2.12 and 2.17).
Fix: read the `Lock-Token` response header, or the `DAV:locktoken/DAV:href` element.

### S4. "Exact bytes" comparisons collapse folded lines. Medium
`normalizeWS` is `strings.Join(strings.Fields(s), " ")`. A content-line fold (`CRLF` + space/tab) becomes a single space, but
an unfolded original has no space at that position. Any server that re-serialises and folds at 75 octets therefore mismatches.
Affected: 5.14, 8.10, 8.11c ("PHOTO … byte-identical"), 10.1, 10.7 and `ExpectBodyContainsFolded` callers such as 11.4.
Fix: unfold with `CRLF[ \t]` removal before comparing. Also note that `calendar-data` InnerXML comparisons (10.1, 10.7) break on
CDATA-wrapped or entity-escaped output.

### S5. Mixed bag of vacuous and over-strict assertions. Medium
Cases that cannot fail: 2.17 (accepts 200 or 400), 11.13, 17.14, 17.16, 17.18 and 5.30e/5.30f (return early when Accept-Post
is absent). Negative cases such as 5.12, 5.19, 5.21 and the 10.x group accept any 2xx, so a server that wrongly accepts invalid input
passes. This is intentional ("documented"), but it should be visible in the report as "recorded", not PASS.

---

## 2. Cases whose expectation contradicts an RFC

### Section 5 – CalDAV core (RFC 4791)

| Case | Problem | Conf. |
|---|---|---|
| 5.36 multi-component resource | PUTs one resource with a VEVENT **and** a VTODO and expects success. RFC 4791 §4.1 / `valid-calendar-object-resource` (§5.3.2.1): a calendar object resource MUST NOT contain more than one type of component. A compliant server returns 403. | High |
| 5.22 calendar-query limit | Request body opens `<C:calendar-query>` and closes `</calendar-query>`. That is malformed XML, so a correct server returns 400; the case expects 207/507. `D:limit` is also not part of calendar-query. | High |
| 5.7c unsupported components | Component list contains `"V FREEBUSY"` (with a space), a typo for `VFREEBUSY`, at `caldav.go:230`. | High |
| 5.4 MKCALENDAR in plain collection | Expects 403/409/400. RFC 4791 §4.2 only forbids calendars **inside calendar collections**. A calendar under a plain collection is legal, so 201 is correct. | High |
| 5.19, 5.21 | Accept only 400/207. `valid-filter` and `supported-filter` are preconditions returned as **403** (4791 line ~302: "MUST either be 403 or 409"). 5.16 has the same issue. | High |
| 5.7e max-instances | Uses `Fixtures.PUT` for a COUNT=100000 event, which turns any non-2xx into a test error. `max-instances` (§5.2.9) lets a server reject that PUT. | Medium |
| 5.7d | `if MinDateTime > "1900" { start = <same value> }` is a no-op, and the date is compared as a string. | High |
| 5.30d | Titled "…same-level-400", but comp-filter with prop-filter siblings is legal per the DTD (`time-range?, prop-filter*, comp-filter*`). Passes only because 207 is accepted. | Medium |
| 5.41 | `calendar-data limit="1"` is not an attribute RFC 4791 defines (`limit-recurrence-set` is an element). Test checks nothing. | High |
| 5.45 | Expects 400/403 when MKCALENDAR omits `calendar` resourcetype; the RFC does not require that, since the request is already a MKCALENDAR. | Low |
| 5.38 | Duplicate UID: accepts 2xx or 403 only. The RFC precondition is `no-uid-conflict` (403) but 409 is common. A 2xx pass hides a violation. | Low |

### Section 0 – discovery / Section 1 – WebDAV (RFC 4918)

| Case | Problem | Conf. |
|---|---|---|
| 0.1, 0.10 tokenRe | DAV header values may be Coded-URLs (RFC 4918 §10.1), e.g. `<http://apache.org/dav/propset/fs/1>` as sent by Apache/SVN. `tokenRe` rejects them. | High |
| 0.10 | Requires classes `1`, `2` **and** `3`. Class 2 means LOCK support, which CalDAV does not require; sabre without locking omits it. | High |
| 0.5 | Requires 400/403 for `Depth: infinity`. RFC 4918 §9.1 only says servers MAY reject. A server supporting infinity is compliant. | High |
| 0.4 | Requests `D:calendar-home-set` / `D:addressbook-home-set` in the **DAV:** namespace. They live in the CalDAV/CardDAV namespaces. The case only asserts 207, so it cannot fail. | High |
| 1.56 | Requires a 412 body that starts with `<`. RFC 7232/4918 do not require any body. | Medium |
| 1.46–1.48, 1.50 | PATCH cases send an invented `<D:patch>` XML format and assert 207. RFC 5789 defines no WebDAV XML patch; a server supporting PATCH with another format would answer 415 and fail. | Medium |
| 1.11, 1.20, 1.31 etc. | Require an `ETag` on non-calendar resources. HTTP does not require it. | Low |
| 1.57 | Iterates a Go map (random order), but the probes depend on each other (COPY before MOVE, PUT before DELETE). It also probes methods advertised on `/` against resources elsewhere. Nondeterministic. | Medium |
| Design | Plain WebDAV collections are created in the calendar/addressbook home. Many servers (e.g. Radicale) refuse plain MKCOL there. Cases 1.x then return ERROR instead of SKIP. | Medium |

### Section 2 – Locking: no contradictions beyond S2 and S3.

### Section 3 – ACL (RFC 3744)

| Case | Problem | Conf. |
|---|---|---|
| 3.2, 3.14, 3.15, 3.18, 3.21 | Pseudo-principals are written `<D:principal><D:href>DAV:all</D:href></D:principal>`. RFC 3744 §5.5.1 defines `<D:principal><D:all/></D:principal>` (and `<D:authenticated/>`). Compliant servers answer 403 `recognized-principal`; a server that accepts the href form is the non-compliant one. | High |
| 3.15, 3.18 | Put `<D:inherited/>` (empty) inside an ACE in an ACL request. `inherited` is read-only and contains an `href`; a client must not set it. | High |
| 3.17 | Sends `REPORT <D:need-privileges>`. `need-privileges` is an **error element** in a 403 body (RFC 3744 §7.1.1), not a report. A compliant server answers 403 `supported-report`, whose body does not contain "privilege"; the case then reports a failure. | High |
| 3.7 | Asks for `principal-property-search` and `principal-search-property-set` as PROPFIND properties. They are REPORTs, so the case does not test them. | High |
| 3.12 | Adds `<D:expand/>` inside `acl-principal-prop-set`; that element is not defined there. | Medium |
| 3.2, 3.9, 3.10, 3.14, 3.22 | An ACL request **replaces** the ACL. A single-ACE ACL removes the owner's own rights unless the server keeps protected ACEs, so later cleanup may be denied. | Medium |
| 3.5, 3.16 | Same scenario (user B tries ACL on A's collection); the `<D:protected/>` in 3.5 changes nothing. Duplicate. | Low |

### Section 4 – DeltaV (RFC 3253)
- 4.1: the check passes if the substring `checked-in`/`checked-out` appears anywhere in InnerXML. `Response.Prop()` falls back to the
  404 propstat, whose empty `<checked-in/>` contains that substring. The case can pass for a server with no versioning. (High)
- 4.4: `<D:prop><D:expand-property/></D:prop>` inside a version-tree is not a defined construct. (Medium)
- 4.1 also says "version-controlled resourcetype"; RFC 3253 does not put that in `resourcetype`. (Medium)

### Section 6 – CalDAV scheduling (RFC 6638)

| Case | Problem | Conf. |
|---|---|---|
| 6.3, 6.12, 6.14, 14.1, 14.3, 14.5, 14.8, 14.10 | POST iTIP bodies use `ORGANIZER:mailto:organizer@example.com`. `valid-organizer` (RFC 6638 §5.2.2, 403) requires the ORGANIZER to match the **outbox owner's** calendar-user-address. A compliant server rejects all these "positive" posts. | High |
| 6.14, 14.10 | `METHOD:FREEBUSY` does not exist in RFC 5546 (methods: PUBLISH, REQUEST, REPLY, ADD, CANCEL, REFRESH, COUNTER, DECLINECOUNTER). A free-busy request is `REQUEST` with a VFREEBUSY; a reply is `REPLY`. | High |
| 14.7 | Treats `METHOD:REQUEST` with a VFREEBUSY as invalid. RFC 5546 §3.3.1 defines exactly that as the free/busy request. (Missing ORGANIZER/ATTENDEE would be the real defect.) | High |
| 6.2, 6.19 | Treat `schedule-agent` as a WebDAV property on the inbox/outbox. In RFC 6638 `SCHEDULE-AGENT` is an iCalendar **property parameter** on ATTENDEE/ORGANIZER. A compliant server returns 404 for the property, so 6.2 always fails and 6.19 is meaningless. | High |
| 6.20 | Queries `schedule-default-calendar-URL` on the **principal**. RFC 6638 §9.2: it is defined only on the scheduling Inbox. | High |
| 6.5, 6.7, 6.15, 6.16, 6.17 | POST to the **Inbox**. RFC 6638 defines POST only on the Outbox; 6.16 requires a 2xx from an operation the RFC does not define. | High |
| 6.11 | Requires `Accept-Post` on the outbox. RFC 6638 never mentions Accept-Post. | High |
| 14.3, 6.12 reply | REPLY payload has no ORGANIZER; RFC 5546 §3.2.3 requires it. | Medium |

### Section 7 – Calendar proxy
README and ROADMAP say "RFC 6638 §3–4". RFC 6638 does not mention "proxy" at all (0 occurrences). The feature is a CalendarServer extension,
whose namespace is `http://calendarserver.org/ns/`. It is modelled as `calendar-proxy-read/-write` sub-principals with `group-member-set`,
plus `calendar-proxy-read-for/-write-for` on the user principal.
7.1 and 7.2 request/PROPPATCH `C:calendar-proxy-read` as a property in the **CalDAV** namespace; neither exists. (High)

### Section 8 – CardDAV (RFC 6352)

| Case | Problem | Conf. |
|---|---|---|
| nearly all 8.x, 10.7 | Use `vcard40.vcf` and `version=4.0` unconditionally. RFC 6352 only requires vCard **3.0**; 4.0 is optional (`supported-address-data`). Servers with 3.0 only fail the whole section. | High |
| 8.11c | The PHOTO uses `ENCODING=b;TYPE=PNG` inside a VERSION:4.0 card. vCard 4.0 (RFC 6350) removed `ENCODING`/`TYPE=PNG` in favour of a data: URI, so the fixture is invalid 4.0. | High |
| 8.17 | `D:limit/D:nresults`; CardDAV defines `CARDDAV:limit/nresults` (RFC 6352 §8.6.1). The limit is ignored. | High |
| 8.25 | Same duplicate-UID weakness as 5.38. | Low |
| mkAB | Uses `panic` on fixture failure; the harness records ERROR rather than SKIP. | Low |

### Section 9 – Sync (RFC 6578)
- 9.1–9.13: `syncReport` always sends `Depth: 1`. RFC 6578 §3.2 and §3.3: the report is defined only for Depth 0, and other values result in 400.
  A strict server fails nearly the whole section. 9.10 and 9.12 test depth/level but are the only ones that do it right. (High)
- 9.3, 9.13: accept only 400/410. `valid-sync-token` is a precondition (403 per RFC 4791 line ~302 and 6578 §3.2). 9.8 accepts 403, so the
  section is inconsistent. (High)
- 9.4: `nresults` on a calendar is not guaranteed to be honoured as "≤1 response" when truncated: the server marks the truncated response with
  507 on the request-URI. Case counts raw responses. (Low)

### Section 10 – Payload
- 5.12 and 8.8 loop over **every** file in `ical/invalid` and `vcard/invalid` and require 400/403/415 for each. Those directories include
  fixtures that other cases (10.5, 10.11, 10.12) treat as "may be accepted": `recurrence-id-no-master.ics` (legal: RFC 5546 allows an instance without a
  master), `bare-lf.*`, `long-line.ics` (folding is SHOULD, RFC 5545 §3.1). A lenient server passes 10.x and fails 5.12/8.8. (High)
- `long-line.ics` is also missing DTSTART and PRODID, so rejection does not prove anything about long lines. (High)
- 10.12 requires stored lines ≤75 octets, but RFC 5545 says SHOULD NOT exceed. (Medium)
- 10.1: creates the calendar with VJOURNAL support but never PUTs a VJOURNAL; it also assumes VJOURNAL is supported, while 5.7c treats it as maybe unsupported.
  (Medium)
- 10.9 `bad-email.vcf`: the invalid part is the TYPE parameter value, not the email (EMAIL is free text). Name is misleading. (Low)
- Fixtures contain no `METHOD`, good: RFC 4791 §4.1 forbids it.

### Section 11 – Robustness
- 11.9 and 17.20 send raw requests **without Authorization**. A server that does not reject at HTTP framing level answers 401, which the case counts as
  a failure (expects 400/501). Raw probes also use default TLS verification and treat any connection error as "safe handling", so a TLS error, DNS failure or
  self-signed certificate makes the probe pass vacuously. (Medium)
- 11.5 path traversal: Go-based servers answer 301 for unclean paths; the case accepts only 400/403/404. (Low)
- 11.10 and 17.19 duplicate each other; both fail if neither well-known URL exists, although RFC 6764 §6 well-known is only a SHOULD for servers. (Medium)
- 11.11 injects CRLF in a property **value** and checks the response body, not headers. XML parsers normalise CRLF, so it cannot detect header injection. (Low)

### Section 12 – Extensions
- 12.x match their RFCs at a high level; issue S1 applies (quota, ordering, redirectref cases use `D:`).
- 12.9: the RFC 7953 property is requested but nothing verifies the VAVAILABILITY behaviour. (Low)

### Section 13 – WebDAV SEARCH (RFC 5323)
The whole section is built on the wrong protocol.

| Problem | Evidence | Conf. |
|---|---|---|
| Uses `REPORT` with a `basicsearch` body | RFC 5323 defines the **SEARCH** method with a `DAV:searchrequest` wrapper; "REPORT" does not appear in the RFC. | High |
| `from/scope` has `href` only | RFC 5323: `<!ELEMENT scope (href, depth, include-versions?)>`. `depth` is required. | High |
| `<D:true/>` where-clause | No such operator in the RFC grammar. Used by 13.6, 13.7, 13.8, 13.12. | High |
| Gating | `discovery.go:106` detects support from the `DAV` header. RFC 5323 §4.1/§6 advertises grammars in the `DASL:` header. Section 13 therefore never runs on a real server; if forced, it would send requests no server implements. | High |
| 13.1 | Requests `supported-query-grammar` as a property; only `supported-query-grammar-set` exists. | Medium |

### Section 14 – iTIP: see Section 6 table (same defects).
### Section 15 – Negotiation: no RFC contradictions found. 15.5 depends on jCal feature detection.
### Section 16/17 – HTTP and operational
- 16.4 requires a body and Content-Type on 404/403/400 errors. HTTP does not require either. (Medium)
- 17.4: after a wrong password the case requires 401/403, but web UIs often return 200 with the login form re-rendered. (Low)
- 17.15 requires `Accept-Post` when POST is allowed. Not an RFC requirement for this context. (Low)
- Most of 17 is heuristic HTML parsing (regex-based login-form detection, hardcoded `/logout`); outside RFC scope, and gated on `HasWebUI`.

---

## 3. Repository hygiene
- README/ROADMAP cite "RFC 6638 §3–4" for proxy (wrong) and describe DASL as "basicsearch REPORT" (wrong).
- Case count (351) matches the code.
- `internal/groups` has essentially no unit tests; the `e2e_test.go` fake accepts the malformed `D:` XML (see S1), which is why none of this shows up.

## 4. Suggested fix order
1. S1 (declare `xmlns:D`): one-line change, repairs the most cases.
2. S2/S3 (lock cleanup and token parsing).
3. Sync Depth 0 and 403 tokens (section 9).
4. Remove or rewrite cases that cannot be correct: 5.22 (typo), 5.36, 5.7c, 6.2/6.19/6.20, 6.14/14.10/14.7, 3.17, the 3.x pseudo-principals,
   section 7 and section 13.
5. Gate CardDAV cases on `supported-address-data` and use vCard 3.0 by default.
6. Widen status sets where the RFC says "403 or 409" (5.4, 5.19, 5.21, 9.3, 9.13).
7. Add a namespace-strict XML well-formedness check to the unit tests (parse every request body with a namespace-aware parser). It would have caught S1,
   5.22, and probably more.

## 5. Fix status
Fixed: S1 (`xmlns:D`, plus an undeclared `D:timeout` in LOCK bodies found by the new test; the timeout element is not part of `lockinfo` and was removed), S2/S3, section 9 Depth/status handling, 5.4, 5.7c, 5.7d, 5.19, 5.21, 5.22, 5.36, 3.x pseudo-principals, 3.17 (rewritten with a second user), CardDAV default vCard 3.0, namespace-strict test (`internal/groups/xmlbodies_test.go`).
Open: scheduling/iTIP (6.x, 14.x), proxy (7.x), DASL (13.x), the remaining lower-confidence items.

Update: scheduling (6.x, 14.x) rewritten: ORGANIZER/ATTENDEE derived from the principal's `calendar-user-address-set`, external recipient on `example.invalid`, no `Originator`/`Recipient` headers, success is 200/204, negatives are strict. Removed 6.15, 6.16, 6.17, 6.19 (POST to Inbox / `schedule-agent` property are not in RFC 6638) and all of section 7 (calendar proxy). Case count is now 343.

Update 2 (all High-confidence items): section 0 (Coded-URL DAV tokens, only class 1 required, Depth infinity may be accepted, home-set properties in the right namespaces), 3.7 (REPORT on a principal collection), 3.18 (no `<D:inherited/>` in requests), 5.16 (403 accepted), 5.22 removed (CalDAV defines no `nresults` limit; count now 342), 5.41 (`limit-recurrence-set`), 8.17 (`CARDDAV:limit`, result count checked), section 13 rewritten to RFC 5323 (`SEARCH` method, `searchrequest` wrapper, `scope/depth`, no `true` operator, `DASL` header detection). Medium/Low-confidence items (S4, S5 and the rest) are unchanged.
