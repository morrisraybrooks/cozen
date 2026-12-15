package chat

import (
	"context"
	"fmt"
	"regexp"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

var (
	// Only treat a message as a scan request when it clearly asks to run
	// one, so questions like "what did the scan find" do not launch a new
	// scan.
	scanTrigger = regexp.MustCompile(`(?i)^\s*/?(scan|run\s+(a\s+)?scan|start\s+(a\s+)?scan|nmap)\b`)
	// A deeper request: hunt for holes and try to get in (default creds).
	huntTrigger = regexp.MustCompile(`(?i)(hunt|find|look\s+for)\s+(for\s+)?holes?|hole[\s-]*hunt|security\s+audit|audit\s+\S|get\s+in|break\s+in|pen\s*test`)
	ipToken     = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}(?:/\d{1,2})?\b`)
	urlToken    = regexp.MustCompile(`https?://[^\s]+`)
	hostToken   = regexp.MustCompile(`\b[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9-]+)+\b`)
)

// parseScanRequest decides whether text is asking to run a scan and, if so,
// what the target is. triggered is true when the message is a scan request
// even if no usable target was found (so the caller can ask for one).
func parseScanRequest(text string) (target, targetType string, triggered bool) {
	if !scanTrigger.MatchString(text) && !huntTrigger.MatchString(text) {
		return "", "", false
	}
	target, targetType = extractTarget(text)
	return target, targetType, true
}

// extractTarget pulls the first URL, IP, or hostname out of the message.
func extractTarget(text string) (target, targetType string) {
	if m := urlToken.FindString(text); m != "" {
		return m, "url"
	}
	if m := ipToken.FindString(text); m != "" {
		return m, "ip"
	}
	if m := hostToken.FindString(text); m != "" {
		return m, "domain"
	}
	return "", ""
}

// isHuntRequest reports whether the message asks for a full hole hunt
// (exposure + default-credential + vulnerability), not just a port scan.
func isHuntRequest(text string) bool {
	return huntTrigger.MatchString(text)
}

// startScan creates a goal node, exactly as the Targets form does, so the
// Planner and Workers run it. The operator issuing the command is taken as
// the authorization. The title steers which intents the Planner generates.
func (a *Agent) startScan(ctx context.Context, target, targetType, title string) (string, error) {
	data := map[string]interface{}{
		"title":       title,
		"description": "Requested from chat",
		"operator_id": "chat",
		"status":      "pending",
		"scope_boundaries": map[string]interface{}{
			"target":      target,
			"target_type": targetType,
			"scope":       "",
			"authorized":  true,
		},
	}
	node, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeGoal), data)
	if err != nil {
		return "", err
	}
	return node.ID, nil
}

// scanReply handles a scan or hole-hunt request end to end and returns the
// chat reply. A hunt runs exposure + default-credential + vulnerability
// checks; a plain scan runs the vulnerability scan only.
func (a *Agent) scanReply(ctx context.Context, text string) string {
	target, targetType, _ := parseScanRequest(text)
	if target == "" {
		return "Which target should I check? For example: scan 192.168.0.169, or: hunt holes on 192.168.0.169"
	}

	hunt := isHuntRequest(text)
	title := "Scan " + target
	kind := "scan"
	if hunt {
		title = "Hunt holes on " + target
		kind = "hole hunt"
	}

	if _, err := a.startScan(ctx, target, targetType, title); err != nil {
		return "I couldn't start that " + kind + ": " + err.Error()
	}

	if hunt {
		return fmt.Sprintf(
			"Starting a hole hunt on %s: checking exposed services, trying "+
				"default credentials (one try each), and running the "+
				"vulnerability scan. Give it a few minutes, then ask me "+
				"\"findings\" or open the Reports tab.", target)
	}
	return fmt.Sprintf(
		"Starting a scan of %s. The Planner is picking it up now; it takes a "+
			"couple of minutes. Ask me \"status\" or \"findings\" to follow "+
			"along, or open the Reports tab when it's done.", target)
}
