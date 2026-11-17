//go:build !js

package device

import (
	"os"
	"testing"
)

// The request lasts while the window opens, and a player's own choice wins.
func TestAskForPowerfulGraphicsCard(t *testing.T) {
	t.Setenv("SHIM_MCCOMPAT", "")
	os.Unsetenv("SHIM_MCCOMPAT")
	opened := AskForPowerfulGraphicsCard()
	if got := os.Getenv("SHIM_MCCOMPAT"); got != "0x800000001" {
		t.Errorf("while the window opens, the variable is %q, want NVIDIA's card", got)
	}
	opened()
	if _, set := os.LookupEnv("SHIM_MCCOMPAT"); set {
		t.Error("once the window is open, the variable is still there for the programs the game starts")
	}

	t.Setenv("SHIM_MCCOMPAT", "0x800000000")
	AskForPowerfulGraphicsCard()()
	if got := os.Getenv("SHIM_MCCOMPAT"); got != "0x800000000" {
		t.Errorf("the player's choice became %q, want it left as it was", got)
	}
}
