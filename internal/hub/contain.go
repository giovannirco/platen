package hub

import (
	"fmt"
	"runtime/debug"
)

// contain turns a panic into an error, so that a document or the answer of a
// device that trips up a decoder fails what it was for and not all of Platen.
// Defer it directly: recover works only there.
func (h *Hub) contain(what string, err *error) {
	if p := recover(); p != nil {
		h.log.Error("recovered from a panic", "while", what, "panic", p, "stack", string(debug.Stack()))
		*err = fmt.Errorf("%s: internal error; Platen's log has the details", what)
	}
}
