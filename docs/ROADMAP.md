# CalDAV / CardDAV Test Roadmap

Black-box test plan for CalDAV/CardDAV servers. All tests are driven by the features
the server **advertises**:

- `OPTIONS` on the root and on collections → `DAV` header tokens
  (`calendar-access`, `addressbook`, `acl`, `version-control`, `checkout`, `checkin`,
  `unlock`, `calendar-proxy`, `sync-collection`, …), `Allow` header, `Accept-Post`.
- `PROPFIND` on the current-user principal → `current-user-principal`,
  `calendar-home-set`, `addressbook-home-set`, `schedule-inbox-URL`,
  `schedule-outbox-URL`, `principal-collection-set`,
  `supported-principal-collection-set`, `acl-restrictions`.
- `PROPFIND` on collections → `resourcetype` (calendar / addressbook / inbox / outbox),
  `supported-calendar-component-set`, `supported-calendar-data`,
  `supported-address-data`, `max-resource-size`, `min-date-time`, `max-date-time`,
  `calendar-timezone`, `sync-token` support.

A test group **runs only if its feature is advertised**; otherwise it is reported as
`SKIP (not advertised)`. Every group contains positive (P) and negative (N) cases.
"Expected" status codes refer to RFC 4918/4791/6352 unless noted.

Legend: **P** = positive test, **N** = negative test.

---

## 0. Discovery & bootstrap (always runs)

| # | Type | Test | Expected |
|---|------|------|----------|
---

## 1. Core WebDAV (RFC 4918) — runs when server is a WebDAV server (always)

| # | Type | Test | Expected |
|---|------|------|----------|

## 2. Locking (RFC 4918 §6.3–6.6) — runs if `LOCK` in `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|

## 3. ACL (RFC 3744) — runs if `acl` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 4. DeltaV versioning (RFC 3253) — runs if `version-control`/`checkout`/`checkin` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 5. CalDAV core (RFC 4791) — runs if `calendar-access` in `DAV` and `calendar-home-set` found

### 5a. Calendar collection discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|

### 5b. CalDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|

### 5c. Calendar object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|

### 5d. Collations and text-match (RFC 4791 §7.5, RFC 4790, RFC 5051)
| # | Type | Test | Expected |
|---|------|------|----------|
### 5e. Partial calendar-data (RFC 4791 §9.6)
| # | Type | Test | Expected |
|---|------|------|----------|
### 5f. Free-busy aggregation (RFC 4791 §7.10)
Per RFC 4791 §7.10 only opaque VEVENTs and VFREEBUSY components are considered, and the `FBTYPE` value SHOULD be derived from the TRANSP/STATUS table (`STATUS:CANCELLED` → FREE, `STATUS:TENTATIVE` → BUSY-TENTATIVE).

| # | Type | Test | Expected |
|---|------|------|----------|
## 6. CalDAV scheduling (RFC 6638) — runs if `schedule-inbox-URL`/`schedule-outbox-URL` advertised

| # | Type | Test | Expected |
|---|------|------|----------|

### 6a. Schedule-Tag (RFC 6638)
| # | Type | Test | Expected |
|---|------|------|----------|
## 7. Calendar Proxy (Apple extension, draft-level) — runs if `calendar-proxy` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 8. CardDAV (RFC 6352) — runs if `addressbook` in `DAV` and `addressbook-home-set` found

### 8a. Address book discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|

### 8b. CardDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|

### 8c. Address book object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|

### 8d. CardDAV collations (RFC 6352 §8.3, RFC 4790)
| # | Type | Test | Expected |
|---|------|------|----------|
## 9. Collection synchronization (RFC 6578) — runs if `sync-collection` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 10. iCalendar / vCard payload validation (RFC 5545 / RFC 2426 / RFC 6350)

| # | Type | Test | Expected |
|---|------|------|----------|

## 11. Cross-feature / robustness

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 12. Optional WebDAV extensions — each runs only if advertised in `DAV` / `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 13. WebDAV SEARCH / DASL (RFC 5323) — runs if a DASL grammar token (e.g. `DAV:basicsearch`) appears in the `DASL` header

| # | Type | Test | Expected |
|---|------|------|----------|

### 13a. Apple principal property search — runs if `calendarserver-principal-property-search` in `DAV`

The base `principal-property-search` REPORT is RFC 3744; the
`calendarserver-principal-property-search` DAV token and the
`CS:email-address-set` property are Apple's extension. Advertised by Apple
CalendarServer and by sabre/dav ≥ 1.7.2 (2012; visible in real Nextcloud
`DAV` headers), so stable and widespread enough to assert at draft level.

| # | Type | Test | Expected |
|---|------|------|----------|

## 14. iTIP scheduling payload conformance (RFC 5546) — runs with section 6 (scheduling advertised)

| # | Type | Test | Expected |
|---|------|------|----------|

## 15. Content-negotiation data formats — run only if the server accepts the format (probe via `Accept` / `supported-calendar-data` / `supported-address-data`)

| # | Type | Test | Expected |
|---|------|------|----------|

## 16. HTTP-level RFC behaviors (always runs)

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 17. Operational & practical HTTP surface (beyond the RFCs — each runs only if detected)

These are not CalDAV/CardDAV conformance items, but they are part of operating a
real server and are common failure points. Detection is heuristic; anything not
detected is `SKIP`.

### 17a. Web UI over HTTP — runs if `GET /` (unauthenticated) returns `text/html`
| # | Type | Test | Expected |
|---|------|------|----------|

### 17b. Transport, sessions & edge behavior — always probed, cheap
| # | Type | Test | Expected |
|---|------|------|----------|

---

## 18. Sharing (draft-level, not RFCs) — runs if `calendarserver-sharing` or `resource-sharing` in `DAV`

Despite the RFC-only focus, these flows are pinned by two specifications frozen
for a decade or more and implemented by shipping clients (Apple Calendar): the
Apple "CalDAV Sharing and Publishing" notes (September 2012,
`http://calendarserver.org/ns/` namespace) and `draft-pot-webdav-resource-sharing-04`
(2016, `DAV:` namespace). Cases here assert only that draft-defined surface;
server-specific extras (public links, per-object permissions, admin access
levels) are out of scope. Sharee-side cases need a second account
(`-user2`/`-pass2`); without one they report `SKIP`.

### 18a. CalendarServer sharing (`calendarserver-sharing`) — CS: namespace
| # | Type | Test | Expected |
|---|------|------|----------|
### 18b. WebDAV resource sharing (`resource-sharing`) — DAV: namespace
| # | Type | Test | Expected |
|---|------|------|----------|
---

## 19. Strict compliance audit backlog

The feature audit compared every normative reference in `README.md` with the
case IDs **and request/assertion bodies** in `internal/groups/`, not just with
`docs/FEATURES.md`. Material gaps exist in every implemented area below. The 404 existing
cases remain documented in `docs/FEATURES.md`; this section is the unimplemented
backlog.

Rows marked **Tighten** replace or strengthen the named existing case before
that behavior can count as covered. All other rows are new. Unless a row
explicitly says **SHOULD**, its assertions derive from MUST/REQUIRED language.
Optional features remain feature-gated and report `SKIP` when not advertised.
Negative cases must assert the specified status and DAV/CS precondition where
defined, verify that no object, property, share, notification, or scheduling
message was created or changed, and must never accept a 2xx response as a pass.
SHOULD-level checks are reported separately from MUST-level conformance
failures. Table-driven payload cases use one standards violation per fixture.

### 19a. Audit disposition

| Area | Existing evidence | Audit result |
|------|-------------------|--------------|
| HTTP, WebDAV, conditionals, Prefer, PATCH, extended MKCOL (RFC 9110/4918/7232/7240/5789/5689) | Sections 0–2; cases 1.8/1.9, 1.15/1.16, 1.30–1.39, 1.46–1.50 | Partial; atomicity, validator precedence, exact error preconditions, and several method semantics are absent or permissive — 19b |
| ACL and DeltaV (RFC 3744/3253) | Sections 3, 4, 13a | Partial; required principal REPORTs, report response shapes, ACE ordering, and version-history invariants are missing — 19c |
| CalDAV, scheduling, synchronization (RFC 4791/6638/6578) | Sections 5, 6, 9 | Partial; UID and recurrence rules, scheduling response/delivery semantics, sync truncation and `If` integration are missing or incorrect — 19d |
| CardDAV, payloads, iTIP, jCal/xCard (RFC 6352/5545/5546/2426/6350/7265/6351) | Sections 8, 10, 14, 15 | Partial; conversion, filtering, cardinality, full semantic round-trips, and method/component matrices are missing — 19e |
| Principal discovery, DASL, well-known URIs, linking, Digest (RFC 5397/5323/5785/6764/8288/7616) | Sections 0, 11, 13, 16, 17 | Partial; unauthenticated principal behavior, service redirects, query scope/schema, link semantics, and modern Digest behavior are missing — 19f |
| Optional extensions (RFC 4331/5842/3648/4437/7953) | Section 12 | Partial; most groups have only a happy-path probe and accept non-compliant negative results — 19g |
| Apple sharing and notifications | Section 18a | Partial; notification XML, unshare, per-user state, accept response, and change notifications are absent — 19h |
| Apple proxy and principal property search | Sections 7, 13a | Partial; indirect groups and base RFC 3744 REPORT behavior are missing; the Apple-specific PPS document is not pinned — 19i |
| Apple private events and private comments | None | Entirely absent; now tracked as feature-gated draft compliance — 19j and 19k |
| WebDAV resource sharing (draft-pot-webdav-resource-sharing-04) | Section 18b | Partial; required media types, 204/Location behavior, invitation flow, privileges, and property semantics are absent — 19l |
| WebDAV-Push (`draft-bitfire-webdav-push`) | None | Remains excluded: it is an active, non-Apple draft and no exact revision is pinned. Pin a revision before adding tests; do not treat the unversioned README link as a stable compliance target |

### 19b. HTTP and core WebDAV compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19b.1 | P | RFC 4918 §9.1: `PROPFIND propname` returns every visible property name with empty values; `allprop` plus `DAV:include` additionally returns the named live property | 207; exact names/values and no unknown-property omission |
| 19b.2 | N | RFC 4918 §9.2: PROPPATCH sets a dead property and then attempts to modify a protected property in one request (tighten 1.3/1.4) | 207 with 403 `cannot-modify-protected-property`; no instruction has a 200 propstat and neither change persists |
| 19b.3 | P | RFC 4918 §9.8/§9.9: COPY and MOVE preserve the required content, dead properties, and live-property behavior on resources and collections | Exact source/destination property and content comparison |
| 19b.4 | N | RFC 4918 §10.6/§9.8/§9.9: invalid `Overwrite` and `Depth` values, and COPY/MOVE with an invalid Destination | 400; source and destination remain byte- and property-identical |
| 19b.5 | N | RFC 4918 §9.1: PROPFIND `Depth: infinity` (tighten 0.5) | Return a correct 207 tree or 403 `propfind-finite-depth`; 400 is not a defined response for this condition |
| 19b.5a | N | RFC 4918 §9.11: UNLOCK with missing, malformed, or out-of-scope tokens (tighten 2.3/2.16) | 400 for a missing/malformed token, 409 `lock-token-matches-request-uri` for wrong scope, and 204 only when the identified lock is removed |
| 19b.6 | P | RFC 7232 §2.3.2/§3.2: `If-None-Match` uses weak comparison for GET and lists of entity-tags | Matching strong or `W/` tag returns 304 with no body; a non-match returns the normal 200 representation |
| 19b.7 | N | RFC 7232 §2.3.2/§3.1: `If-Match` uses strong comparison and fails without performing the method | A weak tag never strongly matches; stale or weak-only match returns 412 and leaves content and ETag unchanged |
| 19b.8 | P | RFC 7232 §3.1/§3.2: true wildcard preconditions | `If-Match: *` on an existing resource permits the method; `If-None-Match: *` on a missing resource permits GET/HEAD and returns 201 for PUT |
| 19b.8a | N | RFC 7232 §3.1/§3.2: false wildcard preconditions | `If-Match: *` on a missing resource returns 412 without creation; `If-None-Match: *` on an existing resource returns 304 for GET/HEAD and 412 for PUT without overwrite |
| 19b.9 | N | RFC 7232 §5/§6: conditional-header precedence and ignored invalid dates (tighten 1.30–1.39) | Entity-tag preconditions are evaluated before date preconditions; each failure returns the header/method-specific 200, 304, or 412 response with no unauthorized side effect |
| 19b.10 | P | RFC 7240 §2/§3: unknown preferences, duplicate preferences, and `Preference-Applied` | Unknown tokens are ignored without failing the request; only the first duplicate is considered; only preferences actually applied are reported |
| 19b.11 | P | RFC 7240 §4.2: `return=minimal` and `return=representation` on each supported write method (tighten 1.34) | Minimal success has no representation; representation success contains the current representation and correct metadata; conflicting directives may be treated as neither |
| 19b.12 | P | RFC 5789 §3.1: OPTIONS and 415 responses advertise `Accept-Patch`, and every advertised format works | OPTIONS **SHOULD** advertise the formats for PATCH-capable resources; advertised formats all work; unsupported input returns 415 and **SHOULD** include `Accept-Patch` |
| 19b.13 | N | RFC 5789 §2.1/§2.2: atomic multi-change PATCH and conditional PATCH failure (tighten 1.46–1.50) | Malformed/conflicting input returns 400/409 and stale `If-Match` returns 412; no partial change is visible during or after the request |
| 19b.14 | P | RFC 5689 §3/§5: discover `extended-mkcol` and create a collection with dead and live properties in document order | OPTIONS advertises the token on supporting URIs; 201 and subsequent PROPFIND verify every property |
| 19b.15 | N | RFC 5689 §3/§4: extended MKCOL with malformed XML, wrong root, unsupported resourcetype, or a failing property | 400/415 for malformed input; 403 `valid-resourcetype` with `mkcol-response` propstats for property failure; no collection or partial properties remain |
| 19b.16 | P | RFC 9110 §14.35: unknown/malformed Range units and valid single/multiple/unsatisfiable ranges (tighten 1.15/1.16) | Unsupported units are ignored with 200; any 206 has exact byte ranges and multipart framing; unsatisfiable ranges return 416 with `Content-Range: */<length>` |

### 19c. ACL and DeltaV compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19c.1 | P | RFC 3744 §9.3: `principal-match` with `self` and with `principal-property` such as `DAV:owner`, including requested return properties | 207 with exactly the matching principals/resources and requested props; non-matches are absent |
| 19c.2 | N | RFC 3744 §9.3/§9.4: `principal-match` and `principal-property-search` with Depth other than 0 | 400; no search is performed |
| 19c.3 | P | RFC 3744 §9.4: multiple `property-search` elements, `apply-to-principal-collection-set`, mixed-content matching, and requested properties | Criteria are ANDed; each contiguous character sequence is matched independently; 207 contains every match and only requested props |
| 19c.4 | P | RFC 3744 §9.4/§9.5: empty search results and `principal-search-property-set` (tighten 3.7 and 13a.6) | No match is an empty 207 multistatus; property-set discovery returns 200 with a `principal-search-property-set` root and `prop` plus `description` for each entry, not 207 |
| 19c.5 | P | RFC 3744 §6: ACE evaluation in both orders and across aggregated/inherited privileges (tighten 3.14) | A grant completed before a later deny succeeds; a matching deny encountered before all required privileges are granted denies; results match the ordered ACL exactly |
| 19c.6 | N | RFC 3744 §5.6/§8.1: `acl-restrictions` and protected/inherited ACE violations | 403 with the applicable `no-invert`, `required-principal`, `allowed-principal`, `ace-conflict`, or protected-ACE precondition; the original ACL is unchanged |
| 19c.7 | P | RFC 3253 §4: VERSION-CONTROL/CHECKOUT/CHECKIN version-history and version properties | `checked-in`, `checked-out`, `version-history`, `predecessor-set`, `successor-set`, `version-name`, `root-version`, and `version-set` link the exact old and new versions |
| 19c.8 | P | RFC 3253 §4.4: UNCHECKOUT restores the pre-checkout state (reclassify 4.6 as positive) | Content and dead properties revert, the working state ends, and no new version appears in the version history |
| 19c.9 | N | RFC 3253 §4.4: writes and lifecycle methods in the wrong checked-in/checked-out state (tighten 4.3/4.5/4.12) | The applicable `must-be-checked-out`, `must-be-checked-in`, or feature precondition fails with no content or history change; collection CHECKOUT is required only when version-controlled collections are advertised |

### 19d. CalDAV, scheduling, and synchronization compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19d.1 | P | RFC 4791 §7/§7.1: `supported-report-set` and `expand-property` on calendar collections and object resources | Required reports are advertised on both resource kinds; `expand-property` returns the requested expanded properties |
| 19d.2 | N | RFC 4791 §4.1/§5.3.2.1: calendar object containing METHOD or different UIDs in same-type components | 403 `valid-calendar-object-resource`; no object is created or overwritten |
| 19d.3 | N | RFC 4791 §4.1/§5.3.2.1: duplicate UID at another href and overwrite changing an existing object's UID (tighten 5.38 and 10.14) | 403 `no-uid-conflict`, with the conflicting href **SHOULD** be returned; both original objects remain unchanged and no duplicate UID exists |
| 19d.4 | P | RFC 4791 §4.1: recurrence overrides without a master component (replace the permissive 10.5) | The override is accepted; query and recurrence expansion return exactly the represented instances without requiring a master |
| 19d.5 | P | RFC 4791 §5.2.9/§5.3.2.1: `max-attendees-per-instance` boundary | Exactly the advertised limit succeeds; the property is protected and has a positive integer value |
| 19d.6 | N | RFC 4791 §5.2.9/§5.3.2.1: attendees above `max-attendees-per-instance` | 403 `max-attendees-per-instance`; no object or scheduling message is created |
| 19d.7 | N | RFC 4791 §5.2.2/§5.2.10/§5.3.1: invalid `calendar-timezone` in MKCALENDAR and PROPPATCH | 403 `valid-calendar-data`; no calendar is created and any previous timezone remains unchanged |
| 19d.8 | P | RFC 4791 §7.3/§9.8: floating DATE-TIME filtering with request timezone and calendar-timezone fallback | UTC results are identical to explicitly zoned equivalents and follow the required timezone precedence |
| 19d.9 | P | RFC 4791 §9.6.7/§9.7.3/§9.7.4: `limit-freebusy-set`, `param-filter`, and `is-not-defined` | Exact matching hrefs and truncated FREEBUSY periods are returned; absent parameters/properties match only when requested |
| 19d.10 | N | RFC 4791 §7.7/§7.8: unsupported component, property, or parameter in a report filter (tighten 5.20/5.21) | 403 `supported-filter` identifying the unsupported filter; no partial or unfiltered result set is returned |
| 19d.11 | P | RFC 6638 §5/§10: free-busy POST response for valid and unknown recipients (tighten 6.14) | 200 `schedule-response` has one response per recipient with href, request-status, and successful calendar-data; recipient errors are reported per recipient rather than hidden by overall success |
| 19d.12 | N | RFC 6638 §5.2: invalid scheduling message and non-owner ORGANIZER (tighten 6.4/6.9 and section 14 negatives) | 400 `valid-scheduling-message` or 403 `valid-organizer` with the XML precondition; no delivery or object change occurs |
| 19d.13 | N | RFC 6638 §3.2.4: duplicate scheduling object, inconsistent organizers, and forbidden organizer/attendee changes | 403 with `unique-scheduling-object-resource`, `same-organizer-in-all-components`, or the applicable allowed-change precondition; stored data and delivery state are unchanged |
| 19d.14 | P | RFC 6638 §7.1: SCHEDULE-AGENT `SERVER`, `CLIENT`, `NONE`, and unknown tokens | Delivery follows the required matrix, unknown tokens behave as `NONE`, and the parameter is not preserved or leaked into generated scheduling messages |
| 19d.15 | P | RFC 6638 §7.2/§7.3: SCHEDULE-FORCE-SEND and SCHEDULE-STATUS | A valid force-send causes exactly one delivery; an unknown method token sets status 2.3; force-send and schedule-status parameters are not emitted in generated messages |
| 19d.16 | P | RFC 6638 §3.2.10/§8.1/§8.3: Schedule-Reply and schedule-tag preconditions on DELETE, COPY, and MOVE | Default/`T` sends the required decline reply, `F` sends none; stale `If-Schedule-Tag-Match` returns 412 and performs no operation |
| 19d.17 | N | RFC 6638 §4.3: invalid default-calendar URL and deletion of the default calendar | PROPPATCH returns 403 `valid-schedule-default-calendar-URL`, or `cannot-modify-protected-property` when changes are not allowed; DELETE returns 403 `default-calendar-needed`; the calendar and property remain valid |
| 19d.18 | P | RFC 6578 §3.2/§3.3: sync report advertisement, URI tokens, and `sync-level: infinite` | `supported-report-set` advertises sync; tokens are URIs; nested changes are exact, and an unsupported child returns 403 with `supported-report` or `sync-traversal-supported` |
| 19d.19 | N | RFC 6578 §3.2: changed/removed response shapes and invalid, expired, or foreign tokens (tighten 9.2/9.3/9.8/9.11/9.13) | Changed members have propstat and no status; removed members have only 404 status; hrefs appear once; invalid tokens fail with `valid-sync-token` (RFC 6578 does not fix one HTTP status, so record it separately and never accept 2xx) |
| 19d.20 | P | RFC 6578 §3.6/§3.7: truncated sync and continuation (tighten 9.4) | 207 includes request-URI 507 with `number-of-matches-within-limits` **SHOULD** and a partial token; walking all continuations yields every change exactly once |
| 19d.21 | P | RFC 6578 §5: collection sync-token in a tagged WebDAV `If` header | The current token permits PUT/MKCOL; a stale token returns 412 and creates nothing |
| 19d.22 | N | RFC 6578 §3.2/§3.3/§6.3: nonzero Depth and invalid sync-level (tighten 9.10/9.12) | Depth other than 0 and values other than `1` or `infinite` return 400; `infinite` is accepted, not rejected |

### 19e. CardDAV, payload, iTIP, and alternate-format compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19e.1 | P | RFC 6352 §7.1.2/§8/§8.1: `principal-address`, `supported-report-set`, and `expand-property` | Principal address is a valid URI; required reports are advertised on address books and objects; expanded properties are returned |
| 19e.2 | N | RFC 6352 §5.1/§6.3.2.1: multiple vCards in one resource, duplicate UID, and UID-changing overwrite (tighten 8.25) | 403 `valid-address-data` or `no-uid-conflict` as applicable; no duplicate exists and original cards remain unchanged |
| 19e.3 | P | RFC 6352 §5.1.1/§8.7: every advertised address-data conversion through GET and REPORT | 200/207 returns the requested media type and version with semantically identical vCard data |
| 19e.4 | N | RFC 6352 §5.1.1/§8.7: unsupported conversion and multiget href outside the target collection | The affected response carries `supported-address-data-conversion` or the appropriate per-href error; no data is returned for the inaccessible href |
| 19e.5 | P | RFC 6352 §8.4/§8.6/§10.4: partial `address-data` in query and multiget | `allprop` and each `prop` selection return exactly the requested vCard properties and required VERSION data, with unselected properties absent |
| 19e.6 | P | RFC 6352 §10.5: all text-match types, negation, anyof/allof, param-filter, and is-not-defined | Each fixture set produces the exact expected href set, including defaults and multi-value parameters |
| 19e.7 | N | RFC 6352 §8.6/§10.5/§10.6: invalid filter attributes and nresults; unsupported property, parameter, or collation | Malformed values return 400; unsupported filters/collations return 403 `supported-filter` or `supported-collation`; no unfiltered results leak |
| 19e.8 | P | RFC 6352 §8.6.1/§8.6.2: query limit and truncation (tighten 8.17) | Exactly n matching-card responses are returned plus a separate request-URI 507; the 507 is not counted toward n and partial results remain ordered |
| 19e.9 | N | RFC 5545 §3.4/§3.6: missing or duplicate VCALENDAR PRODID/VERSION and other component cardinality violations | 403 `valid-calendar-data`; one violation per fixture and no object is stored |
| 19e.10 | N | RFC 5545 §3.8: DTEND/DURATION exclusion, DTEND before DTSTART, DATE versus DATE-TIME mismatch, malformed DURATION/RRULE, and invalid RECURRENCE-ID | 403 `valid-calendar-data`; no object is stored and existing recurrence data is unchanged |
| 19e.11 | N | RFC 5545 §3.6.6: VALARM required properties and action-specific requirements | Missing ACTION/TRIGGER, invalid REPEAT/DURATION combinations, and incomplete EMAIL alarms return 403 `valid-calendar-data`; no object is stored |
| 19e.12 | P | RFC 5545 §3.1/§3.3.11 and RFC 2426 §2.3–§2.6: folding, escaping, non-ASCII text, and binary values | Unfolded semantic values round-trip exactly; folding never splits a UTF-8 sequence and binary data remains byte-identical |
| 19e.13 | N | RFC 5545 §3.1/§3.3.11 and RFC 2426 §2.3–§2.6: invalid UTF-8, continuation lines, TEXT escaping, and base64 | 403 `valid-calendar-data` or `valid-address-data`; malformed input is not silently repaired into different data |
| 19e.14 | P | RFC 2426 and RFC 6350 cardinality/value rules: valid vCard 3.0 and 4.0 boundary fixtures | Required properties and structured values round-trip with exact cardinality, parameters, dates, and language tags |
| 19e.15 | N | RFC 2426 and RFC 6350: duplicate/missing required properties and invalid structured values, parameters, dates, or KIND/GENDER values | 403 `valid-address-data`; one violation per fixture and no card is stored |
| 19e.16 | P | RFC 5546 §3.2–§3.5: positive METHOD/component matrix for PUBLISH, REQUEST, REPLY, ADD, CANCEL, REFRESH, COUNTER, and DECLINECOUNTER | For every method the server supports, each allowed VEVENT/VTODO/VJOURNAL/VFREEBUSY fixture is accepted and produces the specified scheduling effect |
| 19e.17 | N | RFC 5546 §3.1–§3.5: required/prohibited property cardinality for every METHOD/component table (tighten section 14 negatives) | 400 `valid-scheduling-message`; one table violation per fixture, with no delivery or stored-object change |
| 19e.18 | N | RFC 5546 §3.1–§3.7: SEQUENCE, DTSTAMP, RECURRENCE-ID, ORGANIZER, and ATTENDEE consistency | Invalid cardinality or references return 400 `valid-scheduling-message` with no delivery or object change |
| 19e.18a | P | RFC 5546 §2.1.4/§4.1.2 and RFC 6638 §3.2.5: revision processing | A lower SEQUENCE never updates the stored component, a higher valid revision does, and server-generated messages have current UTC DTSTAMP and the iTIP-required SEQUENCE |
| 19e.19 | P | RFC 7265: full jCal semantic round-trip (tighten 15.1/15.2) | GET returns 200 `application/calendar+json`; all components, properties, parameters, and value types convert back to equivalent iCalendar, not only UID and SUMMARY |
| 19e.20 | N | RFC 7265 §3.3/§4: malformed jCal structure and invalid typed values on servers advertising jCal input | 400/415 with no object created; a valid jCal control is accepted and retrieves as equivalent iCalendar/jCal |
| 19e.21 | P | RFC 6351: full xCard namespace and semantic round-trip (tighten 15.3) | GET returns 200 `application/vcard+xml`; XML validates against the xCard namespace and converts back to the same vCard semantics |
| 19e.22 | N | RFC 6351: malformed xCard input on servers advertising xCard input | 400/415 with no object created; a valid xCard control round-trips successfully |

### 19f. Discovery, SEARCH, linking, and authentication compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19f.1 | P | RFC 5397 §3: authenticated and unauthenticated `current-user-principal` (tighten 0.3/16.1) | When returned to an unauthenticated request, the value is `DAV:unauthenticated` (a 401 challenge is also valid); authenticated hrefs use HTTP(S), match `principal-URL` or `alternate-URI-set`, and are consistent across resources |
| 19f.2 | N | RFC 5397 §3: protect and do not copy/move `current-user-principal` | PROPPATCH returns 403 `cannot-modify-protected-property`; COPY/MOVE never preserves a stale computed principal |
| 19f.3 | P | RFC 6764 §5 (with RFC 5785): CalDAV and CardDAV well-known service discovery (tighten 11.10/17.19) | Each URI returns an HTTP redirect such as 301/303/307 with a resolvable Location to the actual context path; direct 207 at the well-known URI is not accepted; 401 before redirect is allowed |
| 19f.4 | P | RFC 6764 §5/§6: redirect resolution and bootstrapping | Relative Location references resolve correctly, the redirected endpoint supports the expected DAV service, and redirect caching follows the server's declared policy **SHOULD** |
| 19f.5 | P | RFC 5323 §3/§4/§5.19: DASL and query-schema discovery | `DASL`/`supported-query-grammar-set` and QSD agree; propdesc datatype/searchable/selectable/sortable/caseless and operator descriptions match actual behavior |
| 19f.6 | P | RFC 5323 §5.4/§5.13: `is-collection` and absolute/relative from-scope at depths 0, 1, and infinity | Exactly the resources in the resolved scope and of the requested collection type are returned, each with propstat |
| 19f.7 | N | RFC 5323 §2.2.2/§5.4/§5.18: unsupported multiple scopes, invalid scope/grammar, and unsupported caseless matching | The named `search-multiple-scope-supported`, `search-scope-valid`, or `search-grammar-supported` precondition fails; unsupported caseless returns 422; no results are returned |
| 19f.8 | P | RFC 5323 §2.3.1/§5.17: limit, ordering, and truncation (tighten 13.7) | Truncation is 207 with search-arbiter 507; partial results are ordered as requested; invalid nresults returns 400 |
| 19f.9 | P | RFC 8288 §3: parse every Link emitted during discovery using valid multi-value, quoted-comma, relative-target, anchor, and relation-type vectors | Targets resolve against the correct context IRI, `anchor` overrides it, repeated headers combine correctly, and relation types are compared as specified |
| 19f.10 | N | RFC 8288 §3: malformed Link parser vectors and server-emitted headers (replace meaningless request-header probe 16.3) | Invalid brackets, quoting, parameters, and URI references are rejected by the client parser; any Link emitted by the server is valid rather than merely ignored |
| 19f.11 | P | RFC 7616 §3.3/§3.7/§3.9: Digest algorithm negotiation and published test vectors | MD5, SHA-256, SHA-512-256, and supported `-sess` variants match known vectors; SHA-256 support is present and the strongest mutually supported challenge is selected |
| 19f.12 | P | RFC 7616 §3.4/§3.8: nonce count, `nextnonce`, opaque, and `stale=true` retry | nc increments per nonce, opaque is returned, nextnonce is used, and a stale retry succeeds without prompting or weakening authentication |
| 19f.13 | N | RFC 7616 §3.4/§5.5: altered digest fields and nonce/nc replay | Tampered response, URI, nonce, opaque, qop, or repeated nc returns 401 and causes no state change, especially for PUT/POST |
| 19f.14 | P | RFC 7616 §3.9.2/§4: UTF-8 charset, `username*`, and userhash vectors | NFC/UTF-8 credentials and hashed/unhashed username forms match the RFC examples and authenticate when offered |
| 19f.15 | N | RFC 7616 §3.2/§3.7: malformed challenges, unsupported algorithm/charset, and wrong credentials | The client fails gracefully without silently selecting a weaker scheme; the server returns 401 with a valid `WWW-Authenticate` challenge and no protected data |
| 19f.16 | P | RFC 6764 §3/§4/§6 and RFC 6352 §11: SRV/TXT service discovery using controlled fixtures and live records when present | `_caldav(s)` and `_carddav(s)` select the correct TLS mode; SRV priority/weight choose the endpoint; a TXT `path` key supplies the exact context path |
| 19f.17 | P | RFC 6764 §6: context-path and user-identifier bootstrapping | Without TXT path the appropriate well-known URI is used; mailto mailbox/local-part and HTTP userinfo identifiers follow the specified order; SRV-based TLS certificate verification succeeds |
| 19f.18 | N | RFC 6764 §6: malformed SRV/TXT data and a TXT path that returns HTTP errors | Invalid endpoints are never contacted; TLS is attempted first when no SRV record exists; a failing TXT path triggers well-known fallback **SHOULD** without leaking credentials |

### 19g. Optional WebDAV and availability extensions

| # | Type | Test | Expected |
|---|------|------|----------|
| 19g.1 | P | RFC 4331 §2–§4: quota property discovery, values, and accounting (tighten 12.1) | `propname` lists supported quota properties, `allprop` omits them **SHOULD**, values are valid octet counts, and usage/availability change consistently after PUT and DELETE |
| 19g.2 | N | RFC 4331 §3/§4/§6: protected quota properties and quota exhaustion (tighten 1.43/12.2) | PROPPATCH returns 403 `cannot-modify-protected-property` **SHOULD**; exhaustion returns 507 `quota-not-exceeded` **SHOULD** with no partial resource |
| 19g.3 | P | RFC 5842 §3–§6: resource identity, REBIND, and UNBIND | Aliases have identical `DAV:resource-id` and content; REBIND moves only the named segment; UNBIND makes that alias 404 while other bindings remain intact |
| 19g.4 | N | RFC 5842 §3–§8: malformed BIND/REBIND, cross-server targets, existing segments, and bind loops | Malformed input returns 400, unsupported cross-server BIND returns 502, and infinity traversal terminates with 508, or 208 only after the client signals `DAV: bind`; no operation hangs or partially mutates the tree |
| 19g.5 | P | RFC 3648 §6/§7/§10: advertised ordering types and every ORDERPATCH position (tighten 12.6) | `first`, `last`, `insert-before`, and `insert-after` produce the exact requested member order; custom types are used only when advertised |
| 19g.6 | N | RFC 3648 §7: unknown/duplicate members and unsupported ordering in ORDERPATCH (tighten 12.7) | 409/403 with the defined precondition; the original ordering and membership remain unchanged |
| 19g.7 | P | RFC 4437 §5/§6/§12/§13: redirect-reference creation, redirect mapping, and update | `reftarget` and lifetime are readable; GET returns the required 301/302 Location including remaining path segments; `Apply-To-Redirect-Ref: T` operates on the reference without 3xx; UPDATEREDIRECTREF changes only supplied fields |
| 19g.8 | N | RFC 4437 §7: UPDATEREDIRECTREF on a non-reference, unsupported lifetime, or failed update | 409 `must-be-redirectref` or 403 `redirect-lifetime-supported` as applicable; the old target and lifetime are restored after every failure |
| 19g.9 | P | RFC 7953 §4/§5/§7: availability discovery, property validation, and free-busy aggregation | `calendar-availability` is advertised; the property contains exactly one VAVAILABILITY plus optional VTIMEZONE; AVAILABLE and busy periods produce exact free-busy results without copying SUMMARY/LOCATION/DESCRIPTION |
| 19g.10 | N | RFC 7953 §3/§7.2.4/§8: invalid availability components, ranges, complexity, and unauthorized changes | Invalid component sets or DTEND before DTSTART return 403 `valid-calendar-data`; excessive complexity is limited; unauthorized PROPPATCH returns 403 and prior availability remains effective |

### 19h. Apple sharing and notification drafts

| # | Type | Test | Expected |
|---|------|------|----------|
| 19h.1 | P | Apple sharing §4/§5.1 and notifications §4: feature and notification-collection discovery (tighten 18.1) | `calendarserver-sharing` is advertised on supporting resources; the collection has DAV:collection plus the exact resourcetype required by the selected frozen profile (`CS:notification` for sharing-2012 or `CS:notifications` for notifications-2012) |
| 19h.2 | P | Apple sharing §4/§4.2.1/§6.15 and notifications §4.2.1: notification document and `notificationtype` agreement | Every generated notification has a CS:notification root, CS:dtstamp, exactly one type child, and a protected empty `notificationtype` child matching that type and its attributes; invite notifications also contain the required UID, sharee href, status, access, hosturl, and organizer |
| 19h.3 | N | Apple notifications §4/§4.2.1: client-created notifications and property modification | PUT/MKCOL in the notification collection is forbidden and creates nothing; PROPPATCH of `notificationtype` returns 403; allprop omits it **SHOULD** |
| 19h.4 | P | Apple sharing §5.2/§5.3: share invitation state and resourcetypes (tighten 18.2/18.3) | CS:invite contains the exact sharee href, access, status, and optional names/summary; owner/sharee resourcetypes contain `shared-owner`/`shared`, and the sharee mount's protected `shared-url` identifies the owner's calendar |
| 19h.5 | P | Apple sharing §5.4.1: accept reply response (tighten 18.6) | Success returns XML with CS:shared-as root and one href exactly equal to the mounted calendar later found in the sharee home; decline creates no mount |
| 19h.6 | N | Apple sharing §5.3.2/§5.4.1: malformed share/remove/reply requests and unknown invite identifiers | Missing set/remove, invalid access/action, unknown UID or hosturl returns 400/403 as applicable; no invite, mount, or notification changes |
| 19h.7 | P | Apple sharing §5.3.1/§5.3.2/§5.4.2: owner unsharing versus sharee mount deletion (tighten 18.11) | CS:remove/unshare sends invite-deleted, revokes access, and removes `shared-owner`; mount DELETE removes the mount and updates the owner's invite status as required (record the literal status because the draft does not assign one); owner data survives |
| 19h.8 | P | Apple sharing §5.5.3: per-user WebDAV properties on read-only and read-write shares | displayname, calendar-description, schedule-calendar-transp, and calendar-color can differ per user, remain writable by a read-only sharee, and never alter protected live properties |
| 19h.9 | P | Apple sharing §5.5.4/§5.5.5: per-user TRANSP and VALARM data and scheduling behavior | Each user's transparency and alarms round-trip independently while shared event identity remains intact; scheduling messages follow the draft's organizer/sharee rules without leaking per-user data |
| 19h.10 | N | Apple sharing §5.5.2: sharing or publishing attempted when the corresponding mode is absent | The request is rejected with 403 and creates no invite, publication, or notification; `can-be-shared` and `can-be-published` accurately advertise the allowed modes |
| 19h.11 | P | Apple notifications §5.3/§5.3.4: per-user `notify-changes` and self-change suppression | Each accessible user can enable/disable the property independently; another user's create/update/delete generates the enabled notification, while the acting user's own change generates none |
| 19h.12 | P | Apple notifications §5.3.1–§5.3.3: resource-change document semantics | Created/updated/deleted hrefs, changed-by, timestamps, collection counts, recurrence changes, and deleted-details match the actual fixture change and validate against the draft DTD |

### 19i. Apple proxy and principal property search

| # | Type | Test | Expected |
|---|------|------|----------|
| 19i.1 | P | Apple proxy §5.3: direct and indirect group membership | `calendar-proxy-read-for` and `calendar-proxy-write-for` include owners reached through nested groups, with no duplicates or recursion hang on cyclic group data |
| 19i.2 | N | Apple proxy §5.2/§5.3: protected proxy properties and group-member updates (tighten 7.13/7.14/7.16) | Both proxy-for properties reject PROPPATCH with 403 and are omitted from allprop **SHOULD**; invalid/non-principal or unauthorized membership changes leave the complete old member set intact |
| 19i.3 | P | Apple proxy §5.4: exact read, write, and scheduling privilege matrix (tighten 7.6–7.10) | Read and read-write proxies receive DAV:read; only read-write receives DAV:write and CALDAV:schedule on inbox/outbox; read-only and non-proxies receive no additional privilege |
| 19i.4 | N | Apple proxy §5.2/§5.3: membership removal and invalid group hrefs | Removal revokes direct and indirect access immediately; invalid non-principal hrefs return 400/409 and cause no partial membership or proxy-for change |
| 19i.5 | P | RFC 3744 §9.4 as used by Apple PPS: AND criteria, apply-to collection set, mixed content, and return props | The REPORT returns exactly the matching principals and requested properties across the selected principal collections |
| 19i.6 | N | RFC 3744 §9.4/§9.5 as used by Apple PPS (tighten 13a.4–13a.6) | Depth other than 0 returns 400; no match and unsupported search properties produce no principal response; property-set discovery returns the exact 200 XML shape from 19c.4 |

**Apple PPS specification blocker:** the README cites RFC 3744 for the base
REPORT but no frozen Apple document defining the
`calendarserver-principal-property-search` token or `CS:email-address-set`.
The Apple directory containing the other cited drafts has no such specification.
Do not turn implementation-observed behavior into a compliance requirement.
Before adding Apple-specific positive/negative cases, pin the normative document
and revision; until then, only the RFC 3744 base cases above may be asserted,
and token-specific discovery or semantic cases must report
`SKIP (specification not pinned)` rather than pass.

### 19j. Apple private events draft (`calendarserver-private-events`)

| # | Type | Test | Expected |
|---|------|------|----------|
| 19j.1 | P | Private events §4.2.1/§4.2.2: token discovery and owner access for every access value | Every supporting calendar resource advertises the token; the owner can store and retrieve full data for PUBLIC, PRIVATE, CONFIDENTIAL, and RESTRICTED fixtures |
| 19j.2 | N | Private events §4.1/§4.2.6/§5: duplicate or misplaced access property and unrecognized value | Unrecognized values fail with `CS:valid-access-restriction`; duplicate or misplaced properties fail iCalendar validation; no object or prior access state changes |
| 19j.3 | N | Private events §4.2.2.1/§4.2.6: non-owner stores a non-PUBLIC value | 403 with `CS:valid-access-restriction-change`; PUBLIC remains subject only to normal ACLs and no restriction is applied |
| 19j.4 | N | Private events §4.2.2.3/§4.2.3/§4.2.4: PRIVATE access by a non-owner | GET, PROPFIND, REPORT, PUT, and other operations are denied by ACL and leak no calendar data; the owner retains full access |
| 19j.5 | P | Private events §4.2.2.4/§4.2.4: CONFIDENTIAL filtering across every data-returning method | Non-owner GET, PROPFIND, calendar-query, and multiget return only the exact allowlist, never VALARM or non-allowlisted properties; non-owner write is forbidden |
| 19j.6 | P | Private events §4.2.2.5/§4.2.4: RESTRICTED filtering and query matching | Only the CONFIDENTIAL allowlist plus SUMMARY and LOCATION is returned; allowed fields match queries and forbidden fields cannot influence matching or leak through errors |
| 19j.7 | N | Private events §4.2.3/§4.2.5/§4.2.7: access changes, COPY/MOVE, and scheduling POST | Every store re-applies the new ACL; OUTBOX POST containing X-CALENDARSERVER-ACCESS fails with `CS:no-access-restrictions` and sends no scheduling message |

### 19k. Apple private comments draft (`calendarserver-private-comments`)

This 2008 draft references the earlier iCalendar/iTIP and scheduling-profile
family. Implementations must record the profile they test. In particular, its
VJOURNAL reply behavior must be checked against the method tables in the selected
iTIP revision; any conflict is a specification blocker, not permission to accept
both behaviors as compliant.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19k.1 | P | Private comments §3.1/§4.2.1: discovery and attendee-originated comment | Supporting calendars advertise the token; adding or changing X-CALENDARSERVER-PRIVATE-COMMENT sends an iTIP REPLY containing that property to the organizer for each component/method combination allowed by the recorded draft/iTIP profile |
| 19k.2 | P | Private comments §3.2/§4.1.5–§4.1.7: new and updated organizer-side comments | Exactly one ATTENDEE-COMMENT per attendee reference is created/updated with the comment value, current UTC DTSTAMP, matching ATTENDEE-REF, and no disallowed parameters or duplicates |
| 19k.3 | P | Private comments §3.2: comment clearing and attendee removal | A reply without the private comment empties the stored comment and updates its timestamp; removing the attendee removes the comment; attendee comments are never included in messages sent to attendees |
| 19k.4 | N | Private comments §4.1.4/§4.1.5/§4.2.3: client-forged or duplicate comment data | Changing ATTENDEE-COMMENT returns a DAV error with `CS:valid-attendee-comment-change`; duplicate PRIVATE-COMMENT or duplicate ATTENDEE-COMMENT for one ref is rejected without state change |
| 19k.5 | N | Private comments §4.1.6/§4.1.7: invalid timestamp or attendee reference | Non-UTC DTSTAMP, missing ATTENDEE-REF, or a reference not matching the component's ATTENDEE is rejected and no comment or reply is generated |
| 19k.6 | P | Private comments §3.2: recurring and multi-component mapping | Each message component updates only its corresponding stored component, creating an override when required, without crossing comments between master, overrides, attendees, or component types |

### 19l. WebDAV resource sharing draft (draft-pot-webdav-resource-sharing-04)

| # | Type | Test | Expected |
|---|------|------|----------|
| 19l.1 | P | Resource sharing §4.1/§4.2: token and share-privilege discovery | Supporting resources advertise `resource-sharing`; DAV:share appears in supported-privilege-set and in current-user-privilege-set exactly when the user may share |
| 19l.2 | N | Resource sharing §4.2/§4.3: sharing without DAV:share privilege | POST returns 403 and creates no invite, mount, notification, or ACL change |
| 19l.3 | P | Resource sharing §4.3: single and multiple sharee changes with the required media type (tighten 18.12–18.14) | `Content-Type: application/davsharing+xml` returns the normative 204 with empty body (the draft's contradictory 200 example is not followed); DAV:invite then contains each sharee's href, status, access, and supported props |
| 19l.4 | N | Resource sharing §4.3/§5.1: missing/wrong media type and malformed sharee entries | Wrong media type is rejected **SHOULD**; missing href/share-access or multiple access values returns 400 and grants no access to the invalid sharee |
| 19l.5 | P | Resource sharing §4.5/§4.6.1: invitation and update notifications | `application/davnotification+xml` contains dtstamp and the exact principal, status, sharer-resource-uri, share-access, prop, and reply-url; updates retain accepted status and revocation removes the invite and reply-url |
| 19l.6 | P | Resource sharing §4.6.2/§4.7.1: accept reply and owner notification | Accept with create-in returns 201 **SHOULD** and a mandatory full Location URL; the mount and stable share-resource-uri are correct, and the owner receives invite-accepted plus an exact share-reply-notification |
| 19l.7 | P | Resource sharing §4.7.1/§4.7.2: decline and silent invitation deletion | Decline returns 200/204 **SHOULD**, creates no mount, and updates the owner; DELETE of an invite notification removes it without notifying the owner or changing its no-response status |
| 19l.8 | P | Resource sharing §4.7.3/§4.8: access enforcement and per-instance properties | Read-only content writes fail while per-instance dead/display properties remain writable and isolated; live properties are not per-instance; read-write child changes appear in the owner's instance |
| 19l.9 | P | Resource sharing §4.4: protected properties and COPY/MOVE behavior | share-access, invite, and share-resource-uri reject PROPPATCH and are omitted from allprop **SHOULD**; MOVE preserves share-access/invite, COPY does not, and share-resource-uri remains stable in both |
| 19l.10 | N | Resource sharing §4.5.1/§4.7.4: revocation and sharee mount deletion (tighten 18.14) | no-access removes the invite and all access; sharee DELETE removes only the mount, preserves owner data, and records the required declined status |

---

## Coverage review note

Sections 7, 13a, and 18 contain initial draft-level cases, but the audit found
that they do not cover the complete frozen surfaces. Section 19 is the authoritative
backlog for those gaps and for existing cases whose assertions are too permissive.
Public links, per-object permissions, and administrator access levels remain out
of scope unless a cited specification defines them.

Apple private-events and private-comments were previously excluded because they
are single-vendor extensions. Their frozen requirements are now tracked in
sections 19j and 19k and will run only when the corresponding DAV token is
advertised; limited server support changes skip frequency, not conformance
requirements. Apple PPS remains blocked for Apple-specific semantics until a
normative document for its token and `CS:email-address-set` is pinned; RFC 3744
base REPORT tests are still required.

A green run therefore means only that the implemented cases passed. It does not
mean complete RFC or frozen-draft conformance until the section 19 backlog is
implemented and the items marked **Tighten** have replaced the older cases.

WebDAV-Push remains excluded because `draft-bitfire-webdav-push` is active and
no exact revision is pinned. If it is brought into scope, first pin the revision,
then add subscription management (SUBSCRIBE/UNSUBSCRIBE), VAPID push registration,
and the `push-register`/`push` REPORT and property semantics with positive and
negative cases.

---

## Implementation plan (Go)

Matches the actual layout (see `docs/ARCHITECTURE.md`):

1. **`internal/client`** — minimal WebDAV client: all methods incl. PATCH/ACL/LOCK, auth (Basic/Digest via `-auth`, bearer), cookie jar, TLS flags, per-request `NoRedirect`/`NoAuth`.
2. **`internal/discovery`** — feature detection from `DAV` header, well-known, principal PROPFIND, home sets; produces the `Features` struct gating test groups.
3. **`internal/dav`** — typed multistatus parsing (XXE-hardened), request builders for PROPFIND/REPORT/MKCALENDAR/LOCK/etc.
4. **`internal/ical`, `internal/vcard`** — payload builders/validators for RFC 5545/2426/6350 fixtures.
5. **`internal/harness`** — test runner: group gating (`Requires`/`RequiresFunc`), P/N kinds, per-case fixtures with verified teardown, assertion helpers.
6. **`internal/fixtures`** + **`internal/testdata`** — namespaced fixture lifecycle, path guard, embedded golden payloads.
7. **`internal/report`** — console/junit/json reporters, sanitized log file, loopback web UI, CLI progress bar.
8. **`cmd/caldavtest`** — CLI entrypoint with flags/env config.
9. **`internal/groups`** — one or more files per roadmap section above, registered via `groups.Register(runner)`.
