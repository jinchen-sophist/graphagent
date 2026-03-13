// Package loader handles importing CallGraph JSON data into the Neo4j graph store.
package loader

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/yourorg/graphagent/callgraph"
	"github.com/yourorg/graphagent/store"
)

// batchSize controls how many nodes/edges are written per transaction.
// Larger batches are faster but use more heap in Neo4j.
const batchSize = 500

// LoadFile reads a CallGraph JSON file from disk and imports it into Neo4j.
// It initializes the schema first, then loads packages, functions, and call edges
// in separate batches.
func LoadFile(ctx context.Context, client *store.Client, filePath string) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read file %q: %w", filePath, err)
	}

	var cg callgraph.CallGraphData
	if err := json.Unmarshal(data, &cg); err != nil {
		return fmt.Errorf("parse callgraph JSON: %w", err)
	}

	log.Printf("loaded callgraph: %d packages, %d functions, %d call edges",
		len(cg.Packages), len(cg.Functions), len(cg.Calls))

	if err := loadPackages(ctx, client, cg.Packages); err != nil {
		return fmt.Errorf("load packages: %w", err)
	}

	if err := loadFunctions(ctx, client, cg.Functions); err != nil {
		return fmt.Errorf("load functions: %w", err)
	}

	if err := loadContainsEdges(ctx, client, cg.Functions); err != nil {
		return fmt.Errorf("load CONTAINS edges: %w", err)
	}

	if err := loadCallEdges(ctx, client, cg.Calls); err != nil {
		return fmt.Errorf("load CALLS edges: %w", err)
	}

	log.Printf("import complete")
	return nil
}

// loadPackages MERGEs all PackageNode records into Neo4j.
func loadPackages(ctx context.Context, client *store.Client, pkgs []callgraph.PackageNode) error {
	const cypher = `
		UNWIND $rows AS row
		MERGE (p:Package {path: row.path})
		SET p.name = row.name,
		    p.dir  = row.dir`

	return runInBatches(ctx, client, cypher, len(pkgs), func(i int) map[string]any {
		p := pkgs[i]
		return map[string]any{
			"path": p.Path,
			"name": p.Name,
			"dir":  p.Dir,
		}
	}, "packages")
}

// loadFunctions MERGEs all FunctionNode records into Neo4j.
func loadFunctions(ctx context.Context, client *store.Client, fns []callgraph.FunctionNode) error {
	const cypher = `
		UNWIND $rows AS row
		MERGE (f:Function {fqn: row.fqn})
		SET f.name       = row.name,
		    f.receiver   = row.receiver,
		    f.file       = row.file,
		    f.line_start = row.line_start,
		    f.line_end   = row.line_end,
		    f.signature  = row.signature,
		    f.exported   = row.exported,
		    f.is_test    = row.is_test`

	return runInBatches(ctx, client, cypher, len(fns), func(i int) map[string]any {
		f := fns[i]
		return map[string]any{
			"fqn":        f.FQN,
			"name":       f.Name,
			"receiver":   f.Receiver,
			"file":       f.File,
			"line_start": f.LineStart,
			"line_end":   f.LineEnd,
			"signature":  f.Signature,
			"exported":   f.Exported,
			"is_test":    f.IsTest,
		}
	}, "functions")
}

// loadContainsEdges creates CONTAINS relationships from Package to Function nodes.
// Each FunctionNode carries its package path which is used to look up the Package node.
func loadContainsEdges(ctx context.Context, client *store.Client, fns []callgraph.FunctionNode) error {
	const cypher = `
		UNWIND $rows AS row
		MATCH (p:Package {path: row.pkg_path})
		MATCH (f:Function {fqn: row.fqn})
		MERGE (p)-[:CONTAINS]->(f)`

	return runInBatches(ctx, client, cypher, len(fns), func(i int) map[string]any {
		f := fns[i]
		return map[string]any{
			"pkg_path": f.Package,
			"fqn":      f.FQN,
		}
	}, "CONTAINS edges")
}

// loadCallEdges creates CALLS relationships between Function nodes.
func loadCallEdges(ctx context.Context, client *store.Client, calls []callgraph.CallEdge) error {
	const cypher = `
		UNWIND $rows AS row
		MATCH (caller:Function {fqn: row.caller_fqn})
		MATCH (callee:Function {fqn: row.callee_fqn})
		MERGE (caller)-[r:CALLS]->(callee)
		SET r.line = row.line`

	return runInBatches(ctx, client, cypher, len(calls), func(i int) map[string]any {
		c := calls[i]
		return map[string]any{
			"caller_fqn": c.CallerFQN,
			"callee_fqn": c.CalleeFQN,
			"line":       c.Line,
		}
	}, "CALLS edges")
}

// runInBatches partitions n items into batches and writes each batch using UNWIND.
// getRow maps an index to a parameter map for a single row.
func runInBatches(
	ctx context.Context,
	client *store.Client,
	cypher string,
	n int,
	getRow func(i int) map[string]any,
	label string,
) error {
	total := 0
	for start := 0; start < n; start += batchSize {
		end := start + batchSize
		if end > n {
			end = n
		}

		rows := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			rows = append(rows, getRow(i))
		}

		// UNWIND expects a single parameter named "rows".
		if err := client.RunWrite(ctx, cypher, map[string]any{"rows": rows}); err != nil {
			return fmt.Errorf("batch %d-%d: %w", start, end, err)
		}
		total += len(rows)
		log.Printf("  wrote %s: %d / %d", label, total, n)
	}
	return nil
}
