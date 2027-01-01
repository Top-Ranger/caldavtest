# caldavtest

<img src="assets/logo.svg" alt="caldavtest logo" width="160">

The logo is derived from the Go gopher, originally designed by [Renée French](https://reneefrench.blogspot.com/) and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

A black-box conformance and interoperability test suite for **CalDAV** and **CardDAV**
servers, written in Go. The suite needs only a running server and valid credentials;
it never touches server internals. It creates and tries to clean up its test data, preserves
pre-existing hrefs, and reconciles newly discovered fixtures so repeated runs do not
accumulate server-generated scheduling objects. Use dedicated test accounts as
described in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

**Status:** 635 test cases in `internal/groups/` are listed with their case IDs in
[docs/FEATURES.md](docs/FEATURES.md). [docs/ROADMAP.md](docs/ROADMAP.md) contains
two open design items and three blocked or excluded entries:
`19d.31c`, Apple principal property search and WebDAV-Push.

## Documentation map

| Document | Contents |
|----------|----------|
| [docs/ROADMAP.md](docs/ROADMAP.md) | Only open, blocked, or excluded future work, with the reason and next required design or specification step |
| [docs/FEATURES.md](docs/FEATURES.md) | Current case inventory: every registered case in `internal/groups/`, mapped to its case ID; inclusion does not imply strict or complete standards coverage |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Design of the tester: packages, discovery, execution model, fixture/test-data lifecycle, retries, reporting, and secrets handling |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to add or extend a test case, run the suite, and open a PR |

## RFC coverage

These references define the implemented inventory and open design scope, not a
claim that every requirement is implemented. See [docs/FEATURES.md](docs/FEATURES.md)
for current cases and [docs/ROADMAP.md](docs/ROADMAP.md) for remaining work.

| RFC | Title | Relevance |
|-----|-------|-----------|
| RFC 9110 | HTTP Semantics | Base HTTP method/status semantics used by WebDAV |
| RFC 4918 | WebDAV | Core methods: OPTIONS, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK, GET, PUT, DELETE |
| RFC 7232 | Conditional Requests in HTTP | If-Match / If-None-Match / If-Modified-Since / If-Unmodified-Since |
| RFC 7240 | Prefer Header in WebDAV | Preference tokens, `return=minimal` / `return=representation`, `Preference-Applied`, and `Vary: Prefer` |
| RFC 5789 | PATCH Method for HTTP | XML patch documents on resources |
| RFC 5689 | Extended MKCOL | Collection creation with a request body |
| RFC 3744 | WebDAV ACL | Principals, privileges, ACEs, ACL REPORT, need-privileges |
| RFC 3253 | DeltaV | VERSION-CONTROL, CHECKOUT/CHECKIN, MKWORKSPACE; optional workspace/UPDATE/MERGE design remains open |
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

Beyond the RFCs, [FEATURES section 17](docs/FEATURES.md#17-operational--practical-http-surface-beyond-the-rfcs--each-runs-only-if-detected)
documents the practical HTTP surface of real servers (web UI login/CSRF/sessions,
compression, TLS/HTTP2, rate limiting, CORS, request-smuggling probes). These
probes are detection-gated and report `SKIP` when absent.

## Drafts and vendor extensions

Implemented extensions are pinned to frozen documents and gated on their
advertised `DAV` token. Active drafts without a pinned revision are excluded.
Apple principal property search remains blocked until a normative Apple document
and revision are supplied.

| Draft / extension | Document | Current status |
|---|---|---|
| Apple CalDAV Sharing (Sept 2012) + notifications (Mar 2012), `CS:` namespace | [caldav-sharing.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-sharing.txt), [caldav-notifications.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-notifications.txt) | Implemented in 18a and 19h. Only behavior defined by the frozen Apple documents is in scope |
| WebDAV resource sharing (2016, `DAV:` namespace) | [draft-pot-webdav-resource-sharing-04](https://datatracker.ietf.org/doc/html/draft-pot-webdav-resource-sharing-04) | Implemented in 18b and 19l, including discovery, invitations, mounts, notifications, access enforcement, property transfer, revocation, and cleanup |
| Apple CalDAV Proxy (Nov 2012, `CS:` namespace) | [caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt) | Implemented in 7 and 19i, including indirect groups and exact privilege matrices |
| Apple principal property search (`calendarserver-principal-property-search`, `CS:email-address-set`) | [RFC 3744](https://datatracker.ietf.org/doc/html/rfc3744) defines only the base REPORT; no frozen Apple specification is cited | **Blocked:** base RFC profiles are implemented in 19i.5 and 19c.3; legacy 13a cases skip until a normative Apple document and revision are pinned |
| Apple private events (`calendarserver-private-events`, `X-CALENDARSERVER-ACCESS`) | [caldav-privateevents.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privateevents.txt) | Implemented in 19j with feature-gated owner, non-owner, filtering, method, transition, property-protection, and scheduling behavior |
| Apple private comments (`calendarserver-private-comments`, `X-CALENDARSERVER-PRIVATE-COMMENT`, `X-CALENDARSERVER-ATTENDEE-REF`) | [caldav-privatecomments.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privatecomments.txt) | Implemented in 19k for the frozen sched-04/RFC 2446/RFC 4791 profile |
| WebDAV-Push (`webdav-push` DAV token) | [draft-bitfire-webdav-push](https://datatracker.ietf.org/doc/draft-bitfire-webdav-push) | **Excluded:** active draft with no pinned revision; pin one before adding SUBSCRIBE/UNSUBSCRIBE, VAPID, and `push-register`/`push` tests |

## How it works

1. **Discovery** — `OPTIONS` reads the `DAV` header; `/.well-known` is probed;
   `current-user-principal` is resolved and queried for `calendar-home-set`,
   `addressbook-home-set`, schedule inbox/outbox URLs, etc. The result is a
   `Features` struct that gates every test group.
2. **Feature-gated groups** — a group runs only if its feature is advertised
   (`DAV` token or predicate); otherwise its cases report `SKIP (not advertised)`.
3. **Positive and negative cases** — [FEATURES](docs/FEATURES.md) records the
   current status, property, precondition, payload, and state assertions for each
   case. Specification-defined partial success and RFC 7232's verified
   already-succeeded exception are explicit; actual status is recorded where the
   specification assigns no unique status.
4. **Fixtures** — every case gets a per-run namespaced fixture set under the
   discovered home sets, guarded by a client-side path allow-list, and torn down
   with verification (404 checks) even on failure. A final discovered-href pass also
   removes new server-generated objects, including scheduling Inbox messages that a
   failed case could not register explicitly.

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

# run all tests except selected IDs
go run ./cmd/caldavtest -server ... -except 5.2-mkcalendar-creates

# combine filters: -only chooses candidates, then -except removes matches
go run ./cmd/caldavtest -server ... -only 0.1-options-dav-header,5.2-mkcalendar-creates -except 5.2-mkcalendar-creates
```

Use dedicated test accounts and do not access them with other clients during a run.
Final reconciliation treats every newly appearing href under a discovered test home
as run-owned; it preserves the pre-run baseline but cannot attribute concurrent
external writes. `SIGINT` and `SIGTERM` still clean up with a fresh context.
`SIGKILL`, power loss, and host crashes cannot run userspace cleanup and have no
persistent journal yet; see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and
[docs/ROADMAP.md](docs/ROADMAP.md).

Server, credential, and files-home settings have these environment equivalents;
other flags do not automatically have environment variables:

`CALDAVTEST_SERVER`, `CALDAVTEST_USER`, `CALDAVTEST_PASS`,
`CALDAVTEST_PASS_STDIN`, `CALDAVTEST_NETRC`, `CALDAVTEST_AUTH`,
`CALDAVTEST_USER2`, `CALDAVTEST_PASS2`, `CALDAVTEST_USER3`,
`CALDAVTEST_PASS3`, and `CALDAVTEST_FILES_HOME`.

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
| `-case-timeout` | `5m` | Per-case watchdog; `0` disables it. Expiry reports `ERROR`, cancels the case context, and warns that late unwinding may leave fixtures |
| `-parallel` | `1` | Concurrent test cases; use only for isolated cases because shared scheduling/account state can still interact |
| `-seed` | random | RNG seed for generated fixtures (recorded in reports) |
| `-report` / `-out` | `console` / stdout | `console`, `junit`, or `json` |
| `-log-file` | — | Sanitized run log file |
| `-webui` / `-webui-addr` | off / `127.0.0.1:8080` | Live web UI, loopback only. When started without `-server`/`-user`, the web UI opens a configuration form first; every test-run setting can be entered there and the run starts on submit. Launch controls and `-pass-stdin` remain CLI-only |
| `-list-tests` | `false` | List all test/section IDs and exit (no server required) |
| `-only` | — | Comma-separated test IDs to run (default: all) |
| `-except` | — | Comma-separated test IDs to omit; applied after `-only` when both are set, so exclusion wins for IDs in both lists |
| `-well-known` | `true` | Probe `/.well-known` endpoints during discovery |
| `-files-home` | auto-detected | Path of a plain WebDAV area for the generic RFC 4918 cases (env `CALDAVTEST_FILES_HOME`). Discovery probes the calendar/address book homes and common file areas such as `/dav/file/<user>/`; a verified plain home is preferred, a collection-only generic home preserves MKCOL coverage, and cases skip when generic MKCOL is refused |

Exit codes: `0` all pass/skip, `1` case failures or global cleanup errors, `2` usage/config error.
A case watchdog expiry or a `WARNING: cleanup ... fixtures may be left behind` message means cleanup is not guaranteed: a case goroutine can unwind late, and failed or timed-out DELETE/verification requests can leave namespaced objects and server-generated scheduling messages. Do not reuse those dedicated accounts until their residue has been inspected and removed; see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md#deadline-and-leftover-behavior).
During a run, stderr shows a live progress bar (counts of pass/fail/skip/error);
with `-webui` the same progress is a stacked bar in the browser, together with the
per-case results table, cleanup errors, and `/results.json`. The results page updates
in place while the run is active and stops polling when the run finishes. Cases can be
filtered by status, with details expanded on demand. The responsive UI uses embedded
styles, inline JavaScript, and the local logo; it loads no third-party assets.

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
  fixtures/             namespaced/discovered fixtures, path guard, verified cleanup
  harness/              group/case runner, feature gating, P/N kinds, assertions
  groups/               registered test groups (registration point)
  report/               console/junit/json, log file, web UI, CLI progress bar
docs/                   ROADMAP.md (open/blocked work), FEATURES.md (current
                        inventory), ARCHITECTURE.md (design)
```

## Development

```sh
go build ./... && go vet ./... && go test ./...   # all must pass
gofmt -l .                                          # must print nothing
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to add or extend test cases.
