package worker

import (
	"strings"
	"testing"
)

func TestFormatProbeOutput_ParsesToFinding(t *testing.T) {
	out := formatProbeOutput([]probeHit{{"postgresql", "cozen", "cozen"}})
	if !strings.Contains(strings.ToLower(out), "valid credentials") {
		t.Fatalf("probe output not in parser format: %q", out)
	}
	// The existing credential parser must turn it into a critical finding.
	fs := parseCredentialFindings(out, "192.168.0.169", "g1", "worker-0")
	if len(fs) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(fs))
	}
	if fs[0].Severity != "critical" {
		t.Errorf("want critical, got %s", fs[0].Severity)
	}
	if !strings.Contains(fs[0].Title, "cozen:cozen") {
		t.Errorf("finding missing cred: %s", fs[0].Title)
	}
}

func TestFormatProbeOutput_NoHits(t *testing.T) {
	out := formatProbeOutput(nil)
	if fs := parseCredentialFindings(out, "t", "g", "w"); len(fs) != 0 {
		t.Errorf("no hits should yield no findings, got %d", len(fs))
	}
}

func TestIsTimeoutError(t *testing.T) {
	for _, s := range []string{"execution timed out", "signal: killed", "SIGNAL: KILLED"} {
		if !isTimeoutError(s) {
			t.Errorf("should detect timeout: %q", s)
		}
	}
	for _, s := range []string{"", "connection refused", "exit status 1"} {
		if isTimeoutError(s) {
			t.Errorf("should not be a timeout: %q", s)
		}
	}
}
