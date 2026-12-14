package chat

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Respond turns an operator's console message into a reply.
//
// The console's chat box had no route to this agent at all: the WebSocket
// handler kept an empty handler map, so every message fell through to a
// broadcast and nothing ever answered.
//
// Commands are answered from the agent's own live state. Anything else is
// sent to the configured LLM; with no endpoint or key configured that is
// reported plainly rather than silently doing nothing.
func (a *Agent) Respond(ctx context.Context, text string) string {
	cmd := strings.ToLower(strings.TrimSpace(text))
	cmd = strings.TrimPrefix(cmd, "/")

	switch {
	case cmd == "":
		return "Say something and I will answer. Try \"help\"."

	case cmd == "help" || cmd == "?" || cmd == "commands":
		return strings.Join([]string{
			"Commands I answer from live state:",
			"  status    - goals, intents, tasks and findings",
			"  findings  - findings by severity",
			"  agents    - what the chat agent can see",
			"  activity  - recent activity",
			"  help      - this list",
			"Anything else goes to the language model.",
		}, "\n")

	case cmd == "status" || cmd == "summary":
		return a.statusReply(ctx)

	case cmd == "findings":
		return a.findingsReply(ctx)

	case cmd == "activity":
		return a.activityReply(ctx)

	case cmd == "agents":
		return a.agentsReply()
	}

	return a.llmReply(ctx, text)
}

func (a *Agent) statusReply(ctx context.Context) string {
	summary, err := a.GetSystemSummary(ctx)
	if err != nil {
		return "Could not read system state: " + err.Error()
	}

	return fmt.Sprintf(strings.Join([]string{
		"Goals:    %d active, %d completed",
		"Intents:  %d pending, %d assigned, %d completed",
		"Tasks:    %d running",
		"Findings: %d total (%d critical, %d high, %d medium, %d low)",
	}, "\n"),
		summary.ActiveGoals, summary.CompletedGoals,
		summary.PendingIntents, summary.AssignedIntents, summary.CompletedIntents,
		summary.RunningTasks,
		summary.TotalFindings, summary.CriticalFindings,
		summary.HighFindings, summary.MediumFindings, summary.LowFindings)
}

func (a *Agent) findingsReply(ctx context.Context) string {
	findings, err := a.GetFindings(ctx, map[string]string{})
	if err != nil {
		return "Could not read findings: " + err.Error()
	}
	if len(findings) == 0 {
		return "No findings recorded yet."
	}

	bySeverity := map[string][]string{}
	for _, f := range findings {
		sev := strings.ToLower(string(f.Severity))
		if sev == "" {
			sev = "unknown"
		}
		bySeverity[sev] = append(bySeverity[sev], f.Title)
	}

	order := []string{"critical", "high", "medium", "low", "info", "unknown"}
	var seen = map[string]bool{}
	for _, s := range order {
		seen[s] = true
	}
	var extra []string
	for sev := range bySeverity {
		if !seen[sev] {
			extra = append(extra, sev)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	var out []string
	out = append(out, fmt.Sprintf("%d finding(s):", len(findings)))
	for _, sev := range order {
		titles := bySeverity[sev]
		if len(titles) == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("  %s (%d):", sev, len(titles)))
		for _, t := range titles {
			out = append(out, "    - "+t)
		}
	}
	return strings.Join(out, "\n")
}

func (a *Agent) activityReply(ctx context.Context) string {
	summary, err := a.GetSystemSummary(ctx)
	if err != nil {
		return "Could not read activity: " + err.Error()
	}
	if len(summary.RecentActivity) == 0 {
		return "No recent activity."
	}
	return "Recent activity:\n  " + strings.Join(summary.RecentActivity, "\n  ")
}

func (a *Agent) agentsReply() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return fmt.Sprintf(
		"Chat agent %s is tracking %d goal(s), %d intent(s) and %d conversation(s).",
		a.GetID(), len(a.activeGoals), len(a.activeIntents), len(a.conversations))
}

func (a *Agent) llmReply(ctx context.Context, text string) string {
	if a.LLMClient == nil || !a.config.LLMConfig.Enabled {
		return "No language model is configured, so I can only answer commands. Try \"help\"."
	}

	req := core.LLMRequest{
		Model:       a.config.LLMConfig.Model,
		Provider:    a.config.LLMConfig.Provider,
		Prompt:      text,
		Temperature: a.config.LLMConfig.Temperature,
		MaxTokens:   a.config.LLMConfig.MaxTokens,
	}
	if sys := a.config.LLMConfig.SystemPrompt; sys != "" {
		req.Messages = []core.LLMMessage{
			{Role: "system", Content: sys},
			{Role: "user", Content: text},
		}
	}

	resp, err := a.LLMClient.SendRequest(ctx, req)
	if err != nil {
		return "The language model did not answer: " + err.Error()
	}
	if resp == nil {
		return "The language model returned nothing."
	}
	if resp.Error != "" {
		return "The language model reported an error: " + resp.Error
	}
	if strings.TrimSpace(resp.Content) == "" {
		return "The language model returned an empty reply."
	}
	return resp.Content
}
