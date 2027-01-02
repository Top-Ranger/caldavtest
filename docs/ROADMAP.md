# CalDAV / CardDAV Test Roadmap

The current registered-case inventory is in [FEATURES.md](FEATURES.md). This
document lists only work that is not implemented. The suite currently has 658
registered cases; a green run means those cases passed at their documented
requirement levels, not that every cited RFC or frozen draft is fully covered.

## Status

- **Open:** three design items: DeltaV optional-feature semantics, persistent
  cleanup journaling for uncatchable termination, and VTIMEZONE in iTIP
  scheduling messages.
- **Blocked or excluded:** three entries: `19d.31c`, Apple principal property
  search and WebDAV-Push.

## Open

### VTIMEZONE in iTIP scheduling messages

Test set 20 covers VTIMEZONE parsing for calendar object storage and query
filtering (20.1–20.18). VTIMEZONE handling in iTIP scheduling messages
(REQUEST/REPLY/CANCEL delivered through scheduling outbox POST and received in
the attendee Inbox) is not yet covered. The next design step is to derive the
fixture requirements from RFC 5546 §3.2 and the existing scheduling test
infrastructure: an organizer sends a REQUEST containing a VTIMEZONE-qualified
recurring event, and the test verifies the VTIMEZONE is preserved in the
delivered Inbox message and correctly applied when the attendee's server
expands the recurrence for free-busy reporting.

### Persistent cleanup journal for `SIGKILL` and host crashes

Run-scoped discovered reconciliation removes new server-generated objects after
normal returns, case failures, global-context cancellation, `SIGINT`, and `SIGTERM`.
It deliberately preserves the pre-run baseline and does not adopt stale objects.
Consequently, `SIGKILL`, power loss, or a host crash can still leave newly created
objects because no userspace defer runs, and a later run cannot distinguish those
objects from pre-existing user data. Case watchdog expiry and cleanup deadline
warnings have the same manual-cleanup requirement: a late case goroutine or failed
DELETE can leave residue that the next run preserves as part of its baseline.

The next design step is a local, permission-restricted persistent journal that
records target roots and baseline hrefs before writes, attributes newly discovered
hrefs during the run, and recovers only journal-owned residue on the next invocation.
The design must avoid storing credentials, must not delete concurrent external
writes, and must define behavior for stale or concurrently active journals. Until
then, use dedicated accounts and explicitly clean residue after uncatchable
termination; do not claim crash-proof cleanup.

### DeltaV optional-feature semantics

RFC 3253 is already pinned, so this is open design work rather than an external
specification blocker. The suite currently covers basic MKWORKSPACE discovery
and MERGE/MKWORKSPACE privilege denial, but it does not establish positive
workspace, UPDATE, MERGE, or merge-preview semantics.

The next design step is to derive the advertised feature-package, precondition,
and rollback matrix from RFC 3253 §6, §7, and §11. Do not infer support merely
from method names or from the existing privilege-denial probes. Add registered
cases and update [FEATURES.md](FEATURES.md) only after that matrix and its
fixture requirements are agreed.

## Blocked or excluded

### `19d.31c`: parameter-only selection

**Blocked by a normative specification conflict.** RFC 4791 §7.7/§9.6 and RFC
6352 §8.5/§10.4 prose can be read as requiring direct parameter-only selection,
but their normative DTDs define only component/property `name` and `novalue`
selectors. Implementing the prose literally would require inventing a selector
shape that the DTDs do not define.

This item needs a normative erratum or revised DTD before a conformance case can
be written. Parent-property parameter preservation is already implemented in
`19d.31a` and `19d.31b`; this blocker does not leave those cases open.

### Apple principal property search

**Blocked until a normative Apple document and revision are pinned.** The
`calendarserver-principal-property-search` DAV token and `CS:email-address-set`
property do not have a frozen normative Apple specification in this project.
The legacy `13a.1`–`13a.6` cases therefore remain registered but report
`SKIP (specification not pinned)` without executing their former Apple-specific
assertions.

RFC 3744 base behavior is implemented in `19i.5` and `19c.3`. Do not promote
implementation-observed Apple behavior into a requirement without the missing
normative reference.

### WebDAV-Push

**Excluded until an exact draft revision is pinned.**
[`draft-bitfire-webdav-push`](https://datatracker.ietf.org/doc/draft-bitfire-webdav-push)
is active, and the unversioned document link is not a stable compliance target.

After a revision is pinned, the design must cover SUBSCRIBE/UNSUBSCRIBE, VAPID,
and `push-register`/`push` semantics with positive and negative cases. No such
cases are currently registered.
