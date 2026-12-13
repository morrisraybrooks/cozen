package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewPluginManager(t *testing.T) {
	manager := NewPluginManager()
	
	if manager == nil {
		t.Fatal("Manager should not be nil")
	}

	if len(manager.pluginDirs) == 0 {
		t.Error("Manager should have default plugin directories")
	}
}

func TestNewPluginManagerWithDirs(t *testing.T) {
	dirs := []string{"custom/plugins"}
	manager := NewPluginManagerWithDirs(dirs)
	
	if manager == nil {
		t.Fatal("Manager should not be nil")
	}

	if len(manager.pluginDirs) != 1 {
		t.Errorf("Expected 1 plugin directory, got %d", len(manager.pluginDirs))
	}

	if manager.pluginDirs[0] != "custom/plugins" {
		t.Errorf("Expected custom/plugins, got %s", manager.pluginDirs[0])
	}
}

func TestAddPluginDir(t *testing.T) {
	manager := NewPluginManager()
	originalCount := len(manager.pluginDirs)
	
	manager.AddPluginDir("new/plugins")
	
	if len(manager.pluginDirs) != originalCount+1 {
		t.Error("Plugin directory count should increase by 1")
	}

	found := false
	for _, dir := range manager.pluginDirs {
		if dir == "new/plugins" {
			found = true
			break
		}
	}
	
	if !found {
		t.Error("New plugin directory should be in the list")
	}
}

func TestLoadAllPlugins(t *testing.T) {
	// Create a temp directory with plugin files
	tmpDir, err := os.MkdirTemp("", "cozen-plugin-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a valid plugin JSON file
	pluginJSON := `{
		"id": "test-plugin",
		"name": "Test Plugin",
		"description": "A test plugin",
		"version": "1.0.0",
		"command": "echo",
		"args": ["hello"],
		"category": "reconnaissance",
		"tags": ["test", "example"],
		"is_safe": true
	}`

	pluginPath := filepath.Join(tmpDir, "test-plugin.json")
	if err := os.WriteFile(pluginPath, []byte(pluginJSON), 0644); err != nil {
		t.Fatalf("Failed to write plugin file: %v", err)
	}

	// Create manager with the temp directory
	manager := NewPluginManagerWithDirs([]string{tmpDir})
	
	// Load plugins
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	// Check that plugin was loaded
	plugin, ok := manager.GetPlugin("test-plugin")
	if !ok {
		t.Fatal("Test plugin should be loaded")
	}

	if plugin.Name != "Test Plugin" {
		t.Errorf("Expected name 'Test Plugin', got '%s'", plugin.Name)
	}

	if plugin.Command != "echo" {
		t.Errorf("Expected command 'echo', got '%s'", plugin.Command)
	}

	if len(plugin.Args) != 1 || plugin.Args[0] != "hello" {
		t.Errorf("Expected args ['hello'], got %v", plugin.Args)
	}

	if !plugin.IsSafe {
		t.Error("Plugin should be marked as safe")
	}
}

func TestGetPlugin(t *testing.T) {
	manager := NewPluginManager()
	
	// Add a plugin manually
	plugin := &Plugin{
		ID:   "test-plugin",
		Name: "Test Plugin",
	}
	
	manager.plugins["test-plugin"] = plugin
	
	// Get the plugin
	result, ok := manager.GetPlugin("test-plugin")
	if !ok {
		t.Fatal("Plugin should be found")
	}

	if result.ID != "test-plugin" {
		t.Errorf("Expected ID 'test-plugin', got '%s'", result.ID)
	}

	// Get non-existent plugin
	_, ok = manager.GetPlugin("non-existent")
	if ok {
		t.Error("Non-existent plugin should not be found")
	}
}

func TestGetAllPlugins(t *testing.T) {
	manager := NewPluginManager()
	
	// Add some plugins manually
	manager.plugins["plugin-1"] = &Plugin{ID: "plugin-1"}
	manager.plugins["plugin-2"] = &Plugin{ID: "plugin-2"}
	manager.plugins["plugin-3"] = &Plugin{ID: "plugin-3"}
	
	plugins := manager.GetAllPlugins()
	
	if len(plugins) != 3 {
		t.Errorf("Expected 3 plugins, got %d", len(plugins))
	}
}

func TestGetPluginsByCategory(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different categories
	manager.plugins["recon-1"] = &Plugin{ID: "recon-1", Category: "reconnaissance"}
	manager.plugins["recon-2"] = &Plugin{ID: "recon-2", Category: "reconnaissance"}
	manager.plugins["scan-1"] = &Plugin{ID: "scan-1", Category: "scanning"}
	
	// Get reconnaissance plugins
	reconPlugins := manager.GetPluginsByCategory("reconnaissance")
	if len(reconPlugins) != 2 {
		t.Errorf("Expected 2 reconnaissance plugins, got %d", len(reconPlugins))
	}

	// Get scanning plugins
	scanPlugins := manager.GetPluginsByCategory("scanning")
	if len(scanPlugins) != 1 {
		t.Errorf("Expected 1 scanning plugin, got %d", len(scanPlugins))
	}

	// Get non-existent category
	emptyPlugins := manager.GetPluginsByCategory("nonexistent")
	if len(emptyPlugins) != 0 {
		t.Errorf("Expected 0 plugins for non-existent category, got %d", len(emptyPlugins))
	}
}

func TestGetPluginsByTag(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different tags
	manager.plugins["plugin-1"] = &Plugin{ID: "plugin-1", Tags: []string{"web", "scanner"}}
	manager.plugins["plugin-2"] = &Plugin{ID: "plugin-2", Tags: []string{"web", "crawler"}}
	manager.plugins["plugin-3"] = &Plugin{ID: "plugin-3", Tags: []string{"network"}}
	
	// Get web plugins
	webPlugins := manager.GetPluginsByTag("web")
	if len(webPlugins) != 2 {
		t.Errorf("Expected 2 web plugins, got %d", len(webPlugins))
	}

	// Get scanner plugins
	scannerPlugins := manager.GetPluginsByTag("scanner")
	if len(scannerPlugins) != 1 {
		t.Errorf("Expected 1 scanner plugin, got %d", len(scannerPlugins))
	}

	// Get non-existent tag
	emptyPlugins := manager.GetPluginsByTag("nonexistent")
	if len(emptyPlugins) != 0 {
		t.Errorf("Expected 0 plugins for non-existent tag, got %d", len(emptyPlugins))
	}
}

func TestGetSafePlugins(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different safety levels
	manager.plugins["safe-1"] = &Plugin{ID: "safe-1", IsSafe: true}
	manager.plugins["safe-2"] = &Plugin{ID: "safe-2", IsSafe: true}
	manager.plugins["unsafe-1"] = &Plugin{ID: "unsafe-1", IsSafe: false}
	
	// Get safe plugins
	safePlugins := manager.GetSafePlugins()
	if len(safePlugins) != 2 {
		t.Errorf("Expected 2 safe plugins, got %d", len(safePlugins))
	}

	// Verify all are safe
	for _, plugin := range safePlugins {
		if !plugin.IsSafe {
			t.Errorf("All returned plugins should be safe")
		}
	}
}

func TestEnableDisablePlugin(t *testing.T) {
	manager := NewPluginManager()
	
	// Add a plugin
	plugin := &Plugin{ID: "test-plugin", Enabled: true}
	manager.plugins["test-plugin"] = plugin
	
	// Disable the plugin
	if err := manager.DisablePlugin("test-plugin"); err != nil {
		t.Fatalf("Failed to disable plugin: %v", err)
	}

	// Verify it's disabled
	plugin, _ = manager.GetPlugin("test-plugin")
	if plugin.Enabled {
		t.Error("Plugin should be disabled")
	}

	// Enable the plugin
	if err := manager.EnablePlugin("test-plugin"); err != nil {
		t.Fatalf("Failed to enable plugin: %v", err)
	}

	// Verify it's enabled
	plugin, _ = manager.GetPlugin("test-plugin")
	if !plugin.Enabled {
		t.Error("Plugin should be enabled")
	}

	// Try to disable non-existent plugin
	if err := manager.DisablePlugin("nonexistent"); err == nil {
		t.Error("Should return error for non-existent plugin")
	}
}

func TestReloadPlugins(t *testing.T) {
	// Create a temp directory with plugin files
	tmpDir, err := os.MkdirTemp("", "cozen-plugin-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a valid plugin JSON file
	pluginJSON := `{
		"id": "test-plugin",
		"name": "Test Plugin",
		"command": "echo",
		"category": "reconnaissance",
		"is_safe": true
	}`

	pluginPath := filepath.Join(tmpDir, "test-plugin.json")
	if err := os.WriteFile(pluginPath, []byte(pluginJSON), 0644); err != nil {
		t.Fatalf("Failed to write plugin file: %v", err)
	}

	// Create manager with the temp directory
	manager := NewPluginManagerWithDirs([]string{tmpDir})
	
	// Load plugins
	if err := manager.LoadAllPlugins(); err != nil {
		t.Fatalf("Failed to load plugins: %v", err)
	}

	// Verify plugin was loaded
	if len(manager.GetAllPlugins()) != 1 {
		t.Fatal("Expected 1 plugin to be loaded")
	}

	// Create another plugin file
	pluginJSON2 := `{
		"id": "test-plugin-2",
		"name": "Test Plugin 2",
		"command": "ls",
		"category": "scanning",
		"is_safe": true
	}`

	pluginPath2 := filepath.Join(tmpDir, "test-plugin-2.json")
	if err := os.WriteFile(pluginPath2, []byte(pluginJSON2), 0644); err != nil {
		t.Fatalf("Failed to write plugin file 2: %v", err)
	}

	// Reload plugins
	if err := manager.ReloadPlugins(); err != nil {
		t.Fatalf("Failed to reload plugins: %v", err)
	}

	// Verify both plugins are loaded
	plugins := manager.GetAllPlugins()
	if len(plugins) != 2 {
		t.Errorf("Expected 2 plugins after reload, got %d", len(plugins))
	}
}

func TestGetStats(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different categories and tags
	manager.plugins["plugin-1"] = &Plugin{
		ID:       "plugin-1",
		Category: "reconnaissance",
		Tags:     []string{"web", "scanner"},
		Enabled:  true,
	}
	manager.plugins["plugin-2"] = &Plugin{
		ID:       "plugin-2",
		Category: "scanning",
		Tags:     []string{"network", "scanner"},
		Enabled:  true,
	}
	manager.plugins["plugin-3"] = &Plugin{
		ID:       "plugin-3",
		Category: "reconnaissance",
		Tags:     []string{"web"},
		Enabled:  false,
	}

	stats := manager.GetStats()
	
	if stats["total_plugins"] != 3 {
		t.Errorf("Expected 3 total plugins, got %v", stats["total_plugins"])
	}

	if stats["enabled_plugins"] != 2 {
		t.Errorf("Expected 2 enabled plugins, got %v", stats["enabled_plugins"])
	}

	if stats["disabled_plugins"] != 1 {
		t.Errorf("Expected 1 disabled plugin, got %v", stats["disabled_plugins"])
	}

	if categories, ok := stats["categories"].(map[string]int); !ok {
		// Try map[string]interface{}
		if categories, ok := stats["categories"].(map[string]interface{}); !ok {
			t.Error("Categories should be a map")
		} else {
			if categories["reconnaissance"] != 2 {
				t.Errorf("Expected 2 reconnaissance plugins, got %v", categories["reconnaissance"])
			}
			if categories["scanning"] != 1 {
				t.Errorf("Expected 1 scanning plugin, got %v", categories["scanning"])
			}
		}
	} else {
		if categories["reconnaissance"] != 2 {
			t.Errorf("Expected 2 reconnaissance plugins, got %d", categories["reconnaissance"])
		}
		if categories["scanning"] != 1 {
			t.Errorf("Expected 1 scanning plugin, got %d", categories["scanning"])
		}
	}
}

func TestGetPluginCategories(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different categories
	manager.plugins["plugin-1"] = &Plugin{ID: "plugin-1", Category: "reconnaissance"}
	manager.plugins["plugin-2"] = &Plugin{ID: "plugin-2", Category: "scanning"}
	manager.plugins["plugin-3"] = &Plugin{ID: "plugin-3", Category: "exploitation"}
	
	categories := manager.GetPluginCategories()
	
	if len(categories) != 3 {
		t.Errorf("Expected 3 categories, got %d", len(categories))
	}

	// Check all categories are present
	categorySet := make(map[string]bool)
	for _, cat := range categories {
		categorySet[cat] = true
	}

	if !categorySet["reconnaissance"] || !categorySet["scanning"] || !categorySet["exploitation"] {
		t.Error("Not all categories are present")
	}
}

func TestGetAllTags(t *testing.T) {
	manager := NewPluginManager()
	
	// Add plugins with different tags
	manager.plugins["plugin-1"] = &Plugin{ID: "plugin-1", Tags: []string{"web", "scanner"}}
	manager.plugins["plugin-2"] = &Plugin{ID: "plugin-2", Tags: []string{"network", "scanner"}}
	manager.plugins["plugin-3"] = &Plugin{ID: "plugin-3", Tags: []string{"web"}}
	
	tags := manager.GetAllTags()
	
	if len(tags) != 3 {
		t.Errorf("Expected 3 unique tags, got %d", len(tags))
	}

	// Check all tags are present
	tagSet := make(map[string]bool)
	for _, tag := range tags {
		tagSet[tag] = true
	}

	if !tagSet["web"] || !tagSet["scanner"] || !tagSet["network"] {
		t.Error("Not all tags are present")
	}
}

func TestValidatePlugin(t *testing.T) {
	manager := NewPluginManager()
	
	tests := []struct {
		name    string
		plugin  Plugin
		wantErr bool
	}{
		{
			name: "Valid plugin with command",
			plugin: Plugin{
				ID:      "test",
				Command: "echo",
			},
			wantErr: false,
		},
		{
			name: "Valid plugin with executable",
			plugin: Plugin{
				ID:       "test",
				Executable: "ls",
			},
			wantErr: false,
		},
		{
			name: "Invalid plugin without command or executable",
			plugin: Plugin{
				ID: "test",
			},
			wantErr: true,
		},
		{
			name: "Valid plugin with empty name (should use ID)",
			plugin: Plugin{
				ID:      "test",
				Command: "echo",
			},
			wantErr: false,
		},
		{
			name: "Valid plugin with empty category (should use custom)",
			plugin: Plugin{
				ID:      "test",
				Command: "echo",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := manager.validatePlugin(&tt.plugin)
			if (err != nil) != tt.wantErr {
				t.Errorf("validatePlugin() error = %v, wantErr %v", err, tt.wantErr)
			}

			// Check name is set to ID if empty
			if tt.plugin.Name == "" && tt.plugin.ID != "" && !tt.wantErr {
				if tt.plugin.Name != tt.plugin.ID {
					t.Error("Name should be set to ID if empty")
				}
			}

			// Check category is set to custom if empty
			if tt.plugin.Category == "" && !tt.wantErr {
				if tt.plugin.Category != "custom" {
					t.Error("Category should be set to custom if empty")
				}
			}
		})
	}
}

func TestPluginCategories(t *testing.T) {
	// Verify standard categories exist
	if len(PluginCategories) == 0 {
		t.Error("PluginCategories should not be empty")
	}

	// Check for some expected categories
	expectedCategories := []string{"reconnaissance", "scanning", "exploitation", "custom"}
	categorySet := make(map[string]bool)
	for _, cat := range PluginCategories {
		categorySet[cat] = true
	}

	for _, expected := range expectedCategories {
		if !categorySet[expected] {
			t.Errorf("Expected category %s not found in PluginCategories", expected)
		}
	}
}
