package humansupport

import (
	"testing"

	"github.com/nyaruka/gocommon/urns"
	"github.com/stretchr/testify/assert"
)

func TestSelectWWCURN(t *testing.T) {
	tel := urns.URN("tel:+16055741111?id=1&channel=aaaa&priority=1000")
	wwc1 := urns.URN("ext:abc?id=2&channel=wwc-1&priority=900&auth=secret-token")
	wwc2 := urns.URN("ext:def?id=3&channel=wwc-2&priority=800")

	isWWC := func(u urns.URN) bool {
		q, _ := u.Query()
		return q.Get("channel") == "wwc-1" || q.Get("channel") == "wwc-2"
	}

	// the preferred URN wins when it is WWC
	assert.Equal(t, urns.URN("ext:def?channel=wwc-2&id=3"), selectWWCURN([]urns.URN{wwc2, tel, wwc1}, isWWC))

	// otherwise the first WWC one, in the order given
	assert.Equal(t, urns.URN("ext:abc?channel=wwc-1&id=2"), selectWWCURN([]urns.URN{tel, wwc1, wwc2}, isWWC))

	// priority and auth are not copied
	got := string(selectWWCURN([]urns.URN{wwc1}, isWWC))
	assert.NotContains(t, got, "auth")
	assert.NotContains(t, got, "priority")
	assert.NotContains(t, got, "secret-token")

	// none
	assert.Equal(t, urns.NilURN, selectWWCURN([]urns.URN{tel}, isWWC))
	assert.Equal(t, urns.NilURN, selectWWCURN(nil, isWWC))
	assert.Equal(t, urns.NilURN, selectWWCURN([]urns.URN{urns.NilURN}, isWWC))
}
