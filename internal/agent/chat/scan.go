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
	ipToken     = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}(?:/\d{1,2})?\b`)
	urlToken    = regexp.MustCompile(`https?://[^\s]+`)
	hostToken   = regexp.MustCompile(`\b[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9-]+)+\b`)
)

// parseScanRequest decides whether text is asking to run a scan and, if so,
// what the target is. triggered is true when the message is a scan request
// even if no usable target was found (so the caller can ask for one).
func parseScanRequest(text string) (target, targetType string, triggered bool) {
	if !scanTrigger.MatchString(text) {
		return "", "", false
	}
	if m := urlToken.FindString(text); m != "" {
		return m, "url", true
	}
	if m := ipToken.FindString(text); m != "" {
		return m, "ip", true
	}
	if m := hostToken.FindString(text); m != "" {
		return m, "domain", true
	}
	return "", "", true
}

// startScan creates a goal node, exactly as the Targets form does, so the
// Planner and Workers run it. The operator issuing the command is taken as
// the authorization.
func (a *Agent) startScan(ctx context.Context, target, targetType string) (string, error) {
	data := map[string]interface{}{
		"title":       "Scan " + target,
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

// scanReply handles a scan request end to end and returns the chat reply.
func (a *Agent) scanReply(ctx context.Context, text string) string {
	target, targetType, _ := parseScanRequest(text)
	if target == "" {
		return "Which target should I scan? For example: scan 192.168.0.169"
	}
	if _, err := a.startScan(ctx, target, targetType); err != nil {
		return "I couldn't start that scan: " + err.Error()
	}
	return fmt.Sprintf(
		"Starting a scan of %s. The Planner is picking it up now; it takes a "+
			"couple of minutes. Ask me \"status\" or \"findings\" to follow "+
			"along, or open the Reports tab when it's done.", target)
}
