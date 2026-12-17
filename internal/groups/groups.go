package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"caldavtest/internal/client"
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

func mkReq(method, path string) client.Request {
	return client.Request{Method: method, Path: path}
}

// parseStatusCode extracts the numeric code from a raw HTTP status line
// (fmt.Sscanf does not support the %* suppression verb).
func parseStatusCode(line string) (int, error) {
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return 0, fmt.Errorf("unparseable status line %q", line)
	}
	return strconv.Atoi(fields[1])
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
	registerACL(r)
	registerOperational(r)
	registerScheduling(r)
	registerITIP(r)
	registerSharing(r)
	registerProxy(r)
	registerPPS(r)
}
