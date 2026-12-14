package llm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "llm_pool.json")
	s := NewStore(path)

	if cfg, err := s.Load(); err != nil || cfg != nil {
		t.Fatalf("empty store: cfg=%v err=%v, want nil nil", cfg, err)
	}

	want := Config{
		Models: []ModelSpec{
			{Name: "runpod-a", BaseURL: "https://a.proxy.runpod.net/v1", Model: "qwen", Enabled: true},
		},
		Assignments:            map[string][]string{"worker": {"runpod-a"}},
		DefaultCooldownSeconds: 45,
	}
	if err := s.Save(want); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := s.Load()
	if err != nil || got == nil {
		t.Fatalf("load: got=%v err=%v", got, err)
	}
	if len(got.Models) != 1 || got.Models[0].Name != "runpod-a" {
		t.Errorf("models = %v", got.Models)
	}
	if got.DefaultCooldownSeconds != 45 {
		t.Errorf("cooldown = %d, want 45", got.DefaultCooldownSeconds)
	}
	if len(got.Assignments["worker"]) != 1 {
		t.Errorf("assignments = %v", got.Assignments)
	}
}

// The file holds API keys, so it must not be world readable.
func TestStoreFileIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm_pool.json")
	s := NewStore(path)
	if err := s.Save(Config{}); err != nil {
		t.Fatalf("save: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
}

func TestNilStoreIsHarmless(t *testing.T) {
	var s *Store = NewStore("")
	if cfg, err := s.Load(); cfg != nil || err != nil {
		t.Errorf("Load on nil store: %v %v", cfg, err)
	}
	if err := s.Save(Config{}); err != nil {
		t.Errorf("Save on nil store: %v", err)
	}
	if s.Path() != "" {
		t.Errorf("Path on nil store: %q", s.Path())
	}
}
