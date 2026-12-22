package routingstate

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestKeyHashesTheURN(t *testing.T) {
	key := Key("chan-1", "ext:abc")

	assert.True(t, strings.HasPrefix(key, "agent-routing:chan-1:"))
	assert.Len(t, key, len("agent-routing:chan-1:")+64)
	assert.NotContains(t, key, "abc")
	assert.Equal(t, key, Key("chan-1", "ext:abc"))
	assert.NotEqual(t, key, Key("chan-2", "ext:abc"))
}

func TestValueFollowsTheContract(t *testing.T) {
	var decoded map[string]interface{}
	assert.NoError(t, json.Unmarshal(Value(StateTicket, "c-1", time.UnixMilli(1766356264000)), &decoded))

	assert.Equal(t, map[string]interface{}{"v": float64(1), "state": "ticket", "contact_uuid": "c-1", "updated_at": float64(1766356264000)}, decoded)
}
