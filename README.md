# caldavtest

<img src="assets/logo.svg" alt="caldavtest logo" width="160">

The logo is derived from the Go gopher, originally designed by [Renée French](https://reneefrench.blogspot.com/) and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

A black-box conformance and interoperability test suite for **CalDAV** and **CardDAV**
servers, written in Go. The suite needs only a running server and valid credentials;
it never touches server internals, and it creates and cleans up all of its own test
data, so runs are repeatable and non-destructive.

**Status:** 601 test cases in `internal/groups/` are listed with their case IDs in
[docs/FEATURES.md](docs/FEATURES.md). A strict feature audit found missing and
overly permissive coverage across the listed specifications; [roadmap section 19](docs/ROADMAP.md#19-strict-compliance-audit-backlog)
now tracks the new tests and the existing cases that must be tightened. A green
run is not yet a claim of complete RFC or frozen-draft conformance.

## Documentation map

| Document | Contents |
|----------|----------|
| [docs/ROADMAP.md](docs/ROADMAP.md) | The test plan: implemented sections 0–18 plus section 19, the strict compliance audit backlog for missing tests and assertions that must be tightened |
| [docs/FEATURES.md](docs/FEATURES.md) | Existing case inventory: every case in `internal/groups/`, mapped to its case ID; inclusion does not imply strict or complete standards coverage |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Design of the tester: packages, discovery, execution model, fixture/test-data lifecycle, secrets handling |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to add a roadmap section or test case, run the suite, and open a PR |

## RFC coverage

These references define the audit scope, not a claim that every requirement is
implemented. See [roadmap section 19](docs/ROADMAP.md#19-strict-compliance-audit-backlog)
for the missing and insufficiently strict tests in each area.

| RFC | Title | Relevance |
|-----|-------|-----------|
| RFC 9110 | HTTP Semantics | Base HTTP method/status semantics used by WebDAV |
| RFC 4918 | WebDAV | Core methods: OPTIONS, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK, GET, PUT, DELETE |
| RFC 7232 | Conditional Requests in HTTP | If-Match / If-None-Match / If-Modified-Since / If-Unmodified-Since |
| RFC 7240 | Prefer Header in WebDAV | Preference tokens, `return=minimal` / `return=representation`, `Preference-Applied`, and `Vary: Prefer` |
| RFC 5789 | PATCH Method for HTTP | XML patch documents on resources |
| RFC 5689 | Extended MKCOL | Collection creation with a request body |
| RFC 3744 | WebDAV ACL | Principals, privileges, ACEs, ACL REPORT, need-privileges |
| RFC 3253 | DeltaV | VERSION-CONTROL, CHECKOUT/CHECKIN, MKWORKSPACE (optional) |
| RFC 4791 | CalDAV | MKCALENDAR, calendar-query / multiget / free-busy-query, calendar properties |
| RFC 6638 | CalDAV Scheduling | Schedule in/outbox, iTIP over HTTP (calendar proxy is an Apple extension — see the drafts table below) |
| RFC 6578 | Collection Synchronization | sync-collection REPORT, sync tokens |
| RFC 6352 | CardDAV | Address books, addressbook-query / multiget |
| RFC 5545 | iCalendar | Calendar payload validation |
| RFC 5546 | iTIP | Scheduling message payload rules per method |
| RFC 2426 / RFC 6350 | vCard 3.0 / 4.0 | Address book payload validation |
| RFC 7265 / RFC 6351 | jCal / xCard | JSON and XML content negotiation |
| RFC 5397 | Current Principal Extension | `current-user-principal` discovery |
| RFC 5323 | WebDAV SEARCH (DASL) | basicsearch REPORT (optional) |
| RFC 5785 | Well-Known URIs | Base `/.well-known/` URI space |
| RFC 6764 | CalDAV/CardDAV Service Discovery | SRV/TXT bootstrapping and the required `/.well-known/caldav` and `/.well-known/carddav` redirects (§5) |
| RFC 8288 | Web Linking | `Link` headers |
| RFC 7616 | HTTP Digest Auth | Auth scheme matrix |
| RFC 4331 / 5842 / 3648 / 4437 / 7953 | Optional extensions | Quota, bindings, ordered collections, redirect refs, VAVAILABILITY |

Beyond the RFCs, roadmap section 17 covers the practical HTTP surface of real servers
(web UI login/CSRF/sessions, compression, TLS/HTTP2, rate limiting, CORS,
request-smuggling probes) — detection-gated, reported as `SKIP` when absent.

## Drafts and vendor extensions

Implemented extensions and roadmap candidates are pinned to frozen documents.
Multi-family implementation is preferred for new work, but frozen single-vendor
Apple drafts remain in the audit backlog; limited support affects how often a
group skips, not its conformance requirements. Implemented groups are gated on
the advertised `DAV` token and report `SKIP` when absent. Active drafts without
a pinned revision are excluded.

| Draft / extension | Document | Implementation / roadmap | Audit disposition |
|---|---|---|---|
| Apple CalDAV Sharing (Sept 2012) + notifications (Mar 2012), `CS:` namespace | [caldav-sharing.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-sharing.txt), [caldav-notifications.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-notifications.txt) | Partial — section 18a; gaps in 19h | Frozen Apple specs implemented by Apple CalendarServer and sabre/dav. Only draft-defined behavior is in scope; public links and per-object permissions remain excluded |
| WebDAV resource sharing (2016, `DAV:` namespace) | [draft-pot-webdav-resource-sharing-04](https://datatracker.ietf.org/doc/html/draft-pot-webdav-resource-sharing-04) | Partial — section 18b and 19l.1/19l.2/19l.3/19l.3a/19l.4/19l.5/19l.6/19l.6a/19l.7/19l.8/19l.8a/19l.9/19l.9a/19l.10/19l.10a implemented; resource-sharing roadmap complete | Frozen IETF draft; token, share-privilege, initial sharing-state discovery, DAV:share enforcement, multiple-sharee mutations, feature-gated instant access, missing/wrong-media plus malformed-sharee handling, invitation/addition/update/revocation notification documents, accept/reply mount and owner-state behavior, invalid create-in/target/media replies, decline replies, silent invitation deletion, read-only/read-write content enforcement, owner reflection, designated per-instance versus live-property profiles, instance-dependent sharing roles with explicit cross-ACL enforcement, COPY/MOVE sharing-property transfers with original-resource URI stability and protected sharing-property PROPPATCH/allprop behavior and sharee mount deletion with literal owner invite-status updates and post-revocation/former-alias read/write denial with owner-state preservation are implemented |
| Apple CalDAV Proxy (Nov 2012, `CS:` namespace) | [caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt) | Partial — section 7; gaps in 19i | Frozen Apple spec implemented by Apple CalendarServer and sabre/dav; indirect groups and exact privileges remain |
| Apple principal property search (`calendarserver-principal-property-search`, `CS:email-address-set`) | [RFC 3744](https://datatracker.ietf.org/doc/html/rfc3744) defines only the base REPORT; no frozen Apple specification is cited | Base RFC profiles implemented in 19i.5; section 13a token cases `SKIP (specification not pinned)` | RFC 3744 base behavior is tested with discovered properties and restored fixtures. Apple-specific semantics remain unasserted until a normative document and revision are supplied |
| Apple private events (`calendarserver-private-events`, `X-CALENDARSERVER-ACCESS`) | [caldav-privateevents.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privateevents.txt) | 19j.1/19j.1a/19j.2/19j.3/19j.4/19j.5/19j.5a/19j.6/19j.7 implemented; private-events roadmap complete | Owner round-trips, PUBLIC normal-ACL behavior, invalid-property rejection, non-owner non-PUBLIC store denial, non-owner PRIVATE ACL denial, CONFIDENTIAL and RESTRICTED filtering with exact component allowlists and query-matching controls, the CONFIDENTIAL/RESTRICTED non-owner method matrix, access reapplication across PUT and COPY/MOVE, DAV:owner protection, and scheduling POST rejection are feature-gated; private comments remain tracked separately in 19k |
| Apple private comments (`calendarserver-private-comments`, `X-CALENDARSERVER-PRIVATE-COMMENT`, `X-CALENDARSERVER-ATTENDEE-REF`) | [caldav-privatecomments.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privatecomments.txt) | 19k.1/19k.2/19k.3/19k.3a/19k.4/19k.5/19k.6 implemented; private-comments roadmap complete | Token discovery, attendee REPLYs, organizer comment creation/update, clearing, attendee removal, CANCEL sanitization, No/No processing, client-forgery/duplicate rejection, server-output timestamp/reference validation, and recurring/multi-component/two-attendee mapping are feature-gated for the frozen sched-04/RFC 2446/RFC 4791 profile |
| WebDAV-Push (`webdav-push` DAV token) | [draft-bitfire-webdav-push](https://datatracker.ietf.org/doc/draft-bitfire-webdav-push) | Excluded | Active draft with no pinned revision. Pin a revision before adding SUBSCRIBE/UNSUBSCRIBE, VAPID registration, and `push-register`/`push` tests |

## How it works

1. **Discovery** — `OPTIONS` reads the `DAV` header; `/.well-known` is probed;
   `current-user-principal` is resolved and queried for `calendar-home-set`,
   `addressbook-home-set`, schedule inbox/outbox URLs, etc. The result is a
   `Features` struct that gates every test group.
2. **Feature-gated groups** — a group runs only if its feature is advertised
   (`DAV` token or predicate); otherwise its cases report `SKIP (not advertised)`.
3. **Positive and negative cases** — the roadmap requires spec-mandated status codes,
   properties, and preconditions where defined, actual-status recording where no
   unique status is assigned, and state verification after negative requests.
   Specification-defined partial success and RFC 7232's verified already-succeeded
   exception are explicit. Section 19 identifies existing cases that still accept
   broad status ranges or even 2xx for invalid requests and must be tightened.
4. **Fixtures** — every case gets a per-run namespaced fixture set under the
   discovered home sets, guarded by a client-side path allow-list, and torn down
   with verification (404 checks) even on failure.

## Usage

```sh
# build / run
go build ./cmd/caldavtest
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret

# machine-readable report for CI
go run ./cmd/caldavtest -server ... -report junit -out report.xml

# sanitized run log (all HTTP exchanges, credentials redacted)
go run ./cmd/caldavtest -server ... -log-file run.log

# live results web UI (loopback only; non-loopback bind is refused)
go run ./cmd/caldavtest -server ... -webui -webui-addr 127.0.0.1:8080

# web UI only — configure everything in the browser, then tests start automatically
go run ./cmd/caldavtest -webui

# list all test/section IDs (no server needed)
go run ./cmd/caldavtest -list-tests

# run only selected tests by ID
go run ./cmd/caldavtest -server ... -only 0.1-options-dav-header,5.2-mkcalendar-creates
```

All flags have env equivalents (`CALDAVTEST_SERVER`, `CALDAVTEST_USER`,
`CALDAVTEST_PASS`, `CALDAVTEST_AUTH`):

| Flag | Default | Meaning |
|------|---------|---------|
| `-server` | — (required unless `-webui` without server) | Server base URL |
| `-user` / `-pass` | — (required unless `-webui` without user) | Credentials (falls back to `-netrc` / `~/.netrc` when unset) |
| `-pass-stdin` | `false` | Read the password from the first line of stdin |
| `-netrc` | `~/.netrc` if present | netrc file with `machine`/`login`/`password` entries |
| `-user2` / `-pass2` | — | Optional second account for multi-user ACL/proxy tests |
| `-user3` / `-pass3` | — | Optional third account for multi-sharee notification tests |
| `-auth` | `auto` | `auto`, `basic`, or `digest` (RFC 7616) |
| `-insecure` | `false` | Skip TLS verification (lab servers only) |
| `-req-timeout` | `30s` | Per-request timeout |
| `-timeout` | `30m` | Global run timeout |
| `-parallel` | `1` | Parallel test cases (fixture names are collision-free) |
| `-seed` | random | RNG seed for generated fixtures (recorded in reports) |
| `-report` / `-out` | `console` / stdout | `console`, `junit`, or `json` |
| `-log-file` | — | Sanitized run log file |
| `-webui` / `-webui-addr` | off / `127.0.0.1:8080` | Live web UI, loopback only. When started without `-server`/`-user`, the web UI opens a configuration form first; all settings can be entered there and the run starts on submit |
| `-list-tests` | `false` | List all test/section IDs and exit (no server required) |
| `-only` | — | Comma-separated test IDs to run (default: all) |
| `-well-known` | `true` | Probe `/.well-known` endpoints during discovery |
| `-files-home` | auto-detected | Path of a plain WebDAV area for the generic RFC 4918 cases (env `CALDAVTEST_FILES_HOME`). Discovery probes the calendar/address book homes and common file areas such as `/dav/file/<user>/`; when found it is preferred for plain-collection cases, otherwise they fall back to the calendar/address book home |

Exit codes: `0` all pass/skip, `1` failures, `2` usage/config error.
During a run, stderr shows a live progress bar (counts of pass/fail/skip/error);
with `-webui` the same progress is a stacked bar in the browser, together with the
per-case results table and `/results.json`.

## Repository layout

```
cmd/caldavtest/         CLI entrypoint (flags -> discovery -> run -> report)
assets/                 logo (embedded via go:embed, served by the web UI)
internal/
  config/               flags + env, validation (incl. loopback-only web UI)
  client/               HTTP transport: Basic/Digest auth, cookie jar, retries,
                        per-request NoRedirect/NoAuth, sanitized exchange log
  discovery/            OPTIONS/well-known/principal PROPFIND -> Features
  dav/                  typed multistatus model + all request-body builders
  ical/ vcard/          payload builders + RFC 5545/5546/2426/6350 validators
  testdata/             embedded golden payloads (valid/invalid ics, vcf, iTIP)
  fixtures/             per-run namespaced fixtures, path guard, verified cleanup
  harness/              group/case runner, feature gating, P/N kinds, assertions
  groups/               roadmap sections as test groups (registration point)
  report/               console/junit/json, log file, web UI, CLI progress bar
docs/                   ROADMAP.md (test plan), FEATURES.md (implemented tests),
                        ARCHITECTURE.md (design)
```

## Development

```sh
go build ./... && go vet ./... && go test ./...   # all must pass
gofmt -l .                                          # must print nothing
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to add or extend test cases.
