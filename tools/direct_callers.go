package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/yourorg/graphagent/store"
)

// directCallersArgs are the input parameters for the direct_callers tool.
type directCallersArgs struct {
	// TargetFQN is the fully-qualified name of the function whose callers to fetch.
	TargetFQN string `json:"target_fqn"`
}

// DirectCallersTool implements tool.InvokableTool.
// It returns the one-hop direct callers of a given function.
type DirectCallersTool struct {
	BaseTool
}

// NewDirectCallersTool constructs a DirectCallersTool backed by the given client.
func NewDirectCallersTool(client *store.Client) *DirectCallersTool {
	return &DirectCallersTool{BaseTool: newBaseTool(client)}
}

var _ tool.InvokableTool = (*DirectCallersTool)(nil)

// Info returns the tool metadata used by the LLM for intent recognition.
func (t *DirectCallersTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "direct_callers",
		Desc: "查找直接调用指定函数的所有调用方（一跳），返回调用方的函数名、文件路径、调用行号和所在包。" +
			"适合快速了解某个函数有哪些直接使用者，是 impact_analysis 的简化版。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"target_fqn": {
				Type:     schema.String,
				Desc:     "目标函数的全限定名（fqn）",
				Required: true,
			},
		}),
	}, nil
}

// InvokableRun executes the one-hop caller query and returns a JSON array.
// Each element has: caller_fqn, caller_name, file, call_line, package.
func (t *DirectCallersTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args directCallersArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("direct_callers: parse arguments: %w", err)
	}
	if args.TargetFQN == "" {
		return `{"error": "target_fqn is required"}`, nil
	}

	const cypher = `
		MATCH (caller:Function)-[r:CALLS]->(target:Function {fqn: $target_fqn})
		OPTIONAL MATCH (pkg:Package)-[:CONTAINS]->(caller)
		RETURN caller.fqn  AS caller_fqn,
		       caller.name AS caller_name,
		       caller.file AS file,
		       r.line      AS call_line,
		       pkg.name    AS package
		ORDER BY pkg.name`

	return t.runCypher(ctx, cypher, map[string]any{"target_fqn": args.TargetFQN})
}
