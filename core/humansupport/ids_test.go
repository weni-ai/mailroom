package humansupport

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFilterExternalIDs(t *testing.T) {
	long := strings.Repeat("a", 65)
	exact := strings.Repeat("b", 64)

	tcs := []struct {
		name     string
		raw      []interface{}
		expected []string
	}{
		{"valid ids keep order", []interface{}{"msg_1", "msg-2", "MSG3"}, []string{"msg_1", "msg-2", "MSG3"}},
		{"non strings are discarded", []interface{}{"msg_1", 42, nil, true, map[string]interface{}{}, "msg_2"}, []string{"msg_1", "msg_2"}},
		{"invalid format is discarded", []interface{}{"a b", "", long, "ok", "ç"}, []string{"ok"}},
		{"64 chars is valid", []interface{}{exact}, []string{exact}},
		{"duplicates removed keeping first position", []interface{}{"a", "b", "a", "c", "b"}, []string{"a", "b", "c"}},
		{"nothing left", []interface{}{1, "a b"}, []string{}},
		{"nil input", nil, []string{}},
	}

	for _, tc := range tcs {
		assert.Equal(t, tc.expected, FilterExternalIDs(tc.raw), tc.name)
	}
}

func TestIsValidIDCount(t *testing.T) {
	assert.False(t, IsValidIDCount(0))
	assert.True(t, IsValidIDCount(1))
	assert.True(t, IsValidIDCount(200))
	assert.False(t, IsValidIDCount(201))
}
