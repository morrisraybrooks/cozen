// Package db provides database access for Cozen
package db

import (
	"context"
	"fmt"
)

// InitSchema initializes the database schema
func InitSchema(ctx context.Context, conn *Connection) error {
	// Check if nodes table exists
	var exists bool
	err := conn.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'nodes')`,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("failed to check nodes table: %w", err)
	}

	if !exists {
		return fmt.Errorf("database schema not initialized - run migrations first")
	}

	return nil
}
