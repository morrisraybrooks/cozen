package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

func testPool() *Pool {
	return NewPool(Config{
		Models: []ModelSpec{
			{Name: "cheap", BaseURL: "http://pod-a/v1", Model: "qwen", Priority: 10, Enabled: true},
			{Name: "strong", BaseURL: "http://pod-b/v1", Model: "llama", Priority: 20, Enabled: true},
			{Name: "off", BaseURL: "http://pod-c/v1", Model: "x", Priority: 1, Enabled: false},
		},
		Assignments: map[string][]string{
			"worker":  {"cheap", "strong"},
			"planner": {"strong", "cheap"},
		},
		DefaultCooldownSeconds: 30,
	})
}

func names(models []ModelSpec) []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.Name
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCandidatesFollowAssignmentOrder(t *testing.T) {
	p := testPool()

	if got := names(p.Candidates("worker")); !equal(got, []string{"cheap", "strong"}) {
		t.Errorf("worker candidates = %v, want [cheap strong]", got)
	}
	if got := names(p.Candidates("planner")); !equal(got, []string{"strong", "cheap"}) {
		t.Errorf("planner candidates = %v, want [strong cheap]", got)
	}
}

// A role with no assignment falls back to priority order, and a disabled
// entry never appears even though its priority is best.
func TestUnassignedRoleUsesPriorityAndSkipsDisabled(t *testing.T) {
	p := testPool()

	if got := names(p.Candidates("reporter")); !equal(got, []string{"cheap", "strong"}) {
		t.Errorf("reporter candidates = %v, want [cheap strong]", got)
	}
}

func TestFailurePutsModelInCooldown(t *testing.T) {
	p := testPool()
	now := time.Now()
	p.now = func() time.Time { return now }

	p.MarkFailure("cheap", errors.New("boom"))

	if got := names(p.Candidates("worker")); !equal(got, []string{"strong"}) {
		t.Errorf("after failure candidates = %v, want [strong]", got)
	}

	// 30s default cooldown from the config.
	now = now.Add(31 * time.Second)
	if got := names(p.Candidates("worker")); !equal(got, []string{"cheap", "strong"}) {
		t.Errorf("after cooldown candidates = %v, want [cheap strong]", got)
	}
}

func TestSuccessClearsCooldown(t *testing.T) {
	p := testPool()
	p.MarkFailure("cheap", errors.New("boom"))
	p.MarkSuccess("cheap")

	if got := names(p.Candidates("worker")); !equal(got, []string{"cheap", "strong"}) {
		t.Errorf("after success candidates = %v, want [cheap strong]", got)
	}
}

// The point of the pool: when the first endpoint errors, the next answers.
func TestSendRequestFailsOverToTheNextModel(t *testing.T) {
	p := testPool()
	var tried []string

	c := p.ClientFor("worker")
	c.send = func(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
		tried = append(tried, m.Name)
		if m.Name == "cheap" {
			return nil, errors.New("rate limited")
		}
		return &core.LLMResponse{Content: "hello from " + m.Name}, nil
	}

	resp, err := c.SendRequest(context.Background(), core.LLMRequest{Prompt: "hi"})
	if err != nil {
		t.Fatalf("SendRequest: %v", err)
	}
	if resp.Content != "hello from strong" {
		t.Errorf("content = %q, want the second model's reply", resp.Content)
	}
	if !equal(tried, []string{"cheap", "strong"}) {
		t.Errorf("tried = %v, want [cheap strong]", tried)
	}

	// The failed one is now in cooldown and skipped next time.
	if got := names(p.Candidates("worker")); !equal(got, []string{"strong"}) {
		t.Errorf("candidates after failover = %v, want [strong]", got)
	}
}

func TestSendRequestReportsWhenEveryModelFails(t *testing.T) {
	p := testPool()
	c := p.ClientFor("worker")
	c.send = func(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
		return nil, errors.New("down")
	}

	if _, err := c.SendRequest(context.Background(), core.LLMRequest{Prompt: "hi"}); err == nil {
		t.Fatal("want an error when every model fails")
	}
}

// Two roles can be served by two different endpoints at the same time.
func TestRolesUseDifferentEndpoints(t *testing.T) {
	p := testPool()
	used := map[string]string{}

	for _, role := range []string{"worker", "planner"} {
		c := p.ClientFor(role)
		r := role
		c.send = func(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
			used[r] = m.BaseURL
			return &core.LLMResponse{Content: "ok"}, nil
		}
		if _, err := c.SendRequest(context.Background(), core.LLMRequest{Prompt: "hi"}); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
	}

	if used["worker"] == used["planner"] {
		t.Fatalf("both roles used %s; they should hit different pods", used["worker"])
	}
	if used["worker"] != "http://pod-a/v1" || used["planner"] != "http://pod-b/v1" {
		t.Errorf("worker=%s planner=%s", used["worker"], used["planner"])
	}
}

// A cancelled context is the caller giving up, not the pod failing.
func TestCancelledContextDoesNotBurnThePool(t *testing.T) {
	p := testPool()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var tried int
	c := p.ClientFor("worker")
	c.send = func(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
		tried++
		return nil, context.Canceled
	}

	if _, err := c.SendRequest(ctx, core.LLMRequest{Prompt: "hi"}); err == nil {
		t.Fatal("want an error")
	}
	if tried != 1 {
		t.Errorf("tried %d models, want 1", tried)
	}
}

func TestSetConfigKeepsHealthForSurvivingModels(t *testing.T) {
	p := testPool()
	p.MarkFailure("cheap", errors.New("boom"))

	cfg := p.Config()
	cfg.Models = append(cfg.Models, ModelSpec{
		Name: "new", BaseURL: "http://pod-d/v1", Model: "m", Enabled: true,
	})
	p.SetConfig(cfg)

	if got := names(p.Candidates("worker")); !equal(got, []string{"strong"}) {
		t.Errorf("cooldown lost across a save: candidates = %v, want [strong]", got)
	}
}

func TestValidateRejectsBadConfigs(t *testing.T) {
	cases := map[string]Config{
		"no name":        {Models: []ModelSpec{{BaseURL: "http://x/v1", Model: "m"}}},
		"no base url":    {Models: []ModelSpec{{Name: "a", Model: "m"}}},
		"bad scheme":     {Models: []ModelSpec{{Name: "a", BaseURL: "pod-a/v1", Model: "m"}}},
		"no model":       {Models: []ModelSpec{{Name: "a", BaseURL: "http://x/v1"}}},
		"unknown kind":   {Models: []ModelSpec{{Name: "a", BaseURL: "http://x/v1", Model: "m", Kind: "weird"}}},
		"duplicate name": {Models: []ModelSpec{{Name: "a", BaseURL: "http://x/v1", Model: "m"}, {Name: "a", BaseURL: "http://y/v1", Model: "m"}}},
		"unknown assignment": {
			Models:      []ModelSpec{{Name: "a", BaseURL: "http://x/v1", Model: "m"}},
			Assignments: map[string][]string{"worker": {"nope"}},
		},
	}

	for name, cfg := range cases {
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: want an error, got nil", name)
		}
	}

	ok := Config{
		Models:      []ModelSpec{{Name: "a", BaseURL: "https://x/v1", Model: "m", Enabled: true}},
		Assignments: map[string][]string{"worker": {"a"}},
	}
	if err := ok.Validate(); err != nil {
		t.Errorf("valid config rejected: %v", err)
	}
}

// A key named by an environment variable must reach the endpoint.
func TestAPIKeyComesFromTheEnvironment(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}]}`))
	}))
	defer server.Close()

	t.Setenv("COZEN_TEST_KEY_FROM_ENV", "sk-from-the-environment")

	pool := NewPool(Config{Models: []ModelSpec{{
		Name: "env-keyed", Kind: KindOpenAI, BaseURL: server.URL,
		Model: "m", APIKeyEnv: "COZEN_TEST_KEY_FROM_ENV", Enabled: true,
	}}})

	_, err := pool.ClientFor("worker").SendRequest(context.Background(), core.LLMRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("SendRequest: %v", err)
	}
	if gotAuth != "Bearer sk-from-the-environment" {
		t.Errorf("Authorization = %q, want the key read from the environment", gotAuth)
	}
}

// The env var wins, so a stale typed-in key cannot override a rotated one.
func TestAPIKeyEnvWinsOverTypedKey(t *testing.T) {
	t.Setenv("COZEN_TEST_KEY_WINS", "sk-env")
	m := ModelSpec{APIKey: "sk-typed-in", APIKeyEnv: "COZEN_TEST_KEY_WINS"}
	if got := m.resolveAPIKey(); got != "sk-env" {
		t.Errorf("resolveAPIKey = %q, want the environment value", got)
	}
}

// An unset variable must not fall back to the typed-in key: that would
// silently use a stale secret the operator thought they had replaced.
func TestUnsetAPIKeyEnvYieldsNoKey(t *testing.T) {
	m := ModelSpec{APIKey: "sk-typed-in", APIKeyEnv: "COZEN_TEST_KEY_DEFINITELY_UNSET"}
	if got := m.resolveAPIKey(); got != "" {
		t.Errorf("resolveAPIKey = %q, want empty", got)
	}
}

// Mistral and some other OpenAI-compatible providers send the assistant's
// content as an array of typed blocks rather than a plain string.
func TestContentArrayIsRead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":[
			{"type":"text","text":"first "},
			{"type":"text","text":"second"}]}}]}`))
	}))
	defer server.Close()

	pool := NewPool(Config{Models: []ModelSpec{{
		Name: "blocks", Kind: KindOpenAI, BaseURL: server.URL, Model: "m", Enabled: true,
	}}})

	resp, err := pool.ClientFor("chat").SendRequest(context.Background(),
		core.LLMRequest{Prompt: "hi"})
	if err != nil {
		t.Fatalf("SendRequest: %v", err)
	}
	if resp.Content != "first second" {
		t.Errorf("Content = %q, want the blocks joined", resp.Content)
	}
}

// The plain-string form must keep working.
func TestContentStringStillWorks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"plain"}}]}`))
	}))
	defer server.Close()

	pool := NewPool(Config{Models: []ModelSpec{{
		Name: "plain", Kind: KindOpenAI, BaseURL: server.URL, Model: "m", Enabled: true,
	}}})

	resp, err := pool.ClientFor("chat").SendRequest(context.Background(),
		core.LLMRequest{Prompt: "hi"})
	if err != nil {
		t.Fatalf("SendRequest: %v", err)
	}
	if resp.Content != "plain" {
		t.Errorf("Content = %q", resp.Content)
	}
}

// A tool-call-only reply carries null content; that is not an error.
func TestNullContentIsNotAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":null},"text":"fallback"}]}`))
	}))
	defer server.Close()

	pool := NewPool(Config{Models: []ModelSpec{{
		Name: "nullc", Kind: KindOpenAI, BaseURL: server.URL, Model: "m", Enabled: true,
	}}})

	resp, err := pool.ClientFor("chat").SendRequest(context.Background(),
		core.LLMRequest{Prompt: "hi"})
	if err != nil {
		t.Fatalf("SendRequest: %v", err)
	}
	if resp.Content != "fallback" {
		t.Errorf("Content = %q, want the text fallback", resp.Content)
	}
}
