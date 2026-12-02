package pagination

import (
	"errors"
	"testing"
)

func TestStateAllowsSingleEmptyTokenAndRejectsRepeatedEmptyToken(t *testing.T) {
	var state State
	empty := ""
	got, more, err := state.Advance(&empty)
	if err != nil || !more || got != "" {
		t.Fatalf("first empty advance = %q, %v, %v", got, more, err)
	}
	if _, _, err := state.Advance(&empty); !errors.Is(err, ErrRepeatedToken) {
		t.Fatalf("second empty advance error = %v, want repeated token", err)
	}
}

func TestStateRejectsRepeatedAndCyclicTokens(t *testing.T) {
	var state State
	for _, token := range []string{"one", "two"} {
		got, more, err := state.Advance(&token)
		if err != nil || !more || got != token {
			t.Fatalf("advance(%q) = %q, %v, %v", token, got, more, err)
		}
	}
	token := "one"
	_, _, err := state.Advance(&token)
	if !errors.Is(err, ErrRepeatedToken) {
		t.Fatalf("error = %v, want repeated token", err)
	}
}

func TestStateAcceptsTerminalPage(t *testing.T) {
	var state State
	token, more, err := state.Advance(nil)
	if err != nil || more || token != "" {
		t.Fatalf("terminal advance = %q, %v, %v", token, more, err)
	}
}
