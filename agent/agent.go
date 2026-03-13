// Package agent provides the ReAct agent orchestration layer (Module C).
// It wires together the Claude language model, the graph-query tools, and the
// eino ReAct loop to deliver conversational change-impact analysis.
package agent

import (
	"context"
	"fmt"
	"io"

	"github.com/cloudwego/eino-ext/components/model/claude"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
	"github.com/yourorg/graphagent/config"
)

// systemPrompt is prepended to every conversation to instruct the agent on its
// role, workflow, and output format.
const systemPrompt = `你是一个 Go 代码库的变更影响分析助手。

工作流程：
1. 先用 find_function 定位用户提到的函数，确认其全限定名（fqn）。
2. 用 impact_analysis 分析影响范围（默认深度 3~5）。
3. 如需了解直接调用方，用 direct_callers；如需查看两函数间的调用路径，用 call_path。
4. 将结果按包/模块分组，标注风险等级：
   - 高风险：HTTP 层、中间件、路由
   - 中风险：Service 层、业务逻辑
   - 低风险：内部工具函数、测试辅助函数
5. 给出具体的测试建议（单元测试、集成测试、回归测试范围）。

回答时使用中文，结构清晰，分点说明。`

// Agent wraps the eino ReAct agent and exposes a simple Generate interface.
type Agent struct {
	reactAgent *react.Agent
}

// New creates a new Agent instance.
// It instantiates the Claude model (Module D), registers all tools, and
// compiles the ReAct graph.
func New(ctx context.Context, cfg *config.Config, tools []tool.InvokableTool) (*Agent, error) {
	// -- Module D: LLM model setup via eino-ext/claude --
	chatModel, err := claude.NewChatModel(ctx, &claude.Config{
		APIKey:    cfg.LLM.APIKey,
		Model:     cfg.LLM.Model,
		MaxTokens: cfg.LLM.MaxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("create claude model: %w", err)
	}

	// Convert []tool.InvokableTool to []tool.BaseTool for ToolsNodeConfig.
	baseTools := make([]tool.BaseTool, len(tools))
	for i, t := range tools {
		baseTools[i] = t
	}

	// messageModifier prepends the system prompt before every model call.
	messageModifier := react.NewPersonaModifier(systemPrompt)

	// Build the ReAct agent.
	// Note: Claude outputs text before tool calls in streaming mode, so we provide
	// a StreamToolCallChecker that reads all chunks and checks if any contain tool calls.
	reactAgt, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: chatModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: baseTools,
		},
		MessageModifier:       messageModifier,
		MaxStep:               20,
		StreamToolCallChecker: claudeStreamToolCallChecker,
	})
	if err != nil {
		return nil, fmt.Errorf("create react agent: %w", err)
	}

	return &Agent{reactAgent: reactAgt}, nil
}

// Generate sends a user message to the agent and returns the final response.
// It runs the full ReAct loop (tool calls + LLM synthesis) synchronously.
func (a *Agent) Generate(ctx context.Context, userMessage string) (string, error) {
	input := []*schema.Message{
		{Role: schema.User, Content: userMessage},
	}

	resp, err := a.reactAgent.Generate(ctx, input)
	if err != nil {
		return "", fmt.Errorf("agent generate: %w", err)
	}
	return resp.Content, nil
}

// claudeStreamToolCallChecker is a StreamToolCallChecker tailored for Claude.
// Claude's streaming responses contain text content first and tool calls later,
// so we must consume all chunks before deciding whether tool calls are present.
// The default eino checker only inspects the first chunk and therefore always
// sees text, never routing to the tools node.
func claudeStreamToolCallChecker(_ context.Context, sr *schema.StreamReader[*schema.Message]) (bool, error) {
	defer sr.Close()

	for {
		msg, err := sr.Recv()
		if err != nil {
			if err == io.EOF {
				break
			}
			return false, err
		}
		if len(msg.ToolCalls) > 0 {
			return true, nil
		}
	}
	return false, nil
}
