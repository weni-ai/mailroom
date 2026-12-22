// Package routingstate publishes, per contact URN and channel, who answers the contact: the agent, a human ticket or
// a flow waiting for a reply. The Nexus turn runtime reads it before taking a webchat message itself, because those
// messages no longer pass through mailroom (Nexus spec 012, contract contact-routing-state).
package routingstate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/goflow/flows"
	"github.com/sirupsen/logrus"
)

const (
	StateAgent  = "agent"
	StateTicket = "ticket"
	StateFlow   = "flow"

	keyPrefix  = "agent-routing"
	version    = 1
	ttlSeconds = 3600
)

type record struct {
	V           int    `json:"v"`
	State       string `json:"state"`
	ContactUUID string `json:"contact_uuid,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

// Key is the Redis key of a contact URN on a channel; the URN is hashed so no key holds a phone number.
func Key(channelUUID, urnIdentity string) string {
	digest := sha256.Sum256([]byte(urnIdentity))
	return keyPrefix + ":" + channelUUID + ":" + hex.EncodeToString(digest[:])
}

// Value is the JSON stored under Key.
func Value(state, contactUUID string, now time.Time) []byte {
	value, _ := json.Marshal(record{V: version, State: state, ContactUUID: contactUUID, UpdatedAt: now.UnixMilli()})
	return value
}

// Publish writes the state of one URN on one channel.
func Publish(rc redis.Conn, channelUUID, urnIdentity, state, contactUUID string) error {
	if channelUUID == "" || urnIdentity == "" {
		return nil
	}
	_, err := rc.Do("SET", Key(channelUUID, urnIdentity), Value(state, contactUUID, time.Now()), "EX", ttlSeconds)
	return err
}

// PublishForContact writes the state for every URN of the contact that has a channel. Failures are logged: the
// state is advisory and the runtime re-checks it before answering.
func PublishForContact(rp *redis.Pool, contact *flows.Contact, state string) {
	if rp == nil || contact == nil {
		return
	}
	rc := rp.Get()
	defer rc.Close()
	for _, contactURN := range contact.URNs() {
		channel := contactURN.Channel()
		if channel == nil {
			continue
		}
		if err := Publish(rc, string(channel.UUID()), string(contactURN.URN().Identity()), state, string(contact.UUID())); err != nil {
			logrus.WithError(err).WithField("state", state).Error("error publishing contact routing state")
		}
	}
}
