package modkey

import "testing"

func TestHeldDoesNotPanic(t *testing.T) {
	_ = Held()
}
