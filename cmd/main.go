// Command graphagent is the CLI entry point for the Change Impact Analysis Agent.
//
// Subcommands:
//
//	load  - Import a callgraph JSON file into Neo4j.
//	query - Run the interactive ReAct agent to analyse change impact.
//
// Usage:
//
//	graphagent load -file callgraph.json
//	graphagent query -q "如果我修改 UserService.GetUser 会有什么影响？"
//	graphagent query          # interactive mode: reads lines from stdin
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/yourorg/graphagent/agent"
	"github.com/yourorg/graphagent/config"
	"github.com/yourorg/graphagent/loader"
	"github.com/yourorg/graphagent/store"
	"github.com/yourorg/graphagent/tools"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	ctx := context.Background()
	cfg := config.Load()

	switch os.Args[1] {
	case "load":
		if err := runLoad(ctx, cfg, os.Args[2:]); err != nil {
			log.Fatalf("load: %v", err)
		}
	case "query":
		if err := runQuery(ctx, cfg, os.Args[2:]); err != nil {
			log.Fatalf("query: %v", err)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

// runLoad handles the "load" subcommand: initializes the Neo4j schema and imports the JSON file.
func runLoad(ctx context.Context, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	filePath := fs.String("file", "", "path to callgraph JSON file (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *filePath == "" {
		fs.Usage()
		return fmt.Errorf("-file is required")
	}

	client, err := store.NewClient(ctx, cfg.Neo4j.URI, cfg.Neo4j.User, cfg.Neo4j.Password)
	if err != nil {
		return fmt.Errorf("connect to Neo4j: %w", err)
	}
	defer client.Close(ctx)

	log.Println("initializing schema…")
	if err := store.InitSchema(ctx, client); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	log.Printf("loading %s…", *filePath)
	return loader.LoadFile(ctx, client, *filePath)
}

// runQuery handles the "query" subcommand: spins up the agent and accepts user queries.
func runQuery(ctx context.Context, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("query", flag.ExitOnError)
	queryStr := fs.String("q", "", "query string; if omitted, reads lines interactively from stdin")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Validate required config.
	if cfg.LLM.APIKey == "" {
		return fmt.Errorf("ANTHROPIC_API_KEY environment variable is not set")
	}
	if cfg.Neo4j.Password == "" {
		return fmt.Errorf("NEO4J_PASSWORD environment variable is not set")
	}

	// Connect to Neo4j.
	neo4jClient, err := store.NewClient(ctx, cfg.Neo4j.URI, cfg.Neo4j.User, cfg.Neo4j.Password)
	if err != nil {
		return fmt.Errorf("connect to Neo4j: %w", err)
	}
	defer neo4jClient.Close(ctx)

	// Build tools and agent.
	agentTools := tools.BuildTools(neo4jClient)
	agt, err := agent.New(ctx, cfg, agentTools)
	if err != nil {
		return fmt.Errorf("create agent: %w", err)
	}

	if *queryStr != "" {
		// Single-shot mode.
		return runSingleQuery(ctx, agt, *queryStr)
	}

	// Interactive mode: read queries from stdin, one per line.
	return runInteractive(ctx, agt)
}

// runSingleQuery sends one query to the agent and prints the response.
func runSingleQuery(ctx context.Context, agt *agent.Agent, query string) error {
	fmt.Printf(">>> %s\n\n", query)
	response, err := agt.Generate(ctx, query)
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	fmt.Println(response)
	return nil
}

// runInteractive reads queries from stdin line by line until EOF (Ctrl-D).
func runInteractive(ctx context.Context, agt *agent.Agent) error {
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Println("变更影响分析助手（输入问题后按 Enter，Ctrl-D 退出）")
	fmt.Println(strings.Repeat("-", 50))

	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		response, err := agt.Generate(ctx, line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			continue
		}
		fmt.Printf("\n%s\n", response)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read stdin: %w", err)
	}
	return nil
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Usage:
  graphagent load  -file <callgraph.json>     Import callgraph data into Neo4j
  graphagent query [-q <question>]            Run the impact analysis agent

Environment variables:
  NEO4J_URI         (default: bolt://localhost:7687)
  NEO4J_USER        (default: neo4j)
  NEO4J_PASSWORD    (required)
  ANTHROPIC_API_KEY (required for query)
  LLM_MODEL         (default: claude-sonnet-4-6)`)
}
