package policygroup

import (
	"math/rand"
	"testing"
)

func TestPickLowestDelayChoosesFastestHealthyNode(t *testing.T) {
	states := map[string]*nodeState{
		"slow": {checked: true, ok: true, delay: 180},
		"fast": {checked: true, ok: true, delay: 40},
		"dead": {checked: true, ok: false},
	}
	got := pickLocked(TypeURLTest, []string{"slow", "dead", "fast"}, states, "slow", 30, rand.New(rand.NewSource(1)))
	if got != "fast" {
		t.Fatalf("expected fast node, got %s", got)
	}
}

func TestPickLowestDelayKeepsCurrentWithinTolerance(t *testing.T) {
	states := map[string]*nodeState{
		"current": {checked: true, ok: true, delay: 70},
		"fast":    {checked: true, ok: true, delay: 50},
	}
	got := pickLocked(TypeURLTest, []string{"current", "fast"}, states, "current", 30, nil)
	if got != "current" {
		t.Fatalf("expected current node to stay within tolerance, got %s", got)
	}
}

func TestFallbackUsesFirstHealthyNode(t *testing.T) {
	states := map[string]*nodeState{
		"first":  {checked: true, ok: false},
		"second": {checked: true, ok: true, delay: 90},
		"third":  {checked: true, ok: true, delay: 20},
	}
	got := pickLocked(TypeFallback, []string{"first", "second", "third"}, states, "third", 30, nil)
	if got != "second" {
		t.Fatalf("expected first healthy node, got %s", got)
	}
}

func TestStablePrefersConsistentNode(t *testing.T) {
	states := map[string]*nodeState{
		"flaky": {
			checked: true, ok: true, delay: 30,
			history: []sample{{ok: true, delay: 30}, {ok: false}, {ok: true, delay: 220}, {ok: false}},
		},
		"steady": {
			checked: true, ok: true, delay: 60,
			history: []sample{{ok: true, delay: 58}, {ok: true, delay: 61}, {ok: true, delay: 60}, {ok: true, delay: 59}},
		},
	}
	got := pickLocked(TypeStable, []string{"flaky", "steady"}, states, "flaky", 30, nil)
	if got != "steady" {
		t.Fatalf("expected steady node, got %s", got)
	}
}
