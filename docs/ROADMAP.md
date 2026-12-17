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
| 5.48 | P | `PROPFIND` for `CALDAV:supported-collation-set` on a calendar collection | 207 listing at least one collation |
| 5.49 | P | `calendar-query` `text-match` with `collation="i;ascii-casemap"` matches a differing US-ASCII case | 207 with the event |
| 5.50 | P | `text-match` with `collation="i;unicode-casemap"` folds non-ASCII case (Ä vs ä) — only if that collation is advertised (RFC 4791 §7.5 requires only `i;ascii-casemap` and `i;octet`; other collations such as `i;unicode-casemap` are optional) | 207 with the event |
| 5.51 | P | `text-match` with `collation="i;octet"` is byte-exact: a case difference does not match | 207 without the event |
| 5.52 | P | `text-match` without a `collation` attribute uses the default `i;ascii-casemap` collation (RFC 4791 §9.7.5), i.e. case-insensitive ASCII matching | 207 with the event |
| 5.53 | N | `text-match` with a collation not listed in `supported-collation-set` | 403 with `CALDAV:supported-collation` precondition (RFC 4791 §7.5: the server MUST respond with this precondition error) |

### 5e. Partial calendar-data (RFC 4791 §9.6)
| # | Type | Test | Expected |
|---|------|------|----------|
| 5.54 | P | `calendar-query` with `<allprop/>` returns every property of the matched components | 207, all props present |
| 5.55 | P | `<comp name="VEVENT"><prop name="SUMMARY"/><prop name="DTSTART"/></comp>` returns only the requested props | 207, SUMMARY+DTSTART present, DESCRIPTION absent |
| 5.56 | P | `<allcomp/>` includes nested sub-components (VALARM inside VEVENT) | 207 with VALARM |
| 5.57 | P | partial `calendar-data` selection in `calendar-multiget` | 207, only requested props |
| 5.58 | N | `prop` directly under `calendar-data` (not inside `comp`) | 400 |
| 5.59 | P | `expand` combined with `comp`/`prop` selection is valid per the RFC 4791 §9.6 DTD (`calendar-data (comp?, (expand | limit-recurrence-set)?, limit-freebusy-set?)`); the server returns expanded instances containing only the selected properties | 207, expanded + partial props |
| 5.60 | N | `expand` with non-UTC `start` or with `end` ≤ `start` (RFC 4791 §9.6.5: both attributes are date with UTC time and `end` MUST be greater than `start`) | 400 |
| 5.61 | N | `limit-recurrence-set` with `end` ≤ `start` or non-UTC (RFC 4791 §9.6.6 imposes the same attribute rules) | 400 |

### 5f. Free-busy aggregation (RFC 4791 §7.10)
Per RFC 4791 §7.10 only opaque VEVENTs and VFREEBUSY components are considered, and the `FBTYPE` value SHOULD be derived from the TRANSP/STATUS table (`STATUS:CANCELLED` → FREE, `STATUS:TENTATIVE` → BUSY-TENTATIVE).

| # | Type | Test | Expected |
|---|------|------|----------|
| 5.62 | P | event with `TRANSP:TRANSPARENT` produces no BUSY period in `free-busy-query` | 207, no FREEBUSY overlapping it |
| 5.63 | P | event with `STATUS:TENTATIVE` is reported as `FBTYPE:BUSY-TENTATIVE` per the §7.10 TRANSP/STATUS table | 207 with BUSY-TENTATIVE |
| 5.64 | P | event with `STATUS:CANCELLED` produces no busy time (CANCELLED maps to FREE in the §7.10 table) | 207, no FREEBUSY |
| 5.65 | P | FREEBUSY periods match the event window (UTC) exactly | 207 with the matching period |
| 5.66 | N | `free-busy-query` without `time-range` | 400 (RFC 4791 §7.10: the request body MUST contain exactly one `CALDAV:time-range` element) |

## 6. CalDAV scheduling (RFC 6638) — runs if `schedule-inbox-URL`/`schedule-outbox-URL` advertised

| # | Type | Test | Expected |
|---|------|------|----------|

### 6a. Schedule-Tag (RFC 6638)
| # | Type | Test | Expected |
|---|------|------|----------|
| 6.21 | P | `PUT` of a scheduling object (ORGANIZER + ATTENDEE) → 201 with `Schedule-Tag` header; `PROPFIND CALDAV:schedule-tag` returns the same value | 201 + matching property |
| 6.22 | P | `PUT` with `If-Schedule-Tag-Match` equal to the current tag | 204 |
| 6.23 | N | `PUT` with a stale `If-Schedule-Tag-Match` | 412 |
| 6.24 | N | `PROPPATCH` attempting to set `CALDAV:schedule-tag` (protected property, RFC 6638 §9.3) | 403 propstat |
| 6.25 | P | `DELETE` with the correct `If-Schedule-Tag-Match` | 204 |

## 7. Calendar Proxy — removed (not defined by RFC 6638)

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
| 8.30 | P | `PROPFIND` for `supported-collation-set` on an address book | 207 listing at least one collation |
| 8.31 | P | `addressbook-query` `text-match` with an advertised collation matches case-insensitively | 207 with the card |
| 8.32 | N | `addressbook-query` `text-match` with an unadvertised collation | 403 with `supported-collation` precondition |

## 9. Collection synchronization (RFC 6578) — runs if `sync-collection` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 10. iCalendar / vCard payload validation (RFC 5545 / RFC 6350 / RFC 6764)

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
| 18.1 | P | `PROPFIND` on the principal exposes `CS:notification-URL` with the notification collection href | 207 |
| 18.2 | P | `CS:share` POST on own calendar inviting the second user (read-write); `CS:invite` property then lists the sharee | 2xx + 207 |
| 18.3 | P | `CS:allowed-sharing-modes` on the collection advertises the supported modes | 207 |
| 18.4 | P | invitee's notification collection holds a `CS:invite-notification` resource naming the shared collection (needs user2) | 207 |
| 18.5 | P | owner's notification collection holds a `CS:invite-reply` resource for the pending invite | 207 |
| 18.6 | P | `CS:invite-reply` POST (accept) to the sharee home set; shared collection then appears in the sharee's home set (needs user2) | 2xx + 207 |
| 18.7 | P | `CS:invite-reply` POST (decline); collection stays out of the sharee home, owner sees declined (needs user2) | 2xx + 207 |
| 18.8 | N | `CS:share` POST by a principal that does not own the collection | 403 |
| 18.9 | N | `CS:share` POST with an unknown sharee principal href | 403/409 |
| 18.10 | P | read-write sharee can `PUT` into the shared collection; read-only sharee's `PUT` is refused (needs user2) | 201 vs 403 |
| 18.11 | N | sharee deleting the mounted collection leaves the share intact for the owner (needs user2) | 204 + share still listed |

### 18b. WebDAV resource sharing (`resource-sharing`) — DAV: namespace
| # | Type | Test | Expected |
|---|------|------|----------|
| 18.12 | P | `DAV:share-resource` POST granting a `DAV:sharee` `DAV:read` access; sharee's mounted collection shows `DAV:share-resource-uri` pointing at the sharer's original resource (needs user2) | 2xx + 207 |
| 18.13 | P | `DAV:share-resource` POST granting a `DAV:sharee` `DAV:read-write` access; sharee `PUT` into the mount succeeds (needs user2) | 201 |
| 18.14 | P | `DAV:share-resource` POST with `DAV:share-access` of `DAV:no-access` revokes the sharee's access (draft -04 DTD: `share-access (read, read-write, no-access)`) (needs user2) | 2xx |
| 18.15 | N | `DAV:share-resource` POST with malformed XML body | 400 |

---

## Coverage review note

Sharing is covered at draft level only: section 18 asserts the frozen,
draft-defined surface (Apple CalendarServer sharing, September 2012, and
`draft-pot-webdav-resource-sharing-04`, 2016 — both unchanged for a decade
and implemented by shipping clients). Everything beyond those drafts — public
links, per-object permissions, administrator access levels — remains out of
scope. Like section 7 (calendar proxy, removed because RFC 6638 does not define
it), anything not pinned by a stable document stays untested; a green run means
"no RFC violations and no violations of the frozen sharing drafts", not
"sharing fully works".

WebDAV-Push is likewise excluded for now: it currently exists only as
`draft-bitfire-webdav-push` (the `webdav-push` DAV token), not as an RFC.
Once the draft is published as an RFC, add a section covering subscription
management (SUBSCRIBE/UNSUBSCRIBE), push notifications with the VAPID key,
and the `push-register`/`push` REPORT/property semantics.

---

## Implementation plan (Go)

Matches the actual layout (see `docs/ARCHITECTURE.md`):

1. **`internal/client`** — minimal WebDAV client: all methods incl. PATCH/ACL/LOCK, auth (Basic/Digest via `-auth`, bearer), cookie jar, TLS flags, per-request `NoRedirect`/`NoAuth`.
2. **`internal/discovery`** — feature detection from `DAV` header, well-known, principal PROPFIND, home sets; produces the `Features` struct gating test groups.
3. **`internal/dav`** — typed multistatus parsing (XXE-hardened), request builders for PROPFIND/REPORT/MKCALENDAR/LOCK/etc.
4. **`internal/ical`, `internal/vcard`** — payload builders/validators for RFC 5545/6350/6764 fixtures.
5. **`internal/harness`** — test runner: group gating (`Requires`/`RequiresFunc`), P/N kinds, per-case fixtures with verified teardown, assertion helpers.
6. **`internal/fixtures`** + **`internal/testdata`** — namespaced fixture lifecycle, path guard, embedded golden payloads.
7. **`internal/report`** — console/junit/json reporters, sanitized log file, loopback web UI, CLI progress bar.
8. **`cmd/caldavtest`** — CLI entrypoint with flags/env config.
9. **`internal/groups`** — one file per roadmap section above, registered via `groups.Register(runner)`.
