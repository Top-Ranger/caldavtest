# Implemented Features

Tests that have been implemented in `internal/groups/` and removed from
[ROADMAP.md](ROADMAP.md). Each row lists the existing case and the
case ID used in reports. Inclusion is an inventory, not a claim of strict or
complete conformance: [roadmap section 19](ROADMAP.md#19-strict-compliance-audit-backlog)
contains the remaining coverage and broader matrices. Strictened cases parse XML
namespaces and status lines, compare payload semantics where the fixture allows,
and assert statuses, status sets, and preconditions when the specification
assigns them (including RFC 4791 §1.3's 403/409 rule). Otherwise they record
the actual status. SHOULD/RECOMMENDED observations
are notes rather than failures, and MAY behavior is feature-gated. The Expected
column summarizes the current probe; it does not replace the normative text.
Implementation-specific interoperability probes are identified explicitly and
are not evidence of RFC conformity.

Legend: **P** = positive test, **N** = negative test.

---

## 0. Discovery & bootstrap (always runs)

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 0.1 | P | `OPTIONS /` returns `DAV`, `Allow`, and `Public`/`MS-Author-Via` headers; `DAV` tokens are well-formed | 200, valid headers | `0.1-options-dav-header` |
| 0.2 | N | `OPTIONS` on a non-existent path | 404 | `0.2-options-missing-path-404` |
| 0.3 | P | `PROPFIND Depth: 0` on current-user-principal resolves via `current-user-principal` from an unauthenticated/`.well-known` or authenticated root | 207 with `href` | `0.3-propfind-principal` |
| 0.4 | P | Discover `calendar-home-set` and `addressbook-home-set` (may be empty href lists if server has none — then CalDAV/CardDAV groups skip) | 207 | `0.4-discover-home-sets` |
| 0.5 | N | `PROPFIND` with `Depth: infinity`: a supporting server returns a non-empty 207; a rejecting server returns 403 and is checked for the SHOULD-level `propfind-finite-depth` precondition | 207 or 403; precondition observation is SHOULD-level | `0.5-propfind-depth-infinity` |
| 0.6 | N | `PROPFIND` with invalid XML body | 400 | `0.6-propfind-invalid-xml` |
| 0.7 | N | `PROPFIND` with unknown/invalid `Depth` header value | 400 | `0.7-propfind-invalid-depth` |
| 0.8 | P | Unauthenticated request to a protected resource → 401 with `WWW-Authenticate` | 401 | `0.8-unauthenticated-401` |
| 0.9 | N | Wrong password → 401; malformed `Authorization` header → 401 | 401 | `0.9-wrong-credentials-401` |
| 0.10 | P | `DAV` header advertises compliance classes (`1`, `2`, and `3` for locking; `calendar-access`/`addressbook` when applicable) and each token is spec-valid | 200, classes present | `0.10-dav-compliance-classes` |
| 0.11 | P | `OPTIONS` on a calendar / addressbook collection still returns its feature token (`calendar-access` / `addressbook`) in `DAV` | 200 | `0.11-options-collection-feature-token` |
| 0.12 | P | `PROPFIND` with `propname`, `allprop`, empty body, and `DAV:include`; verify dead/live/include properties, default depth, and valueless `propname` results | 207 with the required property shapes | `0.12-propfind-allprop` |
| 0.13 | N | `PROPFIND` body containing both `allprop` and `prop` | 400 (RFC 4918 §9.1) | `0.13-propfind-allprop-and-prop` |
| 0.14 | N | `PROPFIND` with `propname` plus `allprop` | 400 | `0.14-propfind-propname-allprop` |
| 0.15 | P | `OPTIONS *` (asterisk-form, RFC 9110 §9.3.6 / RFC 4918 §9.1) returns server-wide capabilities, same `DAV`/`Allow` shape as `OPTIONS /` | 200 | `0.15-options-asterisk` |
| 0.16 | P | `PROPFIND` with empty body is treated as `allprop` (RFC 4918 §9.1) | 207 | `0.16-propfind-empty-body-allprop` |

---

## 1. Core WebDAV (RFC 4918) — runs when server is a WebDAV server (always)

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 1.1 | P | `PROPFIND Depth:1` on a collection lists children with `resourcetype`, `getcontentlength`, `getlastmodified` | 207 multistatus | `1.1-propfind-depth1-children` |
| 1.2 | P | `PROPFIND` with `prop` body requesting dead+live properties; unknown property → 404 propstat inside 207 | 207 | `1.2-propfind-unknown-prop-404-propstat` |
| 1.3 | P | `PROPPATCH` set then get a dead property; remove it | 207, property round-trips | `1.3-proppatch-dead-property-roundtrip` |
| 1.4 | N | `PROPPATCH` of a protected property together with independent and dependent dead properties; verify failing propstats and atomic preservation | 207 with failed/424 propstats and no changes; high-level 4xx and actual status recorded; error precondition is SHOULD-level | `1.4-proppatch-protected-property` |
| 1.5 | N | `PROPPATCH` with malformed XML / empty body | 400 | `1.5-proppatch-malformed` |
| 1.6 | P | `MKCOL` creates collection; `PROPFIND` shows `collection` resourcetype | 201 | `1.6-mkcol-creates-collection` |
| 1.7 | N | `MKCOL` on existing collection | 405 | `1.7-mkcol-existing-405` |
| 1.8 | N | `MKCOL` with request body on server without extended MKCOL (RFC 5689) | 415 | `1.8-mkcol-with-body` |
| 1.9 | P | Extended `MKCOL` with body (if RFC 5689 advertised via successful response) sets properties | 201 | `1.9-extended-mkcol-sets-props` |
| 1.10 | N | `MKCOL` under a non-collection parent | 409 | `1.10-mkcol-under-file-409` |
| 1.11 | P | `PUT` creates resource; `GET` returns identical bytes and correct `Content-Type`/`ETag` | 201 then 200 | `1.11-put-get-identical` |
| 1.12 | P | `PUT` overwriting existing resource | 204 (or 200) | `1.12-put-overwrite` |
| 1.13 | N | `PUT` to a path whose parent collection does not exist | 409 | `1.13-put-missing-parent-409` |
| 1.14 | N | `PUT` with `Content-Length` mismatch / truncated body | 400 | `1.14-put-content-length-mismatch` |
| 1.15 | P | `GET` with valid single/multiple byte ranges and strong, weak, and stale `If-Range` validators; a server MAY ignore Range | Full 200 when ignored; exact 206 bodies/framing and validator behavior when honored | `1.15-get-range-206` |
| 1.16 | N | `GET`/`HEAD` with unsatisfiable, unknown-unit, malformed, and non-GET Range headers | Ignored Range returns the full representation; 416 and `Content-Range` are SHOULD-level observations | `1.16-get-range-unsatisfiable` |
| 1.17 | P | `COPY` resource → destination; verify content and properties | 201 | `1.17-copy-resource` |
| 1.18 | P | `COPY` collection with `Depth: infinity` | 201, full tree copied | `1.18-copy-collection-infinity` |
| 1.19 | P | `COPY` with `Depth: 0` on a collection copies only the collection, not children; remaining live-property rules are roadmap 19b.3 | 201/204, collection present and children absent | `1.19-copy-collection-depth0` |
| 1.20 | P | `COPY`/`MOVE` onto existing resource without `Overwrite` header (defaults to `T`, RFC 4918 §10.6) | 2xx, destination replaced | `1.20-copy-move-default-overwrite-t` |
| 1.21 | P | `COPY`/`MOVE` with `Overwrite: T` replaces destination | 204 | `1.21-copy-move-overwrite-t` |
| 1.22 | N | `COPY`/`MOVE` to a destination in a different collection that doesn't exist | 409 | `1.22-copy-move-missing-dst-collection-409` |
| 1.23 | N | `COPY` with `Overwrite: F` and existing destination | 412 | `1.23-copy-overwrite-f-existing-412` |
| 1.24 | P | `MOVE` resource → destination; source gone (404 on GET) | 201 | `1.24-move-resource` |
| 1.25 | N | `MOVE` collection into its own child (loop) | 403/409 | `1.25-move-collection-into-own-child` |
| 1.26 | P | `DELETE` resource → 204; subsequent GET → 404 | 204/404 | `1.26-delete-resource` |
| 1.27 | P | `DELETE` collection with `Depth: infinity` removes tree | 204 | `1.27-delete-collection-tree` |
| 1.28 | N | `DELETE` on non-existent resource | 404 | `1.28-delete-nonexistent-404` |
| 1.30 | P | `GET` with `If-None-Match` using the current strong or weak ETag, a wildcard, and entity-tag lists; verify weak comparison, matching and wholly nonmatching lists, empty 304 bodies, and the exact normal 200 representation body for nonmatches | 304 for matches; 200 with the original representation body for nonmatches | `1.30-get-if-none-match-304` |
| 1.31 | N | `PUT` with `If-None-Match: *` on an existing resource, plus a missing-resource control | 412 without overwrite on the existing resource; 2xx creation on the missing resource | `1.31-put-if-none-match-star` |
| 1.32 | P | `PUT` with `If-Match` matching ETag succeeds; stale ETag | 204 vs 412 | `1.32-put-if-match` |
| 1.33 | N | `If-Match: *` on non-existent resource | 412 | `1.33-if-match-star-nonexistent-412` |
| 1.34 | P | `Prefer: return=minimal` and `return=representation` on PUT; verify truthful `Preference-Applied`, honored body semantics, and cache variation; other methods remain in roadmap 19b.10/19b.11 | 2xx; honored preferences have exact body and `Vary` behavior | `1.34-put-prefer` |
| 1.35 | N | Unknown method (e.g. `FOOBAR`) → 405 with `Allow` | 405 | `1.35-unknown-method-405` |
| 1.36 | N | `POST` to a resource that doesn't accept POST (no `Accept-Post`) | 405 | `1.36-post-not-accepted-405` |
| 1.37 | P | `PUT` then `PROPFIND` shows correct live properties: `getcontenttype`, `getcontentlength`, `getcontentlanguage`, `getetag`, `displayname`, `source` | 207 with matching values | `1.37-live-properties-after-put` |
| 1.38 | P | `GET` with `If-Modified-Since` newer than `getlastmodified` → 304; older → 200 | 304/200 (RFC 7232) | `1.38-get-if-modified-since` |
| 1.39 | N | `PUT` with `If-Unmodified-Since` older than last modification → 412 | 412 | `1.39-put-if-unmodified-since-stale-412` |
| 1.42 | P | `GET` on a collection returns 200 (listing) or 403/405 — server-defined, must be consistent and not an error | 200/403/405 | `1.42-get-on-collection` |
| 1.44 | P | `HEAD` on a resource returns headers identical to `GET`, no body | 200 | `1.44-head-matches-get` |
| 1.45 | N | `COPY`/`MOVE` with a cross-origin `Destination` that the server will not attempt remotely | Actual non-2xx recorded; source and local destination remain unchanged | `1.45-copy-move-cross-origin` |
| 1.51 | N | `COPY`/`MOVE` without the required `Destination`; verify source content and exact collection membership | non-2xx; 400 is a SHOULD-level observation and other actual statuses are recorded | `1.51-copy-move-no-destination` |
| 1.52 | N | `COPY`/`MOVE` with rootless or dot-segment `Destination` references; verify rejected requests preserve source content and exact collection membership | actual non-2xx recorded, with 400 as a SHOULD-level observation; accepted invalid probes are inconclusive and skip | `1.52-copy-move-bad-destination` |
| 1.53 | P | `PROPFIND Depth: 1` on a plain (non-collection) resource returns only that resource | 207, single response | `1.53-propfind-depth1-on-resource` |
| 1.54 | P | All 207 multistatus responses carry `Content-Type: application/xml` (or `text/xml`) | header check | `1.54-multistatus-content-type` |
| 1.55 | N | `If` header with malformed condition (unbalanced parens / unknown tag) | 400 | `1.55-malformed-if-header-400` |
| 1.56 | P | 4xx responses on precondition failure (e.g. 423 locked PUT) include an XML error body with the matching precondition element (RFC 4918 §10 error marshalling) | XML body present | `1.56-error-xml-body` |
| 1.57 | P | Spot-check that every method advertised in `Allow` actually works (OPTIONS, GET, HEAD, PROPFIND, PROPPATCH, MKCOL, PUT, DELETE, COPY, MOVE, LOCK, UNLOCK, REPORT, POST where applicable) | no 501/405 on advertised methods | `1.57-allow-methods-work` |
| 1.46 | P | Implementation-specific `DAV:patch` XML interoperability probe using the actual media type advertised in `Accept-Patch`; RFC 5789 defines no generic XML patch semantics, so unsupported profiles skip and format-specific conformance remains in roadmap 19b.12/19b.13 | 200/204/207 when the custom profile is accepted | `1.46-patch-xml` |
| 1.47 | N | `PATCH` with a valid media type not listed in `Accept-Patch`; no-advertisement and accepted-probe profiles are inconclusive and skip; verify the representation and ETag remain unchanged after rejection | Actual non-2xx recorded; 405/501 contradicts the advertisement, 415 is a specified option, and its `Accept-Patch` header is SHOULD-level | `1.47-patch-unsupported-content-type` |
| 1.48 | N | `PATCH` with malformed XML using the actual XML media type advertised in `Accept-Patch`; verify the representation and ETag remain unchanged | Actual non-2xx recorded; 400 is SHOULD-level | `1.48-patch-malformed-xml` |
| 1.49 | P | `MOVE` collection with `Depth: infinity` moves the whole tree | 201 | `1.49-move-collection-tree` |
| 1.29 | N | `DELETE` on a locked resource without lock token | 423 | `1.29-delete-locked-423` |
| 1.40 | P | `PROPFIND` for `supportedlock` (exclusive/shared write) and `lockdiscovery` on a locked resource | 207 | `1.40-supportedlock-lockdiscovery` |
| 1.58 | N | `COPY`/`MOVE` with two conflicting `Destination` headers; verify rejected requests preserve source, both destinations, and exact collection membership | actual non-2xx recorded, with 400 as a SHOULD-level observation; accepted duplicate probes are inconclusive and skip | `1.58-copy-move-duplicate-destination` |
| 1.59 | P | `COPY`/`MOVE` with absolute-path `Destination` references; verify destination content and COPY/MOVE source semantics | 201 with the expected destination content; COPY preserves the source and MOVE removes it | `1.59-copy-move-absolute-path-destination` |
| 1.60 | P | `COPY`/`MOVE` with absolute-path `Destination` references containing a query; verify the destination through the same absolute URI, source semantics, and query-URI cleanup | 201 with the expected destination content; a policy refusal of the query profile is recorded as inconclusive and skips | `1.60-copy-move-query-destination` |
| 1.50 | N | `PATCH` on a locked resource without a lock token, using an advertised XML media type; unsupported custom profiles skip | 423, with content and the original lock preserved; 405/501 contradicts the advertisement | `1.50-patch-locked-423` |
| 1.41 | N | `LOCK` on B with a tagged `If` header naming A's lock token (lock cycle) does not hang | 2xx/403/423/507 | `1.41-lock-deadlock-cycle` |
| 1.43 | N | `PUT` exceeding server storage quota using the bounded exhaustion fixture; method-specific rollback/partial-success coverage remains in roadmap 19g.2 | No quota excess; actual status recorded, with 507/precondition observations at their specified requirement level | `1.43-put-exceeds-quota` |

---

## 2. Locking (RFC 4918 §6.3–6.6) — runs if `LOCK` in `Allow`

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 2.1 | P | `LOCK` exclusive write lock on unlocked resource → 200/201 with `locktoken` and `lockdiscovery` | lock token returned | `2.1-lock-exclusive` |
| 2.2 | P | `UNLOCK` with correct token → 204 | 204 | `2.2-unlock-correct-token` |
| 2.3 | N | `UNLOCK` with a wrong, missing, or malformed token; verify the original lock and content survive | 409 for a wrong token, 400 for missing/malformed tokens; the wrong-token error element is SHOULD-level | `2.3-unlock-wrong-token` |
| 2.4 | N | Second exclusive `LOCK` while locked → 423 | 423 | `2.4-second-exclusive-lock-423` |
| 2.5 | P | Shared lock alongside existing shared lock | 200 | `2.5-shared-with-shared` |
| 2.6 | N | Exclusive lock while shared lock held → 423 | 423 | `2.6-exclusive-over-shared-423` |
| 2.7 | P | `PUT` with `If: (<locktoken>)` on locked resource | 204 | `2.7-put-with-lock-token` |
| 2.8 | N | `PUT` without lock token on locked resource | 423 | `2.8-put-without-token-locked-423` |
| 2.9 | N | `LOCK` with malformed XML body (missing locktype/lockscope) | 400 | `2.9-lock-malformed-body-400` |
| 2.10 | P | `LOCK` with `Timeout: Second-60` returns a valid server-selected timeout in lockdiscovery; the server MAY choose a different value | 200 with valid `Second-*` or `Infinite` timeout | `2.10-lock-timeout-reflected` |
| 2.11 | N | Refresh `LOCK` (empty body, `If` token) with invalid token | 412 with `DAV:lock-token-matches-request-uri` | `2.11-lock-refresh-invalid-token-412` |
| 2.12 | P | Lock refresh extends timeout | 200 | `2.12-lock-refresh-extends` |
| 2.13 | P | Lock on collection with `Depth: infinity` locks members (verify via child PUT → 423) | 201 | `2.13-lock-collection-infinity-locks-members` |
| 2.14 | N | `LOCK` with `Depth: 0` does not lock children | child PUT succeeds | `2.14-lock-depth0-children-unlocked` |
| 2.15 | N | `LOCK` with `Depth: 1` (only 0 or infinity allowed, RFC 4918 §6.3.1) | 400 | `2.15-lock-depth1-400` |
| 2.16 | N | `UNLOCK` on a resource that was never locked | 409; `lock-token-matches-request-uri` is a SHOULD-level observation | `2.16-unlock-never-locked` |
| 2.17 | P | Lock refresh with `Timeout: Infinite` succeeds and returns the server-selected timeout; the server MAY ignore the requested value | 200 with valid lockdiscovery and parsed timeout | `2.17-lock-refresh-infinite` |
| 2.18 | N | Depth-infinity `LOCK` on a collection with a conflicting locked descendant; verify content, the original token/type/scope/depth, owner and lockroot when present, and no partial hierarchy lock | 423; `no-conflicting-lock` and lockroot emission are SHOULD-level observations | `2.18-lock-conflicting-descendant-423` |

---

## 5. CalDAV core (RFC 4791) — runs if `calendar-access` in `DAV` and `calendar-home-set` found

### 5a. Calendar collection discovery & creation
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.1 | P | `PROPFIND` on calendar-home-set lists calendar collections with `resourcetype` = `calendar` | 207 | `5.1-propfind-home-lists-calendars` |
| 5.2 | P | `MKCALENDAR` creates calendar; `resourcetype` includes `calendar`; `supported-calendar-component-set` present | 201 | `5.2-mkcalendar-creates` |
| 5.3 | N | `MKCALENDAR` with invalid XML body | 400 | `5.3-mkcalendar-invalid-xml-400` |
| 5.4 | N | `MKCALENDAR` where parent is not a calendar home | 403/409 | `5.4-mkcalendar-wrong-parent` |
| 5.5 | N | `MKCALENDAR` on existing calendar path | 405 | `5.5-mkcalendar-existing-405` |
| 5.6 | P | `supported-calendar-data` lists content types (text/calendar; charset, version 2.0) | 207 | `5.6-supported-calendar-data` |
| 5.7 | P | `supported-calendar-component-set` includes at least VEVENT for a basic calendar | 207 containing VEVENT | `5.7-component-set-has-vevent` |
| 5.7a | P | `calendar-user-address-set` on the principal lists mailto: URIs used for scheduling | 207 | `5.7a-calendar-user-address-set` |
| 5.7b | P | `MKCALENDAR` with request body setting `supported-calendar-component-set` (VEVENT+VTODO) and `displayname` | 201, props set | `5.7b-mkcalendar-sets-props` |
| 5.7c | N | `MKCALENDAR` body requesting a component type the server cannot support | 403 | `5.7c-mkcalendar-unsupported-comp` |
| 5.7d | N | `PUT` event with DTSTART outside advertised `min-date-time`/`max-date-time` | 403 | `5.7d-put-event-outside-date-range` |
| 5.7e | N | Recurring event whose expansion exceeds `max-instances` in a calendar-query | 403/507 per server | `5.7e-recurring-exceeds-max-instances` |
| 5.8 | P | `calendar-timezone` property returns valid VTIMEZONE iCalendar | 207 | `5.8-calendar-timezone` |
| 5.9 | P | `min-date-time`/`max-date-time`/`max-resource-size`/`max-instances` advertised | 207 | `5.9-limit-properties` |
| 5.10 | N | `PUT` calendar object with `Content-Type: text/plain` into calendar | 415 | `5.10-put-text-plain-415` |
| 5.11 | P | `PUT` valid VEVENT `text/calendar; charset=utf-8` → 201 with ETag | 201 | `5.11-put-valid-event-201` |
| 5.12 | N | `PUT` invalid iCalendar (RFC 5545 violation, e.g. missing DTSTAMP/UID, bad date format) | 400/403/415 | `5.12-put-invalid-ical` |
| 5.13 | N | `PUT` VTODO into calendar supporting only VEVENT (per supported-calendar-component-set) | 403/415 | `5.13-put-vtodo-vevent-only-403` |
| 5.14 | P | `GET` calendar object returns equivalent unfolded content lines rather than requiring lexical storage; the full semantic/folding/binary matrix is implemented in 19e.12a | 200 with equivalent unfolded content lines | `5.14-get-object-exact-bytes` |
| 5.15 | P | `calendar-data` property in PROPFIND returns the iCalendar | 207 | `5.15-propfind-calendar-data` |
| 5.16 | N | `PROPFIND` requesting `calendar-data` with invalid `calendar-data` XML element (bad time-range) | 400 | `5.16-propfind-calendar-data-bad-timerange` |

### 5b. CalDAV REPORTs
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.17 | P | `REPORT calendar-query` with `comp-filter` VEVENT, no time-range → all VEVENTs | 207 multistatus with hrefs+calendar-data | `5.17-calendar-query-all-vevents` |
| 5.18 | P | `calendar-query` with `time-range` start/end filters correctly (boundary events included/excluded per RFC 4791 §9.9 overlap rules) | 207 | `5.18-calendar-query-time-range` |
| 5.19 | N | `calendar-query` with `time-range` where start > end | 400 | `5.19-time-range-start-gt-end-400` |
| 5.20 | N | `calendar-query` with non-standard property and parameter filters; supporting the optional filter skips the negative probe, while rejection requires `CALDAV:supported-filter`; broader matrix is roadmap 19d.10 | 403/409 with `CALDAV:supported-filter` when unsupported; actual status and SHOULD-level filter identification recorded | `5.20-prop-filter-unsupported` |
| 5.21 | N | `calendar-query` with a non-standard component filter; supporting the optional filter skips the negative probe, while rejection requires `CALDAV:supported-filter`; broader matrix is roadmap 19d.10 | 403/409 with `CALDAV:supported-filter` when unsupported; actual status recorded | `5.21-comp-filter-unsupported` |
| 5.23 | P | `calendar-multiget` with multiple hrefs returns all objects with calendar-data | 207 | `5.23-calendar-multiget` |
| 5.24 | N | `calendar-multiget` with href of non-calendar resource | 404/403 in propstat or response-level status | `5.24-multiget-non-calendar-href` |
| 5.25 | N | `calendar-multiget` with empty href list | 400 | `5.25-multiget-empty-hrefs-400` |
| 5.26 | P | `free-busy-query` for a time range returns VFREEBUSY with correct BUSY periods | 207 | `5.26-free-busy-query` |
| 5.27 | N | `free-busy-query` on an ordinary collection (RFC 4791 §7.10 allows it: succeeds only if advertised in `supported-report-set`, else 400/403/409) and on a calendar object resource (403) | see description | `5.27-free-busy-on-plain-collection` |
| 5.28 | N | `REPORT` with unknown report type on calendar | 400/403 | `5.28-unknown-report-400` |
| 5.29 | N | `REPORT calendar-query` with malformed XML | 400 | `5.29-report-malformed-xml-400` |
| 5.30 | P | `calendar-query` `expand`/`limit` on time-range with recurrence expansion (RFC 4791 §9.6.5) | 207, expanded instances | `5.30-query-expand-recurrence` |
| 5.30a | P | `calendar-query` `filter` with `test=\"anyof\"`/`\"allof\"` combining comp-filter and prop-filter | 207 | `5.30a-filter-anyof-allof` |
| 5.30b | P | `comp-filter` nesting: VEVENT containing VALARM is matched by nested `comp-filter` | 207 | `5.30b-nested-comp-filter-valarm` |
| 5.30c | P | `prop-filter` on a property with nested `time-range` (e.g. inside VEVENT) | 207 | `5.30c-prop-filter-nested-time-range` |
| 5.30d | N | `calendar-query` `filter` with both `comp-filter` and `prop-filter` at the same level | 400 | `5.30d-comp-and-prop-filter-same-level-400` |
| 5.30e | P | `POST` to a calendar collection with `text/calendar` body (advertised via `Accept-Post`) adds a member with server-assigned href | 201 + Location | `5.30e-post-add-member` |
| 5.30f | N | `POST` to a calendar collection when `Accept-Post` does not allow `text/calendar` | 405/415 | `5.30f-post-not-allowed-405` |
| 5.30g | P | `free-busy-query` result `VFREEBUSY` `FBTYPE` reflects event transparency (BUSY vs BUSY-TENTATIVE vs BUSY-UNAVAILABLE) | 207 | `5.30g-free-busy-fbtype` |

### 5c. Calendar object lifecycle
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.31 | P | `PUT` new event, `GET` with ETag, conditional `PUT` with `If-Match` | 201/200/204 | `5.31-put-get-conditional-put` |
| 5.32 | P | `DELETE` calendar object → 204 | 204 | `5.32-delete-object-204` |
| 5.33 | N | `DELETE` non-existent object | 404 | `5.33-delete-nonexistent-object-404` |
| 5.34 | P | `COPY`/`MOVE` calendar object within/between calendars; UID preserved, href changes | 201 | `5.34-copy-move-between-calendars` |
| 5.35 | N | `MOVE` event to address book collection | 403/409 | `5.35-move-event-to-addressbook` |
| 5.36 | N | Multiple component types (VEVENT+VTODO), or an iCalendar METHOD property, in one calendar resource via `PUT`; verify no object is stored | 403/409 with `CALDAV:valid-calendar-object-resource` | `5.36-multi-component-resource` |
| 5.37 | N | `PUT` resource with VEVENT but `method` mismatch / wrong charset | 415 | `5.37-put-wrong-charset-415` |
| 5.38 | N | Two objects with the same UID at different hrefs in one calendar; verify the original is unchanged and the conflicting href observation | 403/409 with `CALDAV:no-uid-conflict`; no new object; conflicting href is SHOULD-level | `5.38-duplicate-uid` |
| 5.39 | N | `calendar-query` REPORT on an ordinary collection (RFC 4791 §7: servers MAY support it there; success requires `supported-report-set` to list it, else 400/403/409) | see description | `5.39-calendar-query-on-plain-collection` |
| 5.40 | N | `free-busy-query` with `time-range` start > end | 400 | `5.40-free-busy-start-gt-end-400` |
| 5.41 | P | `calendar-data` with `limit-recurrence-set` (RFC 4791 §9.6.5) | 207 | `5.41-calendar-data-limit-recurrence-set` |
| 5.42 | N | `PUT` with `text/calendar; version=1.0` (version not in supported-calendar-data) | 415 | `5.42-put-version-1-0-415` |
| 5.43 | N | `calendar-query` `filter` containing neither `comp-filter` nor `prop-filter` | 400 | `5.43-empty-filter-400` |
| 5.44 | P | `time-range` on a VTODO without DTSTART matches on DUE (RFC 4791 §9.9) | 207 | `5.44-vtodo-due-time-range` |
| 5.45 | N | `MKCALENDAR` body whose `resourcetype` lacks `calendar`: refuse, or create a collection whose resourcetype still has `calendar` (RFC 4791 §5.3.1 postcondition) | 400/403 or 201 with calendar resourcetype | `5.45-mkcalendar-no-calendar-resourcetype-400` |
| 5.46 | P | `calendar-timezone` settable via PROPPATCH and readable back via PROPFIND | 207 | `5.46-calendar-timezone-proppatch` |
| 5.47 | N | PROPPATCH attempting to change `supported-calendar-component-set` (protected property) | 403 propstat | `5.47-proppatch-protected-component-set` |

### 5d. Collations and text-match (RFC 4791 §7.5, RFC 4790, RFC 5051)
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.48 | P | `PROPFIND` for `CALDAV:supported-collation-set` on a calendar collection | 207 listing at least one collation | `5.48-supported-collation-set` |
| 5.49 | P | `calendar-query` `text-match` with `collation="i;ascii-casemap"` matches a differing US-ASCII case | 207 with the event | `5.49-text-match-ascii-casemap` |
| 5.50 | P | `text-match` with `collation="i;unicode-casemap"` folds non-ASCII case (Ä vs ä) — only if advertised | 207 with the event | `5.50-text-match-unicode-casemap` |
| 5.51 | P | `text-match` with `collation="i;octet"` is byte-exact: a case difference does not match | 207 without the event | `5.51-text-match-i-octet-byte-exact` |
| 5.52 | P | `text-match` without a `collation` attribute uses the default `i;ascii-casemap` collation (RFC 4791 §9.7.5) | 207 with the event | `5.52-text-match-default-collation` |
| 5.53 | N | `text-match` with a non-wildcard collation not listed in `supported-collation-set` | 403/409 with `CALDAV:supported-collation`; actual status recorded | `5.53-text-match-unsupported-collation` |

### 5e. Partial calendar-data (RFC 4791 §9.6)
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.54 | P | `calendar-query` with `<allprop/>` returns every property of the matched components | 207, all props present | `5.54-calendar-data-allprop` |
| 5.55 | P | `<comp name="VEVENT"><prop name="SUMMARY"/><prop name="DTSTART"/></comp>` returns only the requested props | 207, SUMMARY+DTSTART present, DESCRIPTION absent | `5.55-calendar-data-partial-comp-prop` |
| 5.56 | P | `<allcomp/>` includes nested sub-components (VALARM inside VEVENT) | 207 with VALARM | `5.56-calendar-data-allcomp-valarm` |
| 5.57 | P | partial `calendar-data` selection in `calendar-multiget` | 207, only requested props | `5.57-multiget-partial-calendar-data` |
| 5.58 | N | `prop` directly under `calendar-data` (not inside `comp`) | 400 | `5.58-prop-directly-under-calendar-data-400` |
| 5.59 | P | `expand` combined with `comp`/`prop` selection (RFC 4791 §9.6 DTD) returns expanded instances with only the selected properties | 207, expanded + partial props | `5.59-expand-with-comp-prop-selection` |
| 5.60 | N | `expand` with non-UTC `start` or `end` ≤ `start` (RFC 4791 §9.6.5) | 400 | `5.60-expand-invalid-range-400` |
| 5.61 | N | `limit-recurrence-set` with `end` ≤ `start` or non-UTC (RFC 4791 §9.6.6) | 400 | `5.61-limit-recurrence-set-invalid-range-400` |

### 5f. Free-busy aggregation (RFC 4791 §7.10)
Per RFC 4791 §7.10 only opaque VEVENTs and VFREEBUSY components are considered, and the `FBTYPE` value SHOULD be derived from the TRANSP/STATUS table (`STATUS:CANCELLED` → FREE, `STATUS:TENTATIVE` → BUSY-TENTATIVE).

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 5.62 | P | event with `TRANSP:TRANSPARENT` produces no BUSY period in `free-busy-query` | 200, no FREEBUSY overlapping it | `5.62-free-busy-transparent-no-busy` |
| 5.63 | P | event with `STATUS:TENTATIVE` is reported as `FBTYPE:BUSY-TENTATIVE` per the §7.10 TRANSP/STATUS table | 200 with BUSY-TENTATIVE | `5.63-free-busy-tentative-busy-tentative` |
| 5.64 | P | event with `STATUS:CANCELLED` produces no busy time (CANCELLED maps to FREE in §7.10) | 200, no FREEBUSY | `5.64-free-busy-cancelled-no-busy` |
| 5.65 | P | FREEBUSY periods match the event window (UTC) exactly | 200 with the matching period | `5.65-free-busy-period-matches-window` |
| 5.66 | N | `free-busy-query` without `time-range` | 400 (RFC 4791 §7.10: body MUST contain exactly one `CALDAV:time-range`) | `5.66-free-busy-query-no-time-range-400` |

---

## 8. CardDAV (RFC 6352) — runs if `addressbook` in `DAV` and `addressbook-home-set` found

### 8a. Address book discovery & creation
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 8.1 | P | `PROPFIND` addressbook-home-set lists collections with resourcetype `addressbook` | 207 | `8.1-propfind-home-lists-addressbooks` |
| 8.2 | P | Create address book via `MKCOL` with resourcetype body (RFC 6352 §5.1) | 201 | `8.2-mkcol-addressbook-201` |
| 8.3 | N | `MKCOL` addressbook with malformed XML | 400 | `8.3-mkcol-addressbook-malformed-400` |
| 8.4 | N | `MKCOL` addressbook on existing path | 405 | `8.4-mkcol-addressbook-existing-405` |
| 8.5 | P | `supported-address-data` lists `text/vcard` version 3.0/4.0 (RFC 2426/6350) | 207 | `8.5-supported-address-data` |
| 8.6 | N | `PUT` vCard with `Content-Type: text/plain` | 415 | `8.6-put-text-plain-415` |
| 8.7 | P | `PUT` valid vCard 3.0 (`text/vcard; charset=utf-8; version=3.0`) | 201 | `8.7-put-valid-vcard-201` |
| 8.8 | N | `PUT` malformed vCard (missing FN/VERSION per RFC 2426/6350) | 400/403/415 | `8.8-put-malformed-vcard` |
| 8.9 | N | `PUT` vCard version not in supported-address-data (e.g. 4.0 when only 3.0) | 415 | `8.9-put-unsupported-vcard-version-415` |
| 8.10 | P | `GET` vCard returns equivalent unfolded content lines rather than requiring lexical storage; full semantic/folding/binary coverage is implemented in 19e.12b | 200 with equivalent unfolded content lines | `8.10-get-vcard-exact-bytes` |
| 8.11 | P | `address-data` property returns vCard | 207 | `8.11-propfind-address-data` |
| 8.11a | P | `addressbook-description` property on address book collection (set via MKCOL body, readable via PROPFIND) | 201/207 | `8.11a-addressbook-description` |
| 8.11b | N | `PUT` vCard exceeding address book `max-resource-size` | 413/403 | `8.11b-put-oversized-vcard` |
| 8.11c | P | `PUT`/`GET` vCard 3.0 with a binary PHOTO; current probe compares unfolded content lines, while decoded-binary and version-correct folding coverage is implemented in 19e.12b | 201/200 with equivalent unfolded content lines | `8.11c-photo-binary-roundtrip` |

### 8b. CardDAV REPORTs
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 8.12 | P | `addressbook-query` with `prop-filter` on `FN`/`EMAIL` matches correctly (text match, `is-not-defined`, `param-filter`) | 207 | `8.12-addressbook-query-prop-filter` |
| 8.13 | N | `addressbook-query` with `prop-filter` on unknown property | 400 | `8.13-prop-filter-unknown-400` |
| 8.14 | N | `addressbook-query` with `test=\"anyof\"`/`\"allof\"` malformed | 400 | `8.14-malformed-test-attr-400` |
| 8.15 | P | `addressbook-multiget` with hrefs returns address-data | 207 | `8.15-addressbook-multiget` |
| 8.16 | N | `addressbook-multiget` with non-addressbook href | 404/403 in propstat or response-level status | `8.16-multiget-non-addressbook-href` |
| 8.17 | P | `addressbook-query` with `limit`: the server MAY return the complete result, or truncate without duplicates and respect the client limit | 207 complete result, or partial result with request-URI 507; truncation metadata is SHOULD-level | `8.17-query-limit-exceeded` |
| 8.18 | N | `REPORT` unknown type on addressbook | 400/403 | `8.18-unknown-report-400` |
| 8.19 | P | `addressbook-query` with `filter` matching subset returns only matching cards | 207 | `8.19-query-filter-subset` |

### 8c. Address book object lifecycle
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 8.20 | P | `PUT`/`GET`/conditional `PUT` with ETags | 201/200/204/412 | `8.20-put-get-conditional-put` |
| 8.21 | P | `DELETE` card → 204 | 204 | `8.21-delete-card-204` |
| 8.22 | N | `DELETE` missing card | 404 | `8.22-delete-missing-card-404` |
| 8.23 | P | `COPY`/`MOVE` card between address books; UID preserved | 201 | `8.23-copy-move-between-addressbooks` |
| 8.24 | N | `MOVE` card into calendar collection | 403/409 | `8.24-move-card-into-calendar` |
| 8.25 | N | Duplicate vCard UID at another href, multiple vCards in one resource, and UID-changing overwrite; verify prior data remains unchanged | Non-2xx with `CARDDAV:no-uid-conflict` or `valid-address-data`; actual status recorded | `8.25-duplicate-uid` |
| 8.26 | N | `addressbook-query` REPORT on an ordinary collection (success requires `supported-report-set` to list it, else 400/403/409) | see description | `8.26-query-on-plain-collection` |
| 8.27 | N | `addressbook-multiget` with empty href list | 400 | `8.27-multiget-empty-hrefs-400` |
| 8.28 | N | `addressbook-query` `param-filter` on a property that takes no parameters | 400 or empty result (documented) | `8.28-param-filter-parameterless` |
| 8.29 | N | vCard body `VERSION` disagrees with the `Content-Type` version parameter | 415/400 | `8.29-version-mismatch` |

### 8d. CardDAV collations (RFC 6352 §8.3, RFC 4790)
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 8.30 | P | `PROPFIND` for `supported-collation-set` on an address book | 207 listing at least one collation | `8.30-supported-collation-set` |
| 8.31 | P | `addressbook-query` `text-match` with an advertised collation matches case-insensitively | 207 with the card | `8.31-text-match-advertised-collation` |
| 8.32 | N | `addressbook-query` `text-match` with a non-wildcard unsupported collation | Non-2xx with `CARDDAV:supported-collation`; actual status recorded | `8.32-text-match-unsupported-collation` |

---

## 10. iCalendar / vCard payload validation (RFC 5545 / RFC 2426 / RFC 6350)

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 10.1 | P | Valid VEVENT/VTODO/VJOURNAL round-trip: PUT → PROPFIND calendar-data identical | 207 | `10.1-vevent-vtodo-vjournal-roundtrip` |
| 10.2 | N | iCalendar with missing required props (UID, DTSTAMP in VEVENT) | 400/403 | `10.2-missing-required-props` |
| 10.3 | N | iCalendar with invalid DATE-TIME (bad format) | 400/403 | `10.3-invalid-datetime` |
| 10.4 | N | iCalendar with VALARM outside component / invalid nesting | 400/403 | `10.4-valarm-top-level` |
| 10.5 | P | iCalendar with RECURRENCE-ID but no master is accepted; normal and expanded queries return exactly the represented override instance | 2xx PUT and 207 with exactly one represented instance | `10.5-orphan-recurrence-id-accepted` |
| 10.6 | P | Recurring event expansion via calendar-query expand | 207 | `10.6-recurring-expand` |
| 10.7 | P | Valid vCard 3.0 and 4.0 round-trip | 207 | `10.7-vcard-30-40-roundtrip` |
| 10.8 | N | vCard missing VERSION or FN | 400/403 | `10.8-vcard-missing-version-fn` |
| 10.9 | N | vCard with invalid EMAIL/PROP value type | 400/403 | `10.9-vcard-invalid-email` |
| 10.10 | N | Oversized resource beyond `max-resource-size` | 413/403 | `10.10-oversized-resource` |
| 10.11 | N | iCalendar/vCard payload with bare LF line endings instead of CRLF (RFC 5545 §3.1 / RFC 6350 §3.3) | 400/403 | `10.11-bare-lf-rejected` |
| 10.12 | N | iCalendar content line exceeding 75 octets; accepted output receives only a SHOULD-level folding note, while semantic/folding matrix is implemented in 19e.12a and malformed-input coverage remains in 19e.13 | Acceptance or rejection recorded; server folding is SHOULD-level | `10.12-long-line-unfolded` |
| 10.13 | P | VALARM nested inside VEVENT round-trips; invalid component nesting (VALARM at top level) | 201 vs 400/403 | `10.13-valarm-nested-roundtrip` |
| 10.14 | N | Different UIDs in same-type components, duplicate UID in one resource, and UID-changing overwrite; remaining date/recurrence constraints are in roadmap 19e.10 | 403/409 with `valid-calendar-object-resource` or `no-uid-conflict`; prior data unchanged | `10.14-duplicate-uid-in-resource` |
| 10.15 | P | iCalendar with VTIMEZONE referenced by DTSTART;TZOID round-trips | 207 | `10.15-vtimezone-tzoid-roundtrip` |
| 10.16 | P | All-day event (`DTSTART;VALUE=DATE`) round-trips; time-range query boundary includes/excludes correctly | 207 | `10.16-all-day-event` |
| 10.17 | P | Recurrence with RRULE + RDATE + EXDATE round-trips; `expand` shows exactly the expected instances | 207 | `10.17-rrule-rdate-exdate-expand` |
| 10.18 | N | iCalendar with malformed `DURATION` value (not ISO-8601 duration) | 400/403 | `10.18-malformed-duration` |
| 10.19 | N | Content line with invalid property-name characters | 400/403 | `10.19-invalid-prop-name` |
## 11. Cross-feature / robustness

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 11.1 | N | XXE attempt in PROPFIND/REPORT XML body (external entity) — must not resolve | 400, no leak | `11.1-xxe-external-entity` |
| 11.2 | N | Billion-laughs entity expansion in XML body | 400, no hang | `11.2-billion-laughs-entity-expansion` |
| 11.3 | N | Extremely deep `Depth` header / huge multistatus request | 400/414/413 | `11.3-oversized-request-and-bogus-depth` |
| 11.5 | N | Path traversal attempt (`../`) in URL path | 400/403/404 | `11.5-path-traversal` |
| 11.7 | N | `Content-Type` with unsupported charset on calendar PUT | 415 | `11.7-unsupported-charset` |
| 11.9 | N | Request with conflicting `Content-Length` and `Transfer-Encoding: chunked` | 400 | `11.9-conflicting-content-length-and-chunked` |
| 11.4 | P | Unicode (UTF-8) display names, event summaries with emoji round-trip | 207 | `11.4-unicode-roundtrip` |
| 11.8 | P | HEAD request on calendar object | 200 with headers, no body | `11.8-head-on-calendar-object` |
| 11.12 | P | `PROPFIND` Depth: 1 on a collection containing a calendar object lists the object href (mixed content) | 207 | `11.12-propfind-depth1-mixed-content` |
| 11.6 | P | Concurrent PUTs to same resource with If-Match — exactly one wins | one 204, rest 412 | `11.6-concurrent-if-match-put` |
| 11.10 | P | Well-known CalDAV/CardDAV URIs redirect to HTTP(S) DAV endpoints; unauthenticated 401 is followed by an authenticated retry, same-origin targets are validated, and cross-origin targets are recorded without forwarding credentials | Valid redirect and authenticated discovery for same-origin targets | `11.10-well-known-uris` |
| 11.11 | N | Header/response injection: `PROPPATCH` a property value containing CRLF → rejected (400/403) and never reflected raw in later responses | 400/403, no raw CRLF | `11.11-crlf-property-injection` |
| 11.13 | N | `/.well-known` redirect loop (A→B→A) — client stops after max redirects, no hang | ≤10 hops, then error | `11.13-redirect-loop-no-hang` |

## 16. HTTP-level RFC behaviors (always runs)

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 16.1 | P | RFC 5397: `current-user-principal` available via PROPFIND on any protected resource, not only the root | 207 | `16.1-current-user-principal-on-any-resource` |
| 16.2 | P | RFC 8288: responses that carry links include well-formed `Link` headers (`<uri>; rel="..."`) where applicable | valid Link header | `16.2-well-formed-link-headers` |
| 16.3 | N | `Link` header with malformed syntax (missing `<>` or rel) — server must not crash; response still valid | valid response | `16.3-malformed-link-request-header` |
| 16.4 | P | RFC 9110: error responses (4xx/5xx) include a human-readable body and correct `Content-Type` | per status | `16.4-error-responses-have-body-and-content-type` |
| 16.5 | N | Request with `Expect: 100-continue` and invalid body → 417 or 400, connection handled safely | 400/417 | `16.5-expect-100-continue-invalid-body` |

## 15. Content-negotiation data formats

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 15.1 | P | RFC 7265 jCal: `GET`/`REPORT` calendar-data with `Accept: application/calendar+json` returns valid jCal (array form, `["vcalendar",…]`); structured semantic coverage is implemented in 19e.19a | 200/207 (if supported) | `15.1-jcal-get` |
| 15.2 | N | jCal response must round-trip to the same iCalendar when converted back; structured values and extensions are strictly checked in 19e.19a | equal semantic content | `15.2-jcal-roundtrip` |
| 15.3 | P | RFC 6351 xCard: `Accept: application/vcard+xml` (or `application/xml`) returns well-formed xCard | 200 (if supported) | `15.3-xcard-get` |
| 15.4 | N | `Accept` with only unsupported media types on a calendar resource | 406 | `15.4-accept-unsupported-media-type` |
| 15.5 | N | `PUT` with `Content-Type: application/calendar+json` when server only advertises `text/calendar` | 415 | `15.5-put-jcal-unsupported` |

## 9. Collection synchronization (RFC 6578) — runs if `sync-collection` in `DAV`

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 9.1 | P | Initial `REPORT sync-collection` with empty `sync-token` returns all members + new sync-token | 207 | `9.1-initial-sync-collection` |
| 9.2 | P | After adding/modifying/deleting objects, sync with old token returns only changes with correct `status` (200/404 per member) | 207 | `9.2-incremental-sync-changes` |
| 9.3 | N | Sync with an invalid/garbage sync-token | Non-2xx with `DAV:valid-sync-token`; actual status recorded | `9.3-garbage-sync-token` |
| 9.4 | P | `sync-collection` with `limit` returns partial results and a continuation token, or fails when the server cannot honor the limit | 207 continuation with request-URI 507, or actual non-2xx with `number-of-matches-within-limits` | `9.4-sync-collection-limit` |
| 9.5 | N | `sync-collection` on non-collection resource | 403/409 | `9.5-sync-on-non-collection` |
| 9.6 | N | `sync-collection` with malformed XML | 400 | `9.6-sync-malformed-xml` |
| 9.7 | P | Sync on calendar/addressbook collections includes calendar-data/address-data changes | 207 | `9.7-sync-includes-calendar-data` |
| 9.8 | N | Sync-token from another collection used on this collection | Non-2xx with `DAV:valid-sync-token`; actual status recorded | `9.8-sync-token-from-other-collection` |
| 9.9 | P | `PROPFIND` for `DAV:sync-token` property on a collection returns the current token (usable for sync-collection) | 207 | `9.9-propfind-sync-token` |
| 9.10 | N | `sync-collection` with HTTP `Depth: 1` or `infinity`, plus a default-Depth control | 400 for each nonzero HTTP Depth (RFC 6578 defines only HTTP Depth 0; `sync-level` separately accepts `1` and `infinite`); 207 with valid response shapes for the control | `9.10-sync-depth-infinity` |
| 9.11 | P | Sync after deleting a member reports it with 404 status in multistatus | 207 | `9.11-sync-deleted-member-404` |
| 9.12 | N | `sync-collection` with invalid `sync-level` values and a valid `infinite` control | Non-2xx for invalid values with actual status recorded; 207 for `infinite` | `9.12-sync-level-invalid` |
| 9.13 | N | Sync with an expired/invalidated old sync-token | Non-2xx with `DAV:valid-sync-token`; actual status recorded rather than assuming 410 | `9.13-expired-sync-token` |

## 4. DeltaV versioning (RFC 3253) — runs if `version-control`/`checkout`/`checkin` in `DAV`

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 4.1 | P | `VERSION-CONTROL` on a resource; `PROPFIND` shows `version-controlled` / `checked-in` | 207 | `4.1-version-control-resourcetype` |
| 4.2 | P | `CHECKOUT` → `PUT` new content → `CHECKIN` creates new version; `REPORT version-tree` lists versions | 200/201 | `4.2-checkout-put-checkin-version-tree` |
| 4.3 | N | `PUT` on a checked-in version-controlled resource without the required CHECKOUT state | Applicable wrong-state status and precondition; content and history unchanged | `4.3-put-on-checked-in-precondition` |
| 4.4 | P | `REPORT` with `DAV:version-tree`, `DAV:expand-property`, `DAV:version-controlled-configuration`... use defined REPORTs (`version-tree`, `version-controlled-configuration` is a resource) | 207 | `4.4-version-tree-expand-property` |
| 4.5 | N | `CHECKIN` on non-checked-out resource | 409 | `4.5-checkin-not-checked-out` |
| 4.6 | P | `UNCHECKOUT` restores content and dead properties, checked-in/checked-out state, cache metadata, and the complete version-tree href set; exact subgraph REPORTs remain in roadmap 19c.12 | 200/204 with prior content, properties, state, and version tree restored | `4.6-uncheckout-reverts` |
| 4.7 | P | `MKWORKSPACE` creates workspace; `UPDATE`/`MERGE` basics | 201/207 | `4.7-mkworkspace` |
| 4.8 | N | `MKWORKSPACE` with invalid body | 400 | `4.8-mkworkspace-invalid-body` |
| 4.9 | N | `REPORT` with unknown report name | 400/403 | `4.9-unknown-report` |
| 4.10 | P | `LABEL`/`DELETE` on versions per supported-report-set | per report set | `4.10-label-version` |
| 4.11 | N | `REPORT version-tree` on a non-version-controlled resource | 403 | `4.11-version-tree-on-non-vc-resource` |
| 4.12 | N | Feature-gated CHECKOUT of a version-controlled collection followed by a repeated CHECKOUT; the complete wrong-state matrix remains in roadmap 19c.9 | First CHECKOUT 200/204 with `Cache-Control: no-cache`; repeat 403/409 with `must-be-checked-in` | `4.12-checkout-on-collection` |

## 12. Optional WebDAV extensions — each runs only if advertised in `DAV` / `Allow`

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 12.1 | P | RFC 4331 quota properties use arbitrary-precision nonnegative values, required/optional presence, and repeatability observations; accounting across writes remains in roadmap 19g.1 | 207 with valid values; unlimited quota and SHOULD-level observations recorded | `12.1-quota-properties` |
| 12.2 | N | Protected quota PROPPATCH and bounded quota exhaustion; method-specific rollback/partial-success coverage remains in roadmap 19g.2 | 207 failing propstats or high-level 4xx for protected properties, with values unchanged and no quota excess; actual exhaustion status recorded | `12.2-put-exceeding-quota` |
| 12.3 | P | RFC 5842 bindings: `BIND` creates a second URI for one resource; both GETs return identical content | 201 (if `bind` in DAV) | `12.3-bind-second-uri` |
| 12.4 | P | `UNBIND` removes one binding; other still works | 200/204 | `12.4-unbind-keeps-original` |
| 12.5 | N | `BIND` creating a loop / binding into own descendant | 403/409 | `12.5-bind-loop-rejected` |
| 12.6 | P | RFC 3648 `ORDERPATCH` with valid `segment`, `DAV:custom`, `first`, and exact resulting member order; remaining positions/Position-header rules are in roadmap 19g.5/19g.5a/19g.5b | 200/207 with `DAV:custom` and exact order | `12.6-orderpatch-custom-ordering` |
| 12.7 | N | `ORDERPATCH` with a member href not in the collection; verify response-specific failure and atomic order preservation | 207 with `segment-must-identify-member`, a failing response, and unchanged order | `12.7-orderpatch-unknown-member` |
| 12.8 | P | Actual RFC 4437 `MKREDIRECTREF` creates a temporary relative redirect reference; verify properties, resolved target, 302 `Location`, and `Redirect-Ref`; remaining matrix is roadmap 19g.7 | 201, correct reference properties, and 302 headers | `12.8-mkredirectref-temporary` |
| 12.9 | P | Basic RFC 7953 VAVAILABILITY creation and `calendar-availability` property probe; cardinality, complexity, ACL, priority/time-range/overlay, and privacy coverage remains in roadmap 19g.9–19g.10a | 201/207 when VAVAILABILITY is supported | `12.9-vaailability-property` |

## 13. WebDAV SEARCH / DASL (RFC 5323) — runs if `DAV:basicsearch` appears in the `DASL` header (RFC 5323 §4.1)

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 13.1 | P | `PROPFIND` for `DAV:supported-query-grammar-set` on a collection | 207 | `13.1-supported-query-grammar-set` |
| 13.2 | P | `SEARCH` `DAV:basicsearch` with `DAV:eq` on `displayname` → only matching resources | 207 | `13.2-basicsearch-eq-displayname` |
| 13.3 | P | `DAV:and` / `DAV:or` / `DAV:not` combinations of `DAV:eq`/`DAV:gt`/`DAV:lt`/`DAV:lte`/`DAV:gte` on `getlastmodified`, `getcontentlength` | 207, correct result set | `13.3-basicsearch-boolean-and-range` |
| 13.4 | P | `DAV:like` (SQL LIKE with `%`/`_`) and `DAV:contains` on string dead properties | 207 | `13.4-basicsearch-like-contains` |
| 13.5 | P | `DAV:is-defined` on an optional property | 207 | `13.5-basicsearch-is-defined` |
| 13.6 | P | `DAV:order-by` with `ascending`/`descending` and `caseless="yes"` | 207, ordered hrefs | `13.6-basicsearch-order-by` |
| 13.7 | P | `DAV:limit`/`nresults` in basicsearch with parsed result and truncation shapes; ordered highest-result and invalid-value matrices remain in roadmap 19f.8/19f.8b | 207 complete result, or ordered partial result with search-arbiter 507 and no duplicates | `13.7-basicsearch-limit` |
| 13.8 | P | `DAV:select` limiting returned properties (`DAV:prop` vs `DAV:allprop`) | 207 | `13.8-basicsearch-select-props` |
| 13.9 | N | `SEARCH` with an unsupported grammar (not in supported-query-grammar-set) | 400/403/422 | `13.9-unsupported-grammar` |
| 13.10 | N | `basicsearch` with malformed `where` (unknown operator, unbalanced and/or) | 400 | `13.10-basicsearch-malformed-where` |
| 13.11 | N | `basicsearch` `select` requesting a property on a resource type that doesn't have it | 404 propstat / 207 | `13.11-basicsearch-undefined-prop` |
| 13.12 | N | `SEARCH` on a non-collection resource resource | 403/409 | `13.12-search-on-non-collection` |
| 13.13 | P | Search on a calendar collection combining DASL `where` with results usable by `calendar-multiget` hrefs | 207 | `13.13-search-then-multiget` |
| 13.14 | N | `basicsearch` `DAV:literal` containing quotes / SQL metacharacters — no 5xx, no error leak | 207 or 400 | `13.14-basicsearch-literal-metachars` |

### 13a. Apple principal property search — runs if `calendarserver-principal-property-search` in `DAV`

The base `principal-property-search` REPORT is RFC 3744; the
`calendarserver-principal-property-search` DAV token and the
`CS:email-address-set` property are Apple's extension (Apple CalendarServer
and sabre/dav ≥ 1.7.2).

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 13a.1 | P | `PROPFIND` own principal → `CS:email-address-set` present with ≥1 `mailto:` href | 207 | `13a.1-email-address-set` |
| 13a.2 | P | `principal-property-search` REPORT matching own `CS:email-address-set` → own principal href in the response | 207 + href | `13a.2-pps-email-address-set` |
| 13a.3 | P | `principal-property-search` REPORT matching `DAV:displayname` → own principal href in the response | 207 + href | `13a.3-pps-displayname` |
| 13a.4 | N | `principal-property-search` REPORT with a malformed body or nonzero Depth | 400 | `13a.4-pps-malformed-400` |
| 13a.5 | N | search for an unknown email → 207 with an empty result set (not an error) | 207, empty | `13a.5-pps-unknown-email-empty` |
| 13a.6 | P | `principal-search-property-set` REPORT on the principals collection at Depth 0 and rejection at Depth 1 | valid property set at Depth 0; 400 at Depth 1 | `13a.6-principal-search-property-set` |

## 3. ACL (RFC 3744) — runs if `acl` in `DAV`

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 3.1 | P | `PROPFIND` for `supported-privilege-set`, `current-user-privilege-set`, `acl`, `acl-restrictions`, `owner`, `principal-collection-set` | 207 with properties | `3.1-acl-properties` |
| 3.2 | P | `ACL` method sets ACE granting another principal `read`; verify via `acl` property | 200 | `3.2-acl-method-grant-read` |
| 3.3 | N | `ACL` with ACE referencing unknown principal | 403/409 | `3.3-acl-unknown-principal` |
| 3.4 | N | `ACL` with malformed privilege (not in supported-privilege-set) | 400/403 | `3.4-acl-unknown-privilege` |
| 3.6 | P | `ACL REPORT` (DAV:acl-principal-prop-set etc. via `DAV:expand`) returns principals/privileges | 207 | `3.6-acl-principal-prop-set-report` |
| 3.7 | P | `principal-search-property-set` and `principal-property-search` at Depth 0, with both rejected at Depth 1 | valid Depth-0 responses; 400 for each Depth-1 report | `3.7-principal-property-search` |
| 3.11 | N | `ACL` request with invalid XML | 400 | `3.11-acl-invalid-xml` |
| 3.12 | P | `DAV:expand` multistatus expansion in ACL REPORT | 207 | `3.12-acl-report-expand` |
| 3.13 | P | `PROPFIND` principal properties: `principal-URL`, `alternate-URI-set`, `group-member-set`, `resourcetype` = `principal` | 207 | `3.13-principal-properties` |
| 3.14 | P | ACE ordering: `deny` ACE listed before `grant` ACE wins for that principal/privilege (RFC 3744 §5.1.1 evaluation order) | 403 despite later grant | `3.14-deny-before-grant-wins` |
| 3.15 | N | `ACL` setting an ACE with `inherited` element by a client | 403 | `3.15-acl-inherited-element-rejected` |
| 3.17 | N | Second user `PUT` into a collection after an explicit write deny; verify `need-privileges` or existence-hiding 404 and no created resource | 403 with resource href and lacking privilege, or 404 | `3.17-need-privileges` |
| 3.18 | P | `ACL REPORT` `DAV:acl` shows `inherited` ACEs from parent collections | 207 | `3.18-inherited-aces-visible` |
| 3.21 | P | ACE with pseudo-principals `DAV:all` / `DAV:authenticated` / `DAV:unauthenticated` applies as expected | per grant | `3.21-pseudo-principals` |
| 3.23 | P | `principal-match` with `principal-property` `DAV:owner` on an isolated collection containing one child whose owner is verified as the current principal | 207 with exactly that child, not the collection root, and the requested `resourcetype` | `3.23-principal-match-owner` |
| 3.24 | N | `principal-match` with `Depth: 1` and `Depth: infinity`; verify content, an exact dead-property value, and collection membership remain unchanged | 400 for each; no content, dead-property, or membership change | `3.24-principal-match-nonzero-depth-400` |
| 3.25 | P | `principal-match` with a custom `principal-property` containing `DAV:href` on two members, one identifying the current principal and one identifying a verified second-user principal | 207 with exactly the matching member and requested `resourcetype`; the nonmatching member and collection root are absent | `3.25-principal-match-nonmatch` |

## 17. Operational & practical HTTP surface (beyond the RFCs — each runs only if detected)

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 17.1 | P | Unauthenticated `GET /` returns an HTML login page directly (200, `text/html`) or redirects to it (302) | 200 + HTML or 302 | `17.1-unauthenticated-root-login-page` |
| 17.2 | P | Login form contains a CSRF token hidden field and posts to a same-origin URL | token present | `17.2-login-form-csrf-token` |
| 17.3 | P | `POST` login with valid credentials sets a session cookie (`Set-Cookie`, `HttpOnly`, `SameSite`) and redirects (303) | 303 + cookie | `17.3-login-sets-session-cookie` |
| 17.4 | N | `POST` login with wrong password → 401/403, no session cookie | 401/403 | `17.4-login-wrong-password` |
| 17.5 | N | `POST` login without the CSRF token → 403 | 403 | `17.5-login-without-csrf` |
| 17.6 | P | Authenticated `GET` of a UI page returns 200; session cookie required (request without it → redirect to login) | 200 / 303 | `17.6-ui-page-requires-session` |
| 17.7 | P | Logout invalidates the session; reuse of the old cookie → redirected to login | 303 then 303/401 | `17.7-logout-invalidates-session` |
| 17.8 | N | Session fixation: cookie value issued pre-login must change after login | cookie rotates | `17.8-session-cookie-rotates` |
| 17.9 | N | UI must not reflect raw input unescaped (stored/reflected XSS probe in a fixture displayname) | escaped output | `17.9-ui-xss-probe` |
| 17.10 | P | Auth matrix: each offered scheme works — Basic, Digest (RFC 7616), bearer token if advertised; wrong scheme → 401 with matching `WWW-Authenticate` | per scheme | `17.10-auth-matrix` |
| 17.11 | P | `Accept-Encoding: gzip` on a compressible response → `Content-Encoding: gzip`, decompresses to identical bytes | 200 + gzip | `17.11-gzip-content-encoding` |
| 17.12 | P | HTTP/2 via ALPN when TLS is used (h2 negotiated) — optional; record version in report | h2 or h1.1 (recorded) | `17.12-http2-alpn` |
| 17.13 | P | TLS certificate valid for the host (unless `-insecure`); minimum TLS 1.2 | valid cert | `17.13-tls-cert-valid` |
| 17.14 | N | TLS below 1.2 (if server accepts) is recorded as a finding | recorded | `17.14-tls-below-1-2-recorded` |
| 17.15 | P | `OPTIONS` advertises `Accept-Post` where POST is supported (inbox/outbox, calendar) with explicit content types | header present | `17.15-accept-post-header` |
| 17.16 | N | Excessive rapid requests → 429 with `Retry-After` (rate limiting) or all 2xx (record behavior) | 429+Retry-After or 2xx | `17.16-rate-limiting` |
| 17.17 | P | CORS: preflight `OPTIONS` with `Origin` returns sane `Access-Control-*` or no CORS headers — recorded, no crash | valid response | `17.17-cors-preflight` |
| 17.18 | N | `Server`/`X-Powered-By` version disclosure on errors — recorded as informational finding, not failure | recorded | `17.18-version-disclosure-recorded` |
| 17.19 | P | Well-known endpoints `/.well-known/caldav` and `/.well-known/carddav` redirect to HTTP(S) endpoints; same-origin targets receive authenticated discovery and cross-origin targets are recorded without credential forwarding | Valid redirect and authenticated discovery for same-origin targets; unauthenticated 401 challenge supported | `17.19-well-known-rfc6764` |
| 17.20 | N | Request smuggling probes: conflicting `Content-Length` values, `Transfer-Encoding` + `Content-Length` → rejected | 400 | `17.20-request-smuggling-dual-cl` |
| 17.21 | P | Session cookie carries the `Secure` flag when the server is reached over HTTPS | Secure present | `17.21-secure-cookie-flag` |

## 6. CalDAV scheduling (RFC 6638) — runs if `schedule-inbox-URL`/`schedule-outbox-URL` advertised

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 6.1 | P | `PROPFIND` inbox/outbox shows resourcetype `schedule-inbox`/`schedule-outbox` | 207 | `6.1-inbox-outbox-resourcetype` |
| 6.2 | P | Principal exposes `calendar-user-address-set` with at least one href | 207 | `6.2-calendar-user-address-set` |
| 6.3 | P | Optional general outbox POST interoperability probe for a valid iTIP REQUEST; this is not an RFC 6638 general scheduling entry point and unsupported profiles skip | 200/204 when the implementation-specific profile is accepted | `6.3-post-itip-request-outbox` |
| 6.4 | N | Malformed iTIP body submitted to the free-busy outbox POST entry point | 400 with `CALDAV:valid-scheduling-message` | `6.4-post-malformed-itip` |
| 6.5 | N | Otherwise valid VFREEBUSY REQUEST submitted to outbox with `Content-Type: text/plain` | 403/409 with `CALDAV:supported-calendar-data`; actual status recorded | `6.5-post-text-plain-to-outbox` |
| 6.6 | P | free/busy via `free-busy-query` reflects scheduled events | 207 | `6.6-free-busy-query-reflects-events` |
| 6.7 | N | Free-busy outbox POST with `METHOD:CANCEL` and VFREEBUSY instead of the required REQUEST | 400 with `CALDAV:valid-scheduling-message` | `6.7-invalid-itip-method-semantics` |
| 6.8 | P | `schedule-calendar-transp` (opaque/transparent) when defined; absent means opaque (RFC 6638 §9.1) | 207 | `6.8-schedule-calendar-transp` |
| 6.9 | N | Free-busy VFREEBUSY REQUEST posted to outbox with an ORGANIZER that is not the outbox owner | 403 with `CALDAV:valid-organizer` | `6.9-organizer-not-owner-403` |
| 6.10 | P | Inbox `calendar-query` with `comp-filter` on scheduling object resources | 207 | `6.10-inbox-calendar-query` |
| 6.11 | P | `OPTIONS` on outbox: `Allow` includes `POST` | 200/204 | `6.11-outbox-allows-post` |
| 6.12 | P | Optional general outbox POST interoperability probes for REQUEST, REPLY, and CANCEL; actual RFC 6638 implicit-entry-point coverage is implemented in case 19e.16 | 200/204 when the implementation-specific profile is accepted; unsupported profiles skip | `6.12-request-reply-cancel-sequence` |
| 6.13 | N | Free-busy outbox POST with `METHOD:COUNTER` and an otherwise well-formed VFREEBUSY component | 400 with `CALDAV:valid-scheduling-message` | `6.13-counter-method-mismatch` |
| 6.14 | P | Free-busy POST with valid and unknown recipients; validate every recipient response, request-status, and successful VFREEBUSY calendar-data | 200 `CALDAV:schedule-response` with exact per-recipient results | `6.14-vfreebusy-to-outbox` |
| 6.18 | N | Free-busy outbox POST with an otherwise valid VFREEBUSY component but no `METHOD` property | 400 with `CALDAV:valid-scheduling-message` | `6.18-outbox-body-no-method` |
| 6.20 | P | `schedule-default-calendar-URL` on the scheduling Inbox | 207 | `6.20-schedule-default-calendar-url` |

### 6a. Schedule-Tag (RFC 6638)
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 6.21 | P | `PUT` of a scheduling object (ORGANIZER + ATTENDEE) → 201 with `Schedule-Tag` header; `PROPFIND CALDAV:schedule-tag` returns the same value | 201 + matching property | `6.21-put-scheduling-object-schedule-tag` |
| 6.22 | P | `PUT` with `If-Schedule-Tag-Match` equal to the current tag | 204 | `6.22-put-if-schedule-tag-match-current` |
| 6.23 | N | `PUT` with a stale `If-Schedule-Tag-Match` | 412 | `6.23-put-stale-schedule-tag-412` |
| 6.24 | N | `PROPPATCH` attempting to set protected `CALDAV:schedule-tag`; verify the tag remains unchanged | 207 with failing propstat or high-level 4xx; protected-property precondition and allprop omission are SHOULD-level | `6.24-proppatch-schedule-tag-protected` |
| 6.25 | P | `DELETE` with the correct `If-Schedule-Tag-Match` | 204 | `6.25-delete-if-schedule-tag-match` |

## 14. iTIP scheduling payload interoperability probes (RFC 5546) — runs with section 6

These are generic iTIP interoperability probes over an implementation-specific
general outbox POST profile, not evidence of RFC 6638 general scheduling support.
RFC 6638 defines regular REQUEST/REPLY/CANCEL/ADD operations through implicit
scheduling-object PUT/DELETE and defines outbox POST for VFREEBUSY REQUEST.
Positive general-profile probes skip when the server rejects that optional
profile; negative probes record the actual non-2xx without inventing an RFC 6638
precondition. Implemented cases 19e.16 and 19e.17a plus roadmap 19e.17–19e.18 contain the actual entry-point matrices.
PUBLISH, REFRESH, COUNTER, DECLINECOUNTER, and VJOURNAL are not general RFC 6638
acceptance requirements.

| # | Type | Test | Expected | Case ID |
|---|---|---|---|---|
| 14.1 | P | Optional general outbox POST interoperability probe for REQUEST with all required properties, including SUMMARY; not an RFC 6638 general entry-point test | 200/204 when accepted; unsupported general POST profiles skip | `14.1-request-full-props` |
| 14.2 | N | General outbox POST interoperability probes for REQUEST missing exactly ORGANIZER or UID; no RFC 6638 precondition is invented | Actual non-2xx recorded; actual-entry-point matrix remains in roadmap 19e.17/19e.18 | `14.2-request-missing-organizer-uid` |
| 14.3 | P | Optional general outbox POST interoperability probe for REPLY with ATTENDEE/partstat; not an RFC 6638 general entry-point test | 200/204 when accepted; unsupported general POST profiles skip | `14.3-reply-with-partstat` |
| 14.4 | N | General outbox POST interoperability probe for REPLY missing ATTENDEE; no blanket RFC 6638 precondition is invented | Actual non-2xx recorded; actual-entry-point matrix remains in roadmap 19e.17/19e.18 | `14.4-reply-missing-attendee` |
| 14.5 | P | Optional general outbox POST interoperability probe for CANCEL; not an RFC 6638 general entry-point test | 200/204 when accepted; unsupported general POST profiles skip | `14.5-cancel` |
| 14.6 | N | General outbox POST interoperability probes for COUNTER missing exactly one required property; COUNTER is not a general RFC 6638 acceptance requirement | Actual non-2xx recorded; isolated implicit PUT failures are implemented in 19e.17a and the complete actual-entry-point matrix remains in roadmap 19e.17 | `14.6-counter-missing-props` |
| 14.7 | N | General outbox POST interoperability probe for REQUEST carrying an otherwise well-formed VJOURNAL; no blanket RFC 6638 precondition is invented | Actual non-2xx recorded; entry-point profiling remains in roadmap 19e.17–19e.18 | `14.7-method-content-mismatch` |
| 14.8 | P | Optional general outbox POST positive controls for VEVENT REQUEST with DTEND or DURATION and all other required properties; positive actual-entry-point coverage is implemented in case 19e.16 and negative coverage remains in roadmap 19e.17 | 200/204 when accepted; unsupported general POST profiles skip | `14.8-dtend-xor-duration` |
| 14.9 | N | General outbox POST interoperability probe with both DTEND and DURATION but otherwise valid REQUEST properties; implicit PUT/DELETE preconditions remain separate | Actual non-2xx recorded; isolated implicit PUT failures are implemented in 19e.17a and the complete matrix remains in roadmap 19e.17 | `14.9-dtend-and-duration` |
| 14.10 | P | Optional REPLY/VFREEBUSY general outbox POST interoperability probe with FREEBUSY periods; RFC 6638 free-busy POST uses VFREEBUSY REQUEST | 200/204 when accepted; unsupported profiles skip; implemented case 19e.16 covers the normative free-busy POST | `14.10-freebusy-periods` |
| 3.8 | N | Authenticated as user B, attempt `PROPFIND`/`GET` on user A's collection with no grant | 403 | `3.8-userB-no-grant-denied` |
| 3.9 | P | Grant `DAV:read` to user B; B can now GET/PROPFIND | 200/207 | `3.9-grant-read-to-userB` |
| 3.10 | N | Grant only `read`, B attempts `PUT` | 403 | `3.10-read-grant-denies-write` |
| 3.5 | N | `ACL` with `protected` ACE modification by non-privileged user | 403 | `3.5-nonprivileged-protected-ace` |
| 3.16 | N | Principal without `DAV:write-acl` privilege attempts `ACL` method | 403 | `3.16-userB-without-write-acl` |
| 3.22 | P | After granting `DAV:read` to user B, B's `current-user-privilege-set` includes `DAV:read` | 207, privilege listed | `3.22-userB-privilege-set` |
| 3.19 | P | `CALDAV:read-free-busy` privilege (RFC 4791 §6.2): granted principal gets `free-busy-query` on the calendar, non-granted gets 403 | 207 vs 403 | `3.19-read-free-busy-grant` |
| 3.20 | N | `read-free-busy` grant does not imply `read` — granted principal still cannot GET calendar objects | 403 | `3.20-read-free-busy-not-read` |

## 18. Sharing (draft-level) — runs if `calendarserver-sharing` or `resource-sharing` in `DAV`

### 18a. CalendarServer sharing (`calendarserver-sharing`) — CS: namespace
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 18.1 | P | `PROPFIND` on the principal exposes `CS:notification-URL` with the notification collection href | 207 | `18.1-notification-url-on-principal` |
| 18.2 | P | `CS:share` POST on own calendar inviting the second user (read-write); `CS:invite` property then lists the sharee (needs user2) | 2xx + 207 | `18.2-cs-share-invite-user2` |
| 18.3 | P | `CS:allowed-sharing-modes` on the collection advertises the supported modes | 207 | `18.3-allowed-sharing-modes` |
| 18.4 | P | invitee's notification collection holds a `CS:invite-notification` resource naming the shared collection (needs user2) | 207 | `18.4-invite-notification-in-user2-inbox` |
| 18.5 | P | After the sharee replies, inspect the owner's notification collection for `CS:invite-reply` (needs user2); notification behavior is recorded at the Apple draft's SHOULD level | Accept returns 2xx with one `CS:shared-as/DAV:href`; owner collection returns 207 when emitted, with absence recorded as specified | `18.5-invite-reply-in-owner-inbox` |
| 18.6 | P | `CS:invite-reply` POST (accept) to the sharee home set; validate the single `CS:shared-as` href and resulting calendar mount without following cross-origin or out-of-home links (needs user2) | 2xx + `CS:shared-as`, then 207 with the mounted calendar and its transparency/invite state | `18.6-invite-reply-accept-mounts` |
| 18.7 | P | `CS:invite-reply` POST (decline); collection stays out of the sharee home (needs user2) | 2xx + no mount | `18.7-invite-reply-decline-no-mount` |
| 18.8 | N | `CS:share` POST by a principal that does not own the collection (needs user2) | 403 | `18.8-cs-share-by-non-owner-403` |
| 18.9 | N | `CS:share` POST with an unknown sharee principal href | 403/409 | `18.9-cs-share-unknown-sharee` |
| 18.10 | P | Read-write sharee can `PUT` into the shared collection and update the owner's data; read-only sharee's `PUT` is refused without creating owner data (needs user2) | 200/201/204 for read-write; actual non-2xx for read-only | `18.10-rw-sharee-put-vs-ro-sharee-put` |
| 18.11 | P | Sharee deletes only the mounted collection; verify owner data and invite access remain intact and record the literal invite status; owner unsharing/notification matrix remains in roadmap 19h.7 (needs user2) | 200/204, owner data unchanged, share invite preserved with status recorded | `18.11-sharee-delete-mount-share-intact` |

### 18b. WebDAV resource sharing (`resource-sharing`) — DAV: namespace
| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 18.12 | P | `DAV:share-resource` POST granting a `DAV:sharee` `DAV:read` access; verify `DAV:invite` and, for an instantly accepted share, a same-home mount whose `DAV:share-resource-uri` identifies the original (needs user2) | 204 with empty body; read access and accepted/pending invitation state verified, with the accept flow left to roadmap 19l.6 | `18.12-share-resource-read-mount-uri` |
| 18.13 | P | `DAV:share-resource` POST granting `DAV:read-write`; for an instantly accepted share, sharee `PUT` into the same-home mount succeeds (needs user2) | 204 for sharing; 200/201/204 for the mount write, with pending invitations left to roadmap 19l.6 | `18.13-share-resource-read-write-put` |
| 18.14 | P | `DAV:share-resource` POST with `DAV:share-access` of `DAV:no-access` revokes the sharee's access (needs user2) | 204 for both mutations; sharee removed from `DAV:invite`, and any former mount refuses access with the applicable ACL response | `18.14-share-resource-no-access-revokes` |
| 18.15 | N | `DAV:share-resource` POST with malformed XML body; verify no `DAV:invite` sharee is created | Actual non-2xx recorded; no invite sharee change | `18.15-share-resource-malformed` |

---

## 7. Calendar Proxy (draft-level) — runs if `calendar-proxy` in `DAV`

`calendar-proxy-read`/`-write` are not defined by RFC 6638; they come from
Apple's calendarserver proxy extension
([caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt),
Nov 2012), implemented by Apple CalendarServer and sabre/dav.

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 7.1 | P | `PROPFIND` own principal → `resourcetype` contains both `DAV:principal` and `DAV:collection` (draft §5.2: principal must be a collection) | 207 + both | `7.1-principal-is-collection` |
| 7.2 | P | `PROPFIND` own principal, Depth:1 → two child principals whose `resourcetype` is `DAV:principal` + `CS:calendar-proxy-read` / `CS:calendar-proxy-write` (§5.2) | 207 + both resourcetypes | `7.2-proxy-child-principals` |
| 7.3 | P | `PROPFIND` own principal requesting `CS:calendar-proxy-read-for` / `-write-for` → 207 with a well-formed href list (200) or a 404 propstat when the principal is not a proxy (§5.3) | 207 + 200/404 propstat | `7.3-proxy-for-propstat` |
| 7.4 | P | owner `PROPPATCH`es `DAV:group-member-set` on own `calendar-proxy-write` child, adding user2; `group-member-set` then lists user2 (§5.2) (needs user2) | 2xx + 207, href present | `7.4-proppatch-group-member-set-add-user2` |
| 7.5 | P | on user2's principal: `DAV:group-membership` contains the owner's `calendar-proxy-write` URI, and `CS:calendar-proxy-write-for` lists the owner (§5.2/§5.3) (needs user2) | 207 + both hrefs | `7.5-user2-group-membership-proxy-write-for` |
| 7.6 | P | proxy-write delegate (user2) `PUT`s an event into the owner's calendar and reads it back (`DAV:write` granted, §5.4) (needs user2) | 201 + 207 | `7.6-proxy-write-put-event` |
| 7.7 | P | add user2 to own `calendar-proxy-read`; delegate can `GET`/`PROPFIND` the owner's calendar objects (`DAV:read` granted, §5.4) (needs user2) | 200/207 | `7.7-proxy-read-get-propfind` |
| 7.8 | P | proxy-write delegate's `current-user-privilege-set` on the owner's schedule outbox includes `CALDAV:schedule` (§5.4) (needs user2 + scheduling) | 207 + schedule privilege | `7.8-proxy-write-schedule-privilege` |
| 7.9 | N | Read-only proxy delegate's `PUT` into the owner's calendar is denied (needs user2) | Applicable `need-privileges` response, normally 403, with no content change | `7.9-proxy-read-put-denied` |
| 7.10 | N | Principal in no proxy group is denied `PROPFIND`/`GET` on the owner's calendar (needs user2) | Applicable `need-privileges` response or existence-hiding 404 | `7.10-non-proxy-principal-denied` |
| 7.11 | N | after removing user2 from the proxy group, delegate access is revoked (needs user2) | 403 | `7.11-removal-revokes-access` |
| 7.12 | N | `PROPPATCH` of another user's proxy-principal `DAV:group-member-set` by a non-owner is denied (needs user2) | 207 failing propstat or applicable high-level denial; no membership change | `7.12-non-owner-proppatch-proxy-principal-denied` |
| 7.13 | N | Direct `PROPPATCH` of protected `CS:calendar-proxy-read-for` and `CS:calendar-proxy-write-for` is refused and prior values remain unchanged | 207 with failing propstats or high-level 4xx; actual status/precondition requirement level recorded | `7.13-proppatch-proxy-for-protected` |
| 7.14 | N | `PROPPATCH` setting `DAV:group-member-set` with a non-principal href on the own proxy principal | 207 with failing propstat and no partial membership/proxy-for change | `7.14-group-member-non-principal` |
| 7.15 | P | `OPTIONS` on a calendar collection → `DAV` header contains `calendar-proxy` (§5.1: token on any resource supporting the feature) | 200 + token | `7.15-options-calendar-proxy-token` |
| 7.16 | P | `PROPFIND` allprop on the own principal; inclusion of `CS:calendar-proxy-read-for`/`-write-for` is recorded because omission is SHOULD NOT, not MUST NOT | 207; proxy-for inclusion produces a SHOULD NOT note | `7.16-allprop-proxy-for` |

Section 7 is pinned by Apple's frozen
[caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt)
(November 2012, `CS:` namespace), implemented by Apple CalendarServer and
sabre/dav ≥ 1.4. Delegate cases need a second account (`-user2`/`-pass2`);
without one they report `SKIP`.

---

## 19b. HTTP and core WebDAV strict compliance

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 19b.8 | P | RFC 7232 §3.1/§3.2 true wildcard preconditions: `If-Match: *` on existing resources across advertised core methods, and `If-None-Match: *` on missing GET/HEAD/PUT resources | True conditions permit the method; missing-resource PUT returns 201 and stores the representation, while GET/HEAD follow the normal 404 path without creation | `19b.8-true-wildcard-preconditions` |
| 19b.8a | N | RFC 7232 §3.1/§3.2/§6 false wildcard preconditions across advertised methods with successful unconditional controls, including creation, read, write, property, namespace, locking, PATCH/POST, and feature-profiled REPORT variants | Missing-resource `If-Match: *` returns 412 without creation; existing-resource `If-None-Match: *` returns 304 for GET/HEAD and 412 for other methods, with representation, ETag, property, member, destination, lock, and sync-token state preserved; normal request failures retain precedence | `19b.8a-false-wildcard-preconditions` |

---

## 19d. CalDAV, scheduling, and synchronization strict compliance

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 19d.30 | P | RFC 4791 §5.3.4 and RFC 6352 §6.3.2.3 strong entity tags on VEVENT, VTODO, vCard 3.0, and vCard 4.0 objects, including folded input and stale/weak-validator negative variants | GET `ETag` and `DAV:getetag` are strong and agree; a current If-Match write succeeds and changes the tag, while stale/weak writes return 412 without state changes; PUT strong ETags are checked against actual stored octets, with octet-equivalent omissions/weak tags reported at SHOULD level and strong tags after normalization forbidden | `19d.30-strong-calendar-address-entity-tags` |
| 19d.21 | P | RFC 6578 §5 current collection sync-token in a tagged WebDAV `If` header: PUT create and overwrite on calendar, address book, and plain collections, plus MKCOL on plain collections | `If: </collection/> (<current-token>)` permits the requested 201/200/204 change, stores the expected member or collection, and advances the tagged collection's sync-token after every successful change | `19d.21-current-sync-token-if-header` |
| 19d.21a | N | RFC 6578 §5 stale collection sync-token in a tagged WebDAV `If` header: PUT create/overwrite on all sync profiles and MKCOL on plain collections | After a real intervening change advances the token, stale requests return 412; missing targets remain missing, original content survives overwrite attempts, and the current collection token remains unchanged | `19d.21a-stale-sync-token-if-header` |
| 19d.23 | P | RFC 6578 §3.4 initial full synchronization with an empty token at sync-level 1 and infinite on calendar, address book, and nested plain collections | 207 returns the exact direct or recursive member URL set, including object and collection members, a valid new URI token, changed-member propstats, and no response-level removed-member or unsupported-child responses | `19d.23-initial-full-synchronization` |
| 19d.24 | P | RFC 6578 §3.5.1/§3.5.2 subsequent add/modify/remove/remap coalescing on all sync profiles, with a BIND-gated mapped-alias variant | Added-then-removed and removed-only members are response-level 404; removed-then-remapped and modified members are changed with propstats; unchanged members are absent, every href appears once, every alias of a changed resource is returned, and the token advances | `19d.24-subsequent-sync-coalescing` |
| 19d.25 | P | RFC 6578 §3.5.2 deletion of a collection during infinite synchronization | After a validated baseline and subtree DELETE, the subsequent report contains exactly one response-level 404 for the collection URL, no propstats or descendant removals, preserves unrelated members, and advances the sync-token | `19d.25-infinite-sync-collection-deletion` |
| 19d.1 | P | RFC 4791 §7/§7.1 and RFC 3253 §3.8 report advertisement and expansion on calendar collections and calendar objects | `calendar-query`, `calendar-multiget`, `free-busy-query`, and `expand-property` are advertised on both resource kinds; dead properties with one and two hrefs are expanded so every href is replaced by exactly one nested response with successful `resourcetype`, with no unexpanded href or duplicate/missing target | `19d.1-caldav-report-discovery` |
| 19d.7 | N | RFC 4791 §5.2.2 and RFC 4918 §9.2 invalid calendar-timezone PROPPATCH values: empty, non-iCalendar, missing/multiple VTIMEZONE, and missing TZID | A valid escaped-timezone control round-trips semantically; every well-formed invalid value returns 207 with a 403/409 calendar-timezone propstat, `valid-calendar-data`, and no successful propstat; the prior timezone remains semantically unchanged across escaped/CDATA responses, allprop inclusion is SHOULD-NOT-level, and high-level or accepted-invalid profiles fail | `19d.7-invalid-calendar-timezone-proppatch` |
| 19d.7a | N | RFC 4791 §5.2.2/§5.3.1 invalid calendar-timezone in advertised MKCALENDAR, with a valid atomic-creation control and five invalid forms | Valid creation records the actual 2xx, requires `Cache-Control: no-cache` and CALDAV:mkcalendar-response when a body is present, and verifies calendar type, timezone, displayname, and dependent property; every invalid request requires `valid-calendar-data` and no-cache, uses either 207 failing propstats without 200 results or high-level 403/409, and leaves no calendar or partial properties | `19d.7a-invalid-calendar-timezone-mkcalendar` |
| 19d.7b | P | RFC 4791 §5.3.1 and RFC 5689 §3.2/§4.1 positive MKCALENDAR and advertised extended-MKCOL calendar creation | MKCALENDAR records the actual 2xx, requires no-cache and CALDAV:mkcalendar-response when a body is present, and verifies collection+calendar type, timezone, displayname, dependent property, and final-value document order; extended MKCOL is token-gated and requires standard 201, DAV:mkcol-response when present, equivalent properties, and later-set ordering, with its optional cache header recorded rather than universally required | `19d.7b-mkcalendar-extended-mkcol-creation` |
| 19d.13 | N | RFC 6638 §3.2.4.2 different ORGANIZER values across components of one recurring scheduling object, using a valid second-user multi-component control and PUT create/overwrite variants | Every inconsistent write returns 403 `same-organizer-in-all-components`; a create leaves no target, an overwrite preserves the semantically unfolded source, and attendee-calendar hrefs and object bodies remain unchanged with no additional delivery; COPY/MOVE are not fabricated from an invalid stored source | `19d.13-same-organizer-in-all-components` |
| 19d.14a | N | RFC 6638 §7.1 and RFC 4791 §5.3.2.1 inconsistent SCHEDULE-AGENT values on repeated ORGANIZER properties and matching ATTENDEE values, with second-user PUT create/overwrite variants | Each violation returns 403/409 `valid-calendar-data`; creates leave no target, overwrites preserve unfolded source semantics, and attendee-calendar hrefs/bodies remain unchanged with no new delivery; default versus explicit SERVER, folded lines, unknown-token consistency, and different-attendee agent variation are distinguished from violations | `19d.14a-inconsistent-schedule-agent` |
| 19d.17 | N | RFC 6638 §4.3/§4.3.1/§9.2 invalid default-calendar targets and DELETE of the current default, across mutable and protected inbox profiles | Missing collections, scheduling inboxes, and calendar objects are rejected with `valid-schedule-default-calendar-URL` on mutable servers or the applicable protected-property error; every rejection preserves the semantic property state; DELETE returns 403 `default-calendar-needed` and preserves both calendar and property; absolute/path and trailing-slash href variants are normalized, accepted-invalid rollback is tested, and the original default is restored before fixture cleanup | `19d.17-default-calendar-invalid-and-delete` |
| 19d.17a | P | RFC 6638 §4.3/§9.2 removal of a mutable default-calendar href, with protected-profile SKIP and second-user delivery verification | Successful removal leaves either an absent property or a present empty property/no default; a subsequent implicit scheduling PUT from a second user creates exactly one attendee object with the expected unfolded UID in a server-chosen calendar and does not recreate the default; missing delivery fails, protected removal skips, and the original property state is restored afterward | `19d.17a-default-calendar-mutable-removal` |
| 19d.18 | P | RFC 6578 §3.2/§3.3 sync report advertisement, opaque URI tokens, and `sync-level: infinite` on every supporting profile, with exact nested changes on supporting plain child collections | Infinite reports return 207; a token obtained at level 1 is accepted for a subsequent infinite report; root and nested additions/modifications return exactly once with changed-member propstats, unchanged collections and unrelated members stay absent, full initial infinite reports include the exact recursive member set, and every new token is a valid URI that advances after changes | `19d.18-infinite-sync-nested-changes` |
| 19d.18a | N | RFC 6578 §3.3 unsupported child collections during initial and subsequent infinite synchronization, covering both refusal causes and honored-traversal controls | A refusing parent returns the child exactly once with response-level 403, no propstat, and `supported-report` when direct sync is absent or `sync-traversal-supported` when direct sync works; descendants are suppressed, other changed hrefs remain exact, and tokens advance; fully honored traversals are validated and reported SKIP for the negative variant rather than passing vacuously | `19d.18a-infinite-sync-unsupported-child` |
| 19d.20a | N | RFC 6578 §3.6/§3.7/§3.12 client sync limits that overflow three changes, across initial and subsequent tokens and limits 1 and 2 on every supporting profile | An inapplicable limit fails with non-2xx `DAV:number-of-matches-within-limits` and no complete multistatus, with the actual status recorded rather than assuming 507; a server that honors the limit instead returns request-URI 507, only the expected changed-member subset within the limit, and an advancing partial-state token, in which case the negative variant is SKIP rather than a vacuous pass | `19d.20a-sync-limit-cannot-apply` |
| 19d.34 | P | RFC 6578 §4 sync-token discovery and allprop/COPY/MOVE behavior on calendar, address book, plain collections, and sync-supporting member resources | Explicit PROPFIND returns an absolute-URI token on every discovered supporting resource; allprop inclusion is SHOULD-NOT-level; COPY/MOVE returns 201 with member/source state intact, a destination-state token that succeeds with zero changes, and rejection of the foreign source token with `valid-sync-token` | `19d.34-sync-token-allprop-copy-move` |
| 19d.34a | N | RFC 6578 §4 and RFC 4918 §9.2 client PROPPATCH of `DAV:sync-token` on discovered calendar, address book, and plain sync collections: set, remove, and atomic mixed dead-property/protected-property instructions | 207 with failing sync-token propstat and no successful propstats, or high-level 4xx before body processing; 403 is usual and `cannot-modify-protected-property` is SHOULD-level; token, original dead property, and dependent-property state remain unchanged, with dependent 424 propstats verified | `19d.34a-proppatch-sync-token-protected` |
| 19d.29 | N | RFC 4791 §4.1/§5.2.3/§5.2.4/§5.3.2.1 and §1.3 invalid calendar object data | Discovery-driven PUT create/overwrite probes cover mixed component types, missing/mismatched/conflicting/malformed VTIMEZONE, unsupported components, versions, and media types with their specific preconditions; valid single/multi-component and timezone controls prevent vacuous passes, rejected creates leave no target, overwrites preserve semantic baselines, and absent support properties follow RFC defaults | `19d.29-invalid-calendar-object-data` |
| 19d.34c | N | RFC 6638 §3.2.6 recurrence-instance privacy for excluded attendees | When an attendee is excluded from an override, delivery contains the recurring master with EXDATE for that recurrence ID and no override details; a no-exclusion control receives both components without EXDATE, organizer sources retain both components, and separate loopback faults catch override leaks and missing EXDATE | `19d.34c-excluded-instance-privacy` |
| 19d.34b | P | RFC 6638 §3.2.6 recurrence instances that explicitly include an attendee | An attendee listed only on an overridden VEVENT receives exactly one delivery containing that override and no master/other instances, while an included-on-both control receives both; organizer sources retain both components with normalized storage allowed, delivery hrefs are tracked per UID, and full-object leaks fail loopback controls | `19d.34b-override-only-attendee` |
| 19d.27 | N | RFC 4791 §7.8/§9.5/§9.6.5/§9.6.6/§9.6.7/§9.9 and §1.3 malformed range XML | Six valid controls precede 34 malformed variants across `time-range`, `expand`, `limit-recurrence-set`, and `limit-freebusy-set`; missing required attributes, floating/invalid values, and equal/reversed endpoints require 403/409 with direct `CALDAV:valid-filter` and no DAV:response, while valid one-sided `time-range` controls prove those attributes remain optional only there; unsupported VFREEBUSY skips only its family | `19d.27-malformed-range-xml` |
| 19d.27a | P | RFC 4791 §9.9 valid open-ended `time-range` controls on VEVENT and DTSTART property filters | Start-only, end-only, and two-sided ranges return exact href sets for fixtures before, across, and after each boundary; event-end/range-start and range-end/event-start exclusions and touching empty ranges are verified, with rejected or ignored open-ended attributes caught by loopback controls; required-attribute elements remain separate | `19d.27a-open-ended-time-range` |
| 19d.10 | N | RFC 4791 §5.3.3/§7.7/§7.8 and §1.3 optional non-standard component, property, and parameter filters | Independent probes first prove required X-data storage/preservation and standard-filter controls; supported filters return 207 with exactly the extension-matching href, while unsupported filters return 403/409 with `CALDAV:supported-filter` and no DAV:response; missing or incorrect filter identification is SHOULD-level, and ignored, empty, wrong-precondition, or unfiltered responses fail | `19d.10-optional-nonstandard-filters` |
| 19d.9 | P | RFC 4791 §9.6.7/§9.7.2/§9.7.3/§9.7.4 `param-filter`, property/parameter `is-not-defined`, and `limit-freebusy-set` | Exact href sets distinguish property absence from parameter absence and evaluate repeated ATTENDEE properties independently; VFREEBUSY time-range boundaries exclude nonoverlap, while returned calendar-data preserves UID/FBTYPE and truncates separate and comma-separated FREEBUSY values to intersecting periods without clipping retained periods; unsupported VFREEBUSY skips only that variant and semantic XML/iCalendar parsing accepts href whitespace and CDATA variations | `19d.9-filter-presence-freebusy` |
| 19d.8 | P | RFC 4791 §7.3/§9.8/§9.9 floating DATE-TIME calendar-query filtering with request timezone and calendar-timezone fallback | With a known fallback-zone fixture (otherwise SKIP), floating, explicit-TZID, and UTC-equivalent VEVENTs return exact href sets under fallback and overriding request zones; explicit zones and UTC values remain independent, outside ranges return empty, duplicate/extra hrefs fail, and escaped/CDATA requests plus absolute/relative href whitespace variations are handled semantically | `19d.8-floating-time-filter-timezone` |
| 19d.6 | N | RFC 4791 §5.2.9/§5.3.2.1 and §1.3 attendees above `max-attendees-per-instance` on PUT create and overwrite | After a valid exact-N recurring baseline, an override with N+1 attendees returns 403/409 with `CALDAV:max-attendees-per-instance`; create leaves no target, overwrite preserves the semantic source and per-instance counts, and attendee-calendar hrefs/bodies remain unchanged with no delivery; accepted-invalid writes fail the control | `19d.6-max-attendees-exceeded` |
| 19d.5 | P | RFC 4791 §5.2.9/§5.3.2.1 `max-attendees-per-instance` discovery, protection, positive integer value, and exact per-instance boundary | The actual second-user calendar must advertise a positive integer; absence or a limit above the safe fixture cap skips, PROPPATCH rejection preserves the value, the protected-property precondition and allprop inclusion are SHOULD-level notes, and exactly N attendees in each of two VEVENT instances succeeds despite 2N total attendees with per-instance counts and one attendee delivery verified | `19d.5-max-attendees-boundary` |
| 19d.28 | P | RFC 4791 §5.2.5–§5.2.9/§5.3.2.1: advertised collection-limit boundaries | Seven adaptive probes cover exact octet size with valid deterministic padding, inclusive min-date-time, exact max-instances and per-instance attendees, both recorded outcomes of the contradictory exact max-date-time boundary, and mandatory acceptance of unoverridden recurrences before/after the date limits. Every advertised limit is validated as a positive integer or UTC DATE-TIME, protected against PROPPATCH with semantic value preservation, and checked for SHOULD-NOT allprop inclusion. Two UID-filtered expansion reports require exact hrefs while permitting out-of-range instance omission; missing limits and unsafe fixture caps skip only affected variants, and seventeen compliant/fault/limit-profile loopback cases guard the matrix | `19d.28-collection-limit-boundaries` |
| 19d.28a | N | RFC 4791 §5.2.5–§5.2.9/§5.3.2.1 and §1.3: over-limit PUT, COPY, and MOVE rejection | Fourteen PUT create/overwrite probes and ten potential COPY/MOVE destination probes cover every advertised limit with 403/409 and the exact named precondition. Explicit and overridden date fixtures are isolated by a semantic violation model, valid baselines precede overwrites, stored transfer sources are revalidated after normalization, and whole-calendar semantic snapshots verify source, destination, and scheduling-state rollback (with delivery-specific rollback retained in 19d.6). Source calendars must legitimately accept each fixture; incompatible or normalized sources skip only affected transfers, while missing limits, unsafe caps, and absent safe fixtures report SKIP. Fourteen end-to-end profiles plus independent violation and extreme-date tables guard acceptance, wrong errors, partial writes, and cleanup | `19d.28a-collection-limit-rejection` |
| 19d.15 | P | RFC 6638 §3.2.5/§3.2.7/§7.2/§7.3: SCHEDULE-FORCE-SEND and SCHEDULE-STATUS | Organizer ATTENDEE/REQUEST and attendee ORGANIZER/REPLY flows derive writes from the latest stored source, use identical-overwrite no-delivery controls and cross-second DTSTAMP checks to observe exactly one forced delivery, and accept either initial-REPLY create behavior; unknown tokens set status 2.3 on either property without an extra overwrite delivery, force-send is removed from stored sources, generated messages omit force-send/status, folded and normalized parameters remain semantic, and loopback faults catch missing/extra deliveries and parameter leaks | `19d.15-force-send-status` |
| 19d.16 | P | RFC 6638 §3.2.2.4/§3.2.3.3/§3.2.3.4/§3.2.5/§8.1: Schedule-Reply on attendee removal | Fourteen fresh-UID probes cover DELETE and calendar-to-plain MOVE with default/`T`/`F`, explicit and implicit SERVER, and CLIENT/NONE controls; required removals produce exactly one additional organizer REPLY with matching UID/ORGANIZER and ATTENDEE PARTSTAT=DECLINED, while `F` and non-SERVER agents produce none; calendar-to-plain COPY preserves the source and sends no removal reply, initial create replies are drained before measurement, cross-second DTSTAMP and semantic source/destination state are verified, and seven loopback faults catch missing/extra replies, wrong PARTSTAT, ignored agents, and failed source removal | `19d.16-schedule-reply-attendee-removal` |
| 19d.16b | P | RFC 6638 §3.2.10/§8.2/§9.3: scheduling merge and automatic-update matrix | Three fresh two-user fixtures verify that an organizer tag remains unchanged after an automatic attendee REPLY, while a matching-tag organizer PUT applies the client SUMMARY change, preserves complete current ATTENDEE properties, and advances the tag. Attendee tags advance after consequential organizer updates and direct PUTs but remain unchanged after partstat-only automatic updates; a matching-tag attendee PUT preserves the other attendee's current server property while changing its own PARTSTAT. Successful GET/PUT Schedule-Tag headers match the property, stale PUT/DELETE requests return 412 with semantic state unchanged, and duplicate delivery fails. An optional organizer-policy rejection skips only the CLIENT-attendee partstat variant; folded/iCalendar and XML whitespace controls plus twelve loopback faults guard the rules | `19d.16b-schedule-tag-merge-automatic-update` |
| 19d.13a | P | RFC 6638 §3.2.2.1: every enumerated allowed attendee change | Thirty-two independent fresh-UID operations cover own PARTSTAT; add/modify/remove TRANSP, VTODO PERCENT-COMPLETE/COMPLETED, VALARM, top-level CALSCALE, CREATED/DTSTAMP/LAST-MODIFIED, and CLIENT ATTENDEE SCHEDULE-STATUS; PRODID modification; EXDATE addition with override removal; and conforming recurrence-override addition. Every modification starts from the latest stored source and verifies the requested semantic state rather than only HTTP success; DTSTAMP addition uses a separate allowed-removal preparation, override RECURRENCE-ID/DTSTART/DTEND values are consistent, folded and reordered input is handled semantically, and rejection/data-loss loopback faults fail; forbidden policy restrictions remain allocated to 19d.13b | `19d.13a-allowed-attendee-changes` |
| 19d.13b | N | RFC 6638 §3.2.1/§3.2.4.1/§3.2.4.3/§3.2.4.4: policy-gated duplicate UIDs and organizer/attendee restrictions | Nine independent probes cover organizer- and attendee-owned cross-calendar duplicate UIDs through PUT/COPY/MOVE, organizer PARTSTAT changes with explicit/default SERVER agents, and an attendee SUMMARY restriction through PUT. Accepted 2xx policies are recorded and their requested source/destination state is verified; a 403 rejection must contain the applicable `unique-scheduling-object-resource`, `allowed-organizer-scheduling-object-change`, or `allowed-attendee-scheduling-object-change` precondition and preserve complete owner-calendar and scheduling-recipient state semantically. Accepted and rejected compliant profiles pass, while six wrong-precondition and partial-write loopback faults fail | `19d.13b-policy-gated-restrictions` |
| 19d.14b | P | RFC 6638 §3.2.1/§7.1: organizer SCHEDULE-AGENT delivery matrix | Forty-five organizer create/modify/remove probes cover every ATTENDEE table cell across original/modified absent, removed, explicit/default SERVER, CLIENT, NONE, and unknown-token states, with unknown values treated as NONE. Each expected delivery adds exactly one inbox message with the source UID and applicable REQUEST, ADD, or CANCEL METHOD; REQUEST/ADD cells accept either specified method, unexpected deliveries fail, preexisting inbox messages remain unchanged, and generated ORGANIZER/ATTENDEE properties must omit SCHEDULE-AGENT. An independent table cross-check and five missing/extra/wrong-method/wrong-UID/parameter-leak loopback faults guard the matrix | `19d.14b-organizer-schedule-agent` |
| 19d.14c | P | RFC 6638 §3.2.2/§7.1/§8.1: attendee SCHEDULE-AGENT delivery matrix | Twenty attendee probes cover create, PARTSTAT and EXDATE modification, and default-header removal for ORGANIZER explicit/default SERVER, CLIENT, NONE, and unknown-token agents, with unknown values treated as NONE. SERVER creates permit either zero or one initial REPLY; required modifications and removals add exactly one second-user inbox REPLY with the source UID and correct ACCEPTED/DECLINED partstat, while CLIENT/NONE/unknown operations add none. Generated messages must omit SCHEDULE-AGENT, source state is verified, missing second-user inbox discovery reports SKIP, and two compliant profiles plus five delivery/parameter faults and an inbox-gating profile guard the matrix | `19d.14c-attendee-schedule-agent` |

| 19d.31a | P | RFC 4791 §5.3.3/§7.7/§9.6: CalDAV non-standard storage and component/property selection | PUT and GET preserve X- components, properties, and parameters exactly once. Query and multiget cover default full data, explicit `allprop`/`allcomp`, X-component selection, X-property selection at multiple component levels, `novalue=yes` with retained parameters and no value, and a standard-property control. Partial responses require the exact requested property set, full responses require every fixture property without duplicates, and folded/reordered/whitespace loopback responses pass while rejected storage, dropped extensions/parameters, over-return, and value leakage fail | `19d.31a-caldav-nonstandard-selection` |

| 19d.31b | P | RFC 6352 §6.2.2/§6.3.2.2/§8.5/§10.4: CardDAV non-standard storage and property/group selection | Discovers `supported-address-data`, defaulting to vCard 3.0 only when absent, and runs every variant for each advertised vCard 3.0/4.0 format with version-correct PUT/GET and URI-form vCard 4.0 UIDs. Query with `Depth: 1` and multiget with normative `Depth: 0` cover default full data, `allprop`, X-properties and parameters, explicit `novalue=no`, ungrouped names matching grouped and ungrouped properties, exact and case-insensitive group selection, standard TEL/FN controls, and `novalue=yes` with group/parameters retained but value removed. Partial responses require exact property sets; folded, reordered, absolute-href, and enumerated-parameter case variations pass, while rejected storage, dropped extensions/parameters, over-return, value leakage, group overmatching, and group undermatching fail loopback controls | `19d.31b-carddav-nonstandard-selection` |

| 19d.32a | P | RFC 4791 §7.5/§9.7.5, RFC 4790, and RFC 5051: mandatory CalDAV collations, defaults, and Unicode vectors | Requires advertised `i;ascii-casemap` and `i;octet`, rejects wildcard/invalid identifiers, and verifies substring match sets for ASCII case folding, byte-exact octet matching, and both absent and explicit `default` resolving to ASCII. Non-ASCII and decomposition negative probes have exact-octet positive controls; optional advertised Unicode coverage checks simple case folding, recursive decomposition, U+01C4/U+01C5/U+01C6 titlecase behavior, and the RFC 5051 decomposed-output asymmetry. Exact href sets reject over/under-return and duplicates, while fourteen reference/loopback profiles guard compliance and faults | `19d.32a-caldav-mandatory-collations` |

| 19d.32b | P | RFC 6352 §8.3/§10.5.4, RFC 4790, and RFC 5051: mandatory CardDAV collations, defaults, match types, and Unicode vectors | Requires advertised `i;ascii-casemap` and `i;unicode-casemap` and verifies 21 mandatory probes across equals, contains, starts-with, and ends-with, including multi-href results and positive-controlled negative cases. Absent and explicit `default` resolve to Unicode, optional advertised `i;octet` adds byte-exact probes, and vCard 3.0/4.0 fixtures follow `supported-address-data`. Unicode vectors cover case folding, recursive decomposition, U+01C4/U+01C5/U+01C6 titlecase behavior, and decomposed-output asymmetry; seventeen reference/loopback profiles reject advertisement, default, match-type, Unicode, over/under-return, and duplicate-response faults | `19d.32b-carddav-mandatory-collations` |

---

## 19e. CardDAV strict compliance

| # | Type | Test | Expected | Case ID |
|---|------|------|----------|---------|
| 19e.1 | P | RFC 6352 §7.1.2/§8/§8.1 and RFC 3253 §3.8 principal-address, report advertisement, and expansion on address books and address objects | `principal-address` contains exactly one valid resource URI and its allprop inclusion is SHOULD-NOT-level; `addressbook-query`, `addressbook-multiget`, and `expand-property` are advertised on both resource kinds; one- and two-href dead properties expand to the exact nested href set with successful `resourcetype` and no unexpanded href | `19e.1-carddav-report-discovery` |
| 19e.3a | P | RFC 6352 §5.1.1/§6.2.2/§8.6/§8.7/§10.4: advertised vCard 3.0/4.0 storage and possible GET/REPORT conversions | Discovery drives every advertised vCard source/target pair through storage, GET, addressbook-query, and addressbook-multiget (2 PUTs, 4 GETs, and 8 REPORTs when both versions are advertised). Same-version retrieval is mandatory; successful cross-version responses must use the requested media type/version and preserve exact semantic properties apart from VERSION, ignoring folding, order, name case, CDATA, and absolute-href variations. Only cross-version requests may record an explicit top-level or per-href supported-address-data-conversion refusal as not possible; silent fallback, wrong metadata, data leaks, and semantic changes fail. Additional advertised media types remain in roadmap 19e.3b. Independent reference checks and 22 compliant/default/refusal/fault loopback profiles guard the matrix | `19e.3a-carddav-address-data-conversion` |
| 19e.4 | N | RFC 6352 §5.1.1/§6.2.2/§6.3.2.1/§8.6/§8.7: impossible conversion and unadvertised address-data formats | Same-version controls precede cross-version GET/query/multiget probes. Successful conversions are semantically validated and recorded as making refusal inapplicable; otherwise a 4xx/5xx top-level or per-href response must contain direct CARDDAV:supported-address-data-conversion, with exact REPORT href shape and no returned vCard/xCard data. A valid unadvertised vCard 3.0/4.0 or RFC 6351 xCard candidate is selected from the advertisement: PUT requires top-level supported-address-data and a post-rejection 404, while unadvertised query/multiget address-data attributes require top-level supported-address-data. Actual HTTP and per-href statuses are recorded. Missing cross-version pairs, candidates, or source fixtures produce explicit not-applicable notes rather than invented probes. Candidate/leak classifiers and 19 success/refusal/storage/fault loopback profiles guard the matrix | `19e.4-carddav-conversion-rejection` |
| 19e.4a | N | RFC 6352 §8.7: addressbook-multiget href outside the target collection or inaccessible | Uses normative `Depth: 0` (the §8.7.1 example's `Depth: 1` is conflicting) and requires a 207 response for every requested href. Accessible controls return semantically correct vCards; missing hrefs return response-level 404, while outside-collection and inaccessible hrefs return response-level 403/404 with no `address-data`. Absolute/relative hrefs and reordered responses are canonicalized, extra/missing/duplicate responses fail, and an ACL plus second-user profile isolates a denied card inside the target collection with successful sibling controls. Twelve compliant/fault loopback profiles guard the matrix | `19e.4a-carddav-multiget-href-errors` |
| 19e.5 | P | RFC 6352 §8.4/§8.5/§10.4: standard partial `address-data` selection in query and multiget | Runs eight selections for every advertised vCard 3.0/4.0 version through query and multiget (32 REPORTs when both versions are advertised): empty selection, `allprop`, single and multiple standard properties, duplicate selectors, case-insensitive names, explicit `novalue=no`, and standard `novalue=yes`. Empty/`allprop` responses must contain the complete fixture exactly; partial responses require one VCARD and exactly the selected union without duplicates or over-return, while required properties including VERSION may be absent. `novalue=yes` preserves names, groups, and parameters with an empty value and trailing colon. Independent reference evaluation covers every selector; folded/reordered responses pass and 18 compliant/storage/selection/serialization fault profiles guard the matrix. Non-standard and group-prefix selection remains covered by 19d.31b | `19e.5-carddav-partial-address-data` |
| 19e.6 | P | RFC 6352 §10.5: all text-match types, negation, anyof/allof, param-filter, and is-not-defined | Five independent vCard 3.0/4.0 fixtures drive 29 exact-href probes covering equals/contains/starts-with/ends-with and defaults, negated and explicit non-negated matches, top-level and property-level anyof/allof, empty prop-filters, property/parameter absence, exact and arbitrary groups, repeated properties, and same-property AND evaluation. Standard multi-value TYPE parameters use substring matching without inventing element-wise equality semantics. Independent reference evaluation checks every expected set in both versions; fifteen loopback profiles catch ignored negation/defaults/groups, cross-property condition mixing, absent-parent mistakes, first-value-only parameter handling, empty-filter errors, and over/under/duplicate responses | `19e.6-carddav-filter-semantics` |
| 19e.7a | N | RFC 6352 §8.6/§10.5/§10.6: invalid CardDAV filter attributes and nresults | A standard control and 27 malformed probes cover invalid top-level/property `test`, `match-type`, and `negate-condition` values, missing required names, invalid limit structure, and non-digit/empty/signed/whitespace nresults. Every malformed request requires non-2xx with the actual status recorded and no DAV:response or address-data leak. Separate valid controls prove unsigned zero, one, leading zeros, and very large digit strings are not rejected; complete results or bounded subsets with request-URI 507 are accepted, with DAV:number-of-matches-within-limits kept SHOULD-level. Independent classification and eleven complete/truncation/fault profiles guard the matrix | `19e.7a-carddav-invalid-filter-values` |
| 19e.7b | N | RFC 6352 §8.3/§8.5/§8.6/§10.5: unsupported CardDAV property, parameter, and collation filters | A standard control plus four probes cover optional non-standard property and parameter filters and required unsupported/wildcard collation rejection. Supported optional filters must return exactly the extension href with correct vCard data; otherwise non-2xx requires a direct CARDDAV:supported-filter precondition, with filter identification kept SHOULD-level. Unsupported collations are selected from valid identifiers absent from the advertisement, and neither them nor `i;*` may return 207; every rejection forbids DAV:response and address-data leaks. Independent classification and sixteen compliant, whitespace, optional-support, wrong-precondition, over-return, and unfiltered-leak loopback profiles guard the matrix | `19e.7b-carddav-unsupported-filters` |
| 19e.9 | N | RFC 5545 §3.4/§3.6/§3.7 and RFC 4791 §1.3: VCALENDAR and component required-property/cardinality tables | Runs 38 isolated probes when VEVENT/VTODO/VJOURNAL/VFREEBUSY are available (26 in the VEVENT-only profile): missing/duplicate PRODID and VERSION, no calendar component, missing/duplicate UID and DTSTAMP only where required, conditional and duplicate VEVENT DTSTART, and VTIMEZONE TZID/observance plus STANDARD/DAYLIGHT DTSTART/TZOFFSETFROM/TZOFFSETTO violations. Every create requires 403/409 with CALDAV:valid-calendar-data and a 404 target; every overwrite preserves the valid baseline semantically. Valid controls prove VALARM, VTIMEZONE, STANDARD, and DAYLIGHT need no UID/DTSTAMP. Independent reference classification requires exactly one violation per fixture and checks METHOD-only DTSTART boundaries; ten compliant, folded/reordered, selective-acceptance, wrong-status/precondition, and stored-invalid loopback profiles guard cleanup and rollback. Alarm action/trigger rules remain in 19e.11 | `19e.9-calendar-required-properties` |
| 19e.10a | N | RFC 5545 §3.3.6/§3.8.2 and RFC 4791 §1.3/§9.9: date, local-time form, and duration constraints | Runs 25 isolated probes when VTODO is advertised (16 in the VEVENT-only profile): DTEND/DURATION and DUE/DURATION exclusion, DTEND equal/before and DUE before, DATE versus DATE-TIME and UTC/floating form mismatches, and twelve nonpositive, malformed, or DATE-incompatible DURATION variants. Every create requires 403/409 with CALDAV:valid-calendar-data and a 404 target; overwrites preserve valid baselines semantically. Positive controls cover signed, week, minute, and DATE day/week durations. DUE equality is adaptive: accepted objects round-trip semantically, while 403/409 rejection requires valid-calendar-data and a 404 target; either outcome records the RFC 5545/RFC 4791 conflict. Independent value-form, chronology, and DURATION-ABNF classification requires exactly one violation per fixture; eleven compliant, folded/reordered, selective-acceptance, wrong-response, and stored-invalid profiles guard cleanup. RRULE and RECURRENCE-ID constraints are covered in 19e.10b | `19e.10a-calendar-date-duration` |
| 19e.10b | N | RFC 5545 §3.3.10/§3.8.4.4/§3.8.5 and RFC 4791 §1.3: RRULE and RECURRENCE-ID constraints | Table-drives 22 probes for each advertised VEVENT/VTODO/VJOURNAL component (66 when all three are available): 14 missing/duplicate/invalid RRULE parts, nonpositive COUNT/INTERVAL, COUNT with UNTIL, and malformed or DTSTART-incompatible UNTIL forms; plus eight RECURRENCE-ID type/local-form, before-start/after-count/off-instance, and invalid RANGE-parameter violations. Every create requires 403/409 with CALDAV:valid-calendar-data and a 404 target; overwrites preserve valid baselines. Nine positive controls cover valid UNTIL forms, RDATE additions, EXDATE originals with moved overrides, and override-only resources without masters. Independent rule parsing and synchronized-daily recurrence-set expansion require exactly one violation per fixture; undefined sets and override-only resources are not rejected. Eleven compliant, discovery, folded/reordered, selective-acceptance, wrong-response, and stored-invalid profiles guard cleanup and rollback | `19e.10b-calendar-recurrence` |
| 19e.11 | N | RFC 5545 §3.6.6/§3.8.6.1–§3.8.6.3 and RFC 4791 §1.3/§5.3.2.1: VALARM placement, action, and trigger constraints | Runs 32 isolated probes when VEVENT/VTODO/VJOURNAL/VFREEBUSY are available (30 without journal/freebusy and 28 in the VEVENT-only profile): root, nested, and invalid-parent placement; missing/duplicate ACTION and TRIGGER; DISPLAY/EMAIL/AUDIO property cardinality and exclusions; REPEAT/DURATION pairing and duplicates; missing START/END parent properties; and absolute UTC or RELATED trigger violations. Every create requires 403/409 with CALDAV:valid-calendar-data and a 404 target; overwrites preserve valid baselines semantically. Seven positive controls cover sibling alarms, multiple EMAIL attendees/attachments, one sound AUDIO attachment, REPEAT zero, END via parent DTSTART+DURATION, and absolute VTODO triggers without DTSTART. Non-sound AUDIO is adaptive: accepted objects round-trip semantically, while 403/409 rejection requires valid-calendar-data and a 404 target. Independent placement, action-ABNF, and trigger-parent classification requires exactly one violation per invalid fixture; twelve compliant, folded/reordered, component-discovery, adaptive-AUDIO, selective-acceptance, wrong-response, and stored-invalid loopback profiles guard cleanup and rollback | `19e.11-calendar-valarm` |
| 19e.11a | P | RFC 5545 §3.6.6/§3.8.6.1/§3.8.1.1 and Appendix A: valid AUDIO attachments and unknown or deprecated alarm actions | Five PUT fixtures cover a known DISPLAY control, one inline eight-octet audio/basic PCMU silence ATTACH, unknown x-name and iana-token actions isolated beside a known DISPLAY sibling, and adaptive PROCEDURE. Mandatory fixtures require 2xx PUT and GET 200 with semantic round-trip across folding and property/component order, decoded binary equality, and exact preservation of each target ACTION; notes distinguish storage preservation from user-agent execution/ignoring, which CalDAV cannot observe. PROCEDURE may instead return 403/409 with CALDAV:valid-calendar-data and a 404 target; either outcome records the Appendix A deprecation versus actionvalue iana-token tension without requiring universal rejection. Independent fixture-isolation, action, alarm-validity, and binary reference checks plus fourteen compliant, folded/reordered, rejection, preservation, wrong-response, and stored-rejection loopback profiles guard cleanup | `19e.11a-calendar-alarm-actions` |
| 19e.12a | P | RFC 5545 §3.1/§3.3/§3.3.11: iCalendar folding, TEXT escaping, Unicode, and inline binary | Runs two PUT/GET fixtures and six exact i;octet calendar-query REPORTs: properly folded input and the same logical object with an intentional UTF-8-splitting fold. Byte-based unfolding precedes UTF-8 validation, TEXT decoding, and base64 decoding; exact semantic property structure, two-/three-/four-octet characters, comma/semicolon/backslash/newline escaping, COLON non-escaping, and a 96-byte attachment are verified rather than lexical storage. Exact REPORT matches prove restored Unicode, escaped delimiters/backslashes, and newlines are parsed rather than opaquely stored. Overlong or UTF-8-splitting physical output lines receive SHOULD-level notes, while invalid logical UTF-8, escaping, structure, or decoded binary fails. Independent reference checks and fourteen compliant, normalization, parser, REPORT-matching, mutation, and cleanup loopback profiles guard the matrix | `19e.12a-calendar-payload-semantics` |
| 19e.12b | P | RFC 2426 §2.3–§2.6 and RFC 6350 §3.2–§3.4: vCard folding, TEXT and structured-value escaping, Unicode, and inline binary | Discovery drives one proper vCard 3 fixture and proper plus adaptive split-input vCard 4 fixtures: three PUT/GET round-trips and six exact i;unicode-casemap REPORTs when both versions are advertised and split input is accepted, with version-only and rejection variants. Byte-based unfolding precedes semantic FN and five-field N decoding and PNG binary decoding; vCard 3 requires ENCODING=b/TYPE=PNG, while vCard 4 requires an inline data:image/png;base64 URI rather than inventing VALUE=BINARY. Version-correct escaping, two-/three-/four-octet characters, property order, and decoded bytes are checked. vCard 4 UTF-8-splitting or empty physical folds fail MUST-level output checks, overlong output receives version-correct SHOULD notes, and split input may instead receive an actual-status 4xx rejection with a 404 target and SHOULD-level restoration note without an invented precondition. Independent PNG/TEXT/N references and twenty discovery, normalization, parser, REPORT, mutation, adaptive-rejection, and cleanup loopback profiles guard the matrix | `19e.12b-carddav-payload-semantics` |
| 19e.13a | N | RFC 5545 §3.1/§3.3.11 and RFC 4791 §1.3/§5.3.2.1: malformed iCalendar folding, line endings, UTF-8, TEXT escapes, and base64 | Two valid controls precede thirteen isolated malformed probes covering orphan space/tab continuations, bare LF, standalone and truncated logical UTF-8, five TEXT escape/delimiter failures, and three inline-base64 failures. Every invalid create and overwrite requires 403/409 with direct CALDAV:valid-calendar-data; creates must remain absent and overwrites must preserve the valid baseline semantically. Properly folded and UTF-8-split-but-restorable controls prevent overbroad rejection, while classification unfolds physical lines before validating logical UTF-8, TEXT, and decoded binary. Independent reference checks and fifteen compliant, normalization, selective-acceptance, wrong-response, and stored-invalid loopback profiles guard cleanup and rollback | `19e.13a-calendar-malformed-payload` |
| 19e.13b | N | RFC 2426 §2.5–§2.6/§4, RFC 6350 §3.1–§3.4/§4/§6.2.2/§6.2.4, and RFC 6352 §6.3.2.1: malformed vCard folding, line endings, UTF-8, TEXT escapes, structured delimiters, and inline binary | Discovery drives fifteen isolated probes per advertised vCard 3.0/4.0 version: orphan space/tab continuations, bare LF, standalone and truncated logical UTF-8, four common FN escape failures, two structured-N failures, three binary failures, plus vCard 3 raw FN semicolon or vCard 4 empty-fold rejection. Every invalid create and overwrite requires a 4xx/5xx response with direct CARDDAV:valid-address-data and the actual status recorded; creates must remain absent and overwrites must preserve the valid baseline semantically. Proper controls cover version-correct FN semicolons, structured-N list commas, property order, folding, and decoded PNG binary. A restorable vCard 4 UTF-8 split remains adaptive: accepted input must round-trip with contiguous output, while 4xx rejection requires a 404 target and a SHOULD-level restoration note. Independent classification and twenty-seven discovery, normalization, selective-acceptance, wrong-response, stored-invalid, semantic-mutation, and cleanup loopback profiles guard the matrix | `19e.13b-carddav-malformed-payload` |
| 19e.14 | P | RFC 2426 and RFC 6350 cardinality/value rules: valid vCard 3.0 and 4.0 boundary fixtures | Discovery drives six vCard 3.0 and eight vCard 4.0 PUT/GET fixtures (14 round-trips when both are advertised): minimal required/optional documents, FN `1*` and ALTID-aware logical `*1` cardinality, repeated properties and text lists, N/ADR/ORG/GENDER/CLIENTPIDMAP structures, PREF 1/100, TYPE/PID/SORT-AS/LABEL/CALSCALE/MEDIATYPE parameters, language tags, complete/reduced/truncated temporal values and offsets, URI/GEO/TZ/boolean/integer/float values, and version-specific standard and X-extension tokens. Semantic comparison canonicalizes typed values and compares property multisets rather than lexical storage, ignoring property/parameter order, name case, and folding while enforcing vCard 4 VERSION placement and logical cardinality. Independent reference validation and fifteen compliant, normalization, discovery, mutation, cardinality, and cleanup loopback profiles guard the matrix | `19e.14-carddav-valid-boundaries` |
| 19e.15 | N | RFC 2426 and RFC 6350 required-property, cardinality, structure, parameter, temporal, and value rules; RFC 6352 §6.3.2.1: invalid vCard storage rejection | Discovery drives 14 vCard 3.0 and 49 vCard 4.0 isolated probes covering missing VERSION/FN/N, explicit cardinality limits, N/ADR/ORG/CLIENTPIDMAP structures, PREF/PID/TYPE/LANGUAGE/SORT-AS parameters, temporal forms and offsets, KIND/GENDER values, and typed URI/boolean/integer/float/language values. Every mandatory create and overwrite requires a 4xx/5xx response with direct CARDDAV:valid-address-data and the actual status recorded; creates must remain absent and overwrites must preserve the valid baseline semantically. Six vCard 3.0 and eighteen vCard 4.0 controls cover valid boundaries, including basic and extended vCard 3 dates, fractional seconds, and KIND/GENDER values. Unknown IANA tokens and exact non-cardinality duplication are adaptive: accepted objects round-trip semantically, while clean precondition/404 rejections are noted separately. Independent classification and twenty-six compliant, normalization, discovery, selective-acceptance, wrong-response, stored-invalid, semantic-mutation, and cleanup loopback profiles guard the matrix | `19e.15-carddav-invalid-values` |
| 19e.16 | P | RFC 6638 §3/§5 and RFC 5546 §3.1–§3.5: positive scheduling METHOD/component matrix at the actual CalDAV entry points | Discovery gates two-user inbox/outbox support, advertised VEVENT/VTODO components, and calendar transparency. Each advertised component drives eight implicit PUT/DELETE operations and seven generated messages: organizer create/modify REQUEST, attendee PARTSTAT modification and DELETE REPLY, add-attendee REQUEST or ADD, and two organizer DELETE CANCEL probes, plus a no-delivery baseline. Method-specific iTIP properties, UID/addresses, SEQUENCE, generated-parameter stripping, stored objects without METHOD, calendar add/update/removal, PARTSTAT, and SCHEDULE-STATUS effects are verified semantically. VFREEBUSY REQUEST uses the outbox free-busy POST entry point and requires per-recipient success plus METHOD:REPLY calendar-data with UTC intervals and semantic busy-period coverage; transparent calendars skip the busy-time fixture. Independent reference vectors and twenty-six compliant, ADD, folding/order, component-gating, delivery/storage/fault, and cleanup loopback profiles guard the matrix. General REQUEST/REPLY/CANCEL outbox POST probes and PUBLISH/REFRESH/COUNTER/DECLINECOUNTER/VJOURNAL are not treated as general RFC 6638 acceptance requirements | `19e.16-scheduling-method-matrix` |
| 19e.17a | N | RFC 6638 §3.2.3/§3.2.4 and RFC 4791 §1.3/§5.3.2.1: implicit scheduling-object PUT failures and related DELETE preconditions | Discovery gates two-user default-calendar/inbox support, advertised components, and supported media. Up to five isolated probes run as ten create/overwrite operations covering top-level METHOD, malformed DTSTART, unsupported VTODO, unsupported media/version, duplicate-UID create, and UID-changing overwrite. Every rejection requires 403/409 with the direct applicable CALDAV precondition, rejected creates remain absent, overwrites preserve their valid baselines semantically, and organizer/recipient calendar and inbox snapshots remain unchanged. Valid controls verify stored objects and REQUEST delivery; missing no-uid-conflict hrefs are SHOULD-level notes. Independent classification and eleven compliant, normalization, discovery, wrong-response, selective-acceptance, stored-invalid, and delivery-leak loopback profiles guard rollback and cleanup. Distinct stale-tag and default-calendar DELETE failures remain covered by 19d.16b and 19d.17; the complete invalid method/component tables remain in roadmap 19e.17 | `19e.17a-implicit-scheduling-failures` |
| 19e.19a | P | RFC 7265 §3.3–§3.7/§4/§5 and RFC 4791 §9.6: jCal structured values, parameters, and extensions | Stores one valid folded iCalendar fixture and requires semantic `application/calendar+json` GET; when jCal is advertised in `supported-calendar-data`, calendar-query and calendar-multiget must return the same decoded structure with exact href and media metadata. Validates three-element components, lowercase names, numeric GEO coordinate pairs, two-/three-part REQUEST-STATUS arrays, multi-value properties and parameters, singleton-parameter alternatives, VALUE removal, raw unknown values, and unknown extension properties/components while ignoring JSON whitespace and property/component/list order. Source iCalendar is semantically preserved, valid storage rejection fails rather than skips, and REPORT variants skip separately when not advertised. An independent converter matches hardcoded RFC-derived JSON; 21 compliant, discovery, reordering, malformed-structure, metadata, structured-value, extension-loss, and source-mutation loopback profiles guard cleanup. Scalar value conversion is implemented in 19e.19b, standard-property/multi-value conversion in 19e.19c, and standard-parameter conversion in 19e.19d; the remaining component/property/parameter matrix stays in roadmap 19e.19 and malformed input is implemented in case 19e.20 | `19e.19a-jcal-structured-values` |
| 19e.19b | P | RFC 7265 §3.5.1/§3.6/§4/§5 and RFC 5545 §3.3: jCal scalar value conversion and semantic source round-trips | Requires advertised text/calendar 2.0 storage and application/calendar+json 2.0. Eighteen isolated VEVENT sources each require successful PUT, semantic jCal GET, and plain-iCalendar source preservation: 18 PUTs and 36 GETs in the compliant profile. Coverage includes base64 BINARY with ENCODING preprocessing, JSON BOOLEAN, CAL-ADDRESS and default VALUE handling, DATE, local DATE-TIME with a matching VTIMEZONE containing STANDARD/DAYLIGHT observances, and floating DATE-TIME, positive DURATION, exact-rational FLOAT/INTEGER values including exponent forms, explicit-end and duration-end PERIOD values with chronology checks, DATE-UNTIL and singleton-form RECUR rules, escaped TEXT, UTC and timezone-defined local TIME, URI, and extended UTC-OFFSET. All sources are folded to at most 75 octets. The shared semantic converter handles folding, property/parameter/component order, default VALUE addition/removal, non-default types, numeric lexical variants, singleton parameter/RECUR forms, and decoded binary equality while preserving meaningful structured order and rejecting reduced-accuracy temporal forms, wrong JSON types, invalid base64, nonpositive durations, invalid offsets/chronology, and unescaped TEXT delimiters. Independent hardcoded RFC-derived references, sixteen jCal and ten plain-source mutation vectors, and twenty compliant, normalization, discovery, status/media, malformed-type, temporal, timezone-loss, numeric, structured, recurrence, VALUE-leak, property-loss, and source-fault loopback profiles verify exact counts and cleanup. Standard-property/multi-value conversion and standard parameters are implemented in 19e.19c and 19e.19d; the remaining component/property/parameter matrix and value variants stay in roadmap 19e.19 | `19e.19b-jcal-value-conversion` |
| 19e.19c | P | RFC 7265 §3.4–§3.6/§4/§5 and RFC 5545 §3.8: jCal standard-property and multi-value conversion | Requires advertised text/calendar 2.0 storage and application/calendar+json 2.0, with VEVENT coverage always and VTODO coverage when advertised. Fifteen isolated sources each require successful PUT, semantic jCal GET, and plain-iCalendar source preservation: 15 PUTs and 30 GETs in the compliant profile, or 14 PUTs and 28 GETs for a VEVENT-only calendar. Coverage includes GEO coordinate pairs, two-/three-field REQUEST-STATUS values, escaped CATEGORIES/RESOURCES text lists, EXDATE and RDATE DATE/DATE-TIME/PERIOD lists, ATTACH URI, absolute and negative TRIGGER values nested in VALARM, DATE RECURRENCE-ID with matching DTSTART, SEQUENCE/PRIORITY, repeated COMMENT instances, and VTODO DUE/PERCENT-COMPLETE/COMPLETED/CREATED/LAST-MODIFIED/STATUS. Semantic comparison handles folding, property/parameter/component order, default VALUE addition/removal, numeric lexical variants, and unordered list values while preserving coordinate, REQUEST-STATUS field, and PERIOD endpoint order, singleton cardinality, nested components, nonzero durations, and chronology. Independent hardcoded RFC-derived references, eighteen jCal and seven plain-source mutation vectors, and twenty-one compliant, discovery, normalization, status/media, cardinality, structured/list, nested-component, VALUE-leak, property-loss, and source-fault loopback profiles verify exact counts and cleanup. Scalar conversion is implemented in 19e.19b and standard-parameter/alarm-variant conversion in 19e.19d; the remaining component/property/parameter matrix stays in roadmap 19e.19 and malformed input is implemented in case 19e.20 | `19e.19c-jcal-standard-properties` |
| 19e.19d | P | RFC 7265 §3.5/§3.5.2/§4/§5 and RFC 5545 §3.2/§3.8: jCal standard parameters and alarm variants | Requires advertised text/calendar 2.0 storage and application/calendar+json 2.0. Nine isolated VEVENT sources each require successful PUT, semantic jCal GET, and plain-iCalendar source preservation: 9 PUTs and 18 GETs in the compliant profile. Coverage includes ATTENDEE CN/CUTYPE/DELEGATED-FROM/DELEGATED-TO/DIR/LANGUAGE/MEMBER/PARTSTAT/ROLE/RSVP/SENT-BY, ORGANIZER CN/DIR/LANGUAGE/SENT-BY, CONTACT/LOCATION ALTREP, CLASS/TRANSP, RELATED-TO RELTYPE, RECURRENCE-ID RANGE, AUDIO ATTACH FMTTYPE with DURATION/REPEAT, EMAIL required properties, and TRIGGER RELATED=END with DTEND. Semantic comparison handles quoted parameter delimiters, multi-value parameter arrays and their order, singleton string/array alternatives, default VALUE addition/removal, property/parameter order, 75-octet folding, and nested VALARM structure while preserving exact parameter values and property types. Independent hardcoded RFC-derived references, sixteen jCal and nine plain-source mutation vectors, and twenty compliant, normalization, discovery, status/media, parameter, recurrence, alarm, VALUE-leak, property-loss, and source-fault loopback profiles verify exact counts and cleanup. Structured, scalar, and standard-property conversion are implemented in 19e.19a, 19e.19b, and 19e.19c; the remaining component matrix stays in roadmap 19e.19 and malformed input is implemented in case 19e.20 | `19e.19d-jcal-standard-parameters` |
| 19e.20 | N | RFC 7265 §3.3–§3.6/§4/§5 and RFC 4791 §1.3/§5.2.4/§5.3.2.1: malformed jCal input and invalid typed values | Requires advertised jCal 2.0 input and first proves a valid control round-trips through jCal and, when separately advertised, iCalendar. Twenty-four mandatory probes plus a conditional unsupported-version probe run in create and overwrite forms, covering JSON syntax/trailing data, root/component/property/parameter shapes, lowercase names, VALUE leakage, GEO coordinates, REQUEST-STATUS arity, date-time form, categories, and unknown/text/calendar-address value types. Ordinary failures require 403/409 with direct CALDAV:valid-calendar-data; the overlapping version failure accepts supported-calendar-data or valid-calendar-data. Rejected creates remain absent and overwrites preserve valid baselines semantically, while valid-control or baseline rejection fails rather than skips. Independent classification covers all 25 vectors and normalized controls; 12 discovery, normalization, wrong-status/precondition/namespace, selective-acceptance, stored-invalid, and valid-control loopback profiles verify exact counts and cleanup. Positive structured, scalar, standard-property, and standard-parameter conversion are implemented in 19e.19a, 19e.19b, 19e.19c, and 19e.19d; the remaining component/property/parameter matrix stays in roadmap 19e.19 | `19e.20-jcal-invalid-input` |
| 19e.21a | P | RFC 6351 §3/§5/§6 and RFC 6352 §5.1.1/§6.2.2/§10.4: structured xCard conversion, extensions, and REPORT retrieval | Requires advertised text/vCard 4.0 storage and explicit xCard 4.0 support. A 19-property plain-vCard source drives semantic xCard GET plus addressbook-query and addressbook-multiget at depths 1 and 0, with exact UID filtering and hrefs, one 200 address-data response, explicit version 4.0, and an escaped PCDATA payload. Coverage includes N SORT-AS, repeated ADR streets with LABEL/PREF, ORG, GENDER, CLIENTPIDMAP, CATEGORIES TYPE/PID lists, PHOTO MEDIATYPE, REV timestamp, TZ UTC-offset, LANG, boolean/integer/float extensions, unknown property and parameter values using `unknown`, a property group, and an XML-namespace extension; VERSION is absent from xCard. Canonical comparison ignores property/parameter/TYPE-list order, formatting whitespace, and namespace prefixes while preserving expanded names, attributes, exact values, and structured child order. Plain-source comparison handles folding, property/parameter order, TYPE case, typed values, and canonical XML. An independent RFC-derived reference and sixteen compliant, normalization, discovery, media/version, href, payload-shape, extension-loss, structured-mutation, and source-mutation loopback profiles verify exact counts and cleanup. Value, standard-property, and parameter/cardinality conversion are implemented in 19e.21b, 19e.21c, and 19e.21d; only schema-mismatched temporal forms stay in roadmap 19e.21 | `19e.21a-xcard-structured-conversion` |
| 19e.21b | P | RFC 6350 §4 and RFC 6351 §4/§6: xCard temporal, text/URI-alternative, and scalar value conversion | Requires advertised text/vCard 4.0 storage and explicit xCard 4.0 support. Seventeen isolated four-property sources each require successful PUT, semantic xCard GET, and plain-vCard source preservation: 17 PUTs and 34 GETs in the compliant profile. Coverage includes basic, reduced, truncated, and text BDAY values; complete, time-only, and truncated ANNIVERSARY values; hour-offset REV timestamps; TEL/TZ/KEY/RELATED text and URI alternatives; boolean case, integer and float lexical variants, and lowercase language-tag normalization. Canonical comparison handles property/parameter/TYPE-list order, formatting whitespace, namespace prefixes, and valid boolean/integer/float lexical alternatives while preserving value types, structured child order, and exact text, temporal, URI, and language forms. Independent RFC-derived references, seven semantic mutation vectors, and twelve compliant, normalization, discovery, media, namespace, temporal, extension-loss, typed-value, and source-mutation loopback profiles verify exact counts and cleanup. Standard-property and parameter/cardinality conversion are implemented in 19e.21c and 19e.21d; only schema-mismatched temporal forms stay in roadmap 19e.21 | `19e.21b-xcard-value-conversion` |
| 19e.21c | P | RFC 6350 §5/§6 and RFC 6351 §5/§6: remaining standard xCard properties and parameter variants | Requires advertised text/vCard 4.0 storage and explicit xCard 4.0 support. Seventeen isolated sources each require successful PUT, semantic xCard GET, and plain-vCard source preservation: 17 PUTs and 34 GETs in the compliant profile. Coverage includes SOURCE, KIND, NICKNAME, NOTE, TITLE, ROLE, LOGO, MEMBER with its mandatory KIND:group companion, IMPP, SOUND, URL, FBURL, CALADRURI, CALURI, GEO, PRODID, and ADR GEO/TZ parameters, plus ALTID and LANGUAGE parameters. Exact URI delimiters, text escaping and list order, parameter value types, and structured ADR child order are validated semantically. Independent RFC-derived references, nine mutation vectors, and thirteen compliant, normalization, discovery, status/media, namespace, parameter, typed-value, extension-loss, structured-order, and source-mutation loopback profiles verify exact counts and cleanup. Parameter/cardinality conversion is implemented in 19e.21d; only schema-mismatched temporal forms stay in roadmap 19e.21 | `19e.21c-xcard-standard-properties` |
| 19e.21d | P | RFC 6350 §3.3/§4/§5/§6/§7.1 and RFC 6351 §5/§6: xCard parameter and cardinality conversion | Requires advertised text/vCard 4.0 storage and explicit xCard 4.0 support. Fourteen isolated sources each require successful PUT, semantic xCard GET, and plain-vCard source preservation: 14 PUTs and 28 GETs in the compliant profile. Coverage includes repeated FN instances, same-ALTID multilingual FN/N alternatives with untagged and distinct-ALTID N negative controls, repeated N components and SORT-AS lists, PREF 1/100 boundaries with invalid 0/101 controls, two CLIENTPIDMAP sources with EMAIL PID=1.1,2.1, a group containing EMAIL and TITLE, and default VALUE normalization for UID/FN/TZ/SOUND/PHOTO/TEL/KEY/RELATED/BDAY/PRODID. Canonical comparison handles property/parameter/TYPE-list order, formatting whitespace, folding, namespace prefixes, valid integer lexical alternatives, and explicit default VALUE addition/removal while preserving structured child order, exact values, group identity, PID mapping, and non-default/extension types. Independent RFC-derived references, nine mutation vectors, and seventeen compliant, normalization, discovery, status/media, namespace, parameter/cardinality, structured-order, typed-value, PID/group/default-type, property-loss, and source-mutation loopback profiles verify exact counts and cleanup. Only schema-mismatched temporal forms remain in roadmap 19e.21 | `19e.21d-xcard-parameter-cardinality` |
| 19e.22 | N | RFC 6351 and RFC 6352 §6.3.2.1: malformed xCard input on servers advertising xCard input | Requires advertised `application/vcard+xml` input and first proves a valid control round-trips through xCard and, when separately advertised, text/vCard 4.0. Twenty mandatory probes plus a conditional unsupported-version probe run in create and overwrite forms, covering XML syntax and trailing roots, root name/namespace, empty vCards, lowercase names, FN presence/value, N/ADR structure and order, group names, parameter placement, TYPE/PREF values and ranges, and GEO/BDAY/LANG types and values. Repeated FN instances are valid under RFC 6350 cardinality `1*` and are not rejection vectors; their positive conversion coverage is implemented in 19e.21d. Ordinary failures require a 4xx/5xx response with direct CARDDAV:valid-address-data; the overlapping version failure accepts supported-address-data or valid-address-data, and the actual status is recorded. Rejected creates return 404 and overwrites preserve valid baselines semantically, while valid-control or baseline rejection fails rather than skips. Canonical XML comparison ignores formatting whitespace and vCard/group/parameter/TYPE-list order while preserving namespaces, names, attributes, exact values, and N/ADR child order; plain vCard comparison handles folding, property order, TYPE tokens, and only default-type VALUE parameters. Independent classification covers all 21 vectors, normalized controls, and valid repeated FN instances; thirteen discovery, normalization, wrong-status/precondition/namespace, selective-acceptance, stored-invalid, and valid-control loopback profiles verify exact counts and cleanup. Structured, value, standard-property, and parameter/cardinality conversion are implemented in cases 19e.21a, 19e.21b, 19e.21c, and 19e.21d; only schema-mismatched temporal forms stay in roadmap 19e.21 | `19e.22-xcard-invalid-input` |
