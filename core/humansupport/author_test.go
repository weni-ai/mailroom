package humansupport

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	testSecret  = "test-only-secret"
	testProject = "7b1f2d9a-3c4e-4f50-9a1b-0c2d3e4f5a6b"
)

func expectedAuthorID(secret, project, email string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(project + ":" + email))
	return "ha_" + hex.EncodeToString(mac.Sum(nil))[:32]
}

func TestBuildAuthor(t *testing.T) {
	a := BuildAuthor(testSecret, testProject, "Julia", "julia@loja.com.br")
	assert.Equal(t, AuthorTypeHumanAgent, a.Type)
	assert.Equal(t, "Julia", a.Name)
	assert.Equal(t, expectedAuthorID(testSecret, testProject, "julia@loja.com.br"), a.ID)
	assert.Len(t, a.ID, 35)
	assert.Regexp(t, `^ha_[0-9a-f]{32}$`, a.ID)
	assert.False(t, a.IsDegraded())

	// e-mail in another case or with spaces gives the same id
	b := BuildAuthor(testSecret, testProject, "Julia", "  Julia@Loja.com.BR ")
	assert.Equal(t, a.ID, b.ID)

	// other project or other e-mail gives other ids
	assert.NotEqual(t, a.ID, BuildAuthor(testSecret, "00000000-0000-4000-8000-000000000000", "Julia", "julia@loja.com.br").ID)
	assert.NotEqual(t, a.ID, BuildAuthor(testSecret, testProject, "Julia", "maria@loja.com.br").ID)
	assert.NotEqual(t, a.ID, BuildAuthor("other-secret", testProject, "Julia", "julia@loja.com.br").ID)
}

func TestBuildAuthorName(t *testing.T) {
	// trimmed
	assert.Equal(t, "Julia", BuildAuthor(testSecret, testProject, "  Julia \n", "j@x.com").Name)

	// cut to 80 runes, not bytes
	long := strings.Repeat("é", 100)
	assert.Equal(t, strings.Repeat("é", 80), BuildAuthor(testSecret, testProject, long, "j@x.com").Name)

	// omitted when empty, but the id stays
	for _, name := range []string{"", "   ", "\t"} {
		a := BuildAuthor(testSecret, testProject, name, "j@x.com")
		assert.Equal(t, "", a.Name)
		assert.NotEqual(t, "", a.ID)
	}
}

func TestBuildAuthorDegraded(t *testing.T) {
	tcs := []struct {
		name                              string
		secret, project, firstName, email string
	}{
		{"no secret", "", testProject, "Julia", "j@x.com"},
		{"no project", testSecret, "", "Julia", "j@x.com"},
		{"no email", testSecret, testProject, "Julia", ""},
		{"blank email", testSecret, testProject, "Julia", "   "},
		{"invalid email", testSecret, testProject, "Julia", "not-an-email"},
		{"email with display name", testSecret, testProject, "Julia", "Julia <j@x.com>"},
	}

	for _, tc := range tcs {
		a := BuildAuthor(tc.secret, tc.project, tc.firstName, tc.email)
		// only the type: no name without id, and never absent
		assert.Equal(t, &Author{Type: AuthorTypeHumanAgent}, a, tc.name)
		assert.True(t, a.IsDegraded(), tc.name)
	}
}
