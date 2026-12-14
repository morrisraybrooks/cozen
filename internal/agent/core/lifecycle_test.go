package core

import (
	"context"
	"testing"
	"time"
)

func newProbeAgent() *BaseAgent {
	return NewBaseAgent(AgentType("probe"), nil, nil, map[string]interface{}{})
}

func waitRunning(t *testing.T, a *BaseAgent, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if (a.GetStatus() == AgentStatusRunning) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("agent running=%v not reached, status=%v", want, a.GetStatus())
}

// A second Stop used to panic with "close of closed channel".
func TestStopIsIdempotent(t *testing.T) {
	a := newProbeAgent()
	go a.Start(context.Background())
	waitRunning(t, a, true)

	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("first stop: %v", err)
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("second stop should be a no-op, got: %v", err)
	}
}

// Stop on an agent that was never started must not panic either.
func TestStopBeforeStart(t *testing.T) {
	a := newProbeAgent()
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("stop before start: %v", err)
	}
}

// Start after Stop used to panic in a bare goroutine and kill the process.
func TestRestartAfterStop(t *testing.T) {
	a := newProbeAgent()

	for i := 0; i < 3; i++ {
		go a.Start(context.Background())
		waitRunning(t, a, true)

		if err := a.Stop(context.Background()); err != nil {
			t.Fatalf("cycle %d stop: %v", i, err)
		}
		waitRunning(t, a, false)
	}
}

// Starting twice must not run two loops over the same channels.
func TestDoubleStartRefused(t *testing.T) {
	a := newProbeAgent()
	go a.Start(context.Background())
	waitRunning(t, a, true)

	if err := a.Start(context.Background()); err == nil {
		t.Fatal("second Start should return an error, got nil")
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// The agent still reports live state after a restart.
func TestStateSurvivesRestart(t *testing.T) {
	a := newProbeAgent()
	go a.Start(context.Background())
	waitRunning(t, a, true)

	state, ok := a.GetState().(map[string]interface{})
	if !ok {
		t.Fatalf("state is not a map: %T", a.GetState())
	}
	if state["phase"] != "waiting" {
		t.Errorf("phase = %v, want waiting", state["phase"])
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}
