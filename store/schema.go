package store

import (
	"context"
	"fmt"
	"log"
)

// schemaStatements contains all DDL-like Cypher statements that define the graph schema.
// These use CREATE CONSTRAINT and CREATE FULLTEXT INDEX with IF NOT EXISTS guards
// so they are safe to run on every startup.
var schemaStatements = []struct {
	name   string
	cypher string
}{
	// Uniqueness constraints (Neo4j automatically creates a backing index for each).
	{
		name: "unique_function_fqn",
		cypher: `CREATE CONSTRAINT unique_function_fqn IF NOT EXISTS
			FOR (f:Function) REQUIRE f.fqn IS UNIQUE`,
	},
	{
		name: "unique_package_path",
		cypher: `CREATE CONSTRAINT unique_package_path IF NOT EXISTS
			FOR (p:Package) REQUIRE p.path IS UNIQUE`,
	},
	// Full-text index for fuzzy function search (used by the find_function tool).
	{
		name: "func_search",
		cypher: `CREATE FULLTEXT INDEX func_search IF NOT EXISTS
			FOR (f:Function) ON EACH [f.name, f.fqn, f.signature]`,
	},
}

// InitSchema creates all required constraints and indexes in Neo4j.
// It is idempotent: running it multiple times on an already-initialized database
// has no effect because every statement uses IF NOT EXISTS.
func InitSchema(ctx context.Context, client *Client) error {
	for _, stmt := range schemaStatements {
		log.Printf("applying schema: %s", stmt.name)
		if err := client.RunWrite(ctx, stmt.cypher, nil); err != nil {
			return fmt.Errorf("apply schema %q: %w", stmt.name, err)
		}
	}
	return nil
}
