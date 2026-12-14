package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"

	"github.com/morrisraybrooks/cozen/internal/agent/chat"
	"github.com/morrisraybrooks/cozen/internal/agent/core"
	"github.com/morrisraybrooks/cozen/internal/agent/goals"
	"github.com/morrisraybrooks/cozen/internal/agent/planner"
	"github.com/morrisraybrooks/cozen/internal/agent/reporter"
	"github.com/morrisraybrooks/cozen/internal/agent/retester"
	"github.com/morrisraybrooks/cozen/internal/agent/worker"
	"github.com/morrisraybrooks/cozen/internal/api"
	"github.com/morrisraybrooks/cozen/internal/db"
	"github.com/morrisraybrooks/cozen/internal/llm"
	"github.com/morrisraybrooks/cozen/internal/plugin"
	"github.com/morrisraybrooks/cozen/internal/proxy"
)

var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	// Parse command line flags
	configPath := flag.String("config", "config.yaml", "Path to configuration file")
	migrateOnly := flag.Bool("migrate", false, "Run database migrations only")
	flag.Parse()

	// Initialize logger
	logrus.SetFormatter(&logrus.TextFormatter{
		FullTimestamp:   true,
		DisableColors:   false,
		ForceColors:     true,
	})
	logrus.SetLevel(logrus.InfoLevel)

	logrus.WithFields(logrus.Fields{
		"version": version,
		"commit":  commit,
		"date":    date,
	}).Info("Starting Cozen Harness")

	// Load configuration
	config, err := loadConfig(*configPath)
	if err != nil {
		logrus.Fatalf("Failed to load config: %v", err)
	}

	// Override config with environment variables
	overrideConfigFromEnv(config)

	// Initialize database
	logrus.Info("Initializing database connection...")
	dbConn, err := db.NewPostgresConnection(db.DatabaseConfig{
		Host:     config.Database.Host,
		Port:     config.Database.Port,
		Database: config.Database.Database,
		User:     config.Database.User,
		Password: config.Database.Password,
		SSLMode:  config.Database.SSLMode,
	})
	if err != nil {
		logrus.Fatalf("Failed to connect to database: %v", err)
	}
	defer dbConn.Close(context.Background())

	// Run migrations if requested
	if *migrateOnly {
		logrus.Info("Running database migrations...")
		if err := db.RunMigrations(dbConn, db.DatabaseConfig{
			Host:     config.Database.Host,
			Port:     config.Database.Port,
			Database: config.Database.Database,
			User:     config.Database.User,
			Password: config.Database.Password,
			SSLMode:  config.Database.SSLMode,
		}); err != nil {
			logrus.Fatalf("Migration failed: %v", err)
		}
		logrus.Info("Migrations completed successfully")
		return
	}

	// Initialize components
	logrus.Info("Initializing components...")

	// Initialize proxy server
	logrus.Info("Initializing MITM proxy server...")
	proxyServer, err := proxy.NewServer(proxy.Config{
		Host:          config.Proxy.Host,
		Port:          config.Proxy.Port,
		EnableHTTPS:   config.Proxy.EnableHTTPS,
		CertPath:      config.Proxy.CertPath,
		KeyPath:       config.Proxy.KeyPath,
		GenerateCerts: true,
		StoragePath:   "data/captures",
		MaxCaptureSize: 10 * 1024 * 1024, // 10 MB
		MaxCaptures:   10000,
		Verbose:       true,
	})
	if err != nil {
		logrus.Fatalf("Failed to initialize proxy server: %v", err)
	}

	// Initialize agent orchestrator with real dependencies
	logrus.Info("Initializing agent orchestrator...")
	
	// Create graph repository and adapter
	graphRepo := db.NewGraphRepository(dbConn)
	graphClient := db.NewGraphClientAdapter(graphRepo)
	
	// Create LLM client
	llmClient := llm.NewClient(config.Agents.LLMEndpoints, config.Agents.LLMAPIKeys)
	
	// Create tool executor
	pluginManager := plugin.NewPluginManager()
	pluginExec := plugin.NewPluginExecutor(pluginManager)
	toolExecutor := plugin.NewToolExecutorAdapter(pluginExec, pluginManager)
	
	// Convert agents config to map
	agentsConfig := map[string]interface{}{
		"worker_count":     config.Agents.WorkerCount,
		"max_intents":      config.Agents.MaxIntents,
		"cycle_interval":   config.Agents.CycleInterval,
		"tool_timeouts":    config.Agents.ToolTimeouts,
		"llm_endpoints":   config.Agents.LLMEndpoints,
		"llm_api_keys":     config.Agents.LLMAPIKeys,
	}
	
	// Create orchestrator
	orchestrator := core.NewAgentOrchestrator(graphClient, llmClient, toolExecutor, agentsConfig)
	
	// Register all agents
	logrus.Info("Registering agents...")
	
	// Check what the agent constructors expect
	// goals.NewAgent expects: graphClient core.GraphClient, llmClient core.LLMClient, config *goals.Config
	// planner.NewAgent expects: graphClient core.GraphClient, llmClient core.LLMClient, config *planner.Config
	// worker.NewAgent expects: graphClient core.GraphClient, llmClient core.LLMClient, config *worker.Config
	// etc.
	
	// Create agent configs from main config
	plannerConfig := &planner.Config{
		MaxIntentsPerCycle: config.Agents.MaxIntents,
		MaxActiveIntents:    20,
		CycleInterval:      config.Agents.CycleInterval,
		MaxRetries:          3,
	}

	// Use the first worker count from config, default to 3
	workerCount := config.Agents.WorkerCount
	if workerCount <= 0 {
		workerCount = 3
	}

	// Create multiple workers
	for i := 0; i < workerCount; i++ {
		workerConfig := &worker.Config{
			WorkerID:     i,
			ToolTimeouts: config.Agents.ToolTimeouts,
			WorkDir:      "/tmp/cozen-worker",
			Shell:        "/bin/bash",
		}
		orchestrator.Register(worker.NewAgent(graphClient, llmClient, workerConfig))
	}

	reporterConfig := &reporter.Config{
		OutputDir:   "/tmp/cozen-reports",
		Formats:     []string{"json", "html"},
		TemplateDir: "templates",
	}

	chatConfig := &chat.Config{
		ConversationTimeout: 1 * time.Hour,
		MaxConversations:    10,
	}

	orchestrator.Register(goals.NewAgent(graphClient, llmClient, &goals.Config{
		MaxDescriptionLength: 5000,
		DefaultScope:         config.Agents.ScopeBoundaries,
		DefaultRules:          config.Agents.Rules,
		LLMConfig: goals.LLMConfig{
			Enabled:        true,
			Model:          config.Agents.LLMEndpoints["openai"],
			Provider:       "openai",
			MaxTokens:      2000,
			Temperature:    0.7,
			PromptTemplate: "",
		},
	}))
	orchestrator.Register(planner.NewAgent(graphClient, llmClient, plannerConfig))
	orchestrator.Register(chat.NewAgent(graphClient, llmClient, chatConfig))
	orchestrator.Register(reporter.NewAgent(graphClient, llmClient, reporterConfig))
	orchestrator.Register(retester.NewAgent(graphClient, llmClient, &retester.Config{}))
	
	// Start all agents
	logrus.Info("Starting agents...")
	ctx := context.Background()
	if err := orchestrator.Start(ctx); err != nil {
		logrus.Fatalf("Failed to start agents: %v", err)
	}
	
	// Initialize API router with orchestrator
	router := mux.NewRouter()
	apiHandler, err := api.NewHandlerWithOrchestrator(proxyServer, orchestrator)
	if err != nil {
		logrus.Fatalf("Failed to initialize API handler: %v", err)
	}
	// Sanitized configuration for the console's Settings page.
	// Deliberately omits Database.Password and every LLM API key.
	apiHandler.SetSystemInfo(map[string]interface{}{
		"server": map[string]interface{}{
			"host": config.Server.Host,
			"port": config.Server.Port,
		},
		"database": map[string]interface{}{
			"host":     config.Database.Host,
			"port":     config.Database.Port,
			"database": config.Database.Database,
			"sslmode":  config.Database.SSLMode,
		},
		"agents": map[string]interface{}{
			"worker_count": config.Agents.WorkerCount,
			"max_intents":  config.Agents.MaxIntents,
		},
	})

	api.RegisterRoutes(router, apiHandler)

	// Serve static files from web console
	logrus.Info("Initializing web console...")
	consoleDir := "web/console"
	if _, err := os.Stat(consoleDir); err == nil {
		// Serve static files
		router.PathPrefix("/console/").Handler(noCache(http.StripPrefix("/console/", http.FileServer(http.Dir(consoleDir)))))

		// Browsers ask for /favicon.ico on their own, outside /console/.
		// Serve the console's SVG icon there so it is not a 404 in the log.
		router.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			http.ServeFile(w, r, consoleDir+"/favicon.svg")
		}).Methods("GET")

		logrus.Info("Web console enabled at /console/")
	} else {
		logrus.Warn("Web console directory not found, disabling web interface")
	}

	// Start HTTP server
	server := &http.Server{
		Addr:           fmt.Sprintf("%s:%d", config.Server.Host, config.Server.Port),
		Handler:        router,
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   30 * time.Second,
		IdleTimeout:    120 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	logrus.WithFields(logrus.Fields{
		"host": server.Addr,
	}).Info("Starting HTTP server")

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logrus.Fatalf("HTTP server error: %v", err)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logrus.Info("Shutting down...")

	// Create shutdown context
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Stop agents first
	if err := orchestrator.Stop(shutdownCtx); err != nil {
		logrus.Errorf("Error stopping agents: %v", err)
	}

	// Then stop server
	if err := server.Shutdown(shutdownCtx); err != nil {
		logrus.Errorf("Server shutdown error: %v", err)
	}

	logrus.Info("Cozen Harness stopped")
}

// Config represents the application configuration
type Config struct {
	Server   ServerConfig
	Database DatabaseConfig
	Proxy    ProxyConfig
	Agents   AgentConfig
}

// ServerConfig contains HTTP server settings
type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

// DatabaseConfig contains PostgreSQL connection settings
type DatabaseConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Database string `yaml:"database"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	SSLMode  string `yaml:"sslmode"`
}

// ProxyConfig contains MITM proxy settings
type ProxyConfig struct {
	Host        string `yaml:"host"`
	Port        int    `yaml:"port"`
	CertPath    string `yaml:"cert_path"`
	KeyPath     string `yaml:"key_path"`
	EnableHTTPS bool   `yaml:"enable_https"`
}

// AgentConfig contains agent orchestration settings
type AgentConfig struct {
	WorkerCount    int           `yaml:"worker_count"`
	MaxIntents     int           `yaml:"max_intents_per_cycle"`
	CycleInterval  time.Duration `yaml:"cycle_interval"`
	ToolTimeouts   map[string]time.Duration `yaml:"tool_timeouts"`
	LLMEndpoints   map[string]string `yaml:"llm_endpoints"`
	LLMAPIKeys     map[string]string `yaml:"llm_api_keys"`
	// Additional fields for backward compatibility
	CycleIntervalSeconds int `yaml:"cycle_interval_seconds"`
	// Scope boundaries and rules from config
	ScopeBoundaries map[string]interface{} `yaml:"scope_boundaries"`
	Rules          map[string]interface{} `yaml:"rules"`
}

// UnmarshalYAML implements custom YAML unmarshaling for AgentConfig
func (a *AgentConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	type rawAgentConfig struct {
		WorkerCount        int    `yaml:"worker_count"`
		MaxIntents         int    `yaml:"max_intents_per_cycle"`
		CycleInterval      string `yaml:"cycle_interval"`
		CycleIntervalSeconds int   `yaml:"cycle_interval_seconds"`
		ToolTimeouts       map[string]string `yaml:"tool_timeouts"`
		LLMEndpoints       map[string]string `yaml:"llm_endpoints"`
		LLMAPIKeys         map[string]string `yaml:"llm_api_keys"`
		ScopeBoundaries    map[string]interface{} `yaml:"scope_boundaries"`
		Rules              map[string]interface{} `yaml:"rules"`
	}

	raw := rawAgentConfig{}
	if err := unmarshal(&raw); err != nil {
		return err
	}

	a.WorkerCount = raw.WorkerCount
	a.MaxIntents = raw.MaxIntents
	a.ScopeBoundaries = raw.ScopeBoundaries
	a.Rules = raw.Rules
	a.LLMEndpoints = raw.LLMEndpoints
	a.LLMAPIKeys = raw.LLMAPIKeys

	// Handle cycle interval
	if raw.CycleIntervalSeconds > 0 {
		a.CycleInterval = time.Duration(raw.CycleIntervalSeconds) * time.Second
	} else if raw.CycleInterval != "" {
		if duration, err := time.ParseDuration(raw.CycleInterval); err == nil {
			a.CycleInterval = duration
		} else {
			a.CycleInterval = 10 * time.Second // default
		}
	} else {
		a.CycleInterval = 10 * time.Second // default
	}

	// Handle tool timeouts
	a.ToolTimeouts = make(map[string]time.Duration)
	for tool, timeoutStr := range raw.ToolTimeouts {
		if timeout, err := time.ParseDuration(timeoutStr); err == nil {
			a.ToolTimeouts[tool] = timeout
		} else if seconds, err := strconv.Atoi(timeoutStr); err == nil {
			a.ToolTimeouts[tool] = time.Duration(seconds) * time.Second
		}
	}

	return nil
}

// loadConfig loads configuration from YAML file
func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		// If config file doesn't exist, return defaults
		logrus.Warnf("Config file %s not found, using defaults", path)
		return defaultConfig(), nil
	}

	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return &config, nil
}

// defaultConfig returns default configuration
func defaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Host: "localhost",
			Port: 8080,
		},
		Database: DatabaseConfig{
			Host:     "localhost",
			Port:     5432,
			Database: "cozen",
			User:     "cozen",
			Password: "cozen",
			SSLMode:  "disable",
		},
		Proxy: ProxyConfig{
			Host:        "localhost",
			Port:        8081,
			CertPath:    "certs/proxy.crt",
			KeyPath:     "certs/proxy.key",
			EnableHTTPS: true,
		},
		Agents: AgentConfig{
			WorkerCount:    3,
			MaxIntents:     4,
			CycleInterval:  10 * time.Second,
			ToolTimeouts:   map[string]time.Duration{"default": 30 * time.Second},
			LLMEndpoints:   map[string]string{"openai": "https://api.openai.com/v1"},
			LLMAPIKeys:     map[string]string{},
		},
	}
}

// overrideConfigFromEnv overrides configuration values from environment variables
func overrideConfigFromEnv(config *Config) {
	// Server overrides
	if v := os.Getenv("SERVER_HOST"); v != "" {
		config.Server.Host = v
	}
	if v := os.Getenv("SERVER_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			config.Server.Port = p
		}
	}

	// Database overrides
	if v := os.Getenv("DATABASE_HOST"); v != "" {
		config.Database.Host = v
	}
	if v := os.Getenv("DATABASE_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			config.Database.Port = p
		}
	}
	if v := os.Getenv("DATABASE_NAME"); v != "" {
		config.Database.Database = v
	}
	if v := os.Getenv("DATABASE_USER"); v != "" {
		config.Database.User = v
	}
	if v := os.Getenv("DATABASE_PASSWORD"); v != "" {
		config.Database.Password = v
	}
	if v := os.Getenv("DATABASE_SSLMODE"); v != "" {
		config.Database.SSLMode = v
	}

	// Proxy overrides
	if v := os.Getenv("PROXY_HOST"); v != "" {
		config.Proxy.Host = v
	}
	if v := os.Getenv("PROXY_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			config.Proxy.Port = p
		}
	}
	if v := os.Getenv("PROXY_ENABLE_HTTPS"); v != "" {
		config.Proxy.EnableHTTPS = v == "true"
	}
	if v := os.Getenv("PROXY_CERT_PATH"); v != "" {
		config.Proxy.CertPath = v
	}
	if v := os.Getenv("PROXY_KEY_PATH"); v != "" {
		config.Proxy.KeyPath = v
	}

	// Agent overrides
	if v := os.Getenv("AGENT_WORKER_COUNT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			config.Agents.WorkerCount = p
		}
	}
	if v := os.Getenv("AGENT_MAX_INTENTS"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			config.Agents.MaxIntents = p
		}
	}
}

// noCache stops the browser caching the console's HTML, CSS and JavaScript.
// These files are edited in place, and the file server sends only
// Last-Modified, with no Cache-Control or ETag. Given just that, Chrome
// applies a heuristic freshness lifetime and will keep running a stale script
// long after the file on disk has changed, which looks exactly like a fix that
// did not work.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Drop conditional headers, so the file server cannot answer 304 from
		// a validator the client is still holding for the old file.
		r.Header.Del("If-Modified-Since")
		r.Header.Del("If-None-Match")

		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")

		next.ServeHTTP(w, r)
	})
}
