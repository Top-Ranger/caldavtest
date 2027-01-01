# Tester Architecture

Design of the Go black-box test suite (`cmd/caldavtest` + `internal/*`). The suite
talks to a running CalDAV/CardDAV server over HTTP(S) only; it never touches server
internals, databases, or configuration files.

## Goals

1. **Black-box**: the server is reached only through its HTTP API with credentials.
2. **Feature-gated**: advertised capabilities and discovered principal/collection
   properties decide which cases run; inapplicable cases report `SKIP`.
3. **Non-destructive and repeatable**: each run creates namespaced fixtures, tracks
   them for cleanup, preserves the discovered pre-run baseline, and verifies removal
   even after failures. Discovered final reconciliation requires dedicated test
   accounts as described below.
4. **Deterministic and debuggable**: seeded randomness, recorded seeds, sanitized
   exchanges, and machine-readable reports.

## Component map

```
cmd/caldavtest          CLI entrypoint: flags, wiring, exit code
internal/config         Flags and environment overrides, validation, secret handling
internal/client         HTTP transport: Basic/Digest auth, TLS options, timeouts,
                        retries, redirect/auth controls, request/response logging
internal/discovery      Feature detection -> Features struct gating all groups
internal/dav            WebDAV XML model, multistatus parsing, request-body builders
internal/ical           iCalendar/iTIP builders, parsing, and validation helpers
internal/vcard          vCard builders, parsing, and validation helpers
internal/fixtures       Namespaced and discovered fixture registries, path guard, verified cleanup
internal/harness        Group registry, gating, case runner, assertions, results
internal/groups         Registered test cases; groups.Register(runner)
internal/report         Console/JUnit/JSON reporters, sanitized logs, loopback web UI
internal/testdata       Embedded golden payloads under data/
```

Data flow: `config -> client -> discovery -> harness -> (fixtures, dav/ical/vcard) -> report`.
The module uses Go 1.23 and the existing `golang.org/x/text` dependency for RFC 7616
NFC credential handling.

## Execution model

- A **group** declares its feature requirements and registered cases. A case has an
  ID, positive/negative kind, and a Run function with this shape:

  ```go
  func(ctx context.Context, t *harness.T) error
  ```

- The runner schedules **cases** through a cancellation-aware semaphore. The default
  is one concurrent case; `-parallel N` permits N concurrent cases. Fixture names are
  collision-free, but parallel cases can still observe each other's scheduling
  messages and shared account state. Use parallelism only for independently isolated
  cases; the full stateful and scheduling matrix runs sequentially.
- The global run context applies to the run, `-case-timeout` bounds each started case
  (five minutes by default, `0` disables it), and `-req-timeout` applies to each
  request. Case expiry reports `ERROR` without waiting indefinitely for the case
  goroutine. Per-case fixture cleanup uses a detached 15-second context, discovered
  final reconciliation uses a detached two-minute context, scheduling baseline
  restoration uses a detached 30-second context, and scheduling ACL provisioning
  restoration uses a detached 60-second context. Cancellation of the run does not
  skip teardown. Cleanup deadlines emit a loud `WARNING` when exceeded.
- Assertion failures are recorded on `harness.T` and take precedence over a returned
  case error. `harness.ErrNotApplicable` and `fixtures.ErrUnsupported` produce
  `SKIP`; other case errors and recovered panics produce `ERROR`.
- Results are `PASS`, `FAIL`, `SKIP`, or `ERROR`. Recorded assertion failures take
  precedence over a returned error, followed by a recorded skip, then
  `ErrNotApplicable`/`ErrUnsupported`, then other errors. Any failure, error, or
  global cleanup error makes the run unsuccessful. Case cleanup details are added
  to the case result, and a nominal `PASS` can become `ERROR` when teardown fails.

## Feature discovery (`internal/discovery`)

1. `OPTIONS` reads `DAV` and `Allow` tokens, including calendar/access, address book,
   ACL, DeltaV, proxy, synchronization, and DASL capabilities.
2. Discovery resolves `current-user-principal` through the configured root and
   well-known paths, then queries principal properties such as calendar/address-book
   home sets, scheduling Inbox/Outbox URLs, and calendar user addresses.
3. Collection PROPFINDs discover resource types, supported components and payload
   formats, scheduling properties, sync support, limits, and related features.
4. The resulting `Features` struct gates groups and supplies discovered URLs to
   fixtures and cases. Plain-home probing distinguishes `PlainHome`, which passed a
   generic-collection plus text-file round-trip, from `GenericHome`, which passed
   generic MKCOL even if text-file storage was unavailable.

## Test data and fixtures

### Embedded and generated payloads

`internal/testdata/data` contains 21 embedded files across `ical`, `itip`, and
`vcard`. Tests access them through `testdata.MustGet` and enumerate them with
`testdata.List`; the embedded files are immutable. Generated payloads use the
`internal/ical` and `internal/vcard` helpers. XML request bodies are built by
`internal/dav` rather than stored as universal fixture manifests.

Round-trips compare parsed semantics where the format allows it, including decoded
binary values, rather than requiring identical lexical storage. Negative cases
assert only the rollback or partial success required by the governing specification.

### Fixture registry and request guard

The harness constructs fixture state with:

```go
fixtures.NewRun(cl, seed, allowedPrefixes)
```

`fixtures.Run` provides `MKCOL`, `MKCALENDAR`, `PUT`, `PUTGolden`, `GET`, `DELETE`,
`Request`, `RequestNoRedirect`, `Track`, `Propfind`, `Options`, `REPORT`, and
`Cleanup`. Cases normally use the harness-owned `t.Fixtures` value. `Track` registers
a created href; the allowed-prefix guard rejects unintended paths. Direct client use
is reserved for probes that intentionally need different authentication, redirect,
or tracking behavior.

Generic-collection provisioning uses `PlainHome` first and `GenericHome` second.
When neither probe verified generic MKCOL, `davCol` reports `SKIP` instead of
attempting to provision a generic collection in a CalDAV- or CardDAV-only home.
Path-only security probes use `davPath` and still execute without provisioning.
This preserves coverage on servers that permit generic collections inside a
calendar home while avoiding invalid provisioning on servers that reject MKCOL itself.

Cleanup releases tracked locks, deletes tracked hrefs in reverse order, accepts
2xx/404 deletion results, and verifies absence with GET 404 and PROPFIND fallback.
It returns teardown details, including transport failures from either verification
request, instead of silently ignoring leaks.

### Discovered final reconciliation

Tracked cleanup alone cannot remove every object generated by a scheduling server:
a later read or snapshot can fail before a helper registers the generated Inbox
href. The CLI therefore also constructs a run-scoped discovered registry for each
validated user. Its targets are the discovered calendar/address-book homes, plain
and generic WebDAV homes, and scheduling Inbox/Outbox; principal collections are not targets.

Before cases run, the registry records hrefs from every successfully listed target
root and its immediate collections. After all cases finish, it rescans those same
roots, finds newly appearing same-origin hrefs inside the configured prefixes,
deletes them deepest-first, and verifies absence. This covers direct second-user
writes, server-generated Inbox messages, and newly created collections even when a
case failed. Pre-existing hrefs are never adopted or deleted, and an unreadable
baseline root is not adopted.

**Use dedicated test accounts and do not run other clients against them during a
run.** Black-box href comparison cannot distinguish a test-created object from an
external object created concurrently under the same root; final reconciliation
treats every new href in a configured target as run-owned. This is why the registry
is not safe for shared production accounts.

`SIGINT`, `SIGTERM`, case failure, and global-context cancellation still execute the
deferred reconciliation with a fresh context. `SIGKILL`, power loss, and a host
crash cannot execute userspace defers. There is currently no persistent journal or
stale-object adoption, so objects left by those events and residues that predate a
run are preserved and require explicit dedicated-account cleanup. Normal repeated
runs do not accumulate newly generated scheduling objects when cleanup completes
without warnings.

### Deadline and leftover behavior

A case watchdog bounds the tester, not the server or the Go scheduler. On expiry the
runner cancels the case context and records `ERROR` without waiting forever. Go
cannot kill the underlying goroutine, so a case that ignores cancellation can unwind
late, issue a late write, or run its own deferred cleanup after its result was
reported. Stop the tester process and do not access the accounts with other clients
until that old process is gone.

Tracked and discovered cleanup use detached, bounded contexts so run cancellation
does not skip teardown. Reaching a cleanup deadline prints
`WARNING: cleanup ... fixtures may be left behind` to stderr. Central tracked and
discovered cleanup also returns that warning in case teardown details or global
`cleanupErrors`; group-specific deferred helpers emit the stderr warning before
their own error handling. DELETE and verification are not transactional: a server
can fail after partial deletion, return HTTP 500, become unreachable, or ignore
cancellation. A warning therefore means possible residue, not proof that every
fixture remains or that cleanup succeeded.

After any watchdog expiry, cleanup warning, cancellation, or uncatchable termination,
inspect the dedicated accounts before rerunning. Use the report seed and the
`caldavtest-run-...` fixture namespace to identify owned collections and objects,
and also inspect calendar homes, address-book homes, generic WebDAV homes, and
scheduling Inbox/Outbox collections for server-generated messages. Remove confirmed
test residue explicitly. Final reconciliation compares against the pre-run baseline;
it deliberately preserves stale or pre-existing hrefs and cannot clean residue from
an earlier run automatically. Shared production accounts are unsafe because the
same baseline comparison cannot distinguish concurrent external writes.

## Secrets and sanitization

Credentials come from flags, the documented environment overrides, netrc, or
`-pass-stdin`; they must never be committed or printed. Log and report sanitization
uses this sensitive-header expression:

```text
(?i)^(authorization|cookie|www-authenticate|proxy-authorization)$|(?i)(token|secret|api[-_]?key)
```

The web UI is loopback-only, and non-loopback listen addresses are refused.

## Reporting

- JSON reports contain `results` and `features` data for tooling, plus a top-level
  `cleanupErrors` array when global cleanup fails.
- JUnit reports contain per-case `testcases` for CI. Each global cleanup error is a
  separate `fixtures` / `discovered-cleanup` error testcase and increases the suite
  test count; it is not added to the registered case inventory.
- Console output prints results, discovered features, a summary, and global cleanup
  errors.
- Log files contain the seed, user, features, results, a cleanup-error section when
  needed, and sanitized HTTP exchanges.
- The loopback web UI exposes live progress, results, and global cleanup errors
  without providing a public listener.

Global cleanup errors also produce an unsuccessful exit status. Reports do not embed
credentials or a universal fixture manifest.

## Client retries and failure handling

The client supports Basic and Digest authentication, not bearer authentication.
Transport errors and HTTP 503 are retried up to three times with linear 500 ms
backoff; other HTTP statuses are returned to the case. HTTP 429 honors `Retry-After`
for up to five retries with waits no greater than 90 seconds unless the request sets
`NoThrottleRetry`.

Each case recovers from panics so one case does not terminate the process. Global
and per-case watchdogs bound the run, while detached bounded cleanup contexts allow
tracked fixtures to be removed and teardown failures or stuck cleanup to be reported.
