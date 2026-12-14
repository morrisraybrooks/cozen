package worker

import (
	"bufio"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

var (
	// "22/tcp   open  ssh     OpenSSH 8.2p1 Ubuntu 4ubuntu0.5 (Ubuntu Linux; protocol 2.0)"
	nmapPortRe = regexp.MustCompile(`^(\d+)/(tcp|udp)\s+open\s+(\S+)(?:\s+(.*))?$`)
	// A script result block header, e.g. "| http-vuln-cve2017-5638:"
	nmapScriptRe = regexp.MustCompile(`^\|[_ ]?([a-z0-9][a-z0-9\-]+):\s*$`)
	cveRe        = regexp.MustCompile(`CVE-\d{4}-\d{3,}`)
)

// parseNmapFindings turns nmap stdout into findings for one target. Open
// ports become informational findings; any script block that reports
// "VULNERABLE" becomes a higher-severity finding carrying its CVE ids. The
// caller sets goalID/discoveredBy on the returned findings' owning records.
func parseNmapFindings(stdout, target, goalID, discoveredBy string) []*core.Finding {
	now := time.Now()
	var findings []*core.Finding

	newFinding := func(title, severity, category, desc string, cves []string) *core.Finding {
		return &core.Finding{
			Title:          title,
			Severity:       severity,
			Status:         "open",
			Category:       category,
			Description:    desc,
			GoalID:         goalID,
			DiscoveredBy:   discoveredBy,
			AffectedAssets: []string{target},
			CVEIDs:         cves,
			DiscoveredAt:   now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(stdout))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var curScript string      // most recent "| <script-id>:" header
	var curBlock []string     // lines gathered under the current script
	flushScript := func() {
		if curScript == "" {
			curScript = ""
			curBlock = nil
			return
		}
		block := strings.Join(curBlock, "\n")
		if strings.Contains(strings.ToUpper(block), "VULNERABLE") {
			cves := uniqueStrings(cveRe.FindAllString(block, -1))
			sev := "high"
			if len(cves) == 0 {
				sev = "medium"
			}
			findings = append(findings, newFinding(
				fmt.Sprintf("Vulnerability: %s", curScript),
				sev, "vulnerability",
				strings.TrimSpace(block), cves,
			))
		}
		curScript = ""
		curBlock = nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		if m := nmapPortRe.FindStringSubmatch(trimmed); m != nil {
			flushScript()
			port, proto, service, version := m[1], m[2], m[3], strings.TrimSpace(m[4])
			desc := fmt.Sprintf("Port %s/%s is open running %s", port, proto, service)
			if version != "" {
				desc += " (" + version + ")"
			}
			findings = append(findings, newFinding(
				fmt.Sprintf("Open port %s/%s (%s)", port, proto, service),
				"info", "open-port", desc, nil,
			))
			continue
		}

		if m := nmapScriptRe.FindStringSubmatch(line); m != nil {
			flushScript()
			curScript = m[1]
			curBlock = nil
			continue
		}

		// Continuation line of a script block (starts with "|").
		if curScript != "" && strings.HasPrefix(trimmed, "|") {
			curBlock = append(curBlock, trimmed)
			continue
		}

		// Any other line ends the current script block.
		if curScript != "" {
			flushScript()
		}
	}
	flushScript()

	return findings
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
