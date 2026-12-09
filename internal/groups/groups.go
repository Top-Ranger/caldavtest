package groups

import (
	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func mkReq(method, path string) client.Request {
	return client.Request{Method: method, Path: path}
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
	registerProxy(r)
}
