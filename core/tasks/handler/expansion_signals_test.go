package handler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/nyaruka/mailroom/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeOptOutText(t *testing.T) {
	tcs := []struct {
		input    string
		expected string
	}{
		{"Sair!", "sair"},
		{" STOP ", "stop"},
		{"parar 🛑", "parar"},
		{"parar \u2764\ufe0f", "parar"},
		{"stop 👍🏻", "stop"},
		{"\u200bsair\u200d", "sair"},
		{"Não  Quero Receber.", "não quero receber"},
		{"\u00a0sair\u00a0", "sair"},
		{"promoções", "promoções"},
		{"promocoes", "promocoes"},
		{"stop 2", "stop 2"},
		{"", ""},
		{"👍", ""},
		{"!!!", ""},
	}

	for _, tc := range tcs {
		assert.Equal(t, tc.expected, normalizeOptOutText(tc.input), "normalizing %q", tc.input)
	}
}

func TestIsOptOutRequest(t *testing.T) {
	defaults := runtime.NewDefaultConfig().ExpansionOptOutPhrases

	tcs := []struct {
		name     string
		text     string
		metadata json.RawMessage
		phrases  string
		expected bool
	}{
		{"exact text", "sair", nil, defaults, true},
		{"normalized text", "Sair!", nil, defaults, true},
		{"button payload", "Não quero mais", json.RawMessage(`{"button":{"payload":"Parar promoções","text":"Não quero mais"}}`), defaults, true},
		{"phrase inside a sentence", "quero sair do grupo", nil, defaults, false},
		{"phrase starts a sentence", "não consigo parar de comprar", nil, defaults, false},
		{"cancelar is not a phrase", "cancelar", nil, defaults, false},
		{"detection disabled", "sair", nil, "", false},
		{"blank items ignored", "sair", nil, "sair,,parar,", true},
		{"blank items and emoji text", "👍", nil, "sair,,parar,", false},
		{"blank items and empty text", "", nil, "sair,,parar,", false},
		{"configured phrases normalized", "stop", nil, " Stop! , SAIR ", true},
		{"non-string payload", "oi", json.RawMessage(`{"button":{"payload":123}}`), defaults, false},
		{"array metadata", "oi", json.RawMessage(`[1,2]`), defaults, false},
		{"null metadata", "oi", json.RawMessage(`null`), defaults, false},
	}

	for _, tc := range tcs {
		assert.Equal(t, tc.expected, isOptOutRequest(tc.text, tc.metadata, tc.phrases), tc.name)
	}
}

func TestWithExpansionSignal(t *testing.T) {
	full := make([]string, maxExpansionSignals)
	for i := range full {
		full[i] = fmt.Sprintf("signal_%d", i)
	}
	fullMetadata, err := json.Marshal(map[string][]string{"expansion_signals": full})
	require.NoError(t, err)

	optOutOnly := map[string]string{"expansion_signals": `["opt_out"]`}

	tcs := []struct {
		name     string
		metadata json.RawMessage
		expected map[string]string
		err      string
	}{
		{"nil", nil, optOutOnly, ""},
		{"empty", json.RawMessage(``), optOutOnly, ""},
		{"null", json.RawMessage(`null`), optOutOnly, ""},
		{"empty object", json.RawMessage(`{}`), optOutOnly, ""},
		{
			"other values keep their text",
			json.RawMessage(`{"order_id":12345678901234567890,"note":"<a&b>"}`),
			map[string]string{"order_id": `12345678901234567890`, "note": `"<a&b>"`, "expansion_signals": `["opt_out"]`},
			"",
		},
		{"appended after existing signals", json.RawMessage(`{"expansion_signals":["ctwa"]}`), map[string]string{"expansion_signals": `["ctwa","opt_out"]`}, ""},
		{"null signals replaced", json.RawMessage(`{"expansion_signals":null}`), optOutOnly, ""},
		{"object signals replaced", json.RawMessage(`{"expansion_signals":{"a":1}}`), optOutOnly, ""},
		{"mixed signals replaced", json.RawMessage(`{"expansion_signals":["ctwa",1]}`), optOutOnly, ""},
		{"signals full", fullMetadata, nil, "expansion_signals is full"},
		{"array", json.RawMessage(`[1,2]`), nil, "metadata is not a JSON object"},
		{"string", json.RawMessage(`"str"`), nil, "metadata is not a JSON object"},
		{"invalid JSON", json.RawMessage(`{bad`), nil, "metadata is not a JSON object"},
	}

	for _, tc := range tcs {
		merged, err := withExpansionSignal(tc.metadata, expansionSignalOptOut)
		if tc.err != "" {
			assert.EqualError(t, err, tc.err, tc.name)
			assert.Nil(t, merged, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)

		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(merged, &fields), tc.name)

		actual := make(map[string]string, len(fields))
		for key, value := range fields {
			actual[key] = string(value)
		}
		assert.Equal(t, tc.expected, actual, tc.name)
	}

	// already tagged metadata is returned as it came, byte for byte
	tagged := json.RawMessage(`{ "expansion_signals": ["ctwa", "opt_out"], "b": 1 }`)
	merged, err := withExpansionSignal(tagged, expansionSignalOptOut)
	require.NoError(t, err)
	assert.Equal(t, tagged, merged)
}

func BenchmarkIsOptOutRequest(b *testing.B) {
	phrases := runtime.NewDefaultConfig().ExpansionOptOutPhrases

	cases := []struct {
		name     string
		text     string
		metadata json.RawMessage
	}{
		{"match", "Sair!", nil},
		{"no_match_1kb", strings.Repeat("quero comprar ", 74)[:1024], json.RawMessage(`{"foo":"bar"}`)},
		{"button_payload", "Não quero mais", json.RawMessage(`{"button":{"payload":"Parar promoções","text":"Não quero mais"}}`)},
	}

	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				isOptOutRequest(c.text, c.metadata, phrases)
			}
		})
	}
}
