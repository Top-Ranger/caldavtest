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
`CS:email-address-set` property are Apple's extension. RFC 3744 base behavior
is implemented in 19i.5. Apple-token discovery and semantics remain unasserted
until a normative document and revision are pinned; the registered section 13a
cases report `SKIP (specification not pinned)` without executing their old
Apple-specific assertions.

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
(`-user2`/`-pass2`); without one they report `SKIP`. Cases requiring multiple
sharees also need a distinct third account (`-user3`/`-pass3`).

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
`docs/FEATURES.md`. The original 410 cases and newly implemented strict cases are
documented in `docs/FEATURES.md`; this section contains the remaining backlog. Thirty-one
`(tighten …)` rows and two reclassification/replacement rows were implemented
in those existing cases and removed here. The other 29 direct-audit rows were
broader than their existing fixtures, so only their remaining matrices stay
below alongside the newly identified gaps.

Every row describes remaining coverage, not an unimplemented claim about the
whole named RFC. Requirement levels are explicit: MUST/REQUIRED behavior is a
conformance failure, SHOULD-level checks are reported separately, and
MAY/optional behavior is tested only when the server advertises or chooses
that feature. Optional features report `SKIP` when not advertised. Positive
and negative assertions are split into separate rows.

Negative cases assert the specified status or status set and the
DAV/CS/CALDAV/CARDDAV precondition where the specification defines them. In
particular, RFC 4791 §1.3 requires 403 or 409 for a failed CalDAV
precondition/postcondition unless a method-specific rule assigns another
status or response shape. Where rejection is required but the specification
assigns no status or status set, require a non-2xx response with the named XML
error when one is specified and record the actual status rather than inventing
400, 403, or an error element. Verify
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
| Apple sharing and notifications | Section 18a | Partial; sharing, notification, malformed-request, and owner-unsharing matrices are implemented, while remaining per-user state and shared-data rules stay in 19h |
| Apple proxy and principal property search | Sections 7, 13a | Partial; indirect groups and base RFC 3744 REPORT behavior are missing; the Apple-specific PPS document is not pinned — 19i |
| Apple private events and private comments | Sections 19j and 19k.1–19k.6 | Private events and the complete private-comments roadmap are implemented, including discovery, attendee REPLYs, organizer comment creation/update, clearing, attendee removal, CANCEL sanitization, No/No processing, client-forgery/duplicate rejection, server-output validation, and recurring/multi-component/two-attendee mapping |
| WebDAV resource sharing (draft-pot-webdav-resource-sharing-04) | Sections 18b and 19l.1–19l.10a | Resource-sharing roadmap complete; single-sharee media type/204 behavior, token/share-privilege/initial-state discovery, DAV:share enforcement, multiple-sharee mutations, feature-gated instant access, missing/wrong-media plus malformed-sharee handling, invitation/addition/update/revocation notification documents, accept/reply mount and owner-state behavior, invalid create-in/target/media replies, decline replies, silent invitation deletion, read-only/read-write content enforcement, owner reflection, designated per-instance versus live-property profiles, instance-dependent sharing roles with explicit cross-ACL enforcement, COPY/MOVE sharing-property transfers with original-resource URI stability and protected sharing-property PROPPATCH/allprop behavior, sharee mount deletion, and post-revocation/former-alias read/write denial with owner-state preservation are implemented |
| WebDAV-Push (`draft-bitfire-webdav-push`) | None | Remains excluded: it is an active, non-Apple draft and no exact revision is pinned. Pin a revision before adding tests; do not treat the unversioned README link as a stable compliance target |

### 19b. HTTP and core WebDAV compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19b.3 | P | RFC 4918 §9.8/§9.9 and property-specific rules: remaining live-property COPY/MOVE matrix | Basic content, dead-property, and default-depth checks are implemented in 1.17–1.21/1.24/1.49. Still verify every live property's specific COPY/MOVE rule on resources and collections; COPY of dead properties is SHOULD and MOVE preservation is MUST |
| 19b.4 | N | RFC 4918 §10.2/§10.6/§9.8/§9.9: invalid `Overwrite` and `Depth` values | Missing, malformed, and duplicate Destination probes are implemented in 1.51/1.52/1.58 with actual statuses and SHOULD-level 400 notes. Valid absolute-path Destination references are covered in 1.59/1.60, including the query profile. For invalid Overwrite and Depth, record the actual status rather than asserting a universal 400; verify source/destination byte, property, and namespace consistency after rejection. COPY collections support Depth 0/infinity, MOVE collections require infinity, and Depth is ignored for resources without internal members |
| 19b.7 | N | RFC 7232 §2.3.2/§3.1/§3.4: verified already-succeeded exception and validator emission | Basic strong/weak comparison and rollback are implemented in 1.32/1.33. A 2xx is valid only when the server verifies that the requested final state already exists, and it MUST NOT send a validator unless the request is verified as a duplicate of an immediately prior change by the same user agent |
| 19b.9 | N | RFC 7232 §3.3/§3.4/§5/§6: complete conditional-header precedence and date matrix | Evaluate If-Match, If-Unmodified-Since, If-None-Match, If-Modified-Since, and If-Range in §6 order across methods. Cover false date conditions, ignored invalid dates, ignored If-Modified-Since on non-GET/HEAD, precedence when multiple headers are present, and the already-succeeded exception without accepting a generic 2xx |
| 19b.10 | P | RFC 7240 §2/§3/§4: unknown and duplicate preferences, `Preference-Applied`, and cache variation | Servers MAY ignore preference tokens; unknown tokens MUST be ignored, the first duplicate is considered and later duplicates **SHOULD** be ignored; `Preference-Applied` is optional but MUST be truthful when emitted; a cache-varying response for a supported preference carries `Vary: Prefer` or `Vary: *` |
| 19b.11 | P | RFC 7240 §4.2: `return=minimal` and `return=representation` on every supported write method | PUT behavior is implemented in 1.34. Extend honored-preference verification to every other supported write method: minimal success has no representation, representation success contains the current representation and correct metadata, and conflicting or unsupported directives are never reported as applied |
| 19b.12 | P | RFC 5789 §3/§3.1: every advertised PATCH format on each PATCH-capable resource | Discovery and use of the actual advertised media type are implemented in 1.46/1.48/1.50. RFC 5789 does not define a generic `DAV:patch` XML format, so the existing `DAV:patch` probe is implementation-specific and is not conformance evidence. For every advertised format with a pinned specification, verify that it works on that resource. `Allow` MAY advertise PATCH without `Accept-Patch`; `Accept-Patch` SHOULD appear |
| 19b.13 | N | RFC 5789 §2/§2.2: atomic multi-change and multi-resource PATCH matrix | Media-type, malformed-document, and conditional probes are implemented in 1.47–1.50. The unsupported-media probe selects a type absent from `Accept-Patch` and skips when no format is advertised or the server accepts the probe, rather than guessing that a common type is unsupported. Still prove atomicity for each pinned patch format's multi-change and multi-resource operations, with no partial representation visible and every failure leaving all directly affected resources unchanged. Do not infer atomic propstat shapes for the unspecified `DAV:patch` XML profile |
| 19b.14 | P | RFC 5689 §3/§5: discover `extended-mkcol` and create a collection with dead and explicitly settable live properties in document order | OPTIONS advertises the token on supporting URIs; 201 and subsequent PROPFIND verify every successfully set property, while protected-property failures follow 19b.15a |
| 19b.15 | N | RFC 5689 §3/§4: extended MKCOL with malformed XML or the wrong document root | Require an appropriate non-2xx and record the actual status; RFC 5689 reserves XML bodies without a `DAV:mkcol` root for future usage and assigns no universal 400 to either fixture. No collection or partial properties remain |
| 19b.15a | N | RFC 5689 §3/§3.3/§3.5: extended MKCOL with unsupported resourcetype or another failing property | The overall request fails and no collection or partial properties remain. A property failure response MUST be `DAV:mkcol-response` with propstats for the properties; identify the failing property and applicable precondition such as `valid-resourcetype`, with dependent properties marked as failed. The §3.5 example uses top-level 403 with 403/424 propstats, but RFC 5689 does not make 207 or that top-level status universal, so record the actual top-level and propstat statuses |
| 19b.17 | P | RFC 4918 §6/§7/§9.10/§18.2: complete Class 2 lock capability matrix | Creation, refresh, activelock, and parsed server-selected timeout checks are implemented in section 2. Across supporting resource profiles, verify `lockdiscovery` and `supportedlock`, globally unique lock-token URIs, exclusive/shared scope, owner and timeout behavior, and Lock-Token on creation but not refresh; owner and Timeout request handling follows their optional/server-choice rules rather than a universal requested-value requirement |
| 19b.18 | P | RFC 4918 §7.3 and Appendix D: LOCK on an unmapped URL and locked-empty-resource compatibility | The recommended model returns 201 with `lockdiscovery`, creates an empty non-collection member that accepts token-submitted PUT and is not converted by MKCOL; a server MAY use legacy lock-null resources instead, so record that profile and test only the documented interoperable subset; persistence after unlock is **SHOULD** |
| 19b.19 | P | RFC 4918 §7.4: complete collection lock depth and hierarchy-change matrix | Default depth, activelock depth, and new-member checks are implemented in 2.13/2.14. Still cover depth 0 versus infinity for member content and every MOVE into or out of locked collections, including the exact required token scope |
| 19b.20 | P | RFC 4918 §10.4: tagged and untagged WebDAV `If` lists with entity-tags, lock tokens, `Not`, and multiple lists | Each list applies to the correct resource, every condition in a list is ANDed, lists are ORed, tagged and untagged forms are not mixed, true lists permit the method, and submitted lock tokens authorize the appropriate locked source and destination |
| 19b.21 | P | RFC 4918 §17 and Appendix A: XML extension processing and DTD handling | Unexpected elements, attributes, and their children are ignored for command processing; unexpected property-value elements are ignored **SHOULD** unless the schema says otherwise; dead properties preserve all XML; recipients MUST NOT validate against a hard-coded or dynamically declared DTD |
| 19b.22 | N | RFC 4918 §9.8.4/§9.9.2: COPY/MOVE failure on a locked descendant collection | A 207 reports the failure using error minimization; no member of the failed subtree is copied or moved and namespace consistency is preserved. Other independent subtrees MAY complete as the specification permits, so global rollback is not required |

### 19c. ACL and DeltaV compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19c.1 | P | RFC 3744 §9.3: `principal-match` with `self`, including requested return properties | `principal-property` with `DAV:owner` and with a custom href property, including a verified nonmatching member, is implemented in 3.23/3.25. Still verify principals and groups matching the current user across the target collection's members at any depth; 207 must contain every match with requested props and no non-matches. Depth 0 does not limit the member search to the target resource |
| 19c.3 | P | RFC 3744 §9.4/§9.4.1: multiple `property-search` elements, `apply-to-principal-collection-set`, mixed-content matching, and requested properties | Criteria are ANDed and each contiguous character sequence is matched independently; exact matching, substring/prefix matching, and case sensitivity are server-defined, so fixtures use discovered searchable properties and unique full values; unsupported search properties simply do not match; inaccessible requested properties may have a 403 propstat |
| 19c.5 | P | RFC 3744 §6: aggregated and inherited ACE evaluation matrix | Direct grant/deny ordering is implemented in 3.14. Still cover aggregated and inherited privileges in both orders: a grant completed before a later deny succeeds; a matching deny encountered before all required privileges are granted denies; results match the ordered effective ACL exactly |
| 19c.6 | N | RFC 3744 §5.6/§8.1/§8.1.1: `acl-restrictions` and every ACL precondition | Violations return 403 or 409 with the applicable `no-ace-conflict`, `no-protected-ace-conflict`, `no-inherited-ace-conflict`, `limited-number-of-aces`, `deny-before-grant`, `grant-only`, `no-invert`, `no-abstract`, `not-supported-privilege`, `missing-required-principal`, `recognized-principal`, or `allowed-principal`; failed ACL changes are atomic. An inherited-ACE conflict MAY instead be accepted and resolved through normal ACE evaluation, so unconditional rejection or rollback is not asserted for that case |
| 19c.7 | P | RFC 3253 §3.2–§3.4/§4.2/§5.1–§5.3: VERSION-CONTROL/CHECKOUT/CHECKIN properties by resource type | Version-controlled resources expose `checked-in` or `checked-out` and `version-history`; checked-out resources expose `predecessor-set`; versions expose `predecessor-set`, `successor-set`, `checkout-set`, and `version-name`; histories expose `version-set` and `root-version`, all linking the exact old and new versions |
| 19c.9 | N | RFC 3253 §3.10–§3.16/§4.3–§4.5/§14: complete wrong-state lifecycle matrix | Existing PUT/CHECKIN/CHECKOUT cases now assert their applicable preconditions. Cover every write and lifecycle method in each wrong state with the method-assigned status and exact precondition, and verify content and history remain unchanged; collection CHECKOUT is required only when version-controlled collections are advertised |
| 19c.10 | N | RFC 3744 §7.1.1 and Appendix B: every-method privilege-denial matrix | Selected ACL cases now assert `need-privileges`. For every method and required privilege, verify 403 with a resource href and lacking privilege, or existence-hiding 404, with no protected data or state change; not every simultaneous violation must be reported |
| 19c.11 | P | RFC 3744 §7.3–§7.5: ACL behavior across MOVE, COPY, and LOCK | MOVE preserves every non-inherited, non-protected ACE or fails; COPY initializes the destination ACL as for an individual resource creation rather than copying the source ACL; a lock permits only its owner to modify non-inherited, non-protected ACEs |
| 19c.12 | P | RFC 3253 §3.7/§3.8: exact version-tree and version-subgraph REPORTs | Recursive expand-property and lifecycle metadata checks are implemented in 4.2/4.4/4.6. Still verify exact version subgraphs, predecessor/successor relationships, and report membership for simple and branching histories |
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
| 19d.12 | N | RFC 6638 §3/§5/§5.2: invalid scheduling messages at the actual entry points, with delivery and state verification | Free-busy POST cases 6.4/6.5/6.7/6.9/6.13/6.18 now assert their applicable `supported-calendar-data`, `valid-scheduling-message`, or `valid-organizer` precondition. General REQUEST/REPLY/CANCEL outbox POST probes are implementation-specific: §5.2 does not assign its free-busy preconditions to them. Complete the separate implicit PUT/DELETE and free-busy POST method/component matrices and prove that every rejected message causes no delivery or stored-object change |
| 19d.26 | P | RFC 4791 §9.9: complete time-range matrix for VEVENT, VTODO, VJOURNAL, VFREEBUSY, and VALARM | Table-drive every normative component/property row, DTSTART/DTEND/DUE/DURATION/COMPLETED/CREATED/FREEBUSY/TRIGGER variants, floating and zoned values, recurrence expansion and overrides, nested alarms, and exact inclusive/exclusive start/end boundaries; return precisely the matching hrefs and expanded instances |
| 19d.31c | P | RFC 4791 §7.7/§9.6 and RFC 6352 §8.5/§10.4: direct non-standard parameter-only selection | **Specification blocker:** both prose sections require support for non-standard parameter names in `calendar-data`/`address-data`, but their normative DTDs define only component/property `name` and `novalue` selectors and no parameter-selection element or attribute. Do not invent `C:param` XML or property/parameter compound names. Pin a normative erratum or revised DTD before implementing direct parameter-only selection; parent-property parameter preservation is implemented in 19d.31a/19d.31b |
| 19d.33 | N | RFC 4791 §1.3 and method-specific rules: remaining legacy negative-case status and error-shape alignment | Audit every older CalDAV/payload rejection individually. Several still accept 400/415 or 207 for invalid requests, omit 409, or fail to require the named error, while others correctly use a method-specific shape. Replace broad status lists with the applicable 403/409 precondition response or the explicit MKCALENDAR/free-busy/HTTP status and 207 shape, and verify that rejected writes and reports cause no stored-state change or unfiltered result. Do not apply the CalDAV 403/409 rule blindly where a later method rule assigns another status |
| 19d.34d | P | RFC 6638 §6/§6.3/Appendix A: scheduling privilege discovery, aggregation, and allowed method matrix | Every defined inbox/outbox privilege is non-abstract and appears in the applicable supported-privilege-set; DAV:all, schedule-deliver, and schedule-send aggregate exactly the specified children. For each Appendix A METHOD/component cell, the aggregate or named leaf privilege permits the operation and unrelated privileges do not implicitly permit it |
| 19d.34e | N | RFC 6638 §4/§6/Appendix A and RFC 3744 §7.1.1: denied send, delivery, reply, and free-busy privileges | For each Appendix A cell, use a controlled ACL that removes every aggregate and leaf path granting that operation while retaining an unrelated-privilege control; the operation then fails with no scheduling message, inbox object, automatic calendar update, or free-busy disclosure. Use `need-privileges` and the entry point's specified top-level or per-recipient error channel; do not convert recipient-level failures into an invented universal top-level status |


**CalDAV limit-boundary contradiction:** RFC 4791 §5.2.7 calls max-date-time
the inclusive latest accepted value, while §5.3.2.1 says each recurring
instance must be less than that value. Implemented case 19d.28 in FEATURES.md
records either outcome without turning either wording into a universal
pass/fail requirement. Values beyond the limit are unambiguously covered by
implemented case 19d.28a in FEATURES.md.

### 19e. CardDAV, payload, iTIP, and alternate-format compliance

| # | Type | Test | Expected |
|---|------|------|----------|
| 19e.3b | P | RFC 6352 §5.1.1/§6.2.2: advertised address-data formats other than vCard 3.0/4.0 | Implemented 19e.3a covers vCard 3.0/4.0. For each additional advertised format, use its format-specific valid fixture (structured conversion is implemented in 19e.21a, value conversion in 19e.21b, standard properties in 19e.21c, parameter/cardinality conversion in 19e.21d, and malformed input in 19e.22 in FEATURES.md; only schema-mismatched temporal forms remain in 19e.21) to prove mandatory storage acceptance and same-format GET/REPORT retrieval; validate any successful conversion semantically; implemented 19e.4 in FEATURES.md covers impossible conversions. Unknown vendor formats need a valid fixture and semantic comparator, not an invented payload or automatic pass |
| 19e.17 | N | RFC 6638 §3/§5.2 and RFC 5546 §3.1–§3.5: complete invalid method/component tables at the actual entry points | Existing general outbox POST negative fixtures are interoperability probes only and do not justify a blanket 400 `valid-scheduling-message`. Table-drive implicit PUT/DELETE and free-busy POST separately: free-busy POST uses 400 `valid-scheduling-message`, while implicit operations use their applicable CalDAV/RFC 6638 precondition. Prove no delivery or stored-object change for every rejected fixture. Implemented 19e.17a covers the isolated CalDAV implicit PUT failures and 19e.17b in FEATURES.md covers 28 invalid VFREEBUSY REQUEST free-busy POST table variants plus the valid control; this row retains the other complete method/component tables and remaining entry-point variants |
| 19e.18 | N | RFC 5546 §2.1/§3.1–§3.7 and RFC 6638 §3/§5.2: SEQUENCE, DTSTAMP, RECURRENCE-ID, ORGANIZER, and ATTENDEE consistency | Reject only actual method-table or scheduling-message violations with the applicable precondition at each entry point; 400 `valid-scheduling-message` applies to free-busy POST, not as a blanket status for general outbox POST or implicit PUT/DELETE. Unknown recipients and per-recipient failures use recipient request-status rather than an invented top-level 400, and no invalid delivery or object change occurs. Implemented 19e.18a in FEATURES.md covers positive revision ordering, current generated DTSTAMP, and REQUEST/CANCEL SEQUENCE processing; 19e.18b covers exact-3.7 unknown recipients, mixed-recipient response semantics, and unknown-only state isolation; 19e.18c covers ten invalid free-busy POST value variants, every additional discovered outbox-owner address, current reply DTSTAMP, chronological windows, and forbidden request/reply RECURRENCE-ID; this row retains other method/entry-point property consistency and the VFREEBUSY ATTENDEE-parameter conflict below |
| 19e.19 | P | RFC 7265 and RFC 4791: full jCal semantic conversion matrix | Format negotiation is implemented in 15.1/15.2. When jCal is advertised/requested, verify 200 `application/calendar+json` and conversion of every component, property, parameter, and value type back to equivalent iCalendar without requiring lexical ordering or name case. Implemented 19e.19a covers structured values, parameters, and extensions; 19e.19b covers eighteen binary, boolean, calendar-address, temporal, duration, numeric, period, recurrence, text, time, URI, and UTC-offset value forms with semantic source round-trips; 19e.19c covers fifteen standard-property and multi-value fixtures across VEVENT and advertised VTODO support, including structured GEO/REQUEST-STATUS values, lists, nested VALARM triggers, recurrence dates, and VTODO temporal/status properties; 19e.19d covers nine standard-parameter and alarm fixtures including ATTENDEE/ORGANIZER parameters, ALTREP, RELTYPE, RANGE, AUDIO/repeat, EMAIL, and END-related triggers; 19e.19e covers five VJOURNAL, VFREEBUSY, and extended VTIMEZONE/VEVENT fixtures with independent component discovery; 19e.19f covers nine CALSCALE/RECUR fixtures across six additional frequencies and the remaining rule-part variants; together with DAILY in 19e.19e this covers all seven frequencies. Standard components are covered across 19e.19a–19e.19e; 19e.19g covers four aggregate jCal-input objects with semantic GET and calendar-query/multiget round-trips across VEVENT, VTODO, VJOURNAL, and VFREEBUSY profiles. This row retains any remaining property/parameter/value variants; prohibited EXRULE, THISANDPRIOR, and stored METHOD are not positive fixtures |
| 19e.21 | P | RFC 6351 and RFC 6352: full xCard namespace and semantic conversion matrix | Format negotiation is implemented in 15.3. When xCard is advertised/requested, verify 200 `application/vcard+xml`, the xCard namespace, and conversion of all properties, parameters, and values back to the same vCard semantics. Implemented 19e.21a covers structured properties, parameters, extensions, groups, XML namespaces, GET and REPORT conversion, and source preservation; 19e.21b covers seventeen temporal, text/URI-alternative, and scalar value forms; 19e.21c covers the remaining standard properties plus ALTID/LANGUAGE and ADR GEO/TZ parameters, including the KIND:group companion required by MEMBER; 19e.21d covers repeated FN instances, ALTID alternatives, structured lists, PREF boundaries, multi-source PID maps, grouped properties, and default VALUE normalization. This row retains only temporal forms whose RFC 6350 and RFC 6351 schemas do not align, including year-only dates, rather than inventing a conversion. Malformed input is implemented in 19e.22 in FEATURES.md |

**VFREEBUSY ATTENDEE-parameter contradiction:** RFC 5545 §3.8.4.1 says the
listed ATTENDEE parameters MUST NOT appear in VFREEBUSY, while the RFC 5546
§4.3.2 example uses `ROLE=CHAIR` and RFC 6638 Appendix B.5 uses `CN` on
VFREEBUSY ATTENDEE properties. Implemented case 19e.18c therefore leaves these
parameter probes in roadmap 19e.18 rather than treating either non-normative
example as universal acceptance or silently ignoring the prose prohibition.

**iCalendar DUE-boundary contradiction:** RFC 5545 §3.8.2.3 requires DUE to
be later than DTSTART, while RFC 4791 §9.9 says DUE must be equal to or after
DTSTART. DUE-before is invalid under both and is tested by implemented case
19e.10a in FEATURES.md. That case records either DUE-equality outcome as a
specification conflict; do not silently require either universal rejection or
universal acceptance. DTEND equal to or before DTSTART remains invalid under
RFC 5545 §3.8.2.2.

### 19f. Discovery, SEARCH, linking, and authentication compliance

Controlled DNS and Digest cases use injected resolver/transport fixtures, so the
suite still needs only a live server and credentials; live challenges are
kept separate from client parser and selection vectors.

| # | Type | Test | Expected |
|---|------|------|----------|
| 19f.2 | N | RFC 5397 §3 and RFC 4918 §9.2: protect and do not copy/move `current-user-principal` | PROPPATCH returns 207 with a failing propstat, normally 403 with `cannot-modify-protected-property` at the RFC 4918 SHOULD level; the computed property is never copied or moved and always identifies the principal for the current request |
| 19f.4 | P | RFC 6764 §5/§6: redirect resolution and bootstrapping | Clients handle redirects, relative Location references resolve correctly, and the redirected endpoint supports the expected DAV service; redirect and account caching behavior follows the server's declared policy at SHOULD level |
| 19f.5 | P | RFC 5323 §3/§4/§5.19: DASL and query-schema discovery | `DASL`/`supported-query-grammar-set` and QSD agree; propdesc datatype/searchable/selectable/sortable/caseless and operator descriptions match actual behavior |
| 19f.6 | P | RFC 5323 §5.4/§5.13: `is-collection` and absolute/relative from-scope at depths 0, 1, and infinity | Exactly the resources in the resolved scope and of the requested collection type are returned, each with propstat |
| 19f.7 | N | RFC 5323 §2.2.2/§5.4: unsupported multiple scopes and invalid scope/grammar | The named `search-multiple-scope-supported`, `search-scope-valid`, or `search-grammar-supported` precondition fails with the actual status recorded; no results are returned |
| 19f.8 | P | RFC 5323 §2.3.1/§5.17.1: ordered search truncation and highest-result selection | Limit and response-shape checks are implemented in 13.7. Servers MAY disregard `nresults`; for ordered queries, partial results MUST remain ordered, truncation uses 207 with search-arbiter 507 and SHOULD include partial results, and returning the highest ordered results is SHOULD |
| 19f.8a | P | RFC 5323 §5.5–§5.16 and Appendix A: basicsearch comparisons, Boolean/three-valued logic, and optional operators | Cover eq/lt/lte/gt/gte, and/or/not with TRUE/FALSE/UNKNOWN, NULL and empty-string ordering, mixed-content UNKNOWN, supported typed literals, include-versions, and advertised like/contains/language operators with exact result sets |
| 19f.8b | N | RFC 5323 §5.4/§5.5.2/§5.11/§5.17/§5.18: invalid nresults, typed literals, operators, caseless matching, and include-versions | Unknown typed literals and unsupported operators return 422; uncastable typed values are rejected **SHOULD**; unsupported caseless returns 422 **SHOULD**; unsupported include-versions fails `search-scope-valid`; invalid nresults has no fixed status, so require appropriate non-2xx and record it |

### 19g. Optional WebDAV and availability extensions

| # | Type | Test | Expected |
|---|------|------|----------|
| 19g.2 | N | RFC 4331 §6 and governing method rules: method-specific quota rollback and partial-success matrix | Protected-property and basic exhaustion checks are implemented in 1.43/12.2. For each governing method, verify only its required rollback or permitted partial success and ensure every completed portion remains within quota; do not invent a global no-partial-resource rule |
| 19g.4 | N | RFC 5842 §4–§8: complete BIND/UNBIND/REBIND precondition and loop matrix | Exercise malformed bodies, non-collection targets, missing sources/segments, binding disallowed, cross-server targets, invalid names, Overwrite not T, cycles, and every locked-update/overwrite/source/destination protection precondition. Return the applicable named precondition with the method-assigned status, recording the actual status where RFC 5842 assigns none; cross-server BIND has no mandated 502. BIND, UNBIND, and REBIND failures MUST restore the prior state. Infinity traversal terminates with 508, or 208 inside 207 only for bind-aware clients, and 208 **SHOULD NOT** be used without `DAV: bind` |

### 19h. Apple sharing and notification drafts

All rows in this section are implemented and recorded in [FEATURES.md](FEATURES.md).

### 19i. Apple proxy and principal property search

| # | Type | Test | Expected |
|---|------|------|----------|

**Apple PPS specification blocker:** the README cites RFC 3744 for the base
REPORT but no frozen Apple document defining the
`calendarserver-principal-property-search` token or `CS:email-address-set`.
RFC 3744 base behavior is implemented in 19i.5. Apple-specific token discovery
and semantic cases remain `SKIP (specification not pinned)` until a normative
document and revision are supplied; implementation-observed behavior is not
promoted to a compliance requirement.

### 19j. Apple private events draft (`calendarserver-private-events`)

Scheduling profile note: this 2010 draft normatively references
`draft-desruisseaux-caldav-sched-08`, not RFC 6638. Record the implemented
profile and resolve any conflict in favor of the frozen draft rather than
assuming the later RFC where their requirements differ.

Token discovery and owner full-data access for all four named values are
implemented in 19j.1. Non-owner PUBLIC reads, writes, and deletes with
unchanged normal ACLs are implemented in 19j.1a. Duplicate or misplaced access
properties and unrecognized values are implemented in 19j.2. Non-owner stores
of non-PUBLIC values are implemented in 19j.3. Non-owner PRIVATE method denial,
privilege errors, data-leak checks, and owner-state preservation are implemented
in 19j.4. CONFIDENTIAL filtering across GET, multiget, calendar-query, and
free-busy-query, including allowlisted query matching, is implemented in 19j.5.
The CONFIDENTIAL and RESTRICTED non-owner method matrix, including applied
write-privilege denial, normal-ACL PROPFIND/DELETE/free-busy behavior, and leak
checks, is implemented in 19j.5a. Full RESTRICTED filtering across GET,
multiget, calendar-query, and free-busy-query, including component-specific
SUMMARY/LOCATION allowances and forbidden property/parameter matching, is
implemented in 19j.6. Access reapplication across owner PUT transitions and
same-UID COPY/MOVE destination overwrites, unauthorized DAV:owner change
protection, and scheduling OUTBOX POST rejection are implemented in 19j.7 and
recorded in [FEATURES.md](FEATURES.md). That case also records §4.2.7's
contradictory final reference to a PUT response despite the POST context. The
private-events roadmap is complete; private comments remain in 19k.

### 19k. Apple private comments draft (`calendarserver-private-comments`)

This 2008 draft references `draft-desruisseaux-caldav-sched-04`, RFC 2445,
and RFC 2446. Implementations must record the profile they test and must not
assume RFC 6638/5545/5546 where those later specifications conflict. In
particular, VJOURNAL reply behavior must be checked against the method tables
in the selected iTIP revision; any conflict is a specification blocker, not
permission to accept both behaviors as compliant.

Token discovery and attendee-originated comment addition/update REPLYs are
implemented in 19k.1 and recorded in [FEATURES.md](FEATURES.md). The frozen
RFC 2446 REPLY matrix and the private-comment property matrix intersect only
for VEVENT and VTODO: VJOURNAL REPLY is not allowed, and VFREEBUSY does not
allow the property. RFC 2446 also permits 1+ ATTENDEE properties in a VTODO
REPLY despite §3.2's one-attendee prose, so additional attendees are accepted
with exactly one matching respondent. The VTODO REPLY table's anomalous UID
wording is recorded while the original fixture UID is preserved. Organizer-side
ATTENDEE-COMMENT creation and update are implemented in 19k.2, including exact
per-reference cardinality, processing-time UTC timestamps, quoted attendee
references, and optional-parameter copy validation against the emitted REPLY.
Optional copying is recorded rather than required. Comment clearing, matching
attendee removal, and attendee-bound CANCEL sanitization are implemented in
19k.3. Clearing requires an empty value, a newer processing-time UTC timestamp,
and only the required DTSTAMP/ATTENDEE-REF parameters. Removal matches every
reference parameter. Validation partitions stored comments into matching and
nonmatching sets, requires the post-removal matching set to be empty, and
compares the nonmatching set before and after removal. The client request
leaves comment properties unchanged. No/No processing is implemented in 19k.3a:
with no private comment in the message and no matching stored comment, no
ATTENDEE-COMMENT is created and no comment-driven extra reply occurs. An
independent NEEDS-ACTION to ACCEPTED control measures the actual normal-REPLY
count and requires exactly one. A subsequent ACCEPTED to DECLINED probe on the
same No/No object must match that measured count and contain a valid DECLINED
REPLY. A probe-only extra-REPLY fault passes the control and fails this direct
comparison, so neither an optional zero/one allowance nor an exact-count check
alone can hide comment-driven traffic. Client-forgery and duplicate rejection
are implemented in 19k.4. Duplicate PRIVATE-COMMENT and same-reference
ATTENDEE-COMMENT create/overwrite probes cover VEVENT, VTODO, and VJOURNAL.
For VEVENT and VTODO, a legitimate server-owned comment is established before
duplicate and client value/DTSTAMP/ATTENDEE-REF change probes. Changes require
direct `CS:valid-attendee-comment-change`; actual unassigned statuses and
direct duplicate-error elements are recorded without inventing a
duplicate-specific precondition. Every rejection compares both objects and
both Inboxes and verifies attempted-create absence. Server-output validation
is implemented in 19k.5. Creation, update, and final retrieved organizer data
plus every tracked generated message are checked for UTC component and
parameter DTSTAMP values, one unquoted UTC X-CALENDARSERVER-DTSTAMP, one
DQUOTE-enclosed ATTENDEE-REF matching the same component's ATTENDEE, and at
most one comment per component/reference. Distinct references remain valid.
Organizer-bound REPLY comments are validated without imposing the
attendee-bound prohibition; attendee-bound REQUESTs must contain no
ATTENDEE-COMMENT. Output faults preserve successful client PUT statuses rather
than inventing client-input rejections. Recurrence and cross-attendee mapping
are implemented in 19k.6. Separate VEVENT and VTODO objects respect RFC 4791's
prohibition on mixed component types. Multi-component REPLYs map by UID and
UTC RECURRENCE-ID across the master, an existing override, and a missing
override that must be created. A distinct third attendee proves that comments
and references do not cross attendees, while final read-back proves that later
component-type processing leaves earlier comment state unchanged. The private
comments roadmap is complete.

### 19l. WebDAV resource sharing draft (draft-pot-webdav-resource-sharing-04)

The draft explicitly marks its DTDs non-normative and contains contradictory
definitions and examples. Follow the normative prose, record each contradiction,
and do not enforce a DTD blindly; in particular, §4.3's prose requiring 204
overrides its contradictory 200 example.

Token, share-privilege, and initial sharing-state discovery are implemented in
19l.1. OPTIONS is the per-resource support gate; a token-advertising resource
must expose DAV:share in its nested supported-privilege tree and a valid
current-user-privilege-set. Owner and explicit read-only non-owner profiles
record capability presence or absence without inferring access from an
inaccessible response. Abstract/protected privileges are accepted, and the
draft-specific abstract-current-set requirement is recorded alongside RFC
3744's non-abstract current-set rule. Fresh resources may omit share-access,
implying not-shared, or return exactly that value on the accessed instance.
No sharing POST is performed in 19l.1.

DAV:share enforcement is implemented in 19l.2 with distinct owner, second-user,
and third-sharee principals and homes. An explicit ACL grant and successful
read/write controls establish that the second user can access the fixture but
its current-user-privilege-set omits DAV:share. One valid single-sharee POST
must return 403 with a direct need-privileges element identifying the target
and DAV:share, or an existence-hiding 404; the draft assigns no universal
status. Owner collection/object state, ordered ACLs, semantic calendar data,
second-user privileges when readable, all three homes, and discovered
notification collections are compared before and after the denial. The frozen
draft defines no normative notification-collection discovery property, so
CS:notification-URL is used only as an additional observation hint when
advertised; otherwise notification coverage is explicitly reduced. Fixture
objects, calendars, and namespace-linked mounts/notifications are explicitly
cleaned, with original home and notification baselines restored. The
multiple-sharee mutation matrix is implemented separately in 19l.3.

Five valid requests in 19l.3 each carry two sharee entries: add both, modify
both, remove both, re-add both, and finally modify one while removing the
other. Every successful response must be an empty 204. Invite read-back checks
exact per-sharee identity without duplicates, read/read-write access, initial
invite-noresponse or instant invite-accepted status, status retention during
access modification, and absence after revocation. Re-addition is checked as a
new initial invitation. Semantic calendar data remains unchanged, and
invitation/instant profiles are recorded independently per sharee without
asserting immediate access, mount, or notification semantics. No invalid mixed
request or atomicity rule is invented. Namespace-linked mounts and
notifications are explicitly cleaned, with original home, unrelated invite,
ACL, and notification baselines restored. The feature-gated instant read/write
profile is implemented separately in 19l.3a.

Roadmap 19l.3a issues one read-write share and requires an empty 204 plus an
exact single-sharee invite. Accepted status requires one unambiguous new
CALDAV calendar mount and immediate semantic read/write access. A
noresponse status without a mount, or with access that cannot be confirmed,
reports SKIP for the invitation profile; immediate access with noresponse
passes because accepted status is optional. Mount discovery uses the sharee
home baseline delta and does not require share-resource-uri. Owner baseline
data is read after the share and after every write attempt. Notifications are
observed as optional in both directions without asserting emission or document
semantics. No accept/reply, read-only denial, owner-reflection, per-instance
property, malformed-request, or atomicity assertion is made. Explicit cleanup
removes the mount, objects, calendar, and fixture notifications, then restores
original home, invite, ACL, and notification baselines. Missing/wrong-media
and malformed-sharee handling is implemented separately in 19l.4.

Roadmap 19l.4 runs twelve independent negative profiles covering missing and
wrong Content-Type values, malformed XML, a wrong root, an empty share list,
missing/empty hrefs, missing/empty/multiple/unknown share-access values, and a
mixed valid/invalid request. Every actual HTTP status is recorded. Accepting a
missing/wrong media type produces a SHOULD-level note rather than a failure;
malformed requests may also return 2xx without effect because no status is
assigned. Invalid sharees receive no valid invite, mount, or new direct read
access, while invite-invalid records are allowed without operational access.
The valid portion of a mixed request may be applied or left unchanged, so no
atomic rollback is asserted. Owner data, applicable ACLs, preexisting home
members, and unrelated notifications are preserved. Each profile explicitly
cleans its calendar, objects, mounts, and fixture notifications before the next
profile. Notification documents are implemented in 19l.5, accept/reply in
19l.6, and decline handling in 19l.7; the broader access-method matrix remains
separate. Access enforcement and per-instance profiles are implemented in
19l.8 and instance-dependent roles in 19l.8a; COPY/MOVE transfers are implemented in 19l.9, protected sharing-property PROPPATCH in 19l.9a, and sharee mount deletion in 19l.10, and post-revocation/former-alias access denial in 19l.10a; the resource-sharing roadmap is complete.

Roadmap 19l.5 performs an invitation-mode read addition, read-write
modification, and no-access revocation, requiring an empty 204, exact owner
invite status/access, revocation removal, and unchanged semantic calendar data.
Instant invite-accepted initially reports SKIP. No accept/reply is sent:
accepted-update coverage runs only when accepted status is independently
observed before modification; otherwise the reduced coverage is recorded. The
sharee notification collection is discovered only through the non-normative
CS:notification-URL hint, and an undiscoverable collection reports SKIP rather
than inventing a DAV property. Every mutation requires one added or changed
fixture invite notification after a bounded observation window. New, replaced,
and in-place updated resources are accepted because coalescing is SHOULD, while
unrelated notification changes fail. Documents are checked against the prose
for sharer principal, retained invite-accepted/invite-noresponse status,
read/read-write/no-access access, and a stable resource identifier. Either
share-resource-uri or sharer-resource-uri is accepted, as are consistent both,
original-resource URLs, and opaque absolute URNs/unique URIs; both are not
required. A new noresponse invitation requires reply-url, a later noresponse
update may retain it, and accepted or no-access notifications must omit it.
Optional prop/comment and the non-normative DTD are not promoted to universal
requirements; missing resourcetype is a SHOULD note, and the actual GET
Content-Type is recorded instead of requiring the example media type. Tracked
notifications are deleted even when optional comments omit the fixture marker;
generated mounts, objects, and calendars are cleaned before original home,
ACL, invite, object, and notification baselines are verified. Sixty-two
loopback configurations comprise eighteen PASS, thirteen SKIP, twenty-seven
targeted FAIL, and four cleanup ERROR profiles, plus document and registration
references. Accept/reply is implemented separately in 19l.6, invalid
create-in/media probes in 19l.6a, and decline/silent deletion in 19l.7;
access enforcement and per-instance profiles are implemented in 19l.8.

Roadmap 19l.6 runs independent full and minimal accept flows. The full request
uses an absolute create-in URL, slug, and comment; the minimal request uses a
relative create-in and omits both optional values. Query-relative,
absolute-path, and same-origin absolute reply URLs are resolved, while unsafe
cross-origin targets report SKIP. The accept POST uses invite-reply,
invite-accepted, create-in, and application/davsharing+xml. A 201 is SHOULD, so
alternate successful statuses receive notes. Success must return exactly one
full absolute same-origin Location URL inside the sharee home, identifying one
new CALDAV calendar mount with semantically identical baseline data. The owner
invite must become accepted while retaining read access and leaving the owner
object unchanged. Mount share-resource-uri presence is SHOULD; every emitted
value must contain one href identifying the original resource and remain stable
as a raw value. Owner share-reply notification and initial-invite removal are
SHOULD, with absence or retention recorded as notes. Reply documents require
the accepted sharee and original-resource href, allow an exact optional comment,
and record the actual media type. Unrelated notifications and state must remain
unchanged. Explicit cleanup removes mounts, notifications, invites, objects,
and calendars before verifying all original baselines. Seventy-five loopback
configurations comprise twenty PASS, fifteen SKIP, thirty-four targeted FAIL,
and six cleanup ERROR profiles, plus wire, document, and registration
references. Invalid create-in/media behavior is implemented separately in
19l.6a and decline/silent deletion in 19l.7; access enforcement and per-instance profiles are implemented in 19l.8.

Roadmap 19l.6a runs a valid accept control, nine mandatory-rejection profiles,
and two media profiles. Missing create-in, empty create-in, empty href,
multiple hrefs, malformed href, nonexistent targets, non-collection targets,
read-only targets, and cross-origin targets require non-2xx without assigning a
universal status. Target PROPFINDs establish the usual creation preconditions;
a writable target or omitted resourcetype records reduced coverage instead of
claiming a negative precondition. Every rejected reply must leave both home
memberships, owner invite status/access, semantic calendar data, and owner and
sharee notifications unchanged. Missing and wrong media have SHOULD-level
rejection: acceptance receives a note and must then satisfy the valid control's
full Location, new CALDAV mount, semantic data, and accepted owner-state checks.
A request suppression flag and wire references prove that missing media is
actually absent. Explicit cleanup tracks unexpected as well as control mounts,
notifications, invitations, objects, and calendars before verifying all original
baselines. Fifty-seven loopback configurations comprise fifteen PASS, fifteen
SKIP, twenty-one targeted FAIL, and six cleanup ERROR profiles, plus wire,
document, profile, and registration references. Decline and silent deletion are
implemented separately in 19l.7; access enforcement and per-instance profiles are implemented in 19l.8.

Roadmap 19l.7 runs full and minimal decline flows plus an independent silent
invitation deletion. Decline requests use invite-reply with invite-declined and
no create-in or slug; full includes an exact optional comment and minimal omits
it. A 200 or 204 is SHOULD, with alternate successful statuses recorded as
notes. Decline creates no mount, does not follow any Location value, and changes
the owner invite to declined while retaining read access. Owner reply emission
and initial-invite removal are SHOULD: absence or retention receives notes,
while an emitted reply is checked for the declined sharee, original-resource
identifier, optional exact comment, and actual media type. Silent DELETE uses
both collection comparison and direct GET/PROPFIND evidence to prove removal.
It MUST NOT emit or change an owner notification, create a mount, change the
semantic object, or alter the owner's invite-noresponse/read state; an
undiscoverable owner collection reports SKIP because non-notification cannot be
verified. The draft's invite-noreply wording is recorded as a typo absent from
its status DTD, not accepted as a new status. Explicit cleanup tracks unexpected
mounts, replies, notifications, invitations, objects, and calendars before
verifying every original baseline. Fifty-nine loopback configurations comprise
sixteen PASS, sixteen SKIP, twenty-one targeted FAIL, and six cleanup ERROR
profiles, plus wire, document, profile, and registration references. Access
enforcement and per-instance properties are implemented separately in 19l.8;
instance-dependent roles are implemented separately in 19l.8a.

Roadmap 19l.8 runs independent read-write and read-only accepted mounts through
invitation or instant sharing. A read-write child PUT may use any recorded
successful status and must produce semantically identical mount and owner data,
including folded-iCalendar equivalence, while preserving baseline objects,
homes, and notifications. An ordinary read-only child PUT requires a recorded
4xx refusal without assigning a universal status or XML error; direct
GET/PROPFIND checks prove that neither mount nor owner gained a visible or
hidden object, and semantic baselines, homes, and notifications remain
unchanged. Section 4.8.1 names no concrete mandatory per-instance property and
makes arbitrary dead properties only MAY per-instance. A custom dead-property
candidate on the shared collection therefore records an implementation profile:
accepted exact read-back with an unchanged owner confirms a designated
per-instance property and proves the read-only exception separately from
ordinary content denial, while refusal or propagation reports the mandatory
profile as unconfirmed with SKIP rather than failing an arbitrary property.
False success, refused-but-mutating writes, and unexpected owner mutation fail.
DAV:displayname is only a live-property probe on the read-write mount: refusal
without mutation is recorded and allowed despite the draft's conflicting
personal-property example, while an accepted write must read back and propagate
to the owner because live properties MUST NOT be per-instance. Per-instance
properties on children are only MAY and are not required. Explicit cleanup
removes generated objects, mounts, invitations, notifications, and calendars
before verifying every original baseline. Sixty-one loopback configurations
comprise twenty PASS, seventeen SKIP, twenty-two targeted FAIL, and two cleanup
ERROR profiles, plus profile, document, wire, and registration references;
every targeted failure is isolated to one assertion. Instance-dependent sharing
roles are implemented separately in 19l.8a.

Roadmap 19l.8a requires ACL and establishes explicit direct grants in both
directions, with positive semantic GET controls; refused grants or unavailable
cross-access reads report SKIP because the instance-role preconditions cannot
be established. Independent read-only and read-write profiles support
invitation and instant mounts. Both principals read each instance: the mount
must always report its exact DAV:read or DAV:read-write role, never
DAV:shared-owner, while the original owner instance must report
DAV:shared-owner for either actor. Actual current-user-privilege-set values are
recorded without asserting the implementation-defined ACL mapping in §4.8.3.
An owner-principal PUT through the mount is refused without residual objects on
a read instance and succeeds with semantic owner reflection on a read-write
instance. A sharee PUT through the original owner instance succeeds through its
independent direct read-write ACL even when the mount is read-only, and is
reflected in the mount; DAV:shared-owner itself grants no content or DAV:share
privilege, so the 19l.2 enforcement rule is unchanged. Baseline objects, homes,
and notifications are compared, and explicit cleanup restores every original
baseline. Forty-six loopback configurations comprise thirteen PASS, eighteen
SKIP, thirteen targeted FAIL, and two cleanup ERROR profiles, plus profile,
document, wire, and registration references; every targeted failure is isolated
to one assertion. COPY/MOVE behavior is implemented separately in 19l.9, protected sharing-property PROPPATCH in 19l.9a, and sharee mount deletion in 19l.10, and post-removal access denial in 19l.10a.

Roadmap 19l.9 runs three independent owner, read-mount, and read-write-mount
profiles through invitation or instant sharing. Each profile performs COPY then
MOVE on the selected collection with an absolute same-origin Destination,
Overwrite:F, and Depth:infinity. COPY must produce not-shared access and an
empty or absent invite while preserving semantic content and any emitted
share-resource-uri. MOVE must preserve share-access, canonical invite, raw and
canonical original-resource URI, and semantic content, with direct
GET/PROPFIND source absence. Source and other-instance properties and content
remain unchanged. URI presence is SHOULD: absence is noted, while every emitted
value requires exactly one href identifying the original resource by a
corresponding same-server URL or opaque URN and remaining raw-value stable.
No old moved-from URL is dereferenced. Explicit and deferred cleanup removes
generated destinations in both homes, mounts, invitations, notifications,
objects, and calendars before verifying every original baseline. Forty-seven
loopback configurations comprise fifteen PASS, fourteen SKIP, sixteen targeted
FAIL, and two cleanup ERROR profiles, plus profile, document, wire, and
registration references; every targeted failure is isolated to one assertion.
Protected sharing-property PROPPATCH is implemented separately in 19l.9a;
sharee mount deletion is implemented in 19l.10, and post-removal access denial in 19l.10a.

Roadmap 19l.9a establishes one read-write accepted mount through invitation or
instant sharing so a sharee refusal cannot be confused with read-only ACL
enforcement. It snapshots share-access, invite, share-resource-uri, and
DAV:displayname on both owner and mount, checks allprop on both instances, and
then sends set and remove PROPPATCH requests for each of the three protected
properties on each instance. Every attempt requires a 207 response with the
target property in a failing 4xx propstat and no successful propstat, or a
high-level 4xx response. Actual statuses are recorded; non-403 propstats receive
notes, and cannot-modify-protected-property is checked only at its RFC 4918
SHOULD level. Allprop inclusion is likewise a SHOULD NOT note. After allprop and
every attempt, exact property comparisons on both instances and semantic
owner/mount calendar-data reads must prove unchanged state. share-resource-uri
absence is recorded without removing the protected set/remove probes. Explicit
and deferred cleanup restores mounts, invitations, notifications, objects,
calendars, and original baselines. Forty-two loopback configurations comprise
fifteen PASS, fourteen SKIP, eleven targeted FAIL, and two cleanup ERROR
profiles, plus profile, document, wire, and registration references; every
targeted failure is isolated to one assertion. COPY/MOVE transfers are
implemented separately in 19l.9, sharee mount deletion in 19l.10, and post-removal access denial in 19l.10a.

Roadmap 19l.10 establishes independent read and read-write sharee mounts through
invitation or instant sharing, then sends DELETE with Depth:infinity to each mount.
Every deletion requires a recorded successful 2xx and direct mount GET/PROPFIND
404 responses. The owner invite sharee entry and access must remain, while its
status must change to another recognized literal value; the implementation records
that value rather than assigning invite-declined. Owner non-invite properties,
collection members, home state, ACLs, and semantic calendar data must remain
unchanged, and the sharee home must differ only by removal of the deleted mount.
Section 4.7.4 assigns no notification-emission requirement, so correlated optional
notifications are tracked and cleaned while unrelated notification mutations fail.
Direct 404 checks prove deletion only; former-alias and post-revocation access
denial is implemented separately in 19l.10a. Explicit and deferred cleanup restores calendars,
objects, mounts, invitations, notifications, and every original baseline. Forty-five
loopback configurations comprise fifteen PASS, fourteen SKIP, fourteen targeted
FAIL, and two cleanup ERROR profiles, plus profile, document, wire, and
registration references; every targeted failure is isolated to one assertion.

Roadmap 19l.10a independently proves that the second user has no direct owner
read/write grant before sharing, then establishes accepted read-write access and
positive semantic controls through every newly discovered share-created alias.
Additional aliases are optional, but every alias linked to the fresh owner is
controlled and probed. One scenario applies owner no-access revocation and requires
the sharee to disappear from DAV:invite; the other uses sharee mount DELETE with
Depth:infinity and records the changed literal invite status. After either
transition, GET and same-UID overwrite PUT through every former alias and the
owner URI require either existence-hiding 404 or 403 DAV:error with direct
DAV:need-privileges identifying the target and applicable read/write privilege.
Owner-URI access is not required while sharing is active. Denial responses must
not leak calendar data, and owner collection/object state, semantic calendar data,
both homes, ACLs, notifications, and sharing state must remain unchanged. Explicit
and deferred cleanup restores every original baseline. Fifty-six loopback
configurations comprise seventeen PASS, sixteen SKIP, twenty-one targeted FAIL,
and two cleanup ERROR profiles, plus profile, denial, document, wire,
additional-alias-wire, and registration references; every targeted failure is
isolated to one assertion. The resource-sharing roadmap is complete.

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

A green run therefore means only that the implemented cases passed at their
documented requirement levels. It does not mean complete RFC or frozen-draft
conformance while the section 19 backlog remains.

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
