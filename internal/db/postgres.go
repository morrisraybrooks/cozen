package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Connection represents a PostgreSQL connection pool
type Connection struct {
	Pool *pgxpool.Pool
}

// DatabaseConfig holds PostgreSQL connection parameters
type DatabaseConfig struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	SSLMode  string
}

// NewPostgresConnection creates a new PostgreSQL connection pool
func NewPostgresConnection(cfg DatabaseConfig) (*Connection, error) {
	connString := fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s pool_max_conns=20",
		cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, cfg.SSLMode,
	)

	config, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	// Test connection
	if err := pool.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return &Connection{Pool: pool}, nil
}

// Close closes the connection pool
func (c *Connection) Close(ctx context.Context) {
	c.Pool.Close()
}

// RunMigrations applies all database migrations
func RunMigrations(conn *Connection, cfg DatabaseConfig) error {
	// Check if migrations table exists
	var exists bool
	err := conn.Pool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'schema_migrations')`,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("failed to check migrations table: %w", err)
	}

	if !exists {
		// Create migrations table
		_, err := conn.Pool.Exec(context.Background(), `
			CREATE TABLE schema_migrations (
				version VARCHAR(255) PRIMARY KEY,
				applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)
		`)
		if err != nil {
			return fmt.Errorf("failed to create migrations table: %w", err)
		}
	}

	// Apply all migration files in order
	migrations := []struct {
		version string
		up      string
		down    string
	}{
		{
			version: "001_create_nodes_table",
			up: `
				CREATE TYPE node_type AS ENUM (
					'asset',
					'credential',
					'vulnerability',
					'task',
					'finding',
					'intent',
					'goal',
					'network',
					'host',
					'service',
					'user',
					'group'
				);
				
				CREATE TABLE IF NOT EXISTS nodes (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					type node_type NOT NULL,
					data JSONB NOT NULL,
					metadata JSONB DEFAULT '{}',
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_nodes_type ON nodes(type);
				CREATE INDEX idx_nodes_created_at ON nodes(created_at);
				CREATE INDEX idx_nodes_data ON nodes USING GIN (data jsonb_path_ops);
			`,
			down: `DROP TABLE IF EXISTS nodes; DROP TYPE IF EXISTS node_type;`,
		},
		{
			version: "002_create_edges_table",
			up: `
				CREATE TYPE edge_type AS ENUM (
					'discovered',
					'owns',
					'exploits',
					'connected_to',
					'runs_on',
					'belongs_to',
					'uses',
					'vulnerable_to',
					'mitigates',
					'contains',
					'accesses'
				);
				
				CREATE TABLE IF NOT EXISTS edges (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					source_uuid UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
					target_uuid UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
					type edge_type NOT NULL,
					properties JSONB DEFAULT '{}',
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_edges_source ON edges(source_uuid);
				CREATE INDEX idx_edges_target ON edges(target_uuid);
				CREATE INDEX idx_edges_type ON edges(type);
				CREATE UNIQUE INDEX idx_edges_unique ON edges(source_uuid, target_uuid, type);
			`,
			down: `DROP TABLE IF EXISTS edges; DROP TYPE IF EXISTS edge_type;`,
		},
		{
			version: "003_create_agent_states_table",
			up: `
				CREATE TYPE agent_type AS ENUM (
					'goals',
					'planner',
					'worker',
					'chat',
					'reporter',
					'retester'
				);
				
				CREATE TYPE agent_status AS ENUM (
					'pending',
					'running',
					'completed',
					'failed',
					'idle'
				);
				
				CREATE TABLE IF NOT EXISTS agent_states (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					agent_id UUID NOT NULL,
					agent_type agent_type NOT NULL,
					status agent_status NOT NULL,
					state JSONB NOT NULL DEFAULT '{}',
					current_task UUID,
					started_at TIMESTAMPTZ,
					completed_at TIMESTAMPTZ,
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_agent_states_type ON agent_states(agent_type);
				CREATE INDEX idx_agent_states_status ON agent_states(status);
				CREATE INDEX idx_agent_states_agent_id ON agent_states(agent_id);
			`,
			down: `DROP TABLE IF EXISTS agent_states; DROP TYPE IF EXISTS agent_status; DROP TYPE IF EXISTS agent_type;`,
		},
		// NOTE: Migrations 004-006 create dedicated tables for tasks, intents, and goals.
		// However, the current code uses the generic 'nodes' table with type discriminators
		// (type='intent', type='task', type='goal'). These tables are kept for potential
		// future use or as an alternative schema design. The two approaches should not be
		// mixed in the same deployment.
		{
			version: "004_create_tasks_table",
			up: `
				CREATE TYPE task_status AS ENUM (
					'pending',
					'assigned',
					'in_progress',
					'completed',
					'failed',
					'cancelled'
				);
				
				CREATE TABLE IF NOT EXISTS tasks (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					intent_id UUID NOT NULL,
					agent_id UUID,
					type VARCHAR(100) NOT NULL,
					priority INT NOT NULL DEFAULT 0,
					status task_status NOT NULL DEFAULT 'pending',
					payload JSONB NOT NULL,
					result JSONB,
					errors TEXT[],
					started_at TIMESTAMPTZ,
					completed_at TIMESTAMPTZ,
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_tasks_status ON tasks(status);
				CREATE INDEX idx_tasks_agent_id ON tasks(agent_id);
				CREATE INDEX idx_tasks_intent_id ON tasks(intent_id);
				CREATE INDEX idx_tasks_priority ON tasks(priority);
				CREATE INDEX idx_tasks_created_at ON tasks(created_at);
			`,
			down: `DROP TABLE IF EXISTS tasks; DROP TYPE IF EXISTS task_status;`,
		},
		// Intent table - see note at migration 004
		{
			version: "005_create_intents_table",
			up: `
				CREATE TABLE IF NOT EXISTS intents (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					goal_id UUID NOT NULL,
					title VARCHAR(500) NOT NULL,
					description TEXT,
					priority INT NOT NULL DEFAULT 0,
					status VARCHAR(50) NOT NULL DEFAULT 'pending',
					assigned_worker UUID,
					parameters JSONB DEFAULT '{}',
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_intents_goal_id ON intents(goal_id);
				CREATE INDEX idx_intents_status ON intents(status);
				CREATE INDEX idx_intents_priority ON intents(priority);
				CREATE INDEX idx_intents_assigned_worker ON intents(assigned_worker);
			`,
			down: `DROP TABLE IF EXISTS intents;`,
		},
		// Goal table - see note at migration 004
		{
			version: "006_create_goals_table",
			up: `
				CREATE TYPE goal_status AS ENUM (
					'pending',
					'in_progress',
					'completed',
					'failed',
					'cancelled'
				);
				
				CREATE TABLE IF NOT EXISTS goals (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					operator_id VARCHAR(100),
					title VARCHAR(500) NOT NULL,
					description TEXT,
					scope_boundaries JSONB DEFAULT '{}',
					rules JSONB DEFAULT '{}',
					status goal_status NOT NULL DEFAULT 'pending',
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					completed_at TIMESTAMPTZ
				);
				
				CREATE INDEX idx_goals_status ON goals(status);
				CREATE INDEX idx_goals_operator ON goals(operator_id);
				CREATE INDEX idx_goals_created_at ON goals(created_at);
			`,
			down: `DROP TABLE IF EXISTS goals; DROP TYPE IF EXISTS goal_status;`,
		},
		{
			version: "007_create_proxy_capture_table",
			up: `
				CREATE TABLE IF NOT EXISTS proxy_captures (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					session_id VARCHAR(100) NOT NULL,
					request_method VARCHAR(10),
					request_url TEXT NOT NULL,
					request_headers JSONB DEFAULT '{}',
					request_body BYTEA,
					response_status INT,
					response_headers JSONB DEFAULT '{}',
					response_body BYTEA,
					captured_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					is_https BOOLEAN DEFAULT false,
					source_ip VARCHAR(50),
					destination_ip VARCHAR(50)
				);
				
				CREATE INDEX idx_proxy_captures_session ON proxy_captures(session_id);
				CREATE INDEX idx_proxy_captures_url ON proxy_captures(request_url);
				CREATE INDEX idx_proxy_captures_time ON proxy_captures(captured_at);
				CREATE INDEX idx_proxy_captures_status ON proxy_captures(response_status);
			`,
			down: `DROP TABLE IF EXISTS proxy_captures;`,
		},
		{
			version: "008_create_findings_table",
			up: `
				CREATE TYPE severity AS ENUM (
					'info',
					'low',
					'medium',
					'high',
					'critical'
				);
				
				CREATE TYPE finding_status AS ENUM (
					'unconfirmed',
					'confirmed',
					'false_positive',
					'fixed',
					'acknowledged'
				);
				
				CREATE TABLE IF NOT EXISTS findings (
					id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
					title VARCHAR(500) NOT NULL,
					severity severity NOT NULL DEFAULT 'info',
					status finding_status NOT NULL DEFAULT 'unconfirmed',
					category VARCHAR(100),
					description TEXT,
					recommendation TEXT,
					proof_of_concept TEXT,
					affected_assets UUID[],
					cve_ids TEXT[],
					discovered_by UUID REFERENCES nodes(id),
					discovered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					verified_at TIMESTAMPTZ,
					metadata JSONB DEFAULT '{}',
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
				);
				
				CREATE INDEX idx_findings_severity ON findings(severity);
				CREATE INDEX idx_findings_status ON findings(status);
				CREATE INDEX idx_findings_category ON findings(category);
				CREATE INDEX idx_findings_created_at ON findings(created_at);
			`,
			down: `DROP TABLE IF EXISTS findings; DROP TYPE IF EXISTS finding_status; DROP TYPE IF EXISTS severity;`,
		},
		{
			// The Reporter stores compiled reports as nodes of type
			// 'report', but that value was missing from the node_type enum,
			// so every CreateNode for a report failed and the dedup check
			// (which queries type='report') errored out, producing a new
			// duplicate report every cycle. Add the value. Safe in a
			// transaction on PG12+ because the enum predates this tx and the
			// value is not used within it.
			version: "009_add_report_node_type",
			up:      `ALTER TYPE node_type ADD VALUE IF NOT EXISTS 'report';`,
			down:    ``, // Postgres cannot drop a single enum value cleanly.
		},
	}

	for _, m := range migrations {
		// Check if migration already applied
		var exists bool
		err := conn.Pool.QueryRow(context.Background(),
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`,
			m.version,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("failed to check migration %s: %w", m.version, err)
		}

		if !exists {
			// Apply up migration
			tx, err := conn.Pool.Begin(context.Background())
			if err != nil {
				return fmt.Errorf("failed to begin transaction: %w", err)
			}

			_, err = tx.Exec(context.Background(), m.up)
			if err != nil {
				tx.Rollback(context.Background())
				return fmt.Errorf("failed to apply migration %s: %w", m.version, err)
			}

			_, err = tx.Exec(context.Background(),
				`INSERT INTO schema_migrations (version) VALUES ($1)`,
				m.version,
			)
			if err != nil {
				tx.Rollback(context.Background())
				return fmt.Errorf("failed to record migration %s: %w", m.version, err)
			}

			if err := tx.Commit(context.Background()); err != nil {
				return fmt.Errorf("failed to commit migration %s: %w", m.version, err)
			}

			fmt.Printf("Applied migration: %s\n", m.version)
		}
	}

	return nil
}
