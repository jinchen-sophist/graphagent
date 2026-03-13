package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/yourorg/graphagent/store"
)

// impactAnalysisArgs are the input parameters for the impact_analysis tool.
type impactAnalysisArgs struct {
	// TargetFQN is the fully-qualified name of the function to analyse.
	TargetFQN string `json:"target_fqn"`
	// MaxDepth is the maximum number of call-graph hops to traverse (1–10).
	MaxDepth int `json:"max_depth"`
}

// ImpactAnalysisTool implements tool.InvokableTool.
// It traverses the CALLS graph in reverse (callers of callers) up to MaxDepth
// hops to identify all functions that could be affected by a change to TargetFQN.
type ImpactAnalysisTool struct {
	BaseTool
}

// NewImpactAnalysisTool constructs an ImpactAnalysisTool backed by the given client.
func NewImpactAnalysisTool(client *store.Client) *ImpactAnalysisTool {
	return &ImpactAnalysisTool{BaseTool: newBaseTool(client)}
}

var _ tool.InvokableTool = (*ImpactAnalysisTool)(nil)

// Info returns the tool metadata used by the LLM for intent recognition.
func (t *ImpactAnalysisTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "impact_analysis",
		Desc: "对指定函数进行变更影响分析：沿调用链反向遍历，找出所有（间接）调用该函数的上层函数，" +
			"并返回调用深度、所在包、是否导出及调用链路。用于评估修改某个函数的影响范围。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"target_fqn": {
				Type:     schema.String,
				Desc:     "目标函数的全限定名（fqn），如 github.com/foo/bar.(*Service).GetUser",
				Required: true,
			},
			"max_depth": {
				Type:     schema.Integer,
				Desc:     "反向遍历的最大跳数，建议 3~5，最大 10",
				Required: true,
			},
		}),
	}, nil
}

// InvokableRun runs the reverse-traversal Cypher query and returns a JSON array.
// Each element has: affected_fqn, affected_name, file, is_exported, package_name, depth, chain.
func (t *ImpactAnalysisTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args impactAnalysisArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("impact_analysis: parse arguments: %w", err)
	}
	if args.TargetFQN == "" {
		return `{"error": "target_fqn is required"}`, nil
	}
	if args.MaxDepth <= 0 {
		args.MaxDepth = 3 // sensible default
	}
	if args.MaxDepth > 10 {
		args.MaxDepth = 10
	}

	// The variable-length relationship pattern [:CALLS*1..$max_depth] uses a
	// Cypher parameter for the upper bound. Neo4j supports integer parameters here.
	const cypher = `
		MATCH path = (caller:Function)-[:CALLS*1..$max_depth]->(target:Function {fqn: $target_fqn})
		WITH caller, length(path) AS depth, [n IN nodes(path) | n.fqn] AS chain
		OPTIONAL MATCH (pkg:Package)-[:CONTAINS]->(caller)
		RETURN caller.fqn      AS affected_fqn,
		       caller.name     AS affected_name,
		       caller.file     AS file,
		       caller.exported AS is_exported,
		       pkg.name        AS package_name,
		       depth,
		       chain
		ORDER BY depth, pkg.name`

	return t.runCypher(ctx, cypher, map[string]any{
		"target_fqn": args.TargetFQN,
		"max_depth":  args.MaxDepth,
	})
}
