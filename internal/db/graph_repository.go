// Package db provides database access for the Cozen knowledge graph
package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// GraphRepository provides database operations for the knowledge graph
// This is the primary interface for all graph-related database operations
type GraphRepository struct {
	conn *Connection
}

// NewGraphRepository creates a new graph repository instance
func NewGraphRepository(conn *Connection) *GraphRepository {
	return &GraphRepository{conn: conn}
}

// =============================================================================
// Node Operations
// =============================================================================

// CreateNode creates a new node in the knowledge graph
// Parameters:
//   - ctx: context for cancellation and timeouts
//   - nodeType: type of node (asset, credential, vulnerability, etc.)
//   - data: JSON data to store with the node
// Returns: pointer to the created node or error
func (r *GraphRepository) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	if nodeType == "" {
		return nil, fmt.Errorf("node type cannot be empty")
	}

	query := `
		INSERT INTO nodes (type, data)
		VALUES ($1, $2)
		RETURNING id, type, data, metadata, created_at, updated_at
	`

	var node core.Node
	var metadata map[string]interface{}

	err := r.conn.Pool.QueryRow(ctx, query, nodeType, data).Scan(
		&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create node: %w", err)
	}

	node.Metadata = metadata
	return &node, nil
}

// CreateNodeWithType creates a new node with a typed node type
func (r *GraphRepository) CreateNodeWithType(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	return r.CreateNode(ctx, string(nodeType), data)
}

// CreateNodeWithMetadata creates a new node with custom metadata
func (r *GraphRepository) CreateNodeWithMetadata(
	ctx context.Context,
	nodeType string,
	data map[string]interface{},
	metadata map[string]interface{},
) (*core.Node, error) {
	if nodeType == "" {
		return nil, fmt.Errorf("node type cannot be empty")
	}

	query := `
		INSERT INTO nodes (type, data, metadata)
		VALUES ($1, $2, $3)
		RETURNING id, type, data, metadata, created_at, updated_at
	`

	var node core.Node
	err := r.conn.Pool.QueryRow(ctx, query, string(nodeType), data, metadata).Scan(
		&node.ID, &node.Type, &node.Data, &node.Metadata, &node.CreatedAt, &node.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create node with metadata: %w", err)
	}

	return &node, nil
}

// GetNode retrieves a node by its ID
// Parameters:
//   - ctx: context for cancellation and timeouts
//   - id: node ID (UUID string)
// Returns: pointer to node or nil if not found, error if query failed
func (r *GraphRepository) GetNode(ctx context.Context, id string) (*core.Node, error) {
	if id == "" {
		return nil, fmt.Errorf("node ID cannot be empty")
	}

	query := `
		SELECT id, type, data, metadata, created_at, updated_at
		FROM nodes
		WHERE id = $1
	`

	var node core.Node
	var metadata map[string]interface{}

	err := r.conn.Pool.QueryRow(ctx, query, id).Scan(
		&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // Node not found
		}
		return nil, fmt.Errorf("failed to get node: %w", err)
	}

	node.Metadata = metadata
	return &node, nil
}

// GetNodesByIDs retrieves multiple nodes by their IDs
func (r *GraphRepository) GetNodesByIDs(ctx context.Context, ids []string) ([]*core.Node, error) {
	if len(ids) == 0 {
		return []*core.Node{}, nil
	}

	query := `
		SELECT id, type, data, metadata, created_at, updated_at
		FROM nodes
		WHERE id = ANY($1)
	`

	rows, err := r.conn.Pool.Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to query nodes: %w", err)
	}
	defer rows.Close()

	var nodes []*core.Node
	for rows.Next() {
		var node core.Node
		var metadata map[string]interface{}
		if err := rows.Scan(&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan node: %w", err)
		}
		node.Metadata = metadata
		nodes = append(nodes, &node)
	}

	return nodes, nil
}

// UpdateNode updates an existing node's data (implements GraphClient interface)
func (r *GraphRepository) UpdateNode(
	ctx context.Context,
	id string,
	data map[string]interface{},
) (*core.Node, error) {
	// Call UpdateNodeWithMetadata with empty metadata
	return r.UpdateNodeWithMetadata(ctx, id, data, map[string]interface{}{})
}

// UpdateNodeWithMetadata updates an existing node's data and metadata
func (r *GraphRepository) UpdateNodeWithMetadata(
	ctx context.Context,
	id string,
	data map[string]interface{},
	metadata map[string]interface{},
) (*core.Node, error) {
	if id == "" {
		return nil, fmt.Errorf("node ID cannot be empty")
	}

	query := `
		UPDATE nodes
		SET data = COALESCE($2, data),
		    metadata = COALESCE($3, metadata),
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, type, data, metadata, created_at, updated_at
	`

	var node core.Node
	err := r.conn.Pool.QueryRow(ctx, query, id, data, metadata).Scan(
		&node.ID, &node.Type, &node.Data, &node.Metadata, &node.CreatedAt, &node.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("node not found: %s", id)
		}
		return nil, fmt.Errorf("failed to update node: %w", err)
	}

	return &node, nil
}

// ClaimIntentNode atomically assigns a pending intent to one worker.
//
// This is the fix for the duplicate-worker bug: every worker used to
// read the intent, see it unassigned, and write its own name, so all of
// them "won" and ran the same scan at once. Here the assignment is a
// single conditional UPDATE. Postgres row-locks the intent, so if two
// workers race, the second re-evaluates the WHERE against the row the
// first already changed (status is no longer 'pending'), matches no row,
// and is told it lost. Exactly one worker gets claimed=true.
func (r *GraphRepository) ClaimIntentNode(ctx context.Context, intentID, worker string) (bool, error) {
	if intentID == "" {
		return false, fmt.Errorf("intent ID cannot be empty")
	}

	query := `
		UPDATE nodes
		SET data = jsonb_set(
		             jsonb_set(data, '{assigned_worker}', to_jsonb($2::text), true),
		             '{status}', to_jsonb('assigned'::text), true),
		    updated_at = NOW()
		WHERE id = $1
		  AND type = 'intent'
		  AND COALESCE(data->>'assigned_worker', '') = ''
		  AND data->>'status' = 'pending'
	`

	tag, err := r.conn.Pool.Exec(ctx, query, intentID, worker)
	if err != nil {
		return false, fmt.Errorf("failed to claim intent: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// DeleteNode removes a node from the graph (and its edges via CASCADE)
func (r *GraphRepository) DeleteNode(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("node ID cannot be empty")
	}

	query := `DELETE FROM nodes WHERE id = $1`
	_, err := r.conn.Pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete node: %w", err)
	}

	return nil
}

// QueryNodes queries nodes with filters
// Parameters:
//   - ctx: context for cancellation and timeouts
//   - filters: map of filter criteria (type, data fields, etc.)
//   - limit: maximum number of results
//   - offset: pagination offset
// Returns: slice of nodes matching criteria, error if query failed
func (r *GraphRepository) QueryNodes(
	ctx context.Context,
	filters map[string]interface{},
	limit, offset int,
) ([]*core.Node, error) {
	// Build WHERE clause
	var conditions []string
	var args []interface{}
	argNum := 1

	for key, value := range filters {
		switch key {
		case "type":
			conditions = append(conditions, fmt.Sprintf("type = $%d", argNum))
			args = append(args, value)
			argNum++
		case "id":
			conditions = append(conditions, fmt.Sprintf("id = $%d", argNum))
			args = append(args, value)
			argNum++
		default:
			// JSONB field comparison. The key is bound as a parameter, not
			// pasted into the SQL: it used to be interpolated with %s, so a
			// filter key such as  x' = '' OR '1' = '1  rewrote the WHERE
			// clause. Postgres accepts a parameter on the right of ->>.
			conditions = append(conditions, fmt.Sprintf("data->>($%d::text) = $%d", argNum, argNum+1))
			args = append(args, key, value)
			argNum += 2
		}
	}

	// Build ORDER BY and LIMIT
	query := `SELECT id, type, data, metadata, created_at, updated_at FROM nodes`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", argNum, argNum+1)
	args = append(args, limit, offset)

	rows, err := r.conn.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query nodes: %w", err)
	}
	defer rows.Close()

	var nodes []*core.Node
	for rows.Next() {
		var node core.Node
		var metadata map[string]interface{}
		if err := rows.Scan(&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan node: %w", err)
		}
		node.Metadata = metadata
		nodes = append(nodes, &node)
	}

	return nodes, nil
}

// QueryNodesByType retrieves all nodes of a specific type
func (r *GraphRepository) QueryNodesByType(
	ctx context.Context,
	nodeType string,
	limit, offset int,
) ([]*core.Node, error) {
	query := `
		SELECT id, type, data, metadata, created_at, updated_at
		FROM nodes
		WHERE type = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.conn.Pool.Query(ctx, query, string(nodeType), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to query nodes by type: %w", err)
	}
	defer rows.Close()

	var nodes []*core.Node
	for rows.Next() {
		var node core.Node
		var metadata map[string]interface{}
		if err := rows.Scan(&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan node: %w", err)
		}
		node.Metadata = metadata
		nodes = append(nodes, &node)
	}

	return nodes, nil
}

// CountNodes returns the total number of nodes, optionally filtered by type
func (r *GraphRepository) CountNodes(ctx context.Context, nodeType *core.NodeType) (int64, error) {
	query := `SELECT COUNT(*) FROM nodes`
	var args []interface{}

	if nodeType != nil {
		query += ` WHERE type = $1`
		args = append(args, string(*nodeType))
	}

	var count int64
	err := r.conn.Pool.QueryRow(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count nodes: %w", err)
	}

	return count, nil
}

// SearchNodesByText searches nodes where JSON data contains the text (case-insensitive)
func (r *GraphRepository) SearchNodesByText(
	ctx context.Context,
	text string,
	limit int,
) ([]*core.Node, error) {
	// Search in data JSON for values containing the text
	query := `
		SELECT id, type, data, metadata, created_at, updated_at
		FROM nodes
		WHERE data::text ILIKE $1
		ORDER BY created_at DESC
		LIMIT $2
	`

	searchPattern := "%" + text + "%"
	rows, err := r.conn.Pool.Query(ctx, query, searchPattern, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to search nodes: %w", err)
	}
	defer rows.Close()

	var nodes []*core.Node
	for rows.Next() {
		var node core.Node
		var metadata map[string]interface{}
		if err := rows.Scan(&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan node: %w", err)
		}
		node.Metadata = metadata
		nodes = append(nodes, &node)
	}

	return nodes, nil
}

// =============================================================================
// Edge Operations
// =============================================================================

// CreateEdge creates a relationship between two nodes
// Parameters:
//   - ctx: context for cancellation and timeouts
//   - sourceID: ID of source node
//   - targetID: ID of target node
//   - edgeType: type of relationship
//   - properties: JSON properties for the edge
// Returns: pointer to created edge or error
func (r *GraphRepository) CreateEdge(
	ctx context.Context,
	sourceID, targetID string,
	edgeType string,
	properties map[string]interface{},
) (*core.Edge, error) {
	if sourceID == "" || targetID == "" {
		return nil, fmt.Errorf("source and target IDs cannot be empty")
	}
	if edgeType == "" {
		return nil, fmt.Errorf("edge type cannot be empty")
	}

	// Check if edge already exists
	exists, err := r.edgeExists(ctx, sourceID, targetID, core.EdgeType(edgeType))
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("edge already exists between %s and %s of type %s", sourceID, targetID, edgeType)
	}

	query := `
		INSERT INTO edges (source_uuid, target_uuid, type, properties)
		VALUES ($1, $2, $3, $4)
		RETURNING id, source_uuid, target_uuid, type, properties, created_at
	`

	var edge core.Edge
	err = r.conn.Pool.QueryRow(ctx, query, sourceID, targetID, edgeType, properties).Scan(
		&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create edge: %w", err)
	}

	return &edge, nil
}

// edgeExists checks if an edge already exists between two nodes
func (r *GraphRepository) edgeExists(
	ctx context.Context,
	sourceID, targetID string,
	edgeType core.EdgeType,
) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1 FROM edges
			WHERE source_uuid = $1 AND target_uuid = $2 AND type = $3
		)
	`

	var exists bool
	err := r.conn.Pool.QueryRow(ctx, query, sourceID, targetID, string(edgeType)).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check edge existence: %w", err)
	}

	return exists, nil
}

// GetEdge retrieves an edge by its ID
func (r *GraphRepository) GetEdge(ctx context.Context, id string) (*core.Edge, error) {
	if id == "" {
		return nil, fmt.Errorf("edge ID cannot be empty")
	}

	query := `
		SELECT id, source_uuid, target_uuid, type, properties, created_at
		FROM edges
		WHERE id = $1
	`

	var edge core.Edge
	err := r.conn.Pool.QueryRow(ctx, query, id).Scan(
		&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get edge: %w", err)
	}

	return &edge, nil
}

// GetEdgesBySource retrieves all edges originating from a node
func (r *GraphRepository) GetEdgesBySource(
	ctx context.Context,
	sourceID string,
	edgeType *string,
) ([]*core.Edge, error) {
	query := `
		SELECT id, source_uuid, target_uuid, type, properties, created_at
		FROM edges
		WHERE source_uuid = $1
	`
	var args []interface{}
	args = append(args, sourceID)

	if edgeType != nil {
		query += ` AND type = $2`
		args = append(args, *edgeType)
	}

	rows, err := r.conn.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query edges by source: %w", err)
	}
	defer rows.Close()

	var edges []*core.Edge
	for rows.Next() {
		var edge core.Edge
		if err := rows.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan edge: %w", err)
		}
		edges = append(edges, &edge)
	}

	return edges, nil
}

// GetEdgesByTarget retrieves all edges pointing to a node
func (r *GraphRepository) GetEdgesByTarget(
	ctx context.Context,
	targetID string,
	edgeType *string,
) ([]*core.Edge, error) {
	query := `
		SELECT id, source_uuid, target_uuid, type, properties, created_at
		FROM edges
		WHERE target_uuid = $1
	`
	var args []interface{}
	args = append(args, targetID)

	if edgeType != nil {
		query += ` AND type = $2`
		args = append(args, *edgeType)
	}

	rows, err := r.conn.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query edges by target: %w", err)
	}
	defer rows.Close()

	var edges []*core.Edge
	for rows.Next() {
		var edge core.Edge
		if err := rows.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan edge: %w", err)
		}
		edges = append(edges, &edge)
	}

	return edges, nil
}

// GetEdgesBetween retrieves all edges between two nodes
func (r *GraphRepository) GetEdgesBetween(
	ctx context.Context,
	sourceID, targetID string,
) ([]*core.Edge, error) {
	query := `
		SELECT id, source_uuid, target_uuid, type, properties, created_at
		FROM edges
		WHERE source_uuid = $1 AND target_uuid = $2
	`

	rows, err := r.conn.Pool.Query(ctx, query, sourceID, targetID)
	if err != nil {
		return nil, fmt.Errorf("failed to query edges between nodes: %w", err)
	}
	defer rows.Close()

	var edges []*core.Edge
	for rows.Next() {
		var edge core.Edge
		if err := rows.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan edge: %w", err)
		}
		edges = append(edges, &edge)
	}

	return edges, nil
}

// QueryEdges queries edges based on source, target, and type
// This implements the GraphClient interface
func (r *GraphRepository) QueryEdges(
	ctx context.Context,
	sourceID, targetID string,
	edgeType *string,
) ([]*core.Edge, error) {
	// If both source and target are specified, get edges between them
	if sourceID != "" && targetID != "" {
		return r.GetEdgesBetween(ctx, sourceID, targetID)
	}

	// If only source is specified, get edges from source
	if sourceID != "" && targetID == "" {
		return r.GetEdgesBySource(ctx, sourceID, edgeType)
	}

	// If only target is specified, get edges to target
	if sourceID == "" && targetID != "" {
		return r.GetEdgesByTarget(ctx, targetID, edgeType)
	}

	// If neither is specified, return all edges (with optional type filter)
	query := `SELECT id, source_uuid, target_uuid, type, properties, created_at FROM edges`
	var args []interface{}
	argNum := 1

	if edgeType != nil {
		query += fmt.Sprintf(` WHERE type = $%d`, argNum)
		args = append(args, *edgeType)
		argNum++
	}

	query += fmt.Sprintf(` ORDER BY created_at DESC`)

	rows, err := r.conn.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query edges: %w", err)
	}
	defer rows.Close()

	var edges []*core.Edge
	for rows.Next() {
		var edge core.Edge
		if err := rows.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Type, &edge.Properties, &edge.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan edge: %w", err)
		}
		edges = append(edges, &edge)
	}

	return edges, nil
}

// DeleteEdge removes an edge from the graph
func (r *GraphRepository) DeleteEdge(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("edge ID cannot be empty")
	}

	query := `DELETE FROM edges WHERE id = $1`
	_, err := r.conn.Pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete edge: %w", err)
	}

	return nil
}

// CountEdges returns the total number of edges
func (r *GraphRepository) CountEdges(ctx context.Context) (int64, error) {
	query := `SELECT COUNT(*) FROM edges`

	var count int64
	err := r.conn.Pool.QueryRow(ctx, query).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count edges: %w", err)
	}

	return count, nil
}

// =============================================================================
// Graph Query Operations
// =============================================================================

// GetNeighbors retrieves all nodes connected to a given node
func (r *GraphRepository) GetNeighbors(
	ctx context.Context,
	nodeID string,
	direction string, // "in", "out", or "both"
	edgeType *string,
) ([]*core.Node, error) {
	var neighborIDs []string

	switch direction {
	case "in", "both":
		edges, err := r.GetEdgesByTarget(ctx, nodeID, edgeType)
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			neighborIDs = append(neighborIDs, edge.SourceID)
		}
		fallthrough
	case "out":
		edges, err := r.GetEdgesBySource(ctx, nodeID, edgeType)
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			neighborIDs = append(neighborIDs, edge.TargetID)
		}
	}

	// Get nodes for all neighbor IDs
	if len(neighborIDs) == 0 {
		return []*core.Node{}, nil
	}

	return r.GetNodesByIDs(ctx, neighborIDs)
}

// GetRelatedNodes retrieves nodes related through specific relationship types
func (r *GraphRepository) GetRelatedNodes(
	ctx context.Context,
	nodeID string,
	relationshipTypes []core.EdgeType,
	limit int,
) ([]*core.Node, error) {
	var neighborIDs []string

	for _, relType := range relationshipTypes {
		// Convert core.EdgeType to string
		relTypeStr := string(relType)
		
		// Get nodes where current node is source
		edges, err := r.GetEdgesBySource(ctx, nodeID, &relTypeStr)
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			neighborIDs = append(neighborIDs, edge.TargetID)
		}

		// Get nodes where current node is target
		edges, err = r.GetEdgesByTarget(ctx, nodeID, &relTypeStr)
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			neighborIDs = append(neighborIDs, edge.SourceID)
		}
	}

	// Get nodes for all neighbor IDs
	if len(neighborIDs) == 0 {
		return []*core.Node{}, nil
	}

	return r.GetNodesByIDs(ctx, neighborIDs)
}

// FindShortestPath finds the shortest path between two nodes using BFS
// Returns: slice of node IDs representing the path, or nil if no path exists
func (r *GraphRepository) FindShortestPath(
	ctx context.Context,
	startID, endID string,
	maxDepth int,
) ([]string, error) {
	if startID == endID {
		return []string{startID}, nil
	}

	// BFS implementation
	visited := make(map[string]bool)
	queue := [][]string{{startID}}

	for len(queue) > 0 && maxDepth > 0 {
		path := queue[0]
		queue = queue[1:]

		lastNodeID := path[len(path)-1]

		// Check if we reached the end
		if lastNodeID == endID {
			return path, nil
		}

		// Mark as visited
		visited[lastNodeID] = true

		// Get neighbors
		neighbors, err := r.GetNeighbors(ctx, lastNodeID, "both", nil)
		if err != nil {
			return nil, err
		}

		for _, neighbor := range neighbors {
			if !visited[neighbor.ID] {
				newPath := make([]string, len(path)+1)
				copy(newPath, path)
				newPath[len(path)] = neighbor.ID
				queue = append(queue, newPath)
			}
		}

		maxDepth--
	}

	return nil, nil // No path found
}

// GetSubgraph retrieves a subgraph starting from a node, up to a certain depth
func (r *GraphRepository) GetSubgraph(
	ctx context.Context,
	startID string,
	depth int,
) ([]*core.Node, []*core.Edge, error) {
	if depth < 0 {
		return nil, nil, fmt.Errorf("depth cannot be negative")
	}

	// Collect nodes and edges using BFS
	visitedNodes := make(map[string]*core.Node)
	visitedEdges := make(map[string]*core.Edge)
	queue := []string{startID}

	for len(queue) > 0 && depth >= 0 {
		currentID := queue[0]
		queue = queue[1:]

		// Get node
		node, err := r.GetNode(ctx, currentID)
		if err != nil {
			return nil, nil, err
		}
		if node == nil {
			continue
		}

		// Skip if already visited
		if _, exists := visitedNodes[currentID]; exists {
			continue
		}
		visitedNodes[currentID] = node

		// Get edges from this node
		edges, err := r.GetEdgesBySource(ctx, currentID, nil)
		if err != nil {
			return nil, nil, err
		}

		for _, edge := range edges {
			// Mark edge as visited
			if _, exists := visitedEdges[edge.ID]; !exists {
				visitedEdges[edge.ID] = edge
			}

			// Add target node to queue
			if _, exists := visitedNodes[edge.TargetID]; !exists {
				queue = append(queue, edge.TargetID)
			}
		}

		// Get edges to this node
		edges, err = r.GetEdgesByTarget(ctx, currentID, nil)
		if err != nil {
			return nil, nil, err
		}

		for _, edge := range edges {
			// Mark edge as visited
			if _, exists := visitedEdges[edge.ID]; !exists {
				visitedEdges[edge.ID] = edge
			}

			// Add source node to queue
			if _, exists := visitedNodes[edge.SourceID]; !exists {
				queue = append(queue, edge.SourceID)
			}
		}

		depth--
	}

	// Convert maps to slices
	nodes := make([]*core.Node, 0, len(visitedNodes))
	for _, node := range visitedNodes {
		nodes = append(nodes, node)
	}

	edges := make([]*core.Edge, 0, len(visitedEdges))
	for _, edge := range visitedEdges {
		edges = append(edges, edge)
	}

	return nodes, edges, nil
}

// =============================================================================
// Bulk Operations
// =============================================================================

// CreateNodesInTransaction creates multiple nodes in a single transaction
func (r *GraphRepository) CreateNodesInTransaction(
	ctx context.Context,
	nodes []struct {
		Type     core.NodeType
		Data     map[string]interface{}
		Metadata map[string]interface{}
	},
) ([]*core.Node, error) {
	tx, err := r.conn.Pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var createdNodes []*core.Node

	for _, nodeData := range nodes {
		query := `
			INSERT INTO nodes (type, data, metadata)
			VALUES ($1, $2, $3)
			RETURNING id, type, data, metadata, created_at, updated_at
		`

		var node core.Node
		var metadata map[string]interface{}

		err := tx.QueryRow(ctx, query, string(nodeData.Type), nodeData.Data, nodeData.Metadata).Scan(
			&node.ID, &node.Type, &node.Data, &metadata, &node.CreatedAt, &node.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create node in transaction: %w", err)
		}
		node.Metadata = metadata
		createdNodes = append(createdNodes, &node)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return createdNodes, nil
}

// DeleteAllNodesOfType deletes all nodes of a specific type
func (r *GraphRepository) DeleteAllNodesOfType(ctx context.Context, nodeType string) (int64, error) {
	// First, get all node IDs of this type
	query := `SELECT id FROM nodes WHERE type = $1`
	rows, err := r.conn.Pool.Query(ctx, query, string(nodeType))
	if err != nil {
		return 0, fmt.Errorf("failed to query nodes: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("failed to scan node ID: %w", err)
		}
		ids = append(ids, id)
	}

	if len(ids) == 0 {
		return 0, nil
	}

	// Delete nodes (edges will be deleted by CASCADE)
	deleteQuery := `DELETE FROM nodes WHERE id = ANY($1)`
	result, err := r.conn.Pool.Exec(ctx, deleteQuery, ids)
	if err != nil {
		return 0, fmt.Errorf("failed to delete nodes: %w", err)
	}

	return int64(result.RowsAffected()), nil
}
