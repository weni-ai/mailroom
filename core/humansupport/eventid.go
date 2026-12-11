package humansupport

import (
	"crypto/sha1" //nolint:gosec // UUIDv5 is defined over SHA-1 (RFC 4122); not used for security
	"fmt"
)

// eventIDNamespace is the UUIDv5 namespace of human support events (research.md D-07)
var eventIDNamespace = [16]byte{0x4d, 0x3f, 0x6c, 0x0e, 0x8a, 0x52, 0x4b, 0x1d, 0x9e, 0x7f, 0x3a, 0x1c, 0x5b, 0x9d, 0x2e, 0x60}

// EventID returns the deterministic event_id of an event of a ticket: the UUIDv5 of "<ticket_uuid>:<event>" in the
// human support namespace. It needs no clock and no state, so a retried or duplicated event has the same id.
func EventID(ticketUUID, event string) string {
	return uuidV5(eventIDNamespace, ticketUUID+":"+event)
}

// uuidV5 computes a name-based UUID version 5 (RFC 4122)
func uuidV5(namespace [16]byte, name string) string {
	h := sha1.New() //nolint:gosec // see import
	h.Write(namespace[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)

	var u [16]byte
	copy(u[:], sum[:16])
	u[6] = (u[6] & 0x0f) | 0x50 // version 5
	u[8] = (u[8] & 0x3f) | 0x80 // variant RFC 4122

	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}
