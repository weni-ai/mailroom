package humansupport

import "regexp"

// ClientMessageIDPattern is the format of the id of a shopper message (contract: clientMessageId)
var ClientMessageIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// IsValidClientMessageID returns whether the passed in id has the format of a shopper message id
func IsValidClientMessageID(id string) bool {
	return ClientMessageIDPattern.MatchString(id)
}

// IsValidIDCount returns whether the number of ids of a callback is within the limits of the contract (1 to
// MaxStatusIDs). It is checked on the count received, before any id is discarded.
func IsValidIDCount(n int) bool {
	return n >= 1 && n <= MaxStatusIDs
}

// FilterExternalIDs keeps only the items that are strings with the format of a shopper message id and removes
// repeated ones, preserving the order of the first occurrence. Invalid items are discarded, they never fail the event.
func FilterExternalIDs(raw []interface{}) []string {
	seen := make(map[string]bool, len(raw))
	ids := make([]string, 0, len(raw))

	for _, item := range raw {
		id, ok := item.(string)
		if !ok || !IsValidClientMessageID(id) || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
