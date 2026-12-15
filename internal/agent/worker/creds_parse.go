package worker

import (
	"bufio"
	"fmt"
	"strings"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// sensitivePorts are services where network exposure is especially dangerous
// (databases, caches, admin surfaces); exposing one is ranked "high".
var sensitivePorts = map[string]bool{
	"5432":  true, // postgresql
	"3306":  true, // mysql
	"6379":  true, // redis
	"27017": true, // mongodb
	"9200":  true, // elasticsearch
	"11211": true, // memcached
	"5984":  true, // couchdb
	"1433":  true, // mssql
	"23":    true, // telnet
}

// parseExposureFindings reads `ss -tlnH` output and flags every listening
// socket bound to a routable address (0.0.0.0, ::, or a LAN IP) as exposed.
// Loopback (127.x, ::1) and link-local (fe80::) binds are safe and skipped.
func parseExposureFindings(ssOutput, target, goalID, discoveredBy string) []*core.Finding {
	now := time.Now()
	var findings []*core.Finding
	seen := map[string]bool{}

	scanner := bufio.NewScanner(strings.NewReader(ssOutput))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}
		local := fields[3] // State Recv-Q Send-Q Local:Port ...
		addr, port := splitHostPort(local)
		if port == "" {
			continue
		}
		if !isExposedAddr(addr) {
			continue
		}
		if seen[port] {
			continue
		}
		seen[port] = true

		sev := "medium"
		if sensitivePorts[port] {
			sev = "high"
		}
		findings = append(findings, &core.Finding{
			Title:          fmt.Sprintf("Port %s exposed to the network (bound to %s)", port, addr),
			Severity:       sev,
			Status:         "open",
			Category:       "exposure",
			Description:    fmt.Sprintf("A service is listening on %s, reachable from other hosts. Bind it to 127.0.0.1 or firewall the port unless remote access is required.", local),
			GoalID:         goalID,
			DiscoveredBy:   discoveredBy,
			AffectedAssets: []string{fmt.Sprintf("%s:%s", target, port)},
			DiscoveredAt:   now,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
	}
	return findings
}

// splitHostPort splits an ss local-address token ("0.0.0.0:5432",
// "[::]:22", "[fe80::1]%eth0:80", "127.0.0.53%lo:53") into host and port.
func splitHostPort(s string) (host, port string) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, ""
	}
	host, port = s[:i], s[i+1:]
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if j := strings.Index(host, "%"); j >= 0 { // strip %iface zone
		host = host[:j]
	}
	return host, port
}

func isExposedAddr(addr string) bool {
	switch addr {
	case "0.0.0.0", "*", "::", "":
		return true
	}
	if strings.HasPrefix(addr, "127.") { // IPv4 loopback
		return false
	}
	if addr == "::1" { // IPv6 loopback
		return false
	}
	if strings.HasPrefix(strings.ToLower(addr), "fe80") { // link-local
		return false
	}
	// Anything else is a routable/LAN address: exposed.
	return true
}

// parseCredentialFindings reads nmap NSE output from the brute/auth scripts
// and flags any credential that was accepted, plus anonymous FTP.
func parseCredentialFindings(nmapOutput, target, goalID, discoveredBy string) []*core.Finding {
	now := time.Now()
	var findings []*core.Finding

	newFinding := func(title, severity, desc string) *core.Finding {
		return &core.Finding{
			Title:          title,
			Severity:       severity,
			Status:         "open",
			Category:       "credentials",
			Description:    desc,
			GoalID:         goalID,
			DiscoveredBy:   discoveredBy,
			AffectedAssets: []string{target},
			DiscoveredAt:   now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(nmapOutput))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)

		if strings.Contains(lower, "valid credentials") {
			// "|     postgres:postgres - Valid credentials"
			cred := line
			cred = strings.TrimLeft(cred, "| ")
			if idx := strings.Index(strings.ToLower(cred), " - valid credentials"); idx >= 0 {
				cred = strings.TrimSpace(cred[:idx])
			}
			findings = append(findings, newFinding(
				fmt.Sprintf("Default/weak credentials accepted: %s", cred),
				"critical",
				fmt.Sprintf("A service on %s accepted the credential %q. Change it to a strong, unique secret immediately.", target, cred),
			))
			continue
		}

		if strings.Contains(lower, "anonymous ftp login allowed") {
			findings = append(findings, newFinding(
				"Anonymous FTP login allowed",
				"high",
				fmt.Sprintf("The FTP service on %s permits anonymous login. Disable anonymous access unless it is required.", target),
			))
		}
	}
	return findings
}

// parseCredentialsFromFindings extracts credential information from findings
// and returns them as probeHit structs for storage as credential nodes.
// This is used by the exploitation system to retrieve credentials.
func parseCredentialsFromFindings(nmapOutput, target, goalID, discoveredBy string) []probeHit {
	var creds []probeHit

	scanner := bufio.NewScanner(strings.NewReader(nmapOutput))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)

		if strings.Contains(lower, "valid credentials") {
			// Parse "postgresql cozen:cozen - Valid credentials"
			cred := line
			cred = strings.TrimLeft(cred, "| ")
			if idx := strings.Index(strings.ToLower(cred), " - valid credentials"); idx >= 0 {
				cred = strings.TrimSpace(cred[:idx])
			}

			// Split service and credentials
			parts := strings.Fields(cred)
			if len(parts) >= 2 {
				service := parts[0]
				// The rest should be user:pass
				credPart := strings.Join(parts[1:], " ")
				if strings.Contains(credPart, ":") {
					userPass := strings.SplitN(credPart, ":", 2)
					if len(userPass) == 2 {
						creds = append(creds, probeHit{
							Service: service,
							User:    userPass[0],
							Pass:    userPass[1],
						})
					}
				}
			}
		}
	}
	return creds
}

// parseServiceAccessFindings reads the ACCESS| lines the service probes append
// to the credprobe output ("ACCESS|severity|service|port|message") and turns
// each into a finding. These are unauthenticated-access results (MQTT
// anonymous, SMB null session, telnet no-auth), distinct from the credential
// findings parseCredentialFindings handles.
func parseServiceAccessFindings(output, target, goalID, discoveredBy string) []*core.Finding {
	now := time.Now()
	var findings []*core.Finding

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "ACCESS|") {
			continue
		}
		parts := strings.SplitN(line, "|", 5)
		if len(parts) != 5 {
			continue
		}
		severity, service, port, message := parts[1], parts[2], parts[3], parts[4]
		asset := target
		if port != "" {
			asset = fmt.Sprintf("%s:%s", target, port)
		}
		findings = append(findings, &core.Finding{
			Title:          fmt.Sprintf("Unauthenticated %s access on %s", strings.ToUpper(service), asset),
			Severity:       severity,
			Status:         "open",
			Category:       "access",
			Description:    message,
			GoalID:         goalID,
			DiscoveredBy:   discoveredBy,
			AffectedAssets: []string{asset},
			DiscoveredAt:   now,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
	}
	return findings
}
