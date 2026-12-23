package zendesk

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestZendeskStatusIsClosed(t *testing.T) {
	assert.True(t, zendeskStatusIsClosed("solved"))
	assert.True(t, zendeskStatusIsClosed("closed"))
	assert.True(t, zendeskStatusIsClosed("SOLVED"))
	assert.True(t, zendeskStatusIsClosed("resuelto"))
	assert.True(t, zendeskStatusIsClosed("cerrado"))
	assert.True(t, zendeskStatusIsClosed("resolvido"))
	assert.True(t, zendeskStatusIsClosed("fechado"))
	assert.True(t, zendeskStatusIsClosed("Fechado"))
	assert.True(t, zendeskStatusIsClosed("FECHADO"))
	assert.False(t, zendeskStatusIsClosed("open"))
	assert.False(t, zendeskStatusIsClosed("new"))
	assert.False(t, zendeskStatusIsClosed("pending"))
	assert.False(t, zendeskStatusIsClosed("hold"))
	assert.False(t, zendeskStatusIsClosed(""))
}

func TestZendeskStatusIsFinal(t *testing.T) {
	assert.True(t, zendeskStatusIsFinal("closed"))
	assert.True(t, zendeskStatusIsFinal("Closed"))
	assert.True(t, zendeskStatusIsFinal("CLOSED"))
	assert.True(t, zendeskStatusIsFinal("cerrado"))
	assert.True(t, zendeskStatusIsFinal("Cerrado"))
	assert.True(t, zendeskStatusIsFinal("fechado"))
	assert.True(t, zendeskStatusIsFinal("Fechado"))
	assert.True(t, zendeskStatusIsFinal("FECHADO"))
	assert.False(t, zendeskStatusIsFinal("solved"))
	assert.False(t, zendeskStatusIsFinal("resuelto"))
	assert.False(t, zendeskStatusIsFinal("resolvido"))
	assert.False(t, zendeskStatusIsFinal("open"))
	assert.False(t, zendeskStatusIsFinal(""))
}
