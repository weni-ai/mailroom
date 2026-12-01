// Package humansupport produces the signals that make human support visible in the Shopping Assistant
// (WWC channel): typing, read, delivered, started, ended and the author of agent replies.
//
// The wire shapes are defined by the contracts at
// https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status
// (version 1.0.0). Tests load the pinned copies under specs/005-sa-human-support-status/contracts/.
// The structs here only implement them; nothing is redefined.
package humansupport

// Constants of the contract. A test compares them with the values read from the schemas.
const (
	ActionTypeTypingIndicator   = "typing_indicator"
	ActionTypeHumanSupportEvent = "human_support_event"
	ActionTypeMessageStatus     = "message_status"

	AuthorTypeHumanAgent = "human_agent"
	AuthorIDPrefix       = "ha_"
	AuthorIDHexLen       = 32
	AuthorNameMaxLen     = 80 // runes

	EventStarted = "started"
	EventEnded   = "ended"

	StatusDelivered = "delivered"
	StatusRead      = "read"

	// MaxStatusIDs is the maximum number of ids in a single message_status update
	MaxStatusIDs = 200
)

// Author is who wrote a message (contract: human-support-shared#/$defs/author, human_agent variants only)
type Author struct {
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
	ID   string `json:"id,omitempty"`
}

// HumanSupportEvent is a start or end of a human support period
type HumanSupportEvent struct {
	EventID    string `json:"event_id"`
	Event      string `json:"event"`
	OccurredAt string `json:"occurred_at"`
}

// MessageStatusUpdate is a status update for one or more shopper messages
type MessageStatusUpdate struct {
	IDs    []string `json:"ids"`
	Status string   `json:"status"`
}

// ActionMetadata is the metadata of an action queued for courier
type ActionMetadata struct {
	ActionType        string               `json:"action_type"`
	Author            *Author              `json:"author,omitempty"`
	HumanSupportEvent *HumanSupportEvent   `json:"human_support_event,omitempty"`
	MessageStatus     *MessageStatusUpdate `json:"message_status,omitempty"`
}

// RoomCallbackUser is the user of a chats-engine callback. It has no last name on purpose (BD-003): the last
// name is never read by mailroom.
type RoomCallbackUser struct {
	FirstName string `json:"first_name"`
	Email     string `json:"email"`
}

// TypingStartContent is the content of a typing.start callback
type TypingStartContent struct {
	Room string            `json:"room"`
	User *RoomCallbackUser `json:"user"`
}

// MsgReadContent is the content of a msg.read callback. ExternalIDs is a list of interface{} on purpose: an item
// that is not a string is discarded, it does not fail the event.
type MsgReadContent struct {
	Room        string        `json:"room"`
	ExternalIDs []interface{} `json:"external_ids"`
}

// ReplyMetadata is the metadata of an agent reply (msg.create) that is kept in msgs_msg.metadata
type ReplyMetadata struct {
	ChatsMsgUUID         string  `json:"chats_msg_uuid"`
	ResponseToExternalID string  `json:"response_to_external_id,omitempty"`
	Author               *Author `json:"author,omitempty"`
}
