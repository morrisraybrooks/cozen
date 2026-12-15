package worker

import (
	"strings"
	"testing"
)

func TestParseExposureFindings(t *testing.T) {
	// Representative `ss -tlnH` output.
	out := strings.Join([]string{
		"LISTEN 0      4096       127.0.0.1:8080       0.0.0.0:*",
		"LISTEN 0      4096         0.0.0.0:5432       0.0.0.0:*",
		"LISTEN 0      4096            [::]:22            [::]:*",
		"LISTEN 0      5      192.168.0.169:8765       0.0.0.0:*",
		"LISTEN 0      4096           [::1]:4096          [::]:*",
		"LISTEN 0      10  [fe80::1]%enp1s0:55890         [::]:*",
	}, "\n")

	f := parseExposureFindings(out, "192.168.0.169", "g1", "w1")

	// Exposed: 5432 (0.0.0.0), 22 ([::]), 8765 (LAN IP) = 3.
	// Safe/skipped: 8080 (127.0.0.1), 4096 ([::1]), 55890 (link-local).
	if len(f) != 3 {
		var got []string
		for _, x := range f {
			got = append(got, x.Title)
		}
		t.Fatalf("expected 3 exposure findings, got %d: %v", len(f), got)
	}

	ports := map[string]bool{}
	for _, x := range f {
		if x.Category != "exposure" || x.Status != "open" {
			t.Errorf("bad finding shape: %+v", x)
		}
		for _, p := range []string{"5432", "22", "8765"} {
			if strings.Contains(x.Title, p) {
				ports[p] = true
			}
		}
	}
	for _, p := range []string{"5432", "22", "8765"} {
		if !ports[p] {
			t.Errorf("missing exposure finding for port %s", p)
		}
	}

	// A known-sensitive port (postgres 5432) should rank higher than medium.
	for _, x := range f {
		if strings.Contains(x.Title, "5432") && x.Severity != "high" {
			t.Errorf("5432 should be high, got %s", x.Severity)
		}
	}
}

func TestParseExposureNoFalsePositiveOnLocalhost(t *testing.T) {
	out := "LISTEN 0 128 127.0.0.1:631 0.0.0.0:*\nLISTEN 0 128 127.0.0.53%lo:53 0.0.0.0:*"
	if f := parseExposureFindings(out, "h", "g", "w"); len(f) != 0 {
		t.Fatalf("localhost binds must not be findings, got %d", len(f))
	}
}

func TestParseCredentialFindings(t *testing.T) {
	out := strings.Join([]string{
		"PORT     STATE SERVICE",
		"5432/tcp open  postgresql",
		"| pgsql-brute: ",
		"|   Accounts: ",
		"|     postgres:postgres - Valid credentials",
		"|   Statistics: Performed 6 guesses in 1 seconds",
		"21/tcp open ftp",
		"| ftp-anon: Anonymous FTP login allowed (FTP code 230)",
		"22/tcp open ssh",
		"| ssh-brute: ",
		"|   Accounts: No valid accounts found",
	}, "\n")

	f := parseCredentialFindings(out, "192.168.0.169", "g1", "w1")

	if len(f) != 2 {
		t.Fatalf("expected 2 credential findings (pgsql + ftp-anon), got %d", len(f))
	}

	foundCred, foundAnon := false, false
	for _, x := range f {
		if strings.Contains(x.Title, "postgres:postgres") {
			foundCred = true
			if x.Severity != "critical" {
				t.Errorf("valid creds should be critical, got %s", x.Severity)
			}
			if x.Category != "credentials" {
				t.Errorf("bad category %s", x.Category)
			}
		}
		if strings.Contains(strings.ToLower(x.Title), "anonymous ftp") {
			foundAnon = true
		}
	}
	if !foundCred || !foundAnon {
		t.Errorf("missing expected findings: cred=%v anon=%v", foundCred, foundAnon)
	}
}

func TestParseCredentialNoFalsePositive(t *testing.T) {
	out := "| ssh-brute:\n|   Accounts: No valid accounts found\n|   Statistics: Performed 9 guesses"
	if f := parseCredentialFindings(out, "h", "g", "w"); len(f) != 0 {
		t.Fatalf("no valid accounts should yield 0 findings, got %d", len(f))
	}
}

func TestMapCredentialAndExposure(t *testing.T) {
	a := &Agent{}
	tool, cmd, err := a.mapExposureAudit("192.168.0.169", "ip")
	if err != nil || tool != "ss" || cmd != "ss -tlnH" {
		t.Fatalf("exposure map wrong: %q %q %v", tool, cmd, err)
	}
	tool, cmd, err = a.mapCredentialAudit("192.168.0.169", "ip")
	if err != nil || tool != "nmap" {
		t.Fatalf("cred map wrong tool: %q %v", tool, err)
	}
	for _, want := range []string{"brute.mode=creds", "brute.firstonly", "creds.txt", "192.168.0.169", "pgsql-brute"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("cred cmd missing %q: %s", want, cmd)
		}
	}
	if _, _, err := a.mapCredentialAudit("http://x", "url"); err == nil {
		t.Error("credential audit should reject url targets")
	}
}
