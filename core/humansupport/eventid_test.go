package humansupport

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUUIDV5KnownVector(t *testing.T) {
	// uuid5(NAMESPACE_DNS, "www.example.com")
	dns := [16]byte{0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	assert.Equal(t, "2ed6657d-e927-568b-95e1-2665a8aea6a2", uuidV5(dns, "www.example.com"))
}

func TestEventID(t *testing.T) {
	const ticket = "e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2"

	assert.Equal(t, "2d7cc97b-afbb-567b-847a-b3bdd509b547", EventID(ticket, EventStarted))
	assert.Equal(t, "cd10052a-44d7-51c9-83b6-499f068b9f17", EventID(ticket, EventEnded))

	// deterministic and distinct per event
	assert.Equal(t, EventID(ticket, EventStarted), EventID(ticket, EventStarted))
	assert.NotEqual(t, EventID(ticket, EventStarted), EventID(ticket, EventEnded))
}
