//go:build darwin

package modkey

import "testing"

func TestDarwinFlagsFunctionLoads(t *testing.T) {
	load()
	if cgFlags == nil {
		t.Fatal("CGEventSourceFlagsState did not load")
	}
}
