# Contributing to caldavtest

Guide for humans and AI coding assistants. Read [README.md](README.md) first,
then [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the design,
[docs/FEATURES.md](docs/FEATURES.md) for the current registered-case inventory,
and [docs/ROADMAP.md](docs/ROADMAP.md) for the two open design items and four
blocked or excluded entries. Inclusion in FEATURES.md alone does not establish
strict or complete standards coverage.

## Rules of the road

- All backend code is Go, with web UI assets embedded in the Go report package. Use the standard library except `golang.org/x/text/unicode/norm` for RFC 7616 NFC credentials; no new dependencies without discussion.
- `go build ./...`, `go vet ./...`, `gofmt -l .`, and `go test ./...` must all
  pass before pushing.
- No code comments; keep code self-explanatory, docs in Markdown.
- Never commit credentials; the tester redacts auth headers from logs/reports.
- The web UI must only ever bind loopback (enforced in `internal/config`).
- Work happens on a `vibe/<slug>-<suffix>` branch with a draft PR; see the
  GitHub workflow (PRs via `gh pr create --draft --body-file`).

## Documentation and evidence invariants

- Treat registration in `internal/groups/` as the source of truth. Compare
  `go run ./cmd/caldavtest -list-tests` with the final Case ID cells in
  `docs/FEATURES.md` as multisets. Whole-document occurrence counts are not an
  inventory check: one row can name multiple cases, and explanatory references
  can repeat an ID.
- FEATURES.md describes implemented behavior; ROADMAP.md contains only open,
  blocked, or excluded work. Audit narrative as well as tables when classifying
  remaining items, and record each blocker or exclusion and its next unblock step.
- Keep current feature requirements in FEATURES.md. Keep run-specific timings,
  request counters, and fault-profile outcomes in test or PR evidence instead.
  When condensing documentation, preserve every case and behavior cell, escape
  literal table pipes, and check section ordering, local anchors, and fences.
- Distinguish exhaustive reference-matrix validation from representative HTTP
  execution in reports. Profile-scoped helpers must call the same production
  runner and must not reduce registered full-profile coverage. Tester self-tests
  remain loopback-only; never contact an external conformance target or
  dereference cross-origin hrefs in test fixtures.

## Adding a test case

Registered groups live in `internal/groups/` and are registered from
`groups.Register` in `groups.go`. This example is the actual positive case
`5.11-put-valid-event-201` from `internal/groups/caldav.go`:

```go
{
    ID: "5.11-put-valid-event-201", Group: "caldav-core", Kind: harness.Positive,
    Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
    Run: func(ctx context.Context, t *harness.T) error {
        cal := mkCal(ctx, t, "cal-5-11", "VEVENT")
        obj := cal + "/event.ics"
        resp, err := t.Fixtures.Request(ctx, "PUT", obj, testdata.MustGet("ical/valid/event.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
        if err != nil {
            return err
        }
        t.ExpectStatusIn(resp.Status, 200, 201, 204)
        t.Fixtures.Track(obj)
        t.ExpectHeaderPresent(resp.Headers, "ETag")
        return nil
    },
},
```

Conventions for cases:

- `ID` = feature number + short slug (for example
  `5.11-put-valid-event-201`), so failures map to [docs/FEATURES.md](docs/FEATURES.md).
  Add or update the corresponding inventory row and keep ROADMAP.md limited to
  work that remains open, blocked, or excluded.
- Gate with `Requires` (DAV tokens) and/or `RequiresFunc` (any feature predicate:
  home sets, schedule URLs, jCal support, web UI presence).
- Use `t.Fixtures` for everything the case creates (MKCOL/MKCALENDAR/PUT/GET/
  DELETE/REPORT/Propfind/Request/Track) so cleanup and the path guard apply
  automatically. Use `t.Client` only for requests that must not be guarded or
  tracked (e.g. unauthenticated 401 probes with `client.Request{NoAuth: true}`).
- Assert with helpers including `t.ExpectStatus`, `t.ExpectStatusIn`,
  `t.ExpectHeaderPresent`, `t.ExpectBodyContains`, `t.ExpectMultistatus`,
  `t.ExpectHref`, and `t.ExpectResourcetype`; assertions record failures instead
  of aborting.
- For strict compliance cases, assert the exact status and named
  DAV/CS/CALDAV/CARDDAV precondition where the specification defines them.
  Where rejection is required but no unique status is assigned, require non-2xx
  with the named XML error when one is specified and record the actual status;
  do not invent a status or error element. Verify that negative
  requests cause no state change except specification-defined partial success,
  and demand atomic rollback only where normative. Handle RFC 7232's verified
  already-succeeded 2xx exception and validator restriction explicitly; never
  accept a generic 2xx for a required rejection. Report SHOULD-level checks
  separately from MUST-level failures and feature-gate MAY/optional behavior.
- PROPPATCH property-processing failures use 207 with failing propstat(s), commonly
  424 for dependent instructions; top-level 403 is for high-level rejection, not
  the default property-error shape. Compare payload semantics and decoded binary
  values rather than lexical storage or raw encoded bytes. Controlled DNS/Digest
  cases use injected resolver/transport fixtures so the suite still needs only a
  live server and credentials.
- Golden payloads live in `internal/testdata/data/...` and are loaded with
  `testdata.MustGet("...")`; generated payloads use helpers such as
  `ical.EventAt` and `vcard.Card`. The valid event fixture has UID
  `valid-event-1@caldavtest.local`.
- Keep cases independent: each creates and tracks its own fixtures, commonly via
  helpers such as `mkCal`; never assume another case's fixtures.

## Testing the tester

- Unit tests live next to the code (`*_test.go`) and cover every helper.
- End-to-end tests of the framework itself use in-process fake servers
  (`httptest`); see `internal/groups/e2e_test.go` and
  `internal/discovery/discovery_test.go` for the pattern. Loopback only —
  never bind or dial non-loopback addresses in tests.
- After the final edit, run the complete gate before delivery:

  ```sh
  test -z "$(gofmt -l .)" && go build ./... && go vet ./... && go test -count=1 ./... && go test -race -count=1 ./... && git diff --check
  ```

  The gate can take several minutes. Treat a command timeout as incomplete
  verification, not as a passed gate or a diagnosed assertion failure.

## Typical workflow

```sh
git checkout -b vibe/<slug>-<suffix>
# implement one open roadmap item or extend a current case
# update FEATURES.md and ROADMAP.md to match the registered inventory
# run the complete gate above after the final edit
git add <changed files> && git commit -m "Implement <case or design item>"
git push -u origin <branch>
gh pr create --draft --head <branch> --title "..." --body-file /tmp/pr-body.md
```
