// Package callgraph defines the data structures for the callgraph import JSON format.
// This is Module A - a stub that provides type definitions for serializing/deserializing
// callgraph data produced by external Go static analysis tools (e.g. golang.org/x/tools/go/callgraph).
package callgraph

// CallGraphData is the root structure for a callgraph import file.
// It is produced by an external analysis tool and consumed by the loader.
type CallGraphData struct {
	Packages  []PackageNode  `json:"packages"`
	Functions []FunctionNode `json:"functions"`
	Calls     []CallEdge     `json:"calls"`
}

// PackageNode represents a Go package discovered during analysis.
type PackageNode struct {
	// Path is the full import path, e.g. "github.com/foo/bar/pkg".
	Path string `json:"path"`
	// Name is the short package name as declared in source, e.g. "pkg".
	Name string `json:"name"`
	// Dir is the absolute filesystem path to the package directory.
	Dir string `json:"dir"`
}

// FunctionNode represents a single Go function or method.
type FunctionNode struct {
	// FQN is the fully-qualified name used as the unique graph key,
	// e.g. "github.com/foo/bar/pkg.(*MyType).MyMethod".
	FQN string `json:"fqn"`
	// Name is the short function name, e.g. "MyMethod".
	Name string `json:"name"`
	// Package is the import path of the package that contains this function.
	Package string `json:"package"`
	// Receiver is the receiver type for methods; empty for plain functions.
	// e.g. "*MyType"
	Receiver string `json:"receiver"`
	// File is the source file path (absolute or relative to module root).
	File string `json:"file"`
	// LineStart is the 1-based line number where the function body begins.
	LineStart int `json:"line_start"`
	// LineEnd is the 1-based line number where the function body ends.
	LineEnd int `json:"line_end"`
	// Signature is the full type signature, e.g. "func(ctx context.Context) error".
	Signature string `json:"signature"`
	// Exported indicates whether the function is exported (starts with uppercase).
	Exported bool `json:"exported"`
	// IsTest indicates whether the function is a test function (name starts with Test/Bench/Fuzz).
	IsTest bool `json:"is_test"`
}

// CallEdge represents a call relationship between two functions.
type CallEdge struct {
	// CallerFQN is the FQN of the calling function.
	CallerFQN string `json:"caller_fqn"`
	// CalleeFQN is the FQN of the function being called.
	CalleeFQN string `json:"callee_fqn"`
	// Line is the 1-based source line in the caller where the call occurs.
	Line int `json:"line"`
}
