// Package plugin provides plugin execution functionality
package plugin

import (
	"context"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// ToolExecutorAdapter adapts PluginExecutor to the core.ToolExecutor interface
type ToolExecutorAdapter struct {
	pluginExecutor *PluginExecutor
	pluginManager  *PluginManager
}

// NewToolExecutorAdapter creates a new tool executor adapter
func NewToolExecutorAdapter(pluginExecutor *PluginExecutor, pluginManager *PluginManager) *ToolExecutorAdapter {
	return &ToolExecutorAdapter{
		pluginExecutor: pluginExecutor,
		pluginManager:  pluginManager,
	}
}

// Execute executes a tool by name with arguments
func (a *ToolExecutorAdapter) Execute(
	ctx context.Context,
	toolName string,
	args []string,
	env map[string]string,
) (*core.ToolResult, error) {
	// Convert env to ExecuteOptions
	options := ExecuteOptions{
		Env:     env,
		Timeout: 30, // default timeout
	}

	// Execute the plugin
	result, err := a.pluginExecutor.Execute(toolName, args, options)
	if err != nil {
		return nil, err
	}

	// Convert ExecutionResult to ToolResult
	return &core.ToolResult{
		ToolName:  toolName,
		Command:   result.Command,
		ExitCode:  result.ExitCode,
		Stdout:    result.Stdout,
		Stderr:    result.Stderr,
		Duration:  result.Duration,
		StartedAt: result.StartTime,
		CompletedAt: result.EndTime,
		Error:     result.Error,
	}, nil
}

// ExecuteWithTimeout executes a tool with a specific timeout
func (a *ToolExecutorAdapter) ExecuteWithTimeout(
	ctx context.Context,
	toolName string,
	args []string,
	timeout int,
) (*core.ToolResult, error) {
	options := ExecuteOptions{
		Timeout: timeout,
	}

	result, err := a.pluginExecutor.Execute(toolName, args, options)
	if err != nil {
		return nil, err
	}

	return &core.ToolResult{
		ToolName:  toolName,
		Command:   result.Command,
		ExitCode:  result.ExitCode,
		Stdout:    result.Stdout,
		Stderr:    result.Stderr,
		Duration:  result.Duration,
		StartedAt: result.StartTime,
		CompletedAt: result.EndTime,
		Error:     result.Error,
	}, nil
}

// ListAvailableTools returns a list of available tool names
func (a *ToolExecutorAdapter) ListAvailableTools() []string {
	// Get all plugins
	plugins := a.pluginManager.GetAllPlugins()
	toolNames := make([]string, len(plugins))
	for i, plugin := range plugins {
		toolNames[i] = plugin.ID
	}
	return toolNames
}

// GetToolConfig returns the configuration for a specific tool
func (a *ToolExecutorAdapter) GetToolConfig(toolName string) map[string]interface{} {
	plugin, ok := a.pluginManager.GetPlugin(toolName)
	if !ok {
		return nil
	}
	// Return plugin fields as config
	return map[string]interface{}{
		"timeout":     plugin.Timeout,
		"working_dir": plugin.WorkingDir,
		"is_safe":     plugin.IsSafe,
		"requires_root": plugin.RequiresRoot,
		"category":    plugin.Category,
	}
}
