package humansupport

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/mail"
	"strings"
	"unicode/utf8"
)

// BuildAuthor builds the author of an agent message from the first name and e-mail of the Live Desk user.
//
// The id is "ha_" + the first AuthorIDHexLen hex chars of HMAC-SHA256(secret, "<project_uuid>:<lowercased e-mail>").
// It is stable per agent and project, and it is not reversible to the e-mail. The name is the first name trimmed and
// cut to AuthorNameMaxLen runes, and it is omitted when empty or when the id can not be computed (the contract
// forbids a name without an id).
//
// When the secret, the project UUID or a valid e-mail is missing, the author is degraded to only its type, so that
// the message is never read as written by the AI agent. Neither the e-mail nor the secret is kept anywhere.
func BuildAuthor(secret, projectUUID, firstName, email string) *Author {
	author := &Author{Type: AuthorTypeHumanAgent}

	normalized, ok := normalizeEmail(email)
	if secret == "" || projectUUID == "" || !ok {
		return author
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(projectUUID + ":" + normalized))
	author.ID = AuthorIDPrefix + hex.EncodeToString(mac.Sum(nil))[:AuthorIDHexLen]
	author.Name = trimName(firstName)

	return author
}

// IsDegraded returns whether the author could not be given an id
func (a *Author) IsDegraded() bool {
	return a.ID == ""
}

// normalizeEmail trims and lowercases a plain e-mail address, returning false if it is empty or invalid
func normalizeEmail(email string) (string, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", false
	}

	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", false
	}
	return email, true
}

// trimName trims the first name and cuts it to AuthorNameMaxLen runes
func trimName(name string) string {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > AuthorNameMaxLen {
		name = string([]rune(name)[:AuthorNameMaxLen])
	}
	return strings.TrimSpace(name)
}
