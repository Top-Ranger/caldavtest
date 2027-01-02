package groups

import (
	"context"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

// mkDavCol creates a plain DAV collection fixture under the current home and
// returns its path (relative, without leading slash).
func mkDavCol(ctx context.Context, t *harness.T, name string) string {
	col := davCol(t, name)
	if err := t.Fixtures.MKCOL(ctx, col); err != nil {
		panic(err)
	}
	return col
}

func mkGenericDavCol(ctx context.Context, t *harness.T, name string) string {
	col := davGenericCol(t, name)
	if err := t.Fixtures.MKCOL(ctx, col); err != nil {
		panic(err)
	}
	return col
}

func mkReq(method, path string) client.Request {
	return client.Request{Method: method, Path: path}
}

func parseStatusCode(line string) (int, error) {
	return dav.StatusCode(line)
}

// Register attaches all roadmap test groups to the runner. Each package
// per roadmap section (core, locking, acl, caldav, carddav, ...) registers
// its groups here as they are implemented.
func Register(r *harness.Runner) {
	registerCore(r)
	registerWebDAV(r)
	registerLocking(r)
	registerCalDAV(r)
	registerCardDAV(r)
	registerPayload(r)
	registerRobustness(r)
	registerHTTP(r)
	registerNegotiation(r)
	registerSync(r)
	registerVersioning(r)
	registerExtensions(r)
	registerDASL(r)
	registerStrictDASL(r)
	registerStrictDASLScope(r)
	registerStrictDASLInvalid(r)
	registerStrictDASLLimit(r)
	registerStrictDASLCompare(r)
	registerStrictDASLReject(r)
	registerACL(r)
	registerOperational(r)
	registerScheduling(r)
	registerITIP(r)
	registerSharing(r)
	registerProxy(r)
	registerPPS(r)
	registerPrivateEvents(r)
	registerPrivateComments(r)
	registerStrictLink(r)
	registerStrictServiceDiscovery(r)
	registerStrictDigest(r)
	registerStrictConditionals(r)
	registerStrictETags(r)
	registerStrictSync(r)
	registerStrictScheduling(r)
	registerStrictSchedulingMatrix(r)
	registerStrictSchedulingPrivileges(r)
	registerStrictSchedulingDenial(r)
	registerStrictSchedulingEntryPoints(r)
	registerStrictRevision(r)
	registerStrictImplicitFailures(r)
	registerStrictFreeBusyInvalid(r)
	registerStrictITIPMatrix(r)
	registerStrictValue(r)
	registerStrictFreeBusyRecipients(r)
	registerStrictFreeBusyConsistency(r)
	registerStrictForceSend(r)
	registerStrictScheduleReply(r)
	registerStrictScheduleTag(r)
	registerStrictAllowedChanges(r)
	registerStrictPolicy(r)
	registerStrictAgent(r)
	registerStrictAgentAttendee(r)
	registerStrictRecurrence(r)
	registerStrictCalendarData(r)
	registerStrictRequiredCalendarData(r)
	registerStrictTemporalData(r)
	registerStrictRecurrenceData(r)
	registerStrictAlarmData(r)
	registerStrictAlarmActions(r)
	registerStrictPayloadCalendar(r)
	registerStrictPayloadCardDAV(r)
	registerStrictMalformedCalendar(r)
	registerStrictMalformedCardDAV(r)
	registerStrictCardBoundaries(r)
	registerStrictInvalidCardValues(r)
	registerStrictLimits(r)
	registerStrictLimitBoundaries(r)
	registerStrictLimitRejection(r)
	registerStrictFilters(r)
	registerStrictReports(r)
	registerStrictTimezone(r)
	registerStrictTimezoneFiltering(r)
	registerStrictVTimezone(r)
	registerStrictNonstandard(r)
	registerStrictNonstandardCardDAV(r)
	registerStrictPartialCardDAV(r)
	registerStrictCardConversion(r)
	registerStrictCardAdditionalFormats(r)
	registerStrictCardConversionNegative(r)
	registerStrictJCalStructured(r)
	registerStrictJCalValues(r)
	registerStrictJCalProperties(r)
	registerStrictJCalParameters(r)
	registerStrictJCalComponents(r)
	registerStrictJCalRecurrence(r)
	registerStrictJCalInput(r)
	registerStrictJCalVariants(r)
	registerStrictJCalEnumeration(r)
	registerStrictJCalWeekdays(r)
	registerStrictJCalOrdinals(r)
	registerStrictJCalInvalid(r)
	registerStrictXCardConversion(r)
	registerStrictXCardValues(r)
	registerStrictXCardTemporal(r)
	registerStrictXCardProperties(r)
	registerStrictXCardParameters(r)
	registerStrictXCardInvalid(r)
	registerStrictCurrentPrincipal(r)
	registerStrictCollationCalendar(r)
	registerStrictCollationCardDAV(r)
	registerStrictCardMultiget(r)
	registerStrictCardFilters(r)
	registerStrictCardInvalidFilters(r)
	registerStrictCardUnsupportedFilters(r)
	registerStrictQuota(r)
	registerStrictQuotaMethod(r)
	registerStrictBind(r)
	registerStrictBindFailure(r)
	registerStrictBindParent(r)
	registerStrictOrdering(r)
	registerStrictOrderingPosition(r)
	registerStrictOrderingCapabilities(r)
	registerStrictOrderingInvalid(r)
	registerStrictRedirectRefs(r)
	registerStrictAvailability(r)
}
