package worker

import "testing"

const sampleNmap = `Starting Nmap 7.94 ( https://nmap.org )
Nmap scan report for 192.168.0.169
Host is up (0.00020s latency).
Not shown: 998 closed tcp ports (reset)
PORT   STATE SERVICE VERSION
22/tcp open  ssh     OpenSSH 8.2p1 Ubuntu 4ubuntu0.5 (Ubuntu Linux; protocol 2.0)
80/tcp open  http    Apache httpd 2.4.41 ((Ubuntu))
| http-vuln-cve2017-5638:
|   VULNERABLE:
|   Apache Struts RCE
|     State: VULNERABLE
|     IDs:  CVE:CVE-2017-5638
|_    Reference: https://cve.mitre.org/cgi-bin/cvename.cgi?name=CVE-2017-5638
| http-server-header: Apache/2.4.41
|_http-title: Test Page
Service detection performed.
`

func TestParseNmapFindings_OpenPorts(t *testing.T) {
	findings := parseNmapFindings(sampleNmap, "192.168.0.169", "goal-1", "worker-0")

	ports := 0
	for _, f := range findings {
		if f.Category == "open-port" {
			ports++
			if len(f.AffectedAssets) != 1 || f.AffectedAssets[0] != "192.168.0.169" {
				t.Errorf("finding %q has wrong affected assets: %v", f.Title, f.AffectedAssets)
			}
			if f.GoalID != "goal-1" {
				t.Errorf("finding %q missing goal id, got %q", f.Title, f.GoalID)
			}
		}
	}
	if ports != 2 {
		t.Fatalf("expected 2 open-port findings (22, 80), got %d", ports)
	}
}

func TestParseNmapFindings_Vulnerability(t *testing.T) {
	findings := parseNmapFindings(sampleNmap, "192.168.0.169", "goal-1", "worker-0")

	var vuln *struct {
		title string
		sev   string
		cves  []string
	}
	for _, f := range findings {
		if f.Category == "vulnerability" {
			vuln = &struct {
				title string
				sev   string
				cves  []string
			}{f.Title, f.Severity, f.CVEIDs}
		}
	}
	if vuln == nil {
		t.Fatal("expected a vulnerability finding from the VULNERABLE block")
	}
	if vuln.sev != "high" {
		t.Errorf("expected high severity (has a CVE), got %q", vuln.sev)
	}
	if len(vuln.cves) != 1 || vuln.cves[0] != "CVE-2017-5638" {
		t.Errorf("expected CVE-2017-5638, got %v", vuln.cves)
	}
}

func TestParseNmapFindings_NoFalsePositives(t *testing.T) {
	clean := `Nmap scan report for 10.0.0.5
22/tcp open ssh OpenSSH 9.0
|_http-title: Nothing to see
Service detection performed.
`
	for _, f := range parseNmapFindings(clean, "10.0.0.5", "g", "w") {
		if f.Category == "vulnerability" {
			t.Errorf("no vuln should be reported for clean output, got %q", f.Title)
		}
	}
}
