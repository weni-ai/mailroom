package handler

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/pkg/errors"
)

const (
	// expansionSignalOptOut is the only expansion signal Mailroom writes
	expansionSignalOptOut = "opt_out"

	// maxExpansionSignals is the nexus-ai contract limit on the length of expansion_signals
	maxExpansionSignals = 16
)

// normalizeOptOutText lower-cases s, trims surrounding spaces, punctuation, symbols and emoji
// modifiers, and collapses internal whitespace.
//
// Emoji presentation selectors (U+FE0F) and zero-width joiners (U+200D) are neither punctuation
// nor symbols, so format characters and variation selectors are trimmed too. Other combining
// marks are kept, so a decomposed accent at the end of a word is not cut off.
//
// Diacritics are not folded, because that needs golang.org/x/text as a direct dependency. The
// phrase list carries both spellings instead.
func normalizeOptOutText(s string) string {
	s = strings.TrimFunc(strings.ToLower(s), isOptOutTrimmable)
	return strings.Join(strings.Fields(s), " ")
}

func isOptOutTrimmable(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) ||
		unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r)
}

// isOptOutRequest reports whether the whole normalized text, or the whole normalized WhatsApp
// button payload in metadata, equals one of the comma separated phrases.
func isOptOutRequest(text string, metadata json.RawMessage, phrases string) bool {
	if matchesOptOutPhrase(normalizeOptOutText(text), phrases) {
		return true
	}
	if len(metadata) == 0 {
		return false
	}

	var reply struct {
		Button struct {
			Payload string `json:"payload"`
		} `json:"button"`
	}
	if err := json.Unmarshal(metadata, &reply); err != nil {
		return false
	}
	return matchesOptOutPhrase(normalizeOptOutText(reply.Button.Payload), phrases)
}

func matchesOptOutPhrase(normalized string, phrases string) bool {
	if normalized == "" {
		return false
	}
	for _, phrase := range strings.Split(phrases, ",") {
		if p := normalizeOptOutText(phrase); p != "" && p == normalized {
			return true
		}
	}
	return false
}

// withExpansionSignal returns metadata with signal appended to its expansion_signals. Metadata
// that already carries signal is returned unchanged.
func withExpansionSignal(metadata json.RawMessage, signal string) (json.RawMessage, error) {
	// raw values keep their original JSON text, so large integers are not rounded through float64
	var fields map[string]json.RawMessage
	if len(metadata) > 0 {
		if err := json.Unmarshal(metadata, &fields); err != nil {
			return nil, errors.New("metadata is not a JSON object")
		}
	}
	if fields == nil {
		fields = make(map[string]json.RawMessage, 1)
	}

	var signals []string
	if err := json.Unmarshal(fields["expansion_signals"], &signals); err != nil {
		signals = nil
	}

	for _, s := range signals {
		if s == signal {
			return metadata, nil
		}
	}
	if len(signals) >= maxExpansionSignals {
		return nil, errors.New("expansion_signals is full")
	}

	encodedSignals, err := jsonx.Marshal(append(signals, signal))
	if err != nil {
		return nil, errors.New("unable to encode expansion_signals")
	}
	fields["expansion_signals"] = encodedSignals

	merged, err := jsonx.Marshal(fields)
	if err != nil {
		return nil, errors.New("unable to encode metadata")
	}
	return merged, nil
}
