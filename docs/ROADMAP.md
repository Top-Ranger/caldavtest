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
that behavior can count as covered. All other rows are new. Requirement levels
are explicit: MUST/REQUIRED behavior is a conformance failure, SHOULD-level
checks are reported separately, and MAY/optional behavior is tested only when
the server advertises or chooses that feature. Optional features report `SKIP`
when not advertised. Positive and negative assertions are split into separate
rows.

Negative cases assert the specified status and DAV/CS/CALDAV/CARDDAV
precondition where the specification defines them. Where rejection is required
but no unique HTTP status is assigned, require a non-2xx response with the named
XML error when one is specified and record the actual status rather than
inventing 400, 403, or an error element. Verify
that the rejected operation causes no state change, except where the
specification explicitly permits partial success. Demand atomic rollback only
where the specification requires it. RFC 7232's verified "request already
succeeded" 2xx exception for If-Match and If-Unmodified-Since is handled
explicitly, including its validator-header restriction; a generic 2xx is never
accepted for a required rejection. Table-driven payload cases use one standards
violation per fixture.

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
| 19b.1 | P | RFC 4918 §9.1: `PROPFIND propname`, `allprop`, `include`, and default depth (tighten 0.12/0.16) | 207; `propname` returns every visible property name with empty values; `allprop` returns dead properties plus live properties defined by RFC 4918, not every extension property; `include` adds each named property; omitted Depth defaults to infinity, subject to 19b.5 |
| 19b.2 | N | RFC 4918 §9.2/§9.2.1/§16: PROPPATCH sets a dead property and then attempts to modify a protected property in one request (tighten 1.3/1.4) | After body processing starts, 207 with a failing protected-property propstat (normally 403) and 424 for dependent instructions; `cannot-modify-protected-property` is SHOULD when that error is returned; no instruction has a 200 propstat and no change persists |
| 19b.3 | P | RFC 4918 §9.8/§9.9: COPY and MOVE content, default depth, dead properties, and each live property's specific COPY/MOVE rule (tighten 1.17–1.21/1.24/1.49) | Collection COPY and MOVE default to infinity; COPY duplicates dead properties **SHOULD**, MOVE preserves them **MUST**; live properties remain identically behaving live properties but need not have identical values, and creation-related values follow their own rules |
| 19b.4 | N | RFC 4918 §10.6/§9.8/§9.9: invalid `Overwrite` and `Depth` values, and COPY/MOVE with an invalid Destination | 400; source and destination remain byte- and property-identical |
| 19b.4a | N | RFC 4918 §10.3: COPY/MOVE to a controlled second origin that the source will not attempt (tighten 1.45) | The request fails with an appropriate non-2xx and the source remains unchanged; RFC 4918 does not assign 502, so record the actual status and do not require it |
| 19b.5 | N | RFC 4918 §9.1/§16: PROPFIND `Depth: infinity` (tighten 0.5) | Return a correct 207 tree or reject with 403; `propfind-finite-depth` **SHOULD** accompany that rejection and finite Depth support **SHOULD** be available; 400 is not a defined response for this condition |
| 19b.5a | N | RFC 4918 §9.11: UNLOCK with missing, malformed, or out-of-scope tokens (tighten 2.3/2.16) | 400 for a missing/malformed token, 409 `lock-token-matches-request-uri` for wrong scope, and 204 only when the identified lock is removed |
| 19b.6 | P | RFC 7232 §2.3.2/§3.2: `If-None-Match` uses weak comparison for GET and lists of entity-tags | Matching strong or `W/` tag returns 304 with no body; a non-match returns the normal 200 representation |
| 19b.7 | N | RFC 7232 §2.3.2/§3.1: `If-Match` uses strong comparison and fails without performing the method (tighten 1.32/1.33) | A weak tag never strongly matches; a false condition returns 412 and leaves content and ETag unchanged. A 2xx is valid only when the server verifies that the requested final state already exists, and it MUST NOT send a validator unless the request is verified as a duplicate of an immediately prior change by the same user agent |
| 19b.8 | P | RFC 7232 §3.1/§3.2: true wildcard preconditions | `If-Match: *` on an existing resource permits the method; `If-None-Match: *` on a missing resource permits GET/HEAD and returns 201 for PUT |
| 19b.8a | N | RFC 7232 §3.1/§3.2: false wildcard preconditions | `If-Match: *` on a missing resource returns 412 without creation (the already-succeeded exception cannot apply); `If-None-Match: *` on an existing resource returns 304 for GET/HEAD and 412 for every other method, including PUT, without overwrite |
| 19b.9 | N | RFC 7232 §3.3/§3.4/§5/§6: conditional-header precedence, false date conditions, and ignored invalid dates (tighten 1.30–1.39) | Evaluate in the §6 order: If-Match, then If-Unmodified-Since when If-Match is absent, If-None-Match, If-Modified-Since for GET/HEAD when If-None-Match is absent, then If-Range. Invalid dates and If-Modified-Since on methods other than GET/HEAD are ignored. False If-Match/If-Unmodified-Since conditions follow 19b.7; false If-None-Match and If-Modified-Since conditions return 304 for GET/HEAD, while false If-None-Match on other methods returns 412 |
| 19b.10 | P | RFC 7240 §2/§3/§4: unknown and duplicate preferences, `Preference-Applied`, and cache variation | Servers MAY ignore preference tokens; unknown tokens MUST be ignored, the first duplicate is considered and later duplicates **SHOULD** be ignored; `Preference-Applied` is optional but MUST be truthful when emitted; a cache-varying response for a supported preference carries `Vary: Prefer` or `Vary: *` |
| 19b.11 | P | RFC 7240 §4.2: `return=minimal` and `return=representation` on each supported write method (tighten 1.34) | Test these preferences only when the server honors them: minimal success has no representation, representation success contains the current representation and correct metadata; conflicting or unsupported directives may be ignored and MUST NOT be reported as applied |
| 19b.12 | P | RFC 5789 §3/§3.1: PATCH discovery and advertised formats (tighten 1.46) | `Allow` MAY advertise PATCH without `Accept-Patch`; `Accept-Patch` **SHOULD** appear on OPTIONS for PATCH-capable resources, and every format actually advertised works on that resource |
| 19b.12a | N | RFC 5789 §2.2/§3.1: unsupported PATCH media type (tighten 1.47) | Reject without changing the resource; 415 can be used for an unsupported patch document and its response **SHOULD** include `Accept-Patch`, but RFC 5789 does not make that status or header unconditional |
| 19b.13 | N | RFC 5789 §2/§2.2: atomic multi-change PATCH and conditional PATCH failure (tighten 1.46–1.50) | The entire patch is atomic and no partial representation is visible; malformed input returns an appropriate non-2xx (400 **SHOULD**), conflicting state uses an appropriate error, and stale conditions follow 19b.7/19b.9; every failure leaves all directly affected resources unchanged |
| 19b.14 | P | RFC 5689 §3/§5: discover `extended-mkcol` and create a collection with dead and explicitly settable live properties in document order | OPTIONS advertises the token on supporting URIs; 201 and subsequent PROPFIND verify every successfully set property, while protected-property failures follow 19b.15a |
| 19b.15 | N | RFC 5689 §3/§4: extended MKCOL with malformed XML or the wrong document root | Require an appropriate non-2xx and record the actual status; RFC 5689 reserves XML bodies without a `DAV:mkcol` root for future usage and assigns no universal 400 to either fixture. No collection or partial properties remain |
| 19b.15a | N | RFC 5689 §3/§3.3/§3.5: extended MKCOL with unsupported resourcetype or another failing property | The overall request fails and no collection or partial properties remain. A property failure response MUST be `DAV:mkcol-response` with propstats for the properties; identify the failing property and applicable precondition such as `valid-resourcetype`, with dependent properties marked as failed. The §3.5 example uses top-level 403 with 403/424 propstats, but RFC 5689 does not make 207 or that top-level status universal, so record the actual top-level and propstat statuses |
| 19b.16 | P | RFC 9110 §14.1–§14.4/§13.1.5/§13.2: valid single and multiple ranges and If-Range (tighten 1.15) | For a server that honors byte ranges, 206 responses have exact ranges and multipart framing; a matching strong If-Range validator permits 206, while a stale or weak validator requires the full 200 representation; a server MAY ignore Range instead |
| 19b.16a | N | RFC 9110 §14.1–§14.4/§15.5.17: unknown units, non-GET Range, invalid specifiers, and unsatisfiable ranges (tighten 1.16) | Unknown units and Range on methods other than GET MUST be ignored; an invalid byte-range specifier MAY be ignored or rejected; an unsatisfiable range **SHOULD** produce 416 with `Content-Range: */<length>`, while a server MAY ignore Range and return the normal full response |
| 19b.17 | P | RFC 4918 §6/§7/§9.10/§18.2: LOCK creation, refresh, discovery, owner, timeout, and Lock-Token behavior (tighten section 2) | Class 2 resources return `lockdiscovery` and `supportedlock`, a globally unique lock-token URI (any scheme meeting the uniqueness rule), correct exclusive/shared scope and owner, `Lock-Token` on creation but not refresh, and consistent refresh/timeout behavior; owner and Timeout request support are **SHOULD** |
| 19b.18 | P | RFC 4918 §7.3 and Appendix D: LOCK on an unmapped URL and locked-empty-resource compatibility | The recommended model returns 201 with `lockdiscovery`, creates an empty non-collection member that accepts token-submitted PUT and is not converted by MKCOL; a server MAY use legacy lock-null resources instead, so record that profile and test only the documented interoperable subset; persistence after unlock is **SHOULD** |
| 19b.19 | P | RFC 4918 §7.4: collection lock depth and hierarchy changes (tighten 2.13/2.14) | LOCK on a collection defaults to infinity; depth 0 protects collection membership but not member content, infinity protects all descendants, new descendants become indirectly locked, and MOVE into or out of locked collections updates the required token scope exactly |
| 19b.19a | N | RFC 4918 §7.4: depth-infinity LOCK with a conflicting locked descendant | The complete LOCK fails with 423 and **SHOULD** return `no-conflicting-lock`; no new lock or partial hierarchy lock remains and existing locks and content are unchanged |
| 19b.20 | P | RFC 4918 §10.4: tagged and untagged WebDAV `If` lists with entity-tags, lock tokens, `Not`, and multiple lists | Each list applies to the correct resource, every condition in a list is ANDed, lists are ORed, tagged and untagged forms are not mixed, true lists permit the method, and submitted lock tokens authorize the appropriate locked source and destination |
| 19b.20a | N | RFC 4918 §10.4.1/§10.4.3/§10.4.4: false WebDAV `If` lists (tighten 1.55) | When every list fails, the method returns 412 and causes no content, property, lock, or namespace change; malformed syntax is distinguished from a valid but false condition |
| 19b.21 | P | RFC 4918 §17 and Appendix A: XML extension processing and DTD handling | Unexpected elements, attributes, and their children are ignored for command processing; unexpected property-value elements are ignored **SHOULD** unless the schema says otherwise; dead properties preserve all XML; recipients MUST NOT validate against a hard-coded or dynamically declared DTD |
| 19b.22 | N | RFC 4918 §9.8.4/§9.9.2: COPY/MOVE failure on a locked descendant collection | A 207 reports the failure using error minimization; no member of the failed subtree is copied or moved and namespace consistency is preserved. Other independent subtrees MAY complete as the specification permits, so global rollback is not required |

### 19c. ACL and DeltaV compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19c.1 | P | RFC 3744 §9.3: `principal-match` with `self` and with `principal-property` such as `DAV:owner`, including requested return properties | 207 with exactly the matching principals/resources and requested props; non-matches are absent |
| 19c.2 | N | RFC 3744 §9.3/§9.4/§9.5: `principal-match`, `principal-property-search`, and `principal-search-property-set` with Depth other than 0 | 400 for each report; no search or property-set discovery is performed |
| 19c.3 | P | RFC 3744 §9.4/§9.4.1: multiple `property-search` elements, `apply-to-principal-collection-set`, mixed-content matching, and requested properties | Criteria are ANDed and each contiguous character sequence is matched independently; exact matching, substring/prefix matching, and case sensitivity are server-defined, so fixtures use discovered searchable properties and unique full values; unsupported search properties simply do not match; inaccessible requested properties may have a 403 propstat |
| 19c.4 | P | RFC 3744 §9.4/§9.5: empty search results and `principal-search-property-set` (tighten 3.7 and 13a.6) | No match is an empty 207 multistatus; property-set discovery returns a successful response with a `principal-search-property-set` root and one `prop` plus `description` per entry. The example uses 200, but §9.5 does not assign a universal status, so record the actual 2xx; every description has `xml:lang`, the server MAY return a subset, and Accept-Language selection is **SHOULD** |
| 19c.5 | P | RFC 3744 §6: ACE evaluation in both orders and across aggregated/inherited privileges (tighten 3.14) | A grant completed before a later deny succeeds; a matching deny encountered before all required privileges are granted denies; results match the ordered ACL exactly |
| 19c.6 | N | RFC 3744 §5.6/§8.1/§8.1.1: `acl-restrictions` and every ACL precondition | Violations return 403 or 409 with the applicable `no-ace-conflict`, `no-protected-ace-conflict`, `no-inherited-ace-conflict`, `limited-number-of-aces`, `deny-before-grant`, `grant-only`, `no-invert`, `no-abstract`, `not-supported-privilege`, `missing-required-principal`, `recognized-principal`, or `allowed-principal`; failed ACL changes are atomic. An inherited-ACE conflict MAY instead be accepted and resolved through normal ACE evaluation, so unconditional rejection or rollback is not asserted for that case |
| 19c.7 | P | RFC 3253 §3.2–§3.4/§4.2/§5.1–§5.3: VERSION-CONTROL/CHECKOUT/CHECKIN properties by resource type | Version-controlled resources expose `checked-in` or `checked-out` and `version-history`; checked-out resources expose `predecessor-set`; versions expose `predecessor-set`, `successor-set`, `checkout-set`, and `version-name`; histories expose `version-set` and `root-version`, all linking the exact old and new versions |
| 19c.8 | P | RFC 3253 §4.5: UNCHECKOUT restores a checked-out version-controlled resource (reclassify 4.6 as positive) | Content and dead properties revert, `checked-in` again identifies the former `checked-out` version, `checked-out` is removed, no new version appears, and Cache-Control is `no-cache`; this checkout-in-place flow is not a working-resource UNCHECKOUT flow |
| 19c.9 | N | RFC 3253 §3.10–§3.16/§4.3–§4.5/§14: writes and lifecycle methods in the wrong state (tighten 4.3/4.5/4.12) | Use the method-assigned status and exact applicable precondition, including `cannot-modify-version-controlled-content`, `cannot-modify-version`, `must-be-checked-in`, `must-be-checked-out`, and `must-be-checked-out-version-controlled-resource`; content and history remain unchanged; collection CHECKOUT is required only when version-controlled collections are advertised |
| 19c.10 | N | RFC 3744 §7.1.1 and Appendix B: every method without its required privilege (tighten 3.8–3.10/3.16–3.17/3.20) | Access is denied with 403 and a `need-privileges` error identifying at least one affected resource href and lacking privilege, unless 404 is used to hide existence; no protected data or state change leaks, and not every simultaneous violation must be reported |
| 19c.11 | P | RFC 3744 §7.3–§7.5: ACL behavior across MOVE, COPY, and LOCK | MOVE preserves every non-inherited, non-protected ACE or fails; COPY initializes the destination ACL as for an individual resource creation rather than copying the source ACL; a lock permits only its owner to modify non-inherited, non-protected ACEs |
| 19c.12 | P | RFC 3253 §3.7/§3.8/§4.3–§4.5: version-tree and expand-property REPORTs plus lifecycle response metadata (tighten 4.4) | Reports return the exact version subgraph and recursively expanded properties; CHECKIN returns the new version URL in Location, and CHECKOUT, CHECKIN, and UNCHECKOUT all return `Cache-Control: no-cache` |
| 19c.13 | P | RFC 3253 §9.2–§9.4: working-resource CHECKOUT/CHECKIN and auto-update | CHECKOUT of a version creates a distinct working resource, CHECKIN creates the new version and deletes that working resource, and auto-update updates the working resource when the checked-out version changes; there is no equivalent working-resource UNCHECKOUT requirement |
| 19c.14 | P | RFC 3253 §3.2.2/§3.10–§3.16: each advertised `DAV:auto-version` value | PUT and PROPPATCH perform the defined checkout/checkin and locking transitions for the advertised value, with exact content, dead-property, and version-history results. UNLOCK or lock timeout performs the specified auto-checkin; COPY/MOVE/DELETE and version-controlled collection bindings follow their separate method sections, not a generic DELETE auto-version rule |
| 19c.14a | N | RFC 3253 §3.10–§3.16/§4.1.1/§4.1.2/§4.3/§4.4: auto-versioning, fork restrictions, and failed-operation rollback | A forbidden checkout/checkin fork always fails; a discouraged fork fails unless `fork-ok` is supplied. Use the exact applicable precondition and restore prior state wherever the governing method requires atomic failure, while collection COPY/MOVE follows 19b.22 rather than invented global rollback |


**DeltaV optional-feature design blocker:** existing cases 4.7/4.8 are only
basic MKWORKSPACE probes. Before writing strict UPDATE/MERGE expectations,
record the advertised RFC 3253 feature packages and derive the workspace,
update, merge, merge-preview, precondition, and rollback matrix from §6, §7,
and §11. Do not treat the mere presence of those method names as evidence of
full DeltaV compliance or invent expectations for unadvertised packages.

### 19d. CalDAV, scheduling, and synchronization compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19d.1 | P | RFC 4791 §7/§7.1: `supported-report-set` and `expand-property` on calendar collections and object resources | Required reports are advertised on both resource kinds; `expand-property` returns the requested expanded properties |
| 19d.2 | N | RFC 4791 §4.1/§5.3.2.1: calendar object containing METHOD or different UIDs in same-type components (tighten 5.36/10.14) | Non-2xx with `valid-calendar-object-resource`; RFC 4791 does not assign one HTTP status, so record the actual status; no object is created or overwritten |
| 19d.3 | N | RFC 4791 §4.1/§5.3.2.1: duplicate UID at another href and overwrite changing an existing object's UID (tighten 5.38 and 10.14) | Non-2xx with `no-uid-conflict`, with the conflicting href **SHOULD** be returned; record the actual status because RFC 4791 does not fix one; both original objects remain unchanged and no duplicate UID exists |
| 19d.4 | P | RFC 4791 §4.1: recurrence overrides without a master component (replace the permissive 10.5) | The override is accepted; query and recurrence expansion return exactly the represented instances without requiring a master |
| 19d.5 | P | RFC 4791 §5.2.9/§5.3.2.1: `max-attendees-per-instance` boundary | Exactly the advertised limit succeeds; the property is protected and has a positive integer value |
| 19d.6 | N | RFC 4791 §5.2.9/§5.3.2.1: attendees above `max-attendees-per-instance` | Non-2xx with `max-attendees-per-instance` and the actual status recorded; no object or scheduling message is created |
| 19d.7 | N | RFC 4791 §5.2.2/§5.3.1 and RFC 4918 §9.2: invalid `calendar-timezone` in PROPPATCH | Property processing returns 207 with failing propstat(s) and `valid-calendar-data` where the error body is used; any previous timezone remains unchanged, and top-level 403 is reserved for high-level rejection before body processing rather than being the default property-error shape |
| 19d.7a | N | RFC 4791 §5.2.2/§5.3.1: invalid `calendar-timezone` in advertised MKCALENDAR | The request fails with `valid-calendar-data`, includes the required `Cache-Control: no-cache`, and restores the prior state so no calendar or partial properties remain. RFC 4791 does not define a PROPPATCH-style 207 failure shape or universal top-level status for MKCALENDAR, so record the actual status and body rather than inventing one |
| 19d.7b | P | RFC 4791 §5.3.1 and RFC 5689 §4.1/§3.2: MKCALENDAR creation and extended-MKCOL alternative | When advertised, MKCALENDAR creates a collection whose resourcetype contains both DAV:collection and CALDAV:calendar, applies properties in document order, includes `Cache-Control: no-cache`, and uses `mkcalendar-response` if a success body is returned; §5.3.1's example uses 201 but assigns no universal status, so record the actual 2xx. When extended MKCOL is also advertised, the equivalent MKCOL with collection+calendar resourcetype MUST achieve the same result with standard MKCOL 201 and uses `mkcol-response` if a success body is returned |
| 19d.8 | P | RFC 4791 §7.3/§9.8: floating DATE-TIME filtering with request timezone and calendar-timezone fallback | UTC results are identical to explicitly zoned equivalents and follow the required timezone precedence |
| 19d.9 | P | RFC 4791 §9.6.7/§9.7.3/§9.7.4: `limit-freebusy-set`, `param-filter`, and `is-not-defined` | Exact matching hrefs and truncated FREEBUSY periods are returned; absent parameters/properties match only when requested |
| 19d.10 | N | RFC 4791 §7.7/§7.8: unsupported component, property, or parameter in a report filter (tighten 5.20/5.21) | Non-2xx with `supported-filter` identifying the unsupported filter and the actual status recorded; no partial or unfiltered result set is returned. This includes non-standard filter names the server does not support; support for those names in filters is MAY, unlike their required selection in `calendar-data` under 19d.31 |
| 19d.11 | P | RFC 6638 §5/§5.1/§10: free-busy POST response for valid and unknown recipients (tighten 6.14) | Whenever the response indicates status for one or more users, return 200 with a `schedule-response` root, one response per recipient containing recipient href and request-status, and calendar-data for each successful recipient; recipient errors are reported per recipient. Section 5.1 also lists 204 for success, but it is valid only for a no-content case with no required per-user status and MUST NOT suppress the required XML responses |
| 19d.12 | N | RFC 6638 §5.2: invalid scheduling message and non-owner ORGANIZER (tighten 6.4/6.9 and section 14 negatives) | 400 `valid-scheduling-message` or 403 `valid-organizer` with the XML precondition; no delivery or object change occurs |
| 19d.13 | N | RFC 6638 §3.2.4.2: different ORGANIZER values in components of one scheduling object | 403 with `same-organizer-in-all-components`; stored data and delivery state are unchanged |
| 19d.13a | P | RFC 6638 §3.2.2.1: every enumerated allowed attendee change | Subject to ACLs and other preconditions, the server MUST allow own PARTSTAT changes; TRANSP, PERCENT-COMPLETE, COMPLETED, VALARM, CALSCALE, PRODID, allowed EXDATE/overrides, CREATED/DTSTAMP/LAST-MODIFIED, CLIENT schedule-status, and conforming recurrence-override changes |
| 19d.13b | N | RFC 6638 §3.2.1/§3.2.4.1/§3.2.4.3/§3.2.4.4: policy-gated duplicate UIDs and organizer/attendee restrictions | Cross-calendar duplicate-UID rejection and additional organizer/attendee restrictions are MAY/policy choices, not universal rejection tests; if the server rejects, require 403 with `unique-scheduling-object-resource`, `allowed-organizer-scheduling-object-change`, or `allowed-attendee-scheduling-object-change` as applicable and no partial change; otherwise record the accepted policy |
| 19d.14 | P | RFC 6638 §3.2.1–§3.2.2/§7.1: SCHEDULE-AGENT `SERVER`, `CLIENT`, `NONE`, and unknown tokens | Create, modify, and remove operations follow every applicable delivery-table row and unknown tokens behave as `NONE`. The value MUST match on every ORGANIZER and on each ATTENDEE whose calendar-user values match; different attendees may use different values. The parameter MAY remain in stored objects but MUST NOT be emitted in generated scheduling messages |
| 19d.14a | N | RFC 6638 §7.1 and RFC 4791 §5.3.2.1: inconsistent SCHEDULE-AGENT values | Different values on repeated ORGANIZER properties or on ATTENDEE properties with the same calendar-user value violate the parameter rule; reject through the applicable calendar-data/scheduling precondition, record the actual unassigned status, and preserve the prior object and delivery state. Different values on different attendees remain valid under 19d.14 |
| 19d.15 | P | RFC 6638 §3.2.7/§7.2/§7.3: SCHEDULE-FORCE-SEND and SCHEDULE-STATUS | Against a controlled no-change fixture, a valid force-send causes exactly one delivery; an unknown method token sets status 2.3; SCHEDULE-FORCE-SEND MUST NOT be preserved in stored objects, and force-send/status parameters MUST NOT be emitted in generated messages |
| 19d.16 | P | RFC 6638 §3.2.2.4/§3.2.3.4/§8.1: Schedule-Reply on attendee removal | For attendee DELETE and the applicable MOVE-source removal, default/`T` sends the required DECLINED reply and `F` sends none; COPY does not perform source removal and therefore sends no Schedule-Reply-driven message |
| 19d.16a | N | RFC 6638 §3.2.10.1/§3.2.10.2/§8.3: stale If-Schedule-Tag-Match on PUT, DELETE, COPY, and MOVE (tighten 6.23) | Every stale-tag request returns 412 and performs no store, delete, copy, move, or scheduling delivery |
| 19d.16b | P | RFC 6638 §3.2.10/§8.2/§9.3: PUT merge behavior and schedule-tag change/header rules (tighten 6.21/6.22/6.25) | A matching-tag PUT preserves other attendees' inconsequential server changes while applying the client's own changes; successful GET/PUT and COPY/MOVE to a scheduling destination return Schedule-Tag equal to the property, and the tag changes or remains unchanged for direct and automatic updates exactly as the organizer/attendee rules require |
| 19d.17 | N | RFC 6638 §4.3/§4.3.1/§9.2: invalid default-calendar URL and deletion of the default calendar | PROPPATCH returns 207 with a failing propstat, normally 403 `valid-schedule-default-calendar-URL`, or `cannot-modify-protected-property` when the property is protected; DELETE returns 403 `default-calendar-needed`; the calendar and property remain valid |
| 19d.17a | P | RFC 6638 §4.3/§9.2: removing a mutable default-calendar href | When the property is not protected, removing its only href leaves a valid empty property/no default and subsequent delivery uses the server-chosen calendar; if protected, report SKIP for this mutable-profile case |
| 19d.17b | N | RFC 6638 §9.3 and RFC 4918 §9.2: client PROPPATCH of protected `schedule-tag` (tighten 6.24) | Returns 207 with a failing propstat, normally 403; `cannot-modify-protected-property` is SHOULD with that error, allprop omission is SHOULD, and the tag remains unchanged |
| 19d.18 | P | RFC 6578 §3.2/§3.3: sync report advertisement, URI tokens, and `sync-level: infinite` | `supported-report-set` advertises sync on every supporting collection; tokens are valid opaque URIs; `infinite` is accepted and nested changes are exact across supporting child collections |
| 19d.18a | N | RFC 6578 §3.3: unsupported child collection during `sync-level: infinite` | The child appears once with 403, `supported-report` or `sync-traversal-supported` as appropriate, and no propstat; other supporting results remain valid |
| 19d.19 | P | RFC 6578 §3.2: changed and removed response shapes (tighten 9.2/9.11) | Changed members have at least one propstat and no response-level status; removed members have only one 404 status and no propstat; each href appears exactly once |
| 19d.19a | N | RFC 6578 §3.2: invalid, expired, or foreign sync tokens (tighten 9.3/9.8/9.13) | Fail with `valid-sync-token` and never accept 2xx; RFC 6578 does not fix one HTTP status, so record 400, 410, or any other actual non-2xx separately rather than requiring a particular one |
| 19d.20 | P | RFC 6578 §3.6/§3.7: truncated sync and continuation (tighten 9.4) | 207 includes request-URI 507 with `number-of-matches-within-limits` **SHOULD** and a partial token; walking all continuations yields every change exactly once |
| 19d.20a | N | RFC 6578 §3.7/§3.12: client limit the server cannot apply | The request MUST fail with `number-of-matches-within-limits` and no result is presented as complete; 507 is the RFC example, so record the actual non-2xx rather than treating the example as the only permitted status |
| 19d.21 | P | RFC 6578 §5: current collection sync-token in a tagged WebDAV `If` header | The current token satisfies PUT and MKCOL preconditions on the tagged collection and permits the requested change |
| 19d.21a | N | RFC 6578 §5: stale collection sync-token in a tagged WebDAV `If` header | The stale token returns 412 and PUT/MKCOL creates or changes nothing |
| 19d.22 | N | RFC 6578 §3.2: nonzero HTTP Depth (tighten 9.10) | Every Depth value other than 0 returns 400; this HTTP header is distinct from the required `sync-level` XML value |
| 19d.22a | N | RFC 6578 §3.2/§6.3: invalid `sync-level` XML value (tighten 9.12) | Values other than `1` or `infinite` receive an appropriate non-2xx, with the actual status recorded because no unique status is assigned; the valid `infinite` control in 19d.18 must not be rejected |
| 19d.23 | P | RFC 6578 §3.4: initial full synchronization | An empty token returns every member URL of every member type within the requested sync-level and truncation scope, returns a new token, and returns no removed-member responses |
| 19d.24 | P | RFC 6578 §3.5.1/§3.5.2: subsequent add/modify/remove/remap coalescing | Added-then-removed members are reported removed; removed-then-remapped members are reported changed and not removed; modified members are changed; each href appears once, and every URL mapped to the same changed resource is returned |
| 19d.25 | P | RFC 6578 §3.5.2: deletion of a collection during infinite sync | Only the removed collection URL is reported; descendant removals are omitted so the client can infer that the entire subtree was removed |
| 19d.26 | P | RFC 4791 §9.9: complete time-range matrix for VEVENT, VTODO, VJOURNAL, VFREEBUSY, and VALARM | Table-drive every normative component/property row, DTSTART/DTEND/DUE/DURATION/COMPLETED/CREATED/FREEBUSY/TRIGGER variants, floating and zoned values, recurrence expansion and overrides, nested alarms, and exact inclusive/exclusive start/end boundaries; return precisely the matching hrefs and expanded instances |
| 19d.27 | N | RFC 4791 §7.8/§9.5/§9.6.5/§9.6.6/§9.9: malformed time-range and recurrence-limit XML | Missing attributes required by a specific element, non-UTC values where UTC is required, and `end <= start` when both are present violate `valid-filter`; require non-2xx with that precondition and record the actual status rather than assuming 400, and never return an unfiltered result. Do not confuse optional one-sided `time-range` attributes with the required attributes on `expand`, `limit-recurrence-set`, and `limit-freebusy-set` |
| 19d.27a | P | RFC 4791 §9.9: valid open-ended `time-range` controls | Because both `time-range` attributes are #IMPLIED, exercise start-only, end-only, and two-sided valid ranges against fixtures on both sides of each boundary; return exactly the matches defined by the component/property tables. Keep these distinct from elements whose own definitions require both attributes |
| 19d.28 | P | RFC 4791 §5.2.5–§5.2.9/§5.3.2.1: advertised collection-limit boundaries | Exactly max-resource-size, max-instances, and max-attendees-per-instance succeeds; min-date-time is inclusive; unoverridden recurring instances beyond min/max date limits MUST be accepted and may be omitted from reports; evaluate the max-date-time exact boundary under the specification-conflict note below |
| 19d.28a | N | RFC 4791 §5.2.5–§5.2.9/§5.3.2.1: explicit values beyond each advertised collection limit, including COPY/MOVE targets | Require non-2xx with `max-resource-size`, `min-date-time`, `max-date-time`, `max-instances`, or `max-attendees-per-instance` as applicable and record the actual status; source and destination objects and scheduling state remain unchanged. Date-limit rejection fixtures use explicit out-of-range values or overridden instances; unoverridden recurring instances beyond min/max MUST be accepted under 19d.28 and may be omitted from reports |
| 19d.29 | N | RFC 4791 §4.1/§5.2.3/§5.2.4/§5.3.2.1: mixed component types, VTIMEZONE references, and unsupported data/components | Mixed VEVENT/VTODO-like types, a missing or conflicting VTIMEZONE for a referenced TZID, and unadvertised media/component types fail with the applicable `valid-calendar-object-resource`, `valid-calendar-data`, `supported-calendar-component`, or `supported-calendar-data`; record status and store nothing |
| 19d.30 | P | RFC 4791 §5.3.4 and RFC 6352 §6.3.2.3: strong entity tags on calendar and address objects | `DAV:getetag` and GET `ETag` are strong, match the returned representation, work in If-Match, and change after a representation-changing write. A PUT response strong ETag is SHOULD only when storage is octet-equivalent to the submitted payload; when storage is not octet-equivalent, a strong ETag MUST NOT be returned in that PUT response, so retrieve the stored representation and its current tag instead |
| 19d.31 | P | RFC 4791 §5.3.3/§7.7 and RFC 6352 §6.3.2.2/§8.5: non-standard components, properties, and parameters | Servers MUST accept and preserve X- extension data within each format's rules and support non-standard component/property/parameter selection in `calendar-data` and non-standard vCard property/parameter selection in `address-data`. Filter support is separate and optional: unsupported non-standard filter names fail with `supported-filter` under 19d.10/19e.7; only documented private-extension restrictions may reject stored extension data |
| 19d.32 | P | RFC 4791 §7.5/§9.7.5, RFC 6352 §8.3, RFC 4790, and RFC 5051: mandatory collations, defaults, and Unicode vectors | CalDAV advertises and supports `i;ascii-casemap` and `i;octet` with `i;ascii-casemap` as default; CardDAV advertises and supports `i;ascii-casemap` and `i;unicode-casemap` with `i;unicode-casemap` as default; exact-match, case-fold, titlecase, recursive-decomposition, and RFC 5051 U+01C4 fixtures produce the specified match sets |
| 19d.33 | N | RFC 4791 §7.5 and RFC 6352 §8.3: wildcard and unsupported collations (tighten 5.53/8.32) | Clients MUST NOT use wildcard collation identifiers; keep that as a client-conformance fixture and do not invent a universal server rejection status for it. An unsupported non-wildcard collation MUST fail with `supported-collation`; require non-2xx, record the actual status, and return no unfiltered results |
| 19d.34 | P | RFC 6578 §4: sync-token allprop and COPY/MOVE destination behavior | The property is defined on every sync-supporting resource, SHOULD NOT appear in allprop, and after COPY/MOVE describes the destination's final state rather than preserving the source token |
| 19d.34a | N | RFC 6578 §4 and RFC 4918 §9.2: client PROPPATCH of `DAV:sync-token` | The property MUST be protected; return 207 with a failing propstat, normally 403 with `cannot-modify-protected-property` at the RFC 4918 SHOULD level, and leave the token unchanged |
| 19d.34b | P | RFC 6638 §3.2.6: recurrence instances that explicitly include an attendee | When an attendee is included only in an overridden instance, its scheduling message contains that instance and no master or other instances in which it is not explicitly listed |
| 19d.34c | N | RFC 6638 §3.2.6: recurrence-instance privacy for excluded attendees | An attendee excluded from an override receives no details for that override or other instances that do not explicitly include it; the master uses the specified EXDATE representation rather than leaking the excluded instance |
| 19d.34d | P | RFC 6638 §6/§6.3/Appendix A: scheduling privilege discovery, aggregation, and allowed method matrix | Every defined inbox/outbox privilege is non-abstract and appears in the applicable supported-privilege-set; DAV:all, schedule-deliver, and schedule-send aggregate exactly the specified children. For each Appendix A METHOD/component cell, the aggregate or named leaf privilege permits the operation and unrelated privileges do not implicitly permit it |
| 19d.34e | N | RFC 6638 §4/§6/Appendix A and RFC 3744 §7.1.1: denied send, delivery, reply, and free-busy privileges | For each Appendix A cell, use a controlled ACL that removes every aggregate and leaf path granting that operation while retaining an unrelated-privilege control; the operation then fails with no scheduling message, inbox object, automatic calendar update, or free-busy disclosure. Use `need-privileges` and the entry point's specified top-level or per-recipient error channel; do not convert recipient-level failures into an invented universal top-level status |


**CalDAV limit-boundary contradiction:** RFC 4791 §5.2.7 calls max-date-time
the inclusive latest accepted value, while §5.3.2.1 says each recurring
instance must be less than that value. Record this as a specification blocker
for the exact-boundary fixture; do not silently turn either wording into a
universal pass/fail requirement. Values beyond the limit are unambiguously
covered by 19d.28a.

### 19e. CardDAV, payload, iTIP, and alternate-format compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19e.1 | P | RFC 6352 §7.1.2/§8/§8.1: `principal-address`, `supported-report-set`, and `expand-property` | Principal address is a valid URI; required reports are advertised on address books and objects; expanded properties are returned |
| 19e.2 | N | RFC 6352 §5.1/§6.3.2.1: multiple vCards in one resource, duplicate UID, and UID-changing overwrite (tighten 8.25) | Non-2xx with `valid-address-data` or `no-uid-conflict` as applicable and the actual status recorded; no duplicate exists and original cards remain unchanged |
| 19e.3 | P | RFC 6352 §5.1.1/§8.7: advertised address-data formats and possible conversions through GET and REPORT | Every advertised input format MUST be accepted for storage; when the server can perform a requested output conversion, 200/207 returns that media type/version with semantically identical vCard data; conversion is required only “if possible”, with impossible cases handled by 19e.4 |
| 19e.4 | N | RFC 6352 §5.1.1/§8.7: impossible conversion and unadvertised address-data format | Impossible conversion carries `supported-address-data-conversion` in the appropriate top-level or per-href error; an unadvertised storage format uses `supported-address-data`; no data is returned for the failed target and the actual status is recorded |
| 19e.4a | N | RFC 6352 §8.7: addressbook-multiget href outside the target collection or inaccessible | The corresponding DAV:response carries the appropriate per-href error status and no address data; other accessible hrefs may still be returned as the report specification permits |
| 19e.5 | P | RFC 6352 §8.4/§8.5/§10.4: partial `address-data` in query and multiget | Empty selection/`allprop` returns the complete vCard; explicit `prop` returns exactly the selected properties and MAY omit otherwise required properties, including VERSION; `novalue=yes` returns name, parameters, and trailing colon without a value; group-prefix and non-standard property/parameter selection follow the exact matching rules |
| 19e.6 | P | RFC 6352 §10.5: all text-match types, negation, anyof/allof, param-filter, and is-not-defined | Each fixture set produces the exact expected href set, including defaults and multi-value parameters |
| 19e.7 | N | RFC 6352 §8.3/§8.5/§8.6/§10.5/§10.6: invalid filter attributes and nresults; unsupported property, parameter, or collation | Malformed values receive an appropriate non-2xx with the actual status recorded; unsupported filters, including unsupported non-standard prop/param filter names, return `supported-filter` and unsupported collations `supported-collation`; no unfiltered results leak. Non-standard names in `address-data` remain required under 19d.31 |
| 19e.8 | P | RFC 6352 §8.6.1/§8.6.2/§10.6.1: query maximum and truncation (tighten 8.17) | `nresults` is an unsigned requested maximum that the server MAY disregard, and query results have no ordering requirement. A complete result may contain fewer than n matches; when truncation occurs, return 207 with a separate request-URI 507, SHOULD include partial results and `number-of-matches-within-limits`, and do not count that 507 toward the client limit. If a client limit of n is applied to more than n matches, return n matching-card responses plus the 507; never return duplicates |
| 19e.9 | N | RFC 5545 §3.4/§3.6/§3.7: VCALENDAR and component required-property/cardinality tables | Use one violation per fixture, including missing/duplicate PRODID or VERSION, missing or duplicate UID/DTSTAMP only for components whose own tables require them, missing VEVENT DTSTART when METHOD is absent, and invalid VTIMEZONE/STANDARD/DAYLIGHT required properties. Do not impose UID/DTSTAMP on VALARM or VTIMEZONE; require non-2xx with `valid-calendar-data`, record status, and store nothing |
| 19e.10 | N | RFC 5545 §3.8.2/§3.8.4.4/§3.8.5 and RFC 4791 §9.9: date, duration, recurrence-rule, and recurrence-id constraints | Cover DTEND/DURATION and DUE/DURATION exclusion, DTEND equal to/before DTSTART, DUE before DTSTART, DATE versus DATE-TIME and local-time form mismatches, nonpositive/malformed DURATION, malformed RRULE, and RECURRENCE-ID type/range violations; require non-2xx with `valid-calendar-data`, record status, and preserve prior data. DUE equal to DTSTART is a specification conflict recorded below, not a universal rejection fixture |
| 19e.11 | N | RFC 5545 §3.6.6/§3.8.6.1: VALARM placement and action-specific requirements | Cover VALARM outside VEVENT/VTODO or nested, missing/duplicate ACTION or TRIGGER, DISPLAY without DESCRIPTION, EMAIL without DESCRIPTION/SUMMARY/ATTENDEE, more than one AUDIO ATTACH, REPEAT without DURATION or vice versa, and START/END trigger without the required parent properties; require non-2xx with `valid-calendar-data`, record status, and store nothing. A non-sound or unavailable AUDIO ATTACH permits user-agent fallback and is not a universal server-rejection fixture |
| 19e.11a | P | RFC 5545 §3.6.6/§3.8.6.1 and Appendix A: valid AUDIO ATTACH and unknown alarm actions | A single sound ATTACH is accepted; applications MUST ignore alarms with unrecognized x-name/iana-token actions rather than executing them or rejecting the whole object solely for that action. Record how the server preserves the unknown alarm during round-trip. PROCEDURE is deprecated by Appendix A although `actionvalue` permits iana-token, so record that specification tension instead of inventing a universal PROCEDURE rejection |
| 19e.12 | P | RFC 5545 §3.1/§3.3, RFC 2426 §2.3–§2.6, and RFC 6350 §3.2–§3.4: folding, escaping, Unicode, and binary values | Compare unfolded semantic values and decoded binary, not lexical storage. Check server-generated folds as well as parser input: iCalendar folding is SHOULD and parsers MUST unfold before parsing, including restoration of improperly split UTF-8 sequences; vCard 4 generators MUST keep multi-octet characters contiguous and implementations SHOULD restore improperly split input; vCard 3 folds after encoding and unfolds before decoding |
| 19e.13 | N | RFC 5545 §3.1/§3.3.11 and RFC 2426/RFC 6350 content-line rules: malformed folding, bare LF, invalid UTF-8, TEXT escaping, and base64 | Cover orphan continuation lines and malformed folds rather than rejecting every continuation, bare LF instead of CRLF, invalid UTF-8, invalid escapes, and invalid base64; require non-2xx with `valid-calendar-data` or `valid-address-data`, record status, and never silently repair data into a different value. Do not require universal rejection of vCard 4 input whose fold splits a multi-octet character; that input belongs to the SHOULD-level restoration check in 19e.12, while server output must obey 19e.12 |
| 19e.14 | P | RFC 2426 and RFC 6350 cardinality/value rules: valid vCard 3.0 and 4.0 boundary fixtures | Compare semantic cardinality, values, parameters, dates, structured fields, and language tags rather than lexical form; required properties and valid extension tokens round-trip without forcing property order or name case to remain lexical |
| 19e.15 | N | RFC 2426 and RFC 6350: missing required properties and violations of MUST-level cardinality/value rules | One violation per fixture, including duplicate properties only where cardinality forbids them and invalid structured values, parameters, dates, or KIND/GENDER values; unknown X-/IANA extension tokens are not automatically invalid and SHOULD-NOT duplication is reported separately; require non-2xx with `valid-address-data`, record status, and store no invalid card |
| 19e.16 | P | RFC 6638 §3/§5 and RFC 5546 §3.1–§3.5: positive scheduling METHOD/component matrix at the actual CalDAV entry points | Gate on RFC 6638 inbox/outbox support and advertised components; cover REQUEST/REPLY/CANCEL/ADD for VEVENT/VTODO as defined by RFC 5546 and VFREEBUSY REQUEST for free-busy POST, with the specified scheduling effect; PUBLISH/REFRESH/COUNTER/DECLINECOUNTER and VJOURNAL are not general RFC 6638 acceptance requirements |
| 19e.17 | N | RFC 6638 §5.2 and RFC 5546 §3.1–§3.5: invalid outbox POST method/component tables (tighten section 14 negatives) | One table violation per fixture returns 400 with `valid-scheduling-message` and causes no delivery or stored-object change; do not extend this blanket status to implicit PUT/DELETE operations |
| 19e.17a | N | RFC 6638 §3.2.3/§3.2.4 and RFC 4791 §5.3.2.1: implicit scheduling-object PUT/DELETE failures | Use the applicable CalDAV or RFC 6638 precondition and its assigned status, not blanket 400 `valid-scheduling-message`; stored objects, calendar data, and delivery state remain unchanged |
| 19e.18 | N | RFC 5546 §2.1/§3.1–§3.7 and RFC 6638 §5.2: SEQUENCE, DTSTAMP, RECURRENCE-ID, ORGANIZER, and ATTENDEE consistency | Reject only actual method-table or scheduling-message violations with the applicable precondition, using 400 `valid-scheduling-message` for outbox POST; unknown recipients and per-recipient failures use recipient request-status rather than an invented top-level 400, and no invalid delivery or object change occurs |
| 19e.18a | P | RFC 5546 §2.1.4–§2.1.5/§5.3 and RFC 6638 §3.2.5: revision processing | Lower SEQUENCE never updates the stored component, higher valid SEQUENCE does, and equal UID/RECURRENCE-ID/SEQUENCE uses the latest DTSTAMP as tie-breaker; server-generated messages have current UTC DTSTAMP and the iTIP-required SEQUENCE |
| 19e.19 | P | RFC 7265 and RFC 4791 format negotiation: full jCal semantic round-trip (tighten 15.1/15.2) | Only when jCal is advertised/requested, successful GET returns 200 `application/calendar+json`; all components, properties, parameters, and value types convert back to equivalent iCalendar, without requiring lexical property ordering or name case to round-trip |
| 19e.19a | P | RFC 7265 §3.4–§3.7: jCal structured values, parameters, and extensions | Round-trip GEO coordinate pairs, multi-component REQUEST-STATUS values, multi-value parameters, and unknown extension properties/components without dropping or changing their decoded values |
| 19e.20 | N | RFC 7265 §3.3/§4 and RFC 4791 §5.3.2.1: malformed jCal structure and invalid typed values on servers advertising jCal input | Require non-2xx with the hosting `valid-calendar-data` or `supported-calendar-data` precondition and record the actual status; RFC 7265 assigns no generic 400/415; no object is created and a valid jCal control is accepted and retrieves as equivalent iCalendar/jCal |
| 19e.21 | P | RFC 6351 and RFC 6352 format negotiation: full xCard namespace and semantic round-trip (tighten 15.3) | Only when xCard is advertised/requested, successful GET returns 200 `application/vcard+xml`; XML uses the xCard namespace and converts back to the same vCard semantics, without requiring lexical ordering or name case to round-trip |
| 19e.22 | N | RFC 6351 and RFC 6352 §6.3.2.1: malformed xCard input on servers advertising xCard input | Require non-2xx with the hosting `valid-address-data` or `supported-address-data` precondition and record the actual status; RFC 6351 assigns no generic 400/415; no object is created and a valid xCard control round-trips successfully |

**iCalendar DUE-boundary contradiction:** RFC 5545 §3.8.2.3 requires DUE to
be later than DTSTART, while RFC 4791 §9.9 says DUE must be equal to or after
DTSTART. DUE-before is invalid under both and is tested by 19e.10. Record
DUE-equality as a specification blocker with the implemented profile; do not
silently require either universal rejection or universal acceptance. DTEND
equal to or before DTSTART remains invalid under RFC 5545 §3.8.2.2.

### 19f. Discovery, SEARCH, linking, and authentication compliance

Controlled DNS and Digest cases use injected resolver/transport fixtures, so the
suite still needs only a live server and credentials; live challenges are
kept separate from client parser and selection vectors.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19f.1 | P | RFC 5397 §3: authenticated and unauthenticated `current-user-principal` (tighten 0.3/16.1) | When returned to an unauthenticated request, the value is `DAV:unauthenticated` (a 401 challenge is also valid); authenticated hrefs use HTTP(S) and match `principal-URL` or `alternate-URI-set`. Consistent principal URI selection across resources is SHOULD, so report inconsistency separately rather than as an unconditional MUST failure |
| 19f.2 | N | RFC 5397 §3 and RFC 4918 §9.2: protect and do not copy/move `current-user-principal` | PROPPATCH returns 207 with a failing propstat, normally 403 with `cannot-modify-protected-property` at the RFC 4918 SHOULD level; the computed property is never copied or moved and always identifies the principal for the current request |
| 19f.3 | P | RFC 6764 §5 (with RFC 5785): CalDAV and CardDAV well-known service discovery (tighten 11.10/17.19) | Each URI returns an HTTP redirect such as 301/303/307 with a resolvable Location to the actual context path; direct 207 at the well-known URI is not accepted; 401 before redirect is allowed. Cache-Control on the redirect SHOULD match the server's intended caching policy |
| 19f.4 | P | RFC 6764 §5/§6: redirect resolution and bootstrapping | Clients handle redirects, relative Location references resolve correctly, and the redirected endpoint supports the expected DAV service; redirect and account caching behavior follows the server's declared policy at SHOULD level |
| 19f.5 | P | RFC 5323 §3/§4/§5.19: DASL and query-schema discovery | `DASL`/`supported-query-grammar-set` and QSD agree; propdesc datatype/searchable/selectable/sortable/caseless and operator descriptions match actual behavior |
| 19f.6 | P | RFC 5323 §5.4/§5.13: `is-collection` and absolute/relative from-scope at depths 0, 1, and infinity | Exactly the resources in the resolved scope and of the requested collection type are returned, each with propstat |
| 19f.7 | N | RFC 5323 §2.2.2/§5.4: unsupported multiple scopes and invalid scope/grammar | The named `search-multiple-scope-supported`, `search-scope-valid`, or `search-grammar-supported` precondition fails with the actual status recorded; no results are returned |
| 19f.8 | P | RFC 5323 §2.3.1/§5.17/§5.17.1: limit, ordering, and truncation (tighten 13.7) | Servers MAY disregard nresults; truncation uses 207 with search-arbiter 507 and partial results **SHOULD** be included; ordered partial results MUST remain ordered, and returning the highest ordered results is **SHOULD** |
| 19f.8a | P | RFC 5323 §5.5–§5.16 and Appendix A: basicsearch comparisons, Boolean/three-valued logic, and optional operators | Cover eq/lt/lte/gt/gte, and/or/not with TRUE/FALSE/UNKNOWN, NULL and empty-string ordering, mixed-content UNKNOWN, supported typed literals, include-versions, and advertised like/contains/language operators with exact result sets |
| 19f.8b | N | RFC 5323 §5.4/§5.5.2/§5.11/§5.17/§5.18: invalid nresults, typed literals, operators, caseless matching, and include-versions | Unknown typed literals and unsupported operators return 422; uncastable typed values are rejected **SHOULD**; unsupported caseless returns 422 **SHOULD**; unsupported include-versions fails `search-scope-valid`; invalid nresults has no fixed status, so require appropriate non-2xx and record it |
| 19f.9 | P | RFC 8288 §3: parse every Link emitted during discovery using valid multi-value, quoted-comma, relative-target, anchor, and relation-type vectors | Targets resolve against the correct context IRI, `anchor` overrides it, repeated headers combine correctly, and relation types are compared as specified |
| 19f.10 | N | RFC 8288 §3: malformed Link parser vectors and server-emitted headers (replace meaningless request-header probe 16.3) | Invalid brackets, quoting, parameters, and URI references are rejected by the client parser; any Link emitted by the server is valid rather than merely ignored |
| 19f.11 | P | RFC 7616 §3.3/§3.7/§3.9: Digest algorithm negotiation and published test vectors | Every advertised algorithm and `-sess` variant matches controlled client vectors and live challenges; SHA-256 is mandatory-to-implement, SHA-512-256 is the backup algorithm, MD5 is for backward compatibility, and challenges are ordered by server preference without silent downgrade |
| 19f.12 | P | RFC 7616 §3.3/§3.4/§3.6/§3.8: nonce count, `nextnonce`, opaque, and `stale=true` retry | nc increments per nonce, returning opaque unchanged is a client **SHOULD**, using `nextnonce` on the next request is a client **SHOULD**, and a valid stale retry succeeds without prompting or weakening authentication |
| 19f.12a | P | RFC 7616 §3.5: `Authentication-Info` response digest and parameter agreement | When the server emits Authentication-Info for qop=auth or auth-int, rspauth, cnonce, and nc MUST be present; cnonce/nc match the request, nc has exactly eight hexadecimal digits, rspauth matches the controlled digest vector, and response qop SHOULD equal the request qop. The header itself is optional |
| 19f.13 | N | RFC 7616 §3.4/§3.4.6/§5.5: altered digest fields on live write requests | Improper or missing parameters and invalid responses receive an appropriate 4xx and cause no state change, especially for PUT/POST; do not require universal 401 for every altered nonce, opaque, or qop field. A uri/request-target mismatch identifies different resources and SHOULD return 400. Keep live challenges separate from controlled client parser fixtures |
| 19f.13a | N | RFC 7616 §3.4/§3.6/§3.8: repeated nonce count or old authorization replay | Record the server policy rather than requiring universal replay rejection; if rejected, require an appropriate 4xx, commonly 401, and no state change. Section 3.6 permits accepting old authorization, so acceptance alone is not a failure; invalidly tampered requests remain covered by 19f.13 and must cause no state change |
| 19f.14 | P | RFC 7616 §3.4.4/§3.9.2/§4: UTF-8 charset, `username*`, and userhash vectors | NFC/UTF-8 credentials and hashed username forms match the RFC examples and authenticate when offered. With `userhash=true`, a supporting client MUST hash the username; the server MAY reject an unhashed username or missing userhash=true, so record that policy rather than requiring both forms to authenticate |
| 19f.14a | N | RFC 7616 §3.4: simultaneous `username` and `username*` | Sending both parameters in one Authorization header MUST be treated as an error; require an appropriate 4xx, record the actual status, return no protected data, and cause no write state change |
| 19f.15 | N | RFC 7616 §3.2/§3.7: malformed challenges, unsupported algorithm/charset, and wrong credentials | Controlled client fixtures fail gracefully without silently selecting a weaker scheme; a live server returns 401 with a valid `WWW-Authenticate` challenge and no protected data for wrong credentials |
| 19f.16 | P | RFC 6764 §3/§4/§6, RFC 6352 §11, and RFC 2782: SRV/TXT service discovery using controlled fixtures and live records when present | `_caldav(s)` and `_carddav(s)` select the correct TLS mode; SRV priority is evaluated first and weight selection within a priority follows RFC 2782 using injected random values, not “highest weight wins”; a TXT `path` key supplies the exact context path |
| 19f.17 | P | RFC 6764 §6: context-path and user-identifier bootstrapping | Without TXT path the appropriate well-known URI is used; mailto mailbox/local-part and HTTP userinfo identifiers follow the specified order; SRV-based TLS certificate verification succeeds |
| 19f.18 | N | RFC 6764 §6: malformed SRV/TXT data and a TXT path that returns HTTP errors | Invalid endpoints are never contacted; TLS is attempted first when no SRV record exists; a failing TXT path triggers well-known fallback **SHOULD** without leaking credentials |
| 19f.18a | P | RFC 6764 §6: root fallback and account-cache refresh in controlled bootstrap fixtures | A 404 on the initial context path MAY trigger a retry at `/` or a prompt for a suitable path; it is not a mandatory server fallback. Successful account details SHOULD be cached and reused, and persistent connection or authentication failure SHOULD refresh them through SRV lookup and account discovery without leaking credentials |

### 19g. Optional WebDAV and availability extensions

| # | Type | Test | Expected |
|---|------|------|----------|
| 19g.1 | P | RFC 4331 §2–§4/§7: quota property discovery, values, and accounting (tighten 12.1) | Both properties are REQUIRED on collections and OPTIONAL on other resources; `propname` lists supported properties except for infinite limits, `allprop` omits them **SHOULD**, and values are valid nonnegative octet counts with repeatable accounting. For unlimited storage the server MAY omit quota-available-bytes or return its 404 propstat, although returning an appropriate value is RECOMMENDED. Record actual deltas after PUT/DELETE without requiring equality with getcontentlength sums |
| 19g.2 | N | RFC 4331 §3/§4/§6 and RFC 4918 §9.2: protected quota properties and quota exhaustion (tighten 1.43/12.2) | PROPPATCH returns 207 with a failing propstat; 403 and `cannot-modify-protected-property` are RECOMMENDED/SHOULD. Exhaustion SHOULD use 507 with `quota-not-exceeded`, but the request MUST NOT cause the allocated quota to be exceeded. Verify rollback or partial success only as required by the governing method; do not invent a global no-partial-resource rule, and keep any permitted completed portion within quota |
| 19g.3 | P | RFC 5842 §2.7/§3.1/§4–§6/§8: capability, resource identity, REBIND, and UNBIND | Supporting resources advertise `bind`; aliases have identical `DAV:resource-id` and content, updates and REBIND preserve that URI, new resources receive fresh values, and a deleted value is not reassigned to a later fixture. REBIND moves only the named segment; UNBIND makes that alias 404 while other bindings and the underlying resource remain intact |
| 19g.3a | P | RFC 5842 §2.8/§3/§3.2: optional `parent-set` discovery | When the server maintains `parent-set`, it contains every binding to the resource that the client is authorized to see, with the correct collection href/segment pairs and only one entry per collection for a given binding despite multiple collection aliases. `allprop` SHOULD omit `resource-id` and `parent-set`; absence of optional `parent-set` is not itself a failure |
| 19g.4 | N | RFC 5842 §4–§8: complete BIND/UNBIND/REBIND precondition and loop matrix | Exercise malformed bodies, non-collection targets, missing sources/segments, binding disallowed, cross-server targets, invalid names, Overwrite not T, cycles, and every locked-update/overwrite/source/destination protection precondition. Return the applicable named precondition with the method-assigned status, recording the actual status where RFC 5842 assigns none; cross-server BIND has no mandated 502. BIND, UNBIND, and REBIND failures MUST restore the prior state. Infinity traversal terminates with 508, or 208 inside 207 only for bind-aware clients, and 208 **SHOULD NOT** be used without `DAV: bind` |
| 19g.5 | P | RFC 3648 §7/§8: every ORDERPATCH position and unspecified-member rule (tighten 12.6) | `first`, `last`, `before`, and `after` produce the exact requested member order in document order, and PROPFIND returns members in that order. When ORDERPATCH changes ordering semantics, unspecified members receive server-assigned positions after the last client-specified position; otherwise their positions remain unchanged. The order among server-assigned positions is not prescribed |
| 19g.5a | P | RFC 3648 §6: Position header on PUT/COPY/MKCOL/MOVE and default placement | `first`, `last`, `before segment`, and `after segment` place new or replacement members exactly; without Position, new members append and replacements preserve position; same-parent MOVE may preserve or remove/add as the RFC explicitly leaves implementation-defined, so record that choice |
| 19g.5b | P | RFC 3648 §4.1/§5/§7/§10: Ordering-Type, MKCOL, capability discovery, and repeated instructions | MKCOL without Ordering-Type is unordered; `DAV:unordered` and `DAV:custom` have their defined meanings, and another absolute URI is reflected exactly if that profile is tested without dereferencing it or assuming individual custom types are advertised. When OPTIONS advertises `ordered-collections`, limit it to a collection or null resource and keep Allow plus supported-method/live-property sets consistent; absence of that optional OPTIONS token is recorded under the group's feature gate, not treated as a standalone failure. Repeated order-member instructions for one member are processed in document order, and repositioning to the same place is a valid no-op, not an error |
| 19g.6 | N | RFC 3648 §4.1/§5/§6/§7: unknown members, invalid positions, unsupported namespace ordering, and protected ordering-type (tighten 12.7) | ORDERPATCH errors return 207 with response-specific errors for the request URI or affected member and the applicable `collection-must-be-ordered` or `segment-must-identify-member` precondition; MKCOL uses its method-assigned status and `ordered-collections-supported` where applicable, and PROPPATCH of protected `ordering-type` returns 207 with a failing propstat. ORDERPATCH is atomic, so the original ordering, ordering type, and membership are restored. Do not use duplicate member instructions as a negative case; 19g.5b requires their valid document-order processing |
| 19g.7 | P | RFC 4437 §5/§6/§8–§13: MKREDIRECTREF creation, redirect mapping, collections, and update (tighten 12.8) | MKREDIRECTREF returns 201 and its response MUST NOT be cached; temporary is the default and required lifetime, while permanent is optional and maps to 301 versus temporary 302 when supported. Every 3xx from a reference includes `Redirect-Ref` plus Location, not every non-3xx response. Relative targets and remaining path segments resolve correctly across depth, `Apply-To-Redirect-Ref: T` prevents 3xx, and UPDATEREDIRECTREF changes only supplied fields and is likewise non-cacheable. Leading-segment redirection is SHOULD; a 404 is permitted when checking every leading segment is prohibitive, so record that profile rather than failing it as a MUST violation |
| 19g.7a | N | RFC 4437 §5: direct GET or PUT on the reference with `Apply-To-Redirect-Ref: T` | Both methods fail 403 because redirect references have no body; neither reference properties nor target content changes |
| 19g.8 | N | RFC 4437 §6/§7: UPDATEREDIRECTREF on a non-reference, unsupported lifetime/target, or failed update | Use the applicable `must-be-redirectref`, `redirect-lifetime-supported`, `redirect-lifetime-update-supported`, or `legal-reftarget` failure with the actual status recorded. Permanent-lifetime support and lifetime updates are optional/profile-gated; target-only updates remain governed by the advertised UPDATEREDIRECTREF method. Failed MKREDIRECTREF and UPDATEREDIRECTREF requests MUST restore the prior state |
| 19g.9 | P | RFC 7953 §7/§7.2.1/§7.2.4/§8: availability discovery, property validation, and complexity limits | The `calendar-availability` token implies all RFC 7953 requirements; calendars allowing VAVAILABILITY advertise it in supported-calendar-component-set, free-busy-query aggregation is required, and iTIP aggregation is required when auto-schedule is available. On a scheduling Inbox when auto-schedule is supported, calendar-availability property support is REQUIRED, MAY be protected, and SHOULD NOT appear in allprop. Its value contains exactly one VAVAILABILITY plus optional VTIMEZONE components and no others; complexity MUST be limited |
| 19g.9a | P | RFC 7953 §4/§5: PRIORITY and BUSYTYPE combination | Combine overlapping VAVAILABILITY components in exact priority order 0, 9, 8, …, 1, with absent/zero PRIORITY lowest and higher-priority components overriding lower ones. At equal priority verify BUSY > BUSY-UNAVAILABLE > BUSY-TENTATIVE and the default BUSY-UNAVAILABLE, including complete-override elision |
| 19g.9b | P | RFC 7953 §3/§5/§7.2.2: VAVAILABILITY time-range and recurrence matrix | Table-drive every DTSTART/DTEND/DURATION presence row, including unbounded start/end, exact boundary intersections, UTC and TZID values with required VTIMEZONE coverage. Expand recurring AVAILABLE instances and overrides, clipping them to both the request range and enclosing VAVAILABILITY period |
| 19g.9c | P | RFC 7953 §5/§7.2.3/§7.2.5: event overlay and all free-busy entry points | After availability is calculated, overlay ordinary VEVENT and VFREEBUSY busy time with normal free-busy processing. Verify identical semantics for calendar free-busy-query REPORT and iTIP free-busy requests, including VAVAILABILITY stored on calendar collections and the Inbox calendar-availability property where applicable |
| 19g.10 | N | RFC 7953 §3/§7.2.4/§8/§9 and RFC 4918 §9.2: invalid availability components, ranges, complexity, and unauthorized changes | Invalid property updates return 207 with failing propstat(s) and the applicable error, while unauthorized high-level changes follow normal ACL failure; excessive complexity is rejected or bounded, prior availability remains effective, and no private data appears in free-busy results |
| 19g.10a | N | RFC 7953 §9: nonessential-property removal and generated free-busy privacy | A system allowing VAVAILABILITY to be sent or shared MUST provide a way to remove nonessential properties such as SUMMARY, LOCATION, and DESCRIPTION. Generated VFREEBUSY data MUST contain only busy/free periods and MUST NOT copy those or other user-specified values; verify both shared/stored output and every free-busy response for leaks |

### 19h. Apple sharing and notification drafts

| # | Type | Test | Expected |
|---|------|------|----------|
| 19h.1 | P | Apple sharing §4/§5.1 and notifications §4: feature and notification-collection discovery (tighten 18.1) | `calendarserver-sharing` is advertised on supporting resources; notification-URL identifies the collection for enabled principals, whose resourcetype includes DAV:collection and the notification collection marker. Sharing-2012 says `CS:notification` while notifications-2012 says `CS:notifications`; record that singular/plural specification conflict and the implemented profile rather than requiring both or silently treating them as equivalent |
| 19h.2 | P | Apple sharing §4/§4.2.1/§6.15 and notifications §4.2.1: notification document and `notificationtype` agreement | Every generated notification has a CS:notification root, CS:dtstamp, exactly one type child, and a protected empty `notificationtype` child matching that type and its attributes; invite-notification status is noresponse, deleted, accepted, or declined—`invite-invalid` is not in that notification DTD, although the separate invite property defines it |
| 19h.3 | N | Apple notifications §4/§4.2.1 and RFC 4918 §9.2: client-created notifications and property modification | PUT/MKCOL in the notification collection is forbidden and creates nothing; PROPPATCH of `notificationtype` returns 207 with a failing propstat, normally 403; allprop omits it **SHOULD** |
| 19h.4 | P | Apple sharing §5.2/§5.3: share invitation state and resourcetypes (tighten 18.2/18.3) | CS:invite contains the sharee identity, access, status, and optional names/summary, subject to the server's documented sharee-privacy policy; the server MAY normalize addresses/common names, so verify resolved identity rather than exact href text. Owner/sharee resourcetypes contain `shared-owner`/`shared`, the mount's protected `shared-url` identifies the owner's calendar, shared calendars expose DAV:owner for the owner, and sharee `organizer` discovery is **SHOULD** |
| 19h.4a | N | Apple sharing §4.1.1/§4.2.1/§5.2.2–§5.2.4 and RFC 4918 §9.2: protected sharing and notification properties | PROPPATCH of invite, allowed-sharing-modes, shared-url, and notificationtype returns 207 with failing propstat(s), normally 403; notification-URL protection is **SHOULD** and is reported separately. allprop omission is **SHOULD** for these properties and every value remains unchanged |
| 19h.4b | P | Apple sharing §4.1.1/§4.2.1/§5.2.2–§5.2.4: COPY/MOVE property behavior | invite, allowed-sharing-modes, shared-url, and notificationtype MUST be preserved by COPY and MOVE; notification-URL preservation is **SHOULD**. Verify the destination property and that the operation did not turn a protected live property into an ordinary dead copy |
| 19h.5 | P | Apple sharing §5.4.1/§5.5.5: accept/decline reply response and owner state (tighten 18.6/18.7) | Accept returns XML with CS:shared-as root and one href exactly equal to the mount later found in the sharee home; decline creates no mount and updates owner invite state; the owner invite-reply notification is **SHOULD**. On first acceptance the server SHOULD set schedule-calendar-transp to transparent so the new share does not contribute to free-busy until requested |
| 19h.5a | P | Apple sharing §5.3.2: notifications for changed and unchanged sharees | Every added, modified, or removed sharee whose status changes receives the corresponding invite-notification, including every affected sharee in a multi-instruction request. Notifications to sharees whose status is unchanged are **SHOULD NOT**, so report duplicates or unchanged-state notices separately from MUST-level missing notifications |
| 19h.6 | N | Apple sharing §5.3.2/§5.4.1: malformed share/remove/reply requests and unknown invite identifiers | Record the actual status because the draft assigns no universal 400/403; invalid requests create no unauthorized invite, mount, access, or notification, but multi-sharee atomicity is unspecified, so do not assert rollback of unrelated valid instructions; record the prose/DTD contradiction over an empty set/remove list |
| 19h.7 | P | Apple sharing §5.3.1/§5.3.2/§5.4.2: owner unsharing versus sharee mount deletion (tighten 18.11) | Removing every sharee with CS:remove sends invite-deleted, revokes access, and removes `shared-owner`; mount DELETE removes only the mount and updates the owner's invite status (record the literal status because the draft does not assign one); owner data survives |
| 19h.8 | P | Apple sharing §5.5.3/§7: per-user WebDAV properties on read-only and read-write shares | The draft explicitly MUST treat displayname, calendar-description, schedule-calendar-transp, and calendar-color as per-user and writable even by a read-only sharee, with each value accessible only to its creator. The same section also MUST NOT treat live properties as per-user, conflicting with those named live properties; record that specification blocker and implemented profile rather than claiming both rules can be enforced simultaneously. Other live properties MUST NOT be made per-user |
| 19h.8a | N | Apple sharing §5.5.3–§5.5.4/§7: cross-user per-user data isolation | Another user cannot read or overwrite the creator's per-user WebDAV properties, TRANSP, VALARM, or recurrence overrides through GET, PROPFIND, REPORT, PUT, or PROPPATCH; shared non-per-user data remains governed by the share access level |
| 19h.9 | P | Apple sharing §5.5.4/§7: per-user TRANSP and VALARM data | Each user's transparency and alarms round-trip independently while shared event identity remains intact and other users cannot read them; redundant recurrence-override elimination and not propagating owner alarms by default are **SHOULD**, not mandatory byte-level output rules |
| 19h.9a | N | Apple sharing §5.5.5: wrong ORGANIZER, sharee MOVE, and shared default calendar | A sharee component with an ORGANIZER other than the owner, a sharee MOVE to another collection, and use of a shared calendar as the corresponding user's scheduling default are rejected with the actual draft-unassigned status recorded and no object, namespace, or default-calendar change |
| 19h.9b | P | Apple sharing §5.5.5: allowed sharee attendee changes | With write access, a listed sharee can change their own ATTENDEE participation status and an unlisted sharee can add themselves, without changing the owner ORGANIZER or leaking another user's per-user data |
| 19h.9c | P | Apple sharing §5.5.1/§5.5.5/§6.13: read-write shared-data changes | On a non-scheduling fixture, a read-write sharee can change permitted shared calendar data and the owner's instance reflects the same semantic change; scheduling-specific restrictions and per-user data remain separate |
| 19h.9d | N | Apple sharing §5.5.1/§5.5.3–§5.5.4/§6.12: read-only shared-data writes | A read-only sharee cannot PUT, DELETE, MOVE, or otherwise change ordinary shared calendar data; require an appropriate non-2xx with actual status recorded and no shared-state change. The explicit exceptions are per-user WebDAV properties, TRANSP, and VALARM under 19h.8/19h.9 |
| 19h.10 | N | Apple sharing §5.5.2: sharing attempted when `can-be-shared` is absent | Sharing MUST NOT become enabled and creates no invite, mount, access, or notification; record the actual status because the draft assigns none; `can-be-shared` and `can-be-published` accurately advertise allowed modes, but this frozen draft defines no publication request flow, so do not invent a publishing test or 403 |
| 19h.11 | P | Apple notifications §5.3/§5.3.4: per-user `notify-changes` | Each accessible user can set the unprotected property independently, including on read-only accessible calendars; absent means enabled. Another user's create/update/delete generates the enabled notification, and disabling it suppresses that user's resource-change notifications |
| 19h.11a | N | Apple notifications §5.3/§5.3.4: self-change and disabled-notification suppression | The acting user's own change MUST NOT generate a resource-change notification to that same user, and a user who disabled notify-changes receives none for that collection or its children; other users' enabled notifications and the underlying shared change remain unaffected |
| 19h.12 | P | Apple notifications §5.3/§5.3.1–§5.3.3: resource-change document semantics | Validate created/updated/deleted hrefs and any emitted changed-by, timestamps, positive nonzero collection counts, recurrence changes, and deleted-details against the actual fixture; those details are not universally required, coalescing is **SHOULD**, and DTD/prose/example contradictions such as deleted-details must be recorded rather than enforced blindly |
| 19h.12a | P | Apple notifications §5.1/§5.2/§4: systemstatus, quotastatus, and unknown-type handling | When emitted or supplied through controlled fixtures, validate systemstatus type and required href/description choice, quota warning/exceeded values and nonnegative integers, and record the quotastatus/quota-status naming contradiction; clients ignore unknown notification types without failing or discarding unrelated valid notifications |
| 19h.12b | P | Apple notifications §5.3.2/§5.3.2.1: recurrence-change notification matrix | When calendar-changes details are emitted, table-drive unchanged/changed override addition, override change/removal/cancellation, and override operations without a master. Verify the recurrence identifier in UTC for non-floating values and the added/removed/changes/master semantics, including changes only when a removed override differs from its derived master. Record the prose `recurrence-id` versus DTD `recurrenceid` naming and the cancellation master/recurrence-choice tension instead of forcing incompatible XML into one element; omitted optional details remain allowed by §5.3.1 |

### 19i. Apple proxy and principal property search

| # | Type | Test | Expected |
|---|------|------|----------|
| 19i.1 | P | Apple proxy §5.3: direct and indirect group membership | `calendar-proxy-read-for` and `calendar-proxy-write-for` include owners reached through direct and indirect nested groups. Exercise cyclic group data for termination, but record duplicate and cycle-handling policy separately as robustness because the draft does not assign those behaviors a conformance requirement |
| 19i.2 | N | Apple proxy §5.2/§5.3 and RFC 4918 §9.2: protected proxy properties and group-member updates (tighten 7.13/7.14/7.16) | Both proxy-for properties return 207 with a failing propstat, normally 403, and are omitted from allprop **SHOULD**; invalid/non-principal or unauthorized membership changes leave the complete old member set intact |
| 19i.2a | P | Apple proxy §5.1/§5.2: token, regular/principal collection and proxy-child discovery and membership writes (tighten 7.1–7.5) | Supporting resources advertise `calendar-proxy`; regular principals supporting proxy use have DAV:principal plus DAV:collection; Depth 1 finds child principals with the exact CS:calendar-proxy-read/write resourcetypes; the parent principal can write each child's DAV:group-member-set, and the member's reverse DAV:group-membership and proxy-for hrefs agree |
| 19i.3 | P | Apple proxy §5.4: exact read, write, and scheduling privilege matrix (tighten 7.6–7.10) | Read and read-write proxies receive DAV:read; only read-write receives DAV:write and CALDAV:schedule on inbox/outbox; read-only and non-proxies receive no additional privilege |
| 19i.3a | N | Apple proxy §5.4 and RFC 3744 §7.1.1: read-only and non-proxy privilege denial | Read-only proxies cannot write calendar data or send scheduling messages, and non-proxies receive no granted access; denied operations return the applicable `need-privileges` response, normally 403 unless existence is hidden, and cause no content, property, namespace, or scheduling change |
| 19i.4 | P | Apple proxy §5.2/§5.3: membership removal | Removing a direct or indirect member revokes that member's proxy-for entries and access immediately, without changing unrelated members |
| 19i.4a | N | Apple proxy §5.2/§5.3 and RFC 4918 §9.2: invalid group hrefs | Invalid non-principal or unauthorized membership updates return 207 with a failing propstat and the applicable error; record the actual status and cause no partial membership or proxy-for change |
| 19i.5 | P | RFC 3744 §9.4 as used by Apple PPS: AND criteria, apply-to collection set, mixed content, and return props | Use discovered searchable properties and unique full-value fixtures because matching method and case sensitivity are server-defined; criteria are ANDed, unsupported properties do not match, and requested properties are returned across selected collections with any inaccessible property reported by propstat |
| 19i.6 | N | RFC 3744 §9.4 as used by Apple PPS (tighten 13a.4/13a.5) | Depth other than 0 returns 400; no match and unsupported search properties produce no principal response rather than an invented error |
| 19i.6a | P | RFC 3744 §9.5 as used by Apple PPS (tighten 13a.6) | Property-set discovery returns the XML shape from 19c.4 with the actual successful status recorded, including xml:lang descriptions and any server-selected subset of searchable properties; do not turn the example's 200 into a universal requirement |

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

Scheduling profile note: this 2010 draft normatively references
`draft-desruisseaux-caldav-sched-08`, not RFC 6638. Record the implemented
profile and resolve any conflict in favor of the frozen draft rather than
assuming the later RFC where their requirements differ.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19j.1 | P | Private events §4.2.1/§4.2.2: token discovery and owner access for every access value | Every supporting calendar resource advertises the token; the owner can store and retrieve full data for PUBLIC, PRIVATE, CONFIDENTIAL, and RESTRICTED fixtures |
| 19j.1a | P | Private events §4.2.2.2/§4.2.3/§4.2.4: PUBLIC uses normal ACLs without data filtering | A non-owner whom normal ACLs permit to read a PUBLIC object receives the complete unfiltered component data, including VALARM and properties that CONFIDENTIAL/RESTRICTED would hide; normal write and delete privileges still apply unchanged |
| 19j.2 | N | Private events §4.1/§4.2.6/§5: duplicate or misplaced access property and unrecognized value | Unrecognized values fail with a DAV error containing `CS:valid-access-restriction`; duplicate or misplaced properties fail the applicable iCalendar/CalDAV validation precondition; record the actual non-2xx status and preserve the prior object and access state |
| 19j.3 | N | Private events §4.2.2.1/§4.2.6: non-owner stores a non-PUBLIC value | Require a DAV error with `CS:valid-access-restriction-change` and record the actual non-2xx status; the draft does not mandate 403; PUBLIC remains subject only to normal ACLs and no restriction is applied |
| 19j.4 | N | Private events §4.2.2.3/§4.2.3/§4.2.4: PRIVATE access by a non-owner | GET, PROPFIND, REPORT, PUT, and other operations are denied by ACL and leak no calendar data; the owner retains full access |
| 19j.5 | P | Private events §4.2.2.4/§4.2.4: CONFIDENTIAL filtering across every data-returning method | Non-owner GET, calendar-query, multiget, and every other method returning calendar data return only the exact component-specific allowlist, never VALARM or non-allowlisted properties; query matching uses only allowlisted components, properties, and parameters |
| 19j.5a | N | Private events §4.2.3/§4.2.4: CONFIDENTIAL and RESTRICTED non-owner method matrix | PUT and PROPPATCH are forbidden by the applied DAV:write denial; PROPFIND, DELETE, and free-busy-query follow normal ACLs rather than a blanket write ban, and no filtered data leaks through any method |
| 19j.6 | P | Private events §4.2.2.5/§4.2.4: RESTRICTED filtering and query matching | Start from the CONFIDENTIAL allowlist: VEVENT and VTODO additionally return SUMMARY and LOCATION, VJOURNAL adds SUMMARY only, and VFREEBUSY adds neither; VALARM remains forbidden and forbidden fields cannot influence matching or leak through errors |
| 19j.7 | N | Private events §4.2.3/§4.2.5/§4.2.7/§5: access changes, COPY/MOVE, owner property, and scheduling POST | Every store, including COPY/MOVE destination storage, re-applies the new ACL; unauthorized users cannot modify DAV:owner; profile-appropriate OUTBOX POST containing X-CALENDARSERVER-ACCESS fails with a DAV error containing `CS:no-access-restrictions`, records the unassigned status, and sends no scheduling message |

### 19k. Apple private comments draft (`calendarserver-private-comments`)

This 2008 draft references `draft-desruisseaux-caldav-sched-04`, RFC 2445,
and RFC 2446. Implementations must record the profile they test and must not
assume RFC 6638/5545/5546 where those later specifications conflict. In
particular, VJOURNAL reply behavior must be checked against the method tables
in the selected iTIP revision; any conflict is a specification blocker, not
permission to accept both behaviors as compliant.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19k.1 | P | Private comments §3.1/§4.2.1: discovery and attendee-originated comment | Supporting calendars advertise the token; adding or changing X-CALENDARSERVER-PRIVATE-COMMENT sends an iTIP REPLY containing that property to the organizer for each component/method combination allowed by the recorded draft/iTIP profile |
| 19k.2 | P | Private comments §3.2/§4.1.5–§4.1.7: new and updated organizer-side comments | Exactly one ATTENDEE-COMMENT per attendee reference is created/updated with the comment value, current UTC DTSTAMP, and matching ATTENDEE-REF; retain those required parameters plus only optional parameters the server supports copying, with no duplicates |
| 19k.3 | P | Private comments §3.2 Notes 1–3: comment clearing and attendee removal | A reply without the private comment empties the stored comment, updates its exact processing-time UTC timestamp, and removes parameters other than DTSTAMP/ATTENDEE-REF; removing the attendee removes the comment; attendee comments are never included in messages sent to attendees |
| 19k.3a | P | Private comments §3.2 State No/No: no private comment in message or stored object | No ATTENDEE-COMMENT is created and no comment-driven extra reply occurs; a normal scheduling reply required by the selected profile may still occur |
| 19k.4 | N | Private comments §4.1.1–§4.1.5/§4.2.3: client-forged or duplicate comment data | Changing ATTENDEE-COMMENT returns a DAV error with `CS:valid-attendee-comment-change` and the actual unassigned status recorded; duplicate PRIVATE-COMMENT or duplicate ATTENDEE-COMMENT for one ref is rejected without state change or comment-driven reply |
| 19k.5 | P | Private comments §3.2/§4.1.5–§4.1.7: validate server-emitted timestamp and attendee references | Retrieved organizer data and generated messages never contain non-UTC DTSTAMP, missing ATTENDEE-REF, a reference not matching the component's ATTENDEE, or duplicate comments for one ref; do not turn this server-output validation into an invented client-input status requirement |
| 19k.6 | P | Private comments §3.2: recurring and multi-component mapping | Each message component updates only its corresponding stored component, creating an override when required, without crossing comments between master, overrides, attendees, or component types |

### 19l. WebDAV resource sharing draft (draft-pot-webdav-resource-sharing-04)

The draft explicitly marks its DTDs non-normative and contains contradictory
definitions and examples. Follow the normative prose, record each contradiction,
and do not enforce a DTD blindly; in particular, §4.3's prose requiring 204
overrides its contradictory 200 example.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19l.1 | P | Resource sharing §4.1/§4.2/§4.4.1: token, share-privilege, and initial sharing-state discovery | Supporting resources advertise `resource-sharing`; DAV:share appears in supported-privilege-set and in current-user-privilege-set exactly when the user may share, and MAY be abstract or protected. An unshared resource may omit share-access, which implies `not-shared`; when present it describes the accessed instance rather than the logged-in principal |
| 19l.2 | N | Resource sharing §4.2/§4.3 and RFC 3744 §7.1.1: sharing without DAV:share privilege | The server enforces DAV:share and creates no invite, mount, notification, or ACL change. Use the applicable `need-privileges` response, normally 403 unless the server hides existence with 404; the draft itself does not assign a universal status |
| 19l.3 | P | Resource sharing §4.3/§4.5: single and multiple sharee changes with the required media type (tighten 18.12–18.14) | `Content-Type: application/davsharing+xml` returns the normative 204 with empty body (the contradictory 200 example is not followed); DAV:invite then verifies each sharee identity, status, and access, while returned sharee props remain server/privacy-policy discretion |
| 19l.3a | P | Resource sharing §4.5.2: feature-gated instant sharing | When instant sharing is selected, access is immediate and sharees behave as immediately accepted (and may show accepted status); no invitation notifications are required |
| 19l.4 | N | Resource sharing §4.3/§5.1: missing/wrong media type and malformed sharee entries | Wrong media type is rejected **SHOULD**; malformed sharee status is unassigned, so record it; invalid sharees receive no access, and multi-sharee atomicity is unspecified, so verify only specification-defined effects rather than unrelated rollback |
| 19l.5 | P | Resource sharing §4.5.1/§4.6.1: invitation and update notifications | In invitation mode, each mutation generates the specified invite notification; validate emitted documents against the prose: updates retain current status, revocation removes the sharee from DAV:invite, and reply-url is absent for no-access/non-noresponse states; `application/davnotification+xml` appears in examples but is not clearly registered/required, so record the actual media type; record the `share-resource-uri` versus stale `sharer-resource-uri` contradiction without requiring both, and treat coalescing as **SHOULD** |
| 19l.6 | P | Resource sharing §4.6.2/§4.7.1: accept reply and owner state | Accept with create-in returns 201 **SHOULD** and a mandatory full Location URL identifying the mount; owner invite status changes to accepted. share-resource-uri presence is **SHOULD**; when emitted, its value MUST stably identify the original resource; share-reply notification and initial-invite removal are **SHOULD**, while slug and comment are optional |
| 19l.6a | N | Resource sharing §4.7.1: missing/invalid create-in and wrong reply media type | Accept requires create-in and usual resource-creation preconditions at that collection; wrong media type is rejected **SHOULD**; record the actual status and create no mount or owner-status change for the invalid reply |
| 19l.7 | P | Resource sharing §4.7.1/§4.7.2: decline and silent invitation deletion | Decline returns 200/204 **SHOULD**, creates no mount, and changes owner status to declined; DELETE of an invite notification MUST remove it and MUST NOT notify the owner or change its noresponse status—the draft’s “noreply” wording is a typo to record, not a new status |
| 19l.8 | P | Resource sharing §4.7.3/§4.8: access enforcement and per-instance properties | Ordinary read-only shared-content writes fail while read-write child changes appear in the owner's instance. Arbitrary dead properties are only MAY per-instance and live properties MUST NOT be per-instance, so record the implementation profile and test only designated per-instance properties rather than requiring arbitrary dead/displayname writes despite the conflicting example; keep the per-instance exception separate from the ordinary read-only denial |
| 19l.8a | P | Resource sharing §4.8.2: sharing role depends on the instance, not the logged-in principal | An owner accessing a sharee instance sees read or read-write, never shared-owner; a sharee accessing the owner instance sees shared-owner, with enforcement following that instance role |
| 19l.9 | P | Resource sharing §4.4: COPY/MOVE behavior for sharing properties | MOVE preserves share-access and invite, COPY does not, and share-resource-uri is preserved by both; its presence is **SHOULD**, but when present its value MUST uniquely identify the original shared resource and remain stable during the share lifetime |
| 19l.9a | N | Resource sharing §4.4 and RFC 4918 §9.2: protected sharing-property PROPPATCH | share-access, invite, and share-resource-uri return 207 with failing propstat(s), normally 403 with `cannot-modify-protected-property` at the RFC 4918 SHOULD level; allprop omission is **SHOULD** and all values remain unchanged |
| 19l.10 | P | Resource sharing §4.5.1/§4.6.1/§4.7.4: revocation and sharee mount deletion (tighten 18.14) | no-access removes the sharee from DAV:invite, with no reply-url in the revocation notification; sharee DELETE removes only the mount, preserves owner data, and updates owner invite state. Record the actual status because the draft does not assign a literal declined status for this DELETE or a universal HTTP error |
| 19l.10a | N | Resource sharing §4.3/§4.5.1/§4.7.4: access after revocation or mount removal | Without a separate direct ACL grant, a revoked or removed sharee cannot read or write the owner's resource through the former mount or another share-created alias, and no owner data or sharing state is changed by those denied requests; use the applicable ACL response and record the actual status |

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
