package humansupport_test

import (
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/web"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricsEndpoint(t *testing.T) {
	env := newTestEnv(t)
	stop := web.StartTestServer(t, env.ctx, env.rt)
	defer stop()

	require.NoError(t, humansupport.EmitTypingStart(env.ctx, env.rt, env.oa, env.ticket, &humansupport.RoomCallbackUser{FirstName: "Julia", Email: "julia@loja.com.br"}))

	resp, err := http.Get(fmt.Sprintf("http://%s:%d/mr/metrics", env.rt.Config.Address, env.rt.Config.Port))
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	// the enqueue time is measured per action (the P95 of 0.5 s is read in a real environment), and the actions are
	// counted, with labels that carry no contact data
	assert.Regexp(t, `mr_human_support_enqueue_elapsed_count\{action="typing_indicator"\} [1-9]`, string(body))
	assert.Regexp(t, `mr_human_support_action_total\{action="typing_indicator",outcome="queued"\} [1-9]`, string(body))
	assert.Contains(t, string(body), "mr_human_support_pending_size")
}
