// Package tools implements eino InvokableTool instances backed by Neo4j Cypher queries.
package tools

import (
	"context"
	"fmt"

	"github.com/yourorg/graphagent/store"
)

// BaseTool holds the shared Neo4j client used by all tool implementations.
// Tool structs embed this to gain the runCypher helper.
type BaseTool struct {
	neo4jClient *store.Client
}

// newBaseTool constructs a BaseTool with the given client.
func newBaseTool(client *store.Client) BaseTool {
	return BaseTool{neo4jClient: client}
}

// runCypher executes a Cypher read query and returns the result as a JSON string.
// On database error the returned string is a JSON error object so the LLM
// receives a meaningful message rather than an opaque failure.
func (b *BaseTool) runCypher(ctx context.Context, cypher string, params map[string]any) (string, error) {
	result, err := b.neo4jClient.QueryToJSON(ctx, cypher, params)
	if err != nil {
		return fmt.Sprintf(`{"error": %q}`, err.Error()), nil //nolint:nilerr
	}
	return result, nil
}
