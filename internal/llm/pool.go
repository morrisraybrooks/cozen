// Package llm provides LLM client functionality for Cozen
package llm

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Kind is the wire protocol a model endpoint speaks.
type Kind string

const (
	// KindOpenAI covers OpenAI itself and every OpenAI-compatible server,
	// which is what RunPod's vLLM and TGI templates expose.
	KindOpenAI Kind = "openai"
	// KindAnthropic covers the Anthropic messages API.
	KindAnthropic Kind = "anthropic"
)

// ModelSpec is one endpoint the pool can send work to.
type ModelSpec struct {
	// Name identifies this entry to agents and in the console.
	Name string `json:"name" yaml:"name"`
	// Kind is the wire protocol. Blank means openai.
	Kind Kind `json:"kind" yaml:"kind"`
	// BaseURL is the API root, e.g. https://abc-8000.proxy.runpod.net/v1
	BaseURL string `json:"base_url" yaml:"base_url"`
	// Model is the model name sent in the request body.
	Model string `json:"model" yaml:"model"`
	// APIKey authenticates to the endpoint. A self-hosted pod often needs
	// none; send any non-empty placeholder if the server insists.
	APIKey string `json:"api_key" yaml:"api_key"`

	// APIKeyEnv names an environment variable to read the key from at
	// request time. Prefer it to APIKey: the secret then lives wherever
	// the operator already keeps it, never in this file and never in the
	// console. When both are set, APIKeyEnv wins.
	APIKeyEnv string `json:"api_key_env" yaml:"api_key_env"`
	// Priority orders candidates. Lower is tried first.
	Priority int `json:"priority" yaml:"priority"`
	// Enabled lets an entry stay configured but unused.
	Enabled bool `json:"enabled" yaml:"enabled"`
	// CooldownSeconds is how long to skip this entry after a failure.
	// Zero means use the pool default.
	CooldownSeconds int `json:"cooldown_seconds" yaml:"cooldown_seconds"`
}

// resolveAPIKey returns the key to authenticate with.
//
// It reads the environment at call time rather than at load time, so the
// key is never copied into the pool file or sent to the console. An
// APIKeyEnv naming an unset variable yields an empty key, and the request
// goes out unauthenticated: a self-hosted pod often wants exactly that,
// and a hosted provider answers with a clear 401.
func (m ModelSpec) resolveAPIKey() string {
	if m.APIKeyEnv != "" {
		return strings.TrimSpace(os.Getenv(m.APIKeyEnv))
	}
	return m.APIKey
}

// Health is the live state of one entry.
type Health struct {
	Name          string    `json:"name"`
	Available     bool      `json:"available"`
	CooldownUntil time.Time `json:"cooldown_until,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	Successes     int64     `json:"successes"`
	Failures      int64     `json:"failures"`
	LastUsedAt    time.Time `json:"last_used_at,omitempty"`
}

// Config is the whole pool as it is stored and edited.
type Config struct {
	// Models are the endpoints, in no particular order; Priority orders them.
	Models []ModelSpec `json:"models" yaml:"models"`
	// Assignments maps an agent role (planner, worker, goals, chat,
	// reporter, retester) to model names, best first. A role with no entry
	// falls back to the whole pool by priority.
	Assignments map[string][]string `json:"assignments" yaml:"assignments"`
	// DefaultCooldownSeconds applies to entries that set none.
	DefaultCooldownSeconds int `json:"default_cooldown_seconds" yaml:"default_cooldown_seconds"`
}

// DefaultCooldown is used when neither the entry nor the pool sets one.
const DefaultCooldown = 60 * time.Second

// Pool holds the endpoints, their assignments and their live health.
type Pool struct {
	mu     sync.RWMutex
	cfg    Config
	health map[string]*Health
	now    func() time.Time
	logger *logrus.Entry
}

// NewPool creates a pool from cfg.
func NewPool(cfg Config) *Pool {
	p := &Pool{
		health: map[string]*Health{},
		now:    time.Now,
		logger: logrus.WithField("component", "llm_pool"),
	}
	p.SetConfig(cfg)
	return p
}

// SetConfig replaces the pool's configuration, keeping health for entries
// that are still present so a save from the console does not reset cooldowns.
func (p *Pool) SetConfig(cfg Config) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if cfg.Assignments == nil {
		cfg.Assignments = map[string][]string{}
	}
	p.cfg = cfg

	kept := map[string]*Health{}
	for _, m := range cfg.Models {
		if h, ok := p.health[m.Name]; ok {
			kept[m.Name] = h
		} else {
			kept[m.Name] = &Health{Name: m.Name, Available: true}
		}
	}
	p.health = kept
}

// Config returns a copy of the current configuration.
func (p *Pool) Config() Config {
	p.mu.RLock()
	defer p.mu.RUnlock()

	out := Config{
		Models:                 append([]ModelSpec(nil), p.cfg.Models...),
		Assignments:            map[string][]string{},
		DefaultCooldownSeconds: p.cfg.DefaultCooldownSeconds,
	}
	for role, names := range p.cfg.Assignments {
		out.Assignments[role] = append([]string(nil), names...)
	}
	return out
}

// Health returns the live state of every entry, ordered by name.
func (p *Pool) Health() []Health {
	p.mu.RLock()
	defer p.mu.RUnlock()

	out := make([]Health, 0, len(p.health))
	for _, h := range p.health {
		snapshot := *h
		snapshot.Available = !p.now().Before(h.CooldownUntil)
		out = append(out, snapshot)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Candidates returns the models to try for a role, best first, skipping
// disabled entries and entries still in cooldown.
//
// A role with an explicit assignment uses exactly that list, in that order.
// Any other role falls back to every enabled entry ordered by priority.
func (p *Pool) Candidates(role string) []ModelSpec {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.candidatesLocked(role, true)
}

func (p *Pool) candidatesLocked(role string, skipCoolingDown bool) []ModelSpec {
	byName := map[string]ModelSpec{}
	for _, m := range p.cfg.Models {
		byName[m.Name] = m
	}

	var ordered []ModelSpec
	if names, ok := p.cfg.Assignments[role]; ok && len(names) > 0 {
		for _, name := range names {
			if m, ok := byName[name]; ok {
				ordered = append(ordered, m)
			}
		}
	} else {
		ordered = append(ordered, p.cfg.Models...)
		sort.SliceStable(ordered, func(i, j int) bool {
			return ordered[i].Priority < ordered[j].Priority
		})
	}

	now := p.now()
	var out []ModelSpec
	for _, m := range ordered {
		if !m.Enabled {
			continue
		}
		if skipCoolingDown {
			if h, ok := p.health[m.Name]; ok && now.Before(h.CooldownUntil) {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// MarkSuccess records a working call and clears any cooldown.
func (p *Pool) MarkSuccess(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	h, ok := p.health[name]
	if !ok {
		return
	}
	h.Successes++
	h.LastUsedAt = p.now()
	h.LastError = ""
	h.CooldownUntil = time.Time{}
	h.Available = true
}

// MarkFailure records a failed call and puts the entry in cooldown.
func (p *Pool) MarkFailure(name string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	h, ok := p.health[name]
	if !ok {
		return
	}
	h.Failures++
	h.LastUsedAt = p.now()
	if err != nil {
		h.LastError = err.Error()
	}

	cooldown := p.cooldownForLocked(name)
	h.CooldownUntil = p.now().Add(cooldown)
	h.Available = false

	p.logger.WithFields(logrus.Fields{
		"model":    name,
		"cooldown": cooldown.String(),
	}).Warn("Model put in cooldown")
}

func (p *Pool) cooldownForLocked(name string) time.Duration {
	for _, m := range p.cfg.Models {
		if m.Name == name && m.CooldownSeconds > 0 {
			return time.Duration(m.CooldownSeconds) * time.Second
		}
	}
	if p.cfg.DefaultCooldownSeconds > 0 {
		return time.Duration(p.cfg.DefaultCooldownSeconds) * time.Second
	}
	return DefaultCooldown
}

// Validate reports problems with a configuration without applying it.
func (cfg Config) Validate() error {
	seen := map[string]bool{}
	for i, m := range cfg.Models {
		if strings.TrimSpace(m.Name) == "" {
			return fmt.Errorf("model %d has no name", i+1)
		}
		if seen[m.Name] {
			return fmt.Errorf("duplicate model name %q", m.Name)
		}
		seen[m.Name] = true

		if strings.TrimSpace(m.BaseURL) == "" {
			return fmt.Errorf("model %q has no base_url", m.Name)
		}
		if !strings.HasPrefix(m.BaseURL, "http://") && !strings.HasPrefix(m.BaseURL, "https://") {
			return fmt.Errorf("model %q base_url must start with http:// or https://", m.Name)
		}
		if strings.TrimSpace(m.Model) == "" {
			return fmt.Errorf("model %q has no model name", m.Name)
		}
		switch m.Kind {
		case "", KindOpenAI, KindAnthropic:
		default:
			return fmt.Errorf("model %q has unknown kind %q", m.Name, m.Kind)
		}
	}

	for role, names := range cfg.Assignments {
		for _, name := range names {
			if !seen[name] {
				return fmt.Errorf("role %q is assigned unknown model %q", role, name)
			}
		}
	}
	return nil
}

// RoleClient is a core.LLMClient bound to one agent role. Each agent gets
// its own, so the pool can send different roles to different endpoints.
type RoleClient struct {
	role string
	pool *Pool
	send func(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error)
}

// ClientFor returns the client an agent in this role should use.
func (p *Pool) ClientFor(role string) *RoleClient {
	return &RoleClient{role: role, pool: p, send: sendToModel}
}

// SendRequest tries each candidate in order until one answers.
func (c *RoleClient) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	candidates := c.pool.Candidates(c.role)
	if len(candidates) == 0 {
		// Everything may simply be cooling down; say which it is.
		c.pool.mu.RLock()
		anyConfigured := len(c.pool.candidatesLocked(c.role, false)) > 0
		c.pool.mu.RUnlock()
		if anyConfigured {
			return nil, fmt.Errorf("no model available for %s: all candidates are in cooldown", c.role)
		}
		return nil, fmt.Errorf("no model configured for %s", c.role)
	}

	var lastErr error
	for _, m := range candidates {
		resp, err := c.send(ctx, m, req)
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", m.Name, err)
			c.pool.MarkFailure(m.Name, err)
			// A cancelled context is the caller giving up, not the model
			// failing; do not burn through the rest of the pool.
			if ctx.Err() != nil {
				return nil, lastErr
			}
			continue
		}
		c.pool.MarkSuccess(m.Name)
		return resp, nil
	}

	return nil, fmt.Errorf("every model failed for %s, last error: %w", c.role, lastErr)
}

// SendStreamingRequest sends one response on a channel. Real streaming
// would need SSE support in the transport.
func (c *RoleClient) SendStreamingRequest(ctx context.Context, req core.LLMRequest) (<-chan core.LLMResponse, error) {
	ch := make(chan core.LLMResponse, 1)
	go func() {
		defer close(ch)
		resp, err := c.SendRequest(ctx, req)
		if err != nil {
			ch <- core.LLMResponse{Error: err.Error()}
			return
		}
		ch <- *resp
	}()
	return ch, nil
}

// Compile-time check that RoleClient satisfies the agents' interface.
var _ core.LLMClient = (*RoleClient)(nil)
