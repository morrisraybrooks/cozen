package db

import (
	"context"
	"os"
	"strconv"
	"testing"
)

// testRepo connects to a live Postgres, or skips.
// Set COZEN_TEST_DB_* to point it somewhere else.
func testRepo(t *testing.T) *GraphRepository {
	t.Helper()

	env := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}

	port, _ := strconv.Atoi(env("COZEN_TEST_DB_PORT", "5432"))
	conn, err := NewPostgresConnection(DatabaseConfig{
		Host:     env("COZEN_TEST_DB_HOST", "localhost"),
		Port:     port,
		Database: env("COZEN_TEST_DB_NAME", "cozen"),
		User:     env("COZEN_TEST_DB_USER", "cozen"),
		Password: env("COZEN_TEST_DB_PASSWORD", "cozen"),
		SSLMode:  env("COZEN_TEST_DB_SSLMODE", "disable"),
	})
	if err != nil {
		t.Skipf("no database available: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })

	return NewGraphRepository(conn)
}

// QueryNodes used to paste the filter key straight into the SQL with %s.
// A key carrying a quote rewrote the WHERE clause; now it is a bind
// parameter and simply matches no JSON field.
func TestQueryNodesFilterKeyIsNotInjectable(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()

	marker := "injection-probe-" + strconv.FormatInt(int64(os.Getpid()), 10)
	node, err := repo.CreateNode(ctx, "asset", map[string]interface{}{
		"hostname": marker,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	t.Cleanup(func() { repo.DeleteNode(ctx, node.ID) })

	// An ordinary filter still works.
	found, err := repo.QueryNodes(ctx, map[string]interface{}{"hostname": marker}, 10, 0)
	if err != nil {
		t.Fatalf("query by hostname: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("ordinary filter returned %d nodes, want 1", len(found))
	}

	// Each of these keys used to break out of the quoted identifier.
	injections := []string{
		`hostname' = '` + marker + `' OR '1' = '1`,
		`x' OR 1=1 --`,
		`x'); DROP TABLE nodes; --`,
	}

	for _, key := range injections {
		rows, err := repo.QueryNodes(ctx, map[string]interface{}{key: marker}, 100, 0)
		if err != nil {
			t.Fatalf("injection key %q returned an error: %v", key, err)
		}
		if len(rows) != 0 {
			t.Errorf("injection key %q matched %d nodes, want 0", key, len(rows))
		}
	}

	// The table must still be there.
	if _, err := repo.QueryNodes(ctx, map[string]interface{}{"hostname": marker}, 10, 0); err != nil {
		t.Fatalf("table unusable after injection attempts: %v", err)
	}
}
