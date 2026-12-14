package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"github.com/morrisraybrooks/cozen/internal/llm"
)

func testLLMHandler(t *testing.T) (*LLMHandler, *mux.Router) {
	t.Helper()

	pool := llm.NewPool(llm.Config{
		Models: []llm.ModelSpec{
			{Name: "pod-a", BaseURL: "https://a.proxy.runpod.net/v1", Model: "qwen",
				APIKey: "super-secret-key", Enabled: true, Priority: 10},
		},
		Assignments: map[string][]string{"worker": {"pod-a"}},
	})
	store := llm.NewStore(filepath.Join(t.TempDir(), "llm_pool.json"))

	h := NewLLMHandler(pool, store)
	router := mux.NewRouter()
	h.RegisterRoutes(router.PathPrefix("/api").Subrouter())
	return h, router
}

func do(t *testing.T, router *mux.Router, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// The browser must never be handed a stored API key.
func TestGetPoolMasksAPIKeys(t *testing.T) {
	_, router := testLLMHandler(t)

	rec := do(t, router, "GET", "/api/llm/pool", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "super-secret-key") {
		t.Fatal("the response contains the stored API key")
	}
	if !strings.Contains(rec.Body.String(), maskedKey) {
		t.Error("expected the key to be replaced by the mask")
	}
}

// Saving with the mask in place must keep the real key, not wipe it.
func TestSavePoolKeepsMaskedKey(t *testing.T) {
	h, router := testLLMHandler(t)

	rec := do(t, router, "PUT", "/api/llm/pool", llm.Config{
		Models: []llm.ModelSpec{
			{Name: "pod-a", BaseURL: "https://a.proxy.runpod.net/v1", Model: "qwen",
				APIKey: maskedKey, Enabled: true, Priority: 10},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}

	if got := h.pool.Config().Models[0].APIKey; got != "super-secret-key" {
		t.Errorf("stored key = %q, want the original to survive", got)
	}
}

func TestSavePoolReplacesKeyWhenGivenANewOne(t *testing.T) {
	h, router := testLLMHandler(t)

	do(t, router, "PUT", "/api/llm/pool", llm.Config{
		Models: []llm.ModelSpec{
			{Name: "pod-a", BaseURL: "https://a.proxy.runpod.net/v1", Model: "qwen",
				APIKey: "a-new-key", Enabled: true},
		},
	})

	if got := h.pool.Config().Models[0].APIKey; got != "a-new-key" {
		t.Errorf("stored key = %q, want the new one", got)
	}
}

func TestSavePoolRejectsInvalidConfig(t *testing.T) {
	_, router := testLLMHandler(t)

	rec := do(t, router, "PUT", "/api/llm/pool", llm.Config{
		Models: []llm.ModelSpec{{Name: "bad", BaseURL: "not-a-url", Model: "m"}},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// A saved pool must survive a restart.
func TestSavePoolPersists(t *testing.T) {
	h, router := testLLMHandler(t)

	do(t, router, "PUT", "/api/llm/pool", llm.Config{
		Models: []llm.ModelSpec{
			{Name: "pod-b", BaseURL: "https://b.proxy.runpod.net/v1", Model: "llama", Enabled: true},
		},
		Assignments: map[string][]string{"planner": {"pod-b"}},
	})

	saved, err := h.store.Load()
	if err != nil || saved == nil {
		t.Fatalf("load: %v %v", saved, err)
	}
	if len(saved.Models) != 1 || saved.Models[0].Name != "pod-b" {
		t.Errorf("saved models = %v", saved.Models)
	}
	if len(saved.Assignments["planner"]) != 1 {
		t.Errorf("saved assignments = %v", saved.Assignments)
	}
}

func TestGetPoolListsRoles(t *testing.T) {
	_, router := testLLMHandler(t)
	rec := do(t, router, "GET", "/api/llm/pool", nil)

	var body struct {
		Roles []string `json:"roles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Roles) != 6 {
		t.Errorf("roles = %v, want all six agent roles", body.Roles)
	}
}

// A key held in the environment must never be serialised anywhere: not to
// the browser, and not into the saved pool file.
func TestEnvKeyNeverLeavesTheServer(t *testing.T) {
	t.Setenv("COZEN_TEST_SECRET_ENV", "sk-live-never-show-this")

	h, router := testLLMHandler(t)
	do(t, router, "PUT", "/api/llm/pool", llm.Config{
		Models: []llm.ModelSpec{{
			Name: "anthropic", Kind: llm.KindAnthropic,
			BaseURL: "https://api.anthropic.com/v1", Model: "claude",
			APIKeyEnv: "COZEN_TEST_SECRET_ENV", Enabled: true,
		}},
	})

	rec := do(t, router, "GET", "/api/llm/pool", nil)
	if strings.Contains(rec.Body.String(), "sk-live-never-show-this") {
		t.Fatal("the environment key reached the browser")
	}
	if !strings.Contains(rec.Body.String(), "COZEN_TEST_SECRET_ENV") {
		t.Error("the variable name should be shown; only its value is secret")
	}

	raw, err := os.ReadFile(h.store.Path())
	if err != nil {
		t.Fatalf("read saved pool: %v", err)
	}
	if strings.Contains(string(raw), "sk-live-never-show-this") {
		t.Fatal("the environment key was written to the pool file")
	}
}
