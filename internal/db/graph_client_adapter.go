// Package db provides database access for the Cozen knowledge graph
package db

import (
	"context"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// GraphClientAdapter adapts GraphRepository to the core.GraphClient interface
type GraphClientAdapter struct {
	repo *GraphRepository
}

// NewGraphClientAdapter creates a new graph client adapter
func NewGraphClientAdapter(repo *GraphRepository) *GraphClientAdapter {
	return &GraphClientAdapter{repo: repo}
}

// CreateNode creates a new node in the knowledge graph
func (a *GraphClientAdapter) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	return a.repo.CreateNode(ctx, nodeType, data)
}

// GetNode retrieves a node by its ID
func (a *GraphClientAdapter) GetNode(ctx context.Context, id string) (*core.Node, error) {
	return a.repo.GetNode(ctx, id)
}

// UpdateNode updates an existing node's data
func (a *GraphClientAdapter) UpdateNode(ctx context.Context, id string, data map[string]interface{}) (*core.Node, error) {
	return a.repo.UpdateNode(ctx, id, data)
}

// QueryNodes queries nodes with filters
func (a *GraphClientAdapter) QueryNodes(ctx context.Context, filters map[string]interface{}, limit, offset int) ([]*core.Node, error) {
	return a.repo.QueryNodes(ctx, filters, limit, offset)
}

// CreateEdge creates a relationship between two nodes
func (a *GraphClientAdapter) CreateEdge(ctx context.Context, sourceID, targetID, edgeType string, properties map[string]interface{}) (*core.Edge, error) {
	return a.repo.CreateEdge(ctx, sourceID, targetID, edgeType, properties)
}

// QueryEdges queries edges based on source, target, and type
func (a *GraphClientAdapter) QueryEdges(ctx context.Context, sourceID string, targetID string, edgeType *string) ([]*core.Edge, error) {
	return a.repo.QueryEdges(ctx, sourceID, targetID, edgeType)
}

// ClaimIntentNode atomically assigns a pending intent to one worker.
// The worker agent type-asserts for this method; the real Postgres-backed
// client provides it, so claims never collide in production.
func (a *GraphClientAdapter) ClaimIntentNode(ctx context.Context, intentID, worker string) (bool, error) {
	return a.repo.ClaimIntentNode(ctx, intentID, worker)
}

// DeleteNode removes a node from the graph
func (a *GraphClientAdapter) DeleteNode(ctx context.Context, id string) error {
	return a.repo.DeleteNode(ctx, id)
}

// DeleteEdge removes an edge from the graph
func (a *GraphClientAdapter) DeleteEdge(ctx context.Context, id string) error {
	return a.repo.DeleteEdge(ctx, id)
}

// Compile-time check that GraphClientAdapter implements core.GraphClient
var _ core.GraphClient = (*GraphClientAdapter)(nil)
