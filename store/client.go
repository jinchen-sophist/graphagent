// Package store provides the Neo4j graph database client and schema management.
package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

// Client wraps the Neo4j driver and provides convenience methods for running Cypher queries.
type Client struct {
	driver neo4j.DriverWithContext
	dbName string
}

// NewClient creates a new Neo4j client and verifies connectivity.
// uri should be a Bolt URI, e.g. "bolt://localhost:7687".
func NewClient(ctx context.Context, uri, user, password string) (*Client, error) {
	driver, err := neo4j.NewDriverWithContext(uri, neo4j.BasicAuth(user, password, ""))
	if err != nil {
		return nil, fmt.Errorf("create neo4j driver: %w", err)
	}

	if err := driver.VerifyConnectivity(ctx); err != nil {
		_ = driver.Close(ctx)
		return nil, fmt.Errorf("verify neo4j connectivity at %s: %w", uri, err)
	}

	return &Client{
		driver: driver,
		dbName: "", // empty string means "use server default database"
	}, nil
}

// Close releases the underlying driver resources.
func (c *Client) Close(ctx context.Context) error {
	return c.driver.Close(ctx)
}

// RunQuery executes a read Cypher query with the given parameters and returns all records
// as a slice of maps (column name -> raw value).
func (c *Client) RunQuery(ctx context.Context, cypher string, params map[string]any) ([]map[string]any, error) {
	session := c.driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: c.dbName})
	defer session.Close(ctx)

	result, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		res, err := tx.Run(ctx, cypher, params)
		if err != nil {
			return nil, err
		}
		return res.Collect(ctx)
	})
	if err != nil {
		return nil, fmt.Errorf("execute read query: %w", err)
	}

	records := result.([]*neo4j.Record)
	rows := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		row := make(map[string]any, len(rec.Keys))
		for _, key := range rec.Keys {
			val, _ := rec.Get(key)
			row[key] = val
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// RunWrite executes a write Cypher statement with the given parameters.
// It is used for MERGE/CREATE/SET operations.
func (c *Client) RunWrite(ctx context.Context, cypher string, params map[string]any) error {
	session := c.driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: c.dbName})
	defer session.Close(ctx)

	_, err := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		_, err := tx.Run(ctx, cypher, params)
		return nil, err
	})
	if err != nil {
		return fmt.Errorf("execute write query: %w", err)
	}
	return nil
}

// RunWriteBatch executes a write Cypher statement once per item in the params slice,
// all within a single transaction. This is efficient for bulk imports.
func (c *Client) RunWriteBatch(ctx context.Context, cypher string, paramsBatch []map[string]any) error {
	if len(paramsBatch) == 0 {
		return nil
	}

	session := c.driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: c.dbName})
	defer session.Close(ctx)

	_, err := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		for _, params := range paramsBatch {
			if _, err := tx.Run(ctx, cypher, params); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if err != nil {
		return fmt.Errorf("execute write batch: %w", err)
	}
	return nil
}

// QueryToJSON runs a read query and marshals the result rows to a JSON string.
// This is the primary helper used by tool implementations.
func (c *Client) QueryToJSON(ctx context.Context, cypher string, params map[string]any) (string, error) {
	rows, err := c.RunQuery(ctx, cypher, params)
	if err != nil {
		return "", err
	}

	data, err := json.Marshal(rows)
	if err != nil {
		return "", fmt.Errorf("marshal query results: %w", err)
	}
	return string(data), nil
}
