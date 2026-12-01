package testdata

import (
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom/core/models"
)

// InsertWWCChannel inserts a WWC (web chat) channel, the type the Shopping Assistant talks through
func InsertWWCChannel(db *sqlx.DB, org *Org, name string) *Channel {
	ch := InsertChannel(db, org, "WWC", name, []string{"ext"}, "SR", map[string]interface{}{})
	models.FlushCache()
	return ch
}

// DeleteChannel deletes a channel inserted by a test. Everything that references it (msgs, URNs with affinity,
// counts) has to be removed first, which testsuite.Reset(ResetData) does.
func DeleteChannel(db *sqlx.DB, channel *Channel) {
	db.MustExec(`UPDATE contacts_contacturn SET channel_id = NULL WHERE channel_id = $1`, channel.ID)
	db.MustExec(`DELETE FROM channels_channelcount WHERE channel_id = $1`, channel.ID)
	db.MustExec(`DELETE FROM channels_channel WHERE id = $1`, channel.ID)
	models.FlushCache()
}

// InsertContactURNOnChannel inserts a contact URN that has affinity with the given channel
func InsertContactURNOnChannel(db *sqlx.DB, org *Org, contact *Contact, urn urns.URN, priority int, channel *Channel) models.URNID {
	scheme, path, _, _ := urn.ToParts()

	var id models.URNID
	must(db.Get(&id,
		`INSERT INTO contacts_contacturn(org_id, contact_id, scheme, path, identity, priority, channel_id) 
		 VALUES($1, $2, $3, $4, $5, $6, $7) RETURNING id`, org.ID, contact.ID, scheme, path, urn.Identity(), priority, channel.ID,
	))
	return id
}

// WWCShopper is a contact that talks through a WWC channel, as the Shopping Assistant shoppers do
type WWCShopper struct {
	Contact *Contact
	Channel *Channel
	URNID   models.URNID

	// URN is the contact URN as mailroom holds it for a ticket, with its `id` and `channel` parameters
	URN urns.URN
}

// InsertWWCShopper inserts a WWC channel, a contact and its only URN, on that channel
func InsertWWCShopper(db *sqlx.DB, org *Org, name string) *WWCShopper {
	channel := InsertWWCChannel(db, org, name+" channel")
	contact := InsertContact(db, org, flows.ContactUUID(uuids.New()), name, envs.NilLanguage)

	path := string(uuids.New())
	urn := urns.URN("ext:" + path)
	urnID := InsertContactURNOnChannel(db, org, contact, urn, 1000, channel)

	full, err := urns.NewURNFromParts("ext", path, fmt.Sprintf("id=%d&channel=%s", urnID, channel.UUID), "")
	must(err)

	return &WWCShopper{Contact: contact, Channel: channel, URNID: urnID, URN: full}
}
