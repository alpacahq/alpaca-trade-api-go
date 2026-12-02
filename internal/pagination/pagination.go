// Package pagination tracks page-token progression across paginated SDK workflows.
package pagination

import (
	"errors"
	"fmt"
)

// ErrRepeatedToken reports that a paginated endpoint returned a page token that
// was already visited earlier in the same workflow.
var ErrRepeatedToken = errors.New("pagination repeated a next page token")

// State records visited page tokens to detect repeated-token cycles.
type State struct {
	seen map[string]struct{}
}

// Advance records next and returns the token to request on the following page,
// returning false when next is nil and ErrRepeatedToken when next repeats.
func (state *State) Advance(next *string) (string, bool, error) {
	if next == nil {
		return "", false, nil
	}
	if state.seen == nil {
		state.seen = make(map[string]struct{})
	}
	if _, exists := state.seen[*next]; exists {
		return "", false, fmt.Errorf("%w: %q", ErrRepeatedToken, *next)
	}
	state.seen[*next] = struct{}{}
	return *next, true, nil
}
