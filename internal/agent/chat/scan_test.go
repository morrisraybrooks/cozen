package chat

import (
	"context"
	"testing"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

func TestParseScanRequest(t *testing.T) {
	cases := []struct {
		text      string
		wantTgt   string
		wantType  string
		wantTrig  bool
	}{
		{"scan 192.168.0.169", "192.168.0.169", "ip", true},
		{"/scan 10.0.0.5/24", "10.0.0.5/24", "ip", true},
		{"run a scan on example.com", "example.com", "domain", true},
		{"start scan https://test.local/app", "https://test.local/app", "url", true},
		{"nmap 192.168.1.1", "192.168.1.1", "ip", true},
		{"scan the network", "", "", true},            // triggered, no target
		{"what did the scan find?", "", "", false},     // a question, not a request
		{"summarize findings for 192.168.0.169", "", "", false},
	}
	for _, c := range cases {
		tgt, typ, trig := parseScanRequest(c.text)
		if trig != c.wantTrig || tgt != c.wantTgt || (c.wantTgt != "" && typ != c.wantType) {
			t.Errorf("parseScanRequest(%q) = (%q,%q,%v), want (%q,%q,%v)",
				c.text, tgt, typ, trig, c.wantTgt, c.wantType, c.wantTrig)
		}
	}
}

func TestScanReplyCreatesGoal(t *testing.T) {
	graph := &MockGraphClient{}
	agent := NewAgent(graph, nil, &Config{})

	reply := agent.scanReply(context.TODO(), "scan 192.168.0.169")

	var goal *core.Node
	for _, n := range graph.Nodes {
		if n.Type == string(core.NodeTypeGoal) {
			goal = n
		}
	}
	if goal == nil {
		t.Fatal("scanReply did not create a goal node")
	}
	sb, _ := goal.Data["scope_boundaries"].(map[string]interface{})
	if sb == nil || sb["target"] != "192.168.0.169" || sb["target_type"] != "ip" {
		t.Fatalf("goal scope wrong: %+v", goal.Data["scope_boundaries"])
	}
	if sb["authorized"] != true {
		t.Fatalf("goal not marked authorized")
	}
	if reply == "" {
		t.Fatal("empty reply")
	}
}

func TestHuntRequestRouting(t *testing.T) {
	cases := []struct {
		text     string
		wantTgt  string
		wantHunt bool
		wantTrig bool
	}{
		{"hunt holes on 192.168.0.169", "192.168.0.169", true, true},
		{"find holes in 10.0.0.5", "10.0.0.5", true, true},
		{"try to get in to 192.168.0.169", "192.168.0.169", true, true},
		{"security audit of example.com", "example.com", true, true},
		{"scan 192.168.0.169", "192.168.0.169", false, true},
		{"what holes did you find?", "", false, false},
	}
	for _, c := range cases {
		tgt, _, trig := parseScanRequest(c.text)
		if trig != c.wantTrig || tgt != c.wantTgt {
			t.Errorf("parse(%q)=(%q,%v) want (%q,%v)", c.text, tgt, trig, c.wantTgt, c.wantTrig)
		}
		if isHuntRequest(c.text) != c.wantHunt {
			t.Errorf("isHuntRequest(%q)=%v want %v", c.text, isHuntRequest(c.text), c.wantHunt)
		}
	}
}
