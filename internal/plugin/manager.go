// Package plugin provides a plugin system for Cozen to load and manage
// custom security tools dynamically
package plugin

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sirupsen/logrus"
)

// Plugin represents a custom security tool plugin
type Plugin struct {
	// Metadata
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Author      string   `json:"author"`
	License     string   `json:"license"`
	
	// Execution
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Executable  string   `json:"executable"`
	Timeout     int      `json:"timeout"`        // Timeout in seconds
	WorkingDir  string   `json:"working_dir"`    // Working directory
	
	// Classification
	Category    string   `json:"category"`      // reconnaissance, scanning, exploitation, post-exploitation, reporting
	Tags        []string `json:"tags"`          // Tool tags
	Platforms   []string `json:"platforms"`     // linux, windows, macos, etc.
	
	// Requirements
	Dependencies []string `json:"dependencies"` // Required tools/binaries
	
	// Output handling
	OutputFormat string   `json:"output_format"` // text, json, xml, html
	ParseRegex   string   `json:"parse_regex"`   // Regex to parse output
	
	// Security
	IsSafe      bool     `json:"is_safe"`       // Non-destructive
	RequiresRoot bool    `json:"requires_root"`  // Requires root privileges
	
	// Paths
	PluginDir   string   `json:"-"`             // Directory containing plugin files
	Icon        string   `json:"icon"`          // Icon path
	
	// State
	Loaded      bool     `json:"-"`
	Enabled     bool     `json:"enabled"`
	Error       string   `json:"-"`
}

// PluginManager manages all plugins
type PluginManager struct {
	plugins     map[string]*Plugin
	pluginsMu   sync.RWMutex
	pluginDirs  []string
	logger      *logrus.Entry
}

// NewPluginManager creates a new PluginManager
func NewPluginManager() *PluginManager {
	return &PluginManager{
		plugins:    make(map[string]*Plugin),
		pluginDirs: []string{"plugins", "data/plugins", "/etc/cozen/plugins"},
		logger:     logrus.WithField("component", "plugin_manager"),
	}
}

// NewPluginManagerWithDirs creates a PluginManager with custom directories
func NewPluginManagerWithDirs(dirs []string) *PluginManager {
	return &PluginManager{
		plugins:    make(map[string]*Plugin),
		pluginDirs: dirs,
		logger:     logrus.WithField("component", "plugin_manager"),
	}
}

// AddPluginDir adds a directory to search for plugins
func (pm *PluginManager) AddPluginDir(dir string) {
	pm.pluginsMu.Lock()
	defer pm.pluginsMu.Unlock()
	pm.pluginDirs = append(pm.pluginDirs, dir)
}

// LoadAllPlugins loads all plugins from configured directories
func (pm *PluginManager) LoadAllPlugins() error {
	pm.pluginsMu.Lock()
	defer pm.pluginsMu.Unlock()
	
	for _, dir := range pm.pluginDirs {
		if err := pm.loadPluginsFromDir(dir); err != nil {
			pm.logger.WithError(err).WithField("dir", dir).Warn("Failed to load plugins from directory")
			// Continue with other directories
		}
	}
	
	pm.logger.WithField("count", len(pm.plugins)).Info("Plugins loaded")
	return nil
}

// loadPluginsFromDir loads plugins from a specific directory
func (pm *PluginManager) loadPluginsFromDir(dir string) error {
	// Check if directory exists
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		pm.logger.WithField("dir", dir).Debug("Plugin directory does not exist")
		return nil
	}

	// Walk the directory tree
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		
		// Skip directories and non-JSON files
		if d.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}

		// Load plugin from JSON file
		plugin, err := pm.loadPluginFromFile(path)
		if err != nil {
			pm.logger.WithError(err).WithField("file", path).Warn("Failed to load plugin")
			return nil // Continue with other files
		}

		// Store plugin
		pm.plugins[plugin.ID] = plugin
		pm.logger.WithFields(logrus.Fields{
			"id":   plugin.ID,
			"name": plugin.Name,
			"file": path,
		}).Debug("Plugin loaded")

		return nil
	})
}

// loadPluginFromFile loads a plugin from a JSON file
func (pm *PluginManager) loadPluginFromFile(path string) (*Plugin, error) {
	// Read the file
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read plugin file: %w", err)
	}

	// Parse the JSON
	var plugin Plugin
	if err := json.Unmarshal(data, &plugin); err != nil {
		return nil, fmt.Errorf("failed to parse plugin JSON: %w", err)
	}

	// Validate the plugin
	if err := pm.validatePlugin(&plugin); err != nil {
		return nil, fmt.Errorf("invalid plugin: %w", err)
	}

	// Set the plugin directory
	plugin.PluginDir = filepath.Dir(path)
	plugin.Loaded = true
	plugin.Enabled = true

	return &plugin, nil
}

// validatePlugin validates a plugin configuration
func (pm *PluginManager) validatePlugin(plugin *Plugin) error {
	if plugin.ID == "" {
		return fmt.Errorf("plugin ID is required")
	}
	
	if plugin.Name == "" {
		plugin.Name = plugin.ID
	}

	if plugin.Command == "" && plugin.Executable == "" {
		return fmt.Errorf("plugin must have either command or executable")
	}

	// Default values
	if plugin.Timeout == 0 {
		plugin.Timeout = 30 // 30 seconds default
	}

	if plugin.Category == "" {
		plugin.Category = "custom"
	}

	if len(plugin.Tags) == 0 {
		plugin.Tags = []string{"custom"}
	}

	return nil
}

// GetPlugin returns a plugin by ID
func (pm *PluginManager) GetPlugin(id string) (*Plugin, bool) {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	plugin, ok := pm.plugins[id]
	return plugin, ok
}

// GetAllPlugins returns all loaded plugins
func (pm *PluginManager) GetAllPlugins() []*Plugin {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	plugins := make([]*Plugin, 0, len(pm.plugins))
	for _, plugin := range pm.plugins {
		plugins = append(plugins, plugin)
	}
	return plugins
}

// GetPluginsByCategory returns plugins filtered by category
func (pm *PluginManager) GetPluginsByCategory(category string) []*Plugin {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	var plugins []*Plugin
	for _, plugin := range pm.plugins {
		if plugin.Category == category {
			plugins = append(plugins, plugin)
		}
	}
	return plugins
}

// GetPluginsByTag returns plugins filtered by tag
func (pm *PluginManager) GetPluginsByTag(tag string) []*Plugin {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	var plugins []*Plugin
	for _, plugin := range pm.plugins {
		for _, t := range plugin.Tags {
			if t == tag {
				plugins = append(plugins, plugin)
				break
			}
		}
	}
	return plugins
}

// GetSafePlugins returns only safe (non-destructive) plugins
func (pm *PluginManager) GetSafePlugins() []*Plugin {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	var plugins []*Plugin
	for _, plugin := range pm.plugins {
		if plugin.IsSafe {
			plugins = append(plugins, plugin)
		}
	}
	return plugins
}

// EnablePlugin enables a plugin
func (pm *PluginManager) EnablePlugin(id string) error {
	pm.pluginsMu.Lock()
	defer pm.pluginsMu.Unlock()
	
	plugin, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	plugin.Enabled = true
	pm.logger.WithField("id", id).Info("Plugin enabled")
	return nil
}

// DisablePlugin disables a plugin
func (pm *PluginManager) DisablePlugin(id string) error {
	pm.pluginsMu.Lock()
	defer pm.pluginsMu.Unlock()
	
	plugin, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	plugin.Enabled = false
	pm.logger.WithField("id", id).Info("Plugin disabled")
	return nil
}

// ReloadPlugins reloads all plugins
func (pm *PluginManager) ReloadPlugins() error {
	pm.pluginsMu.Lock()
	defer pm.pluginsMu.Unlock()
	
	// Clear existing plugins
	pm.plugins = make(map[string]*Plugin)

	// Reload from all directories
	for _, dir := range pm.pluginDirs {
		if err := pm.loadPluginsFromDir(dir); err != nil {
			pm.logger.WithError(err).WithField("dir", dir).Warn("Failed to reload plugins from directory")
			// Continue with other directories
		}
	}

	pm.logger.WithField("count", len(pm.plugins)).Info("Plugins reloaded")
	return nil
}

// GetStats returns plugin manager statistics
func (pm *PluginManager) GetStats() map[string]interface{} {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	categories := make(map[string]int)
	tags := make(map[string]int)
	enabledCount := 0
	disabledCount := 0
	
	for _, plugin := range pm.plugins {
		if plugin.Enabled {
			enabledCount++
		} else {
			disabledCount++
		}
		categories[plugin.Category]++
		for _, tag := range plugin.Tags {
			tags[tag]++
		}
	}

	return map[string]interface{}{
		"total_plugins":     len(pm.plugins),
		"enabled_plugins":   enabledCount,
		"disabled_plugins":  disabledCount,
		"plugin_dirs":        pm.pluginDirs,
		"categories":         categories,
		"all_tags":           tags,
	}
}

// GetPluginCategories returns all available categories
func (pm *PluginManager) GetPluginCategories() []string {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	categories := make(map[string]bool)
	for _, plugin := range pm.plugins {
		categories[plugin.Category] = true
	}
	
	var result []string
	for category := range categories {
		result = append(result, category)
	}
	return result
}

// GetAllTags returns all available tags
func (pm *PluginManager) GetAllTags() []string {
	pm.pluginsMu.RLock()
	defer pm.pluginsMu.RUnlock()
	
	tags := make(map[string]bool)
	for _, plugin := range pm.plugins {
		for _, tag := range plugin.Tags {
			tags[tag] = true
		}
	}
	
	var result []string
	for tag := range tags {
		result = append(result, tag)
	}
	return result
}

// PluginCategories defines standard plugin categories
var PluginCategories = []string{
	"reconnaissance",
	"scanning",
	"vulnerability",
	"exploitation",
	"post_exploitation",
	"privilege_escalation",
	"persistence",
	"defense_evasion",
	"credential_access",
	"discovery",
	"lateral_movement",
	"collection",
	"exfiltration",
	"impact",
	"custom",
}
