package tools

import (
	"github.com/cloudwego/eino/components/tool"
	"github.com/yourorg/graphagent/store"
)

// BuildTools constructs the full list of InvokableTool instances that the agent will use.
// All tools share the same Neo4j client.
func BuildTools(client *store.Client) []tool.InvokableTool {
	return []tool.InvokableTool{
		NewFindFunctionTool(client),
		NewImpactAnalysisTool(client),
		NewDirectCallersTool(client),
		NewCallPathTool(client),
	}
}
