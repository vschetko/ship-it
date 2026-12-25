package game_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/vschetko/ship-it/server/internal/game"
)

// A run doesn't outlive its server process. Each process names itself with a random
// instance id; run_started carries it, so after a deploy the client can tell "the server
// was replaced" from "this run is gone" (ADR 0002, spec 0005 D53).
func TestRunStartedCarriesTheServerInstance(t *testing.T) { // D53
	e := newEnv(t, game.Config{Instance: "inst-a"})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	first, ok := e.next(c)
	if !ok || first.Type != "run_started" || first.Payload.Instance != "inst-a" {
		t.Errorf("run_started = %s, want instance inst-a", first.raw)
	}
	if got := e.reg.Instance(); got != "inst-a" {
		t.Errorf("Instance() = %q, want inst-a", got)
	}
}

func TestEachRegistryMakesItsOwnRandomInstance(t *testing.T) { // D53
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := game.NewRegistry(ctx, game.Config{}).Instance()
	b := game.NewRegistry(ctx, game.Config{}).Instance()
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`).MatchString(a) {
		t.Errorf("instance %q, want 64 random bits in base64url (11 characters)", a)
	}
	if a == b {
		t.Errorf("two registries share instance %q", a)
	}
}
