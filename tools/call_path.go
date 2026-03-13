package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/yourorg/graphagent/store"
)

// callPathArgs are the input parameters for the call_path tool.
type callPathArgs struct {
	// FromFQN is the FQN of the starting function.
	FromFQN string `json:"from_fqn"`
	// ToFQN is the FQN of the destination function.
	ToFQN string `json:"to_fqn"`
}

// CallPathTool implements tool.InvokableTool.
// It finds the shortest call path between two functions using Neo4j's shortestPath algorithm.
type CallPathTool struct {
	BaseTool
}

// NewCallPathTool constructs a CallPathTool backed by the given client.
func NewCallPathTool(client *store.Client) *CallPathTool {
	return &CallPathTool{BaseTool: newBaseTool(client)}
}

var _ tool.InvokableTool = (*CallPathTool)(nil)

// Info returns the tool metadata used by the LLM for intent recognition.
func (t *CallPathTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "call_path",
		Desc: "查找两个函数之间的最短调用路径（最多10跳），返回路径上各函数的全限定名列表及跳数。" +
			"适合解释为什么函数A最终会调用到函数B，或验证两者是否存在调用关系。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"from_fqn": {
				Type:     schema.String,
				Desc:     "起始函数的全限定名（fqn）",
				Required: true,
			},
			"to_fqn": {
				Type:     schema.String,
				Desc:     "目标函数的全限定名（fqn）",
				Required: true,
			},
		}),
	}, nil
}

// InvokableRun runs the shortestPath Cypher query and returns a JSON object with path and hops.
// Returns {"path": [...fqns...], "hops": N} or an empty array if no path exists.
func (t *CallPathTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args callPathArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("call_path: parse arguments: %w", err)
	}
	if args.FromFQN == "" || args.ToFQN == "" {
		return `{"error": "from_fqn and to_fqn are both required"}`, nil
	}

	const cypher = `
		MATCH path = shortestPath(
		    (a:Function {fqn: $from_fqn})-[:CALLS*..10]->(b:Function {fqn: $to_fqn})
		)
		RETURN [n IN nodes(path) | n.fqn] AS path,
		       length(path)               AS hops`

	return t.runCypher(ctx, cypher, map[string]any{
		"from_fqn": args.FromFQN,
		"to_fqn":   args.ToFQN,
	})
}
