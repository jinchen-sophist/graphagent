package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/yourorg/graphagent/store"
)

// findFunctionArgs are the input parameters for the find_function tool.
type findFunctionArgs struct {
	// Name is a full-text search query (function name, FQN, or signature fragment).
	Name string `json:"name"`
}

// FindFunctionTool implements tool.InvokableTool.
// It performs a full-text search on the Function graph nodes and returns
// the top-scoring candidates ordered by relevance.
type FindFunctionTool struct {
	BaseTool
}

// NewFindFunctionTool constructs a FindFunctionTool backed by the given client.
func NewFindFunctionTool(client *store.Client) *FindFunctionTool {
	return &FindFunctionTool{BaseTool: newBaseTool(client)}
}

// Ensure FindFunctionTool satisfies the InvokableTool interface at compile time.
var _ tool.InvokableTool = (*FindFunctionTool)(nil)

// Info returns the tool metadata used by the LLM for intent recognition.
func (t *FindFunctionTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "find_function",
		Desc: "通过名称、全限定名或签名关键词在代码库中搜索函数，返回最多5个匹配候选项（含分数）。" +
			"在进行影响分析之前，先用此工具确认函数的全限定名（fqn）。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"name": {
				Type:     schema.String,
				Desc:     "搜索词，可以是函数短名、方法名、包路径片段或签名关键词",
				Required: true,
			},
		}),
	}, nil
}

// InvokableRun executes the full-text search and returns a JSON array of candidates.
// Each element has: fqn, name, file, signature, score.
func (t *FindFunctionTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args findFunctionArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("find_function: parse arguments: %w", err)
	}
	if args.Name == "" {
		return `{"error": "name is required"}`, nil
	}

	const cypher = `
		CALL db.index.fulltext.queryNodes('func_search', $name)
		YIELD node, score WHERE score > 0.5
		RETURN node.fqn       AS fqn,
		       node.name      AS name,
		       node.file      AS file,
		       node.signature AS signature,
		       score
		ORDER BY score DESC LIMIT 5`

	return t.runCypher(ctx, cypher, map[string]any{"name": args.Name})
}
