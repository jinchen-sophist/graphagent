# Go CallGraph × Neo4j — 变更影响分析 Agent

> 输入一个函数名，Agent 自动分析所有受影响的上游调用链，给出分层风险评级和测试建议。

## 目录

- [场景说明](#场景说明)
- [系统架构](#系统架构)
- [项目结构](#项目结构)
- [Neo4j 图 Schema](#neo4j-图-schema)
- [Agent Tools 与 Cypher](#agent-tools-与-cypher)
- [eino 框架集成](#eino-框架集成)
- [快速开始](#快速开始)
- [CallGraph 数据格式](#callgraph-数据格式)
- [配置参考](#配置参考)
- [交互示例](#交互示例)
- [扩展方向](#扩展方向)

---

## 场景说明

开发者在 Code Review 或提 PR 时，常常需要回答：

> "我改了 `pkg/auth.ValidateToken`，会影响到哪些 HTTP Handler？需要关注什么？"

纯粹的 Cypher 查询能找到受影响节点，但开发者真正需要的是"人话总结"——按业务层级归类、识别高风险路径、给出可执行的测试建议。这是 LLM 擅长、规则系统做不到的。

**Agent 做的三件事：**

1. 理解自然语言，用 `find_function` 工具定位图中的目标函数节点
2. 用 `impact_analysis` 反向遍历调用链，找出所有受影响的上游函数
3. 用 LLM 按模块分组、标注影响等级、给出测试建议

---

## 系统架构

```
┌────────────────────────────────────────────────────────┐
│                     graphagent 系统                     │
│                                                        │
│  ┌──────────────┐                                      │
│  │  Module A    │  ← 定义导入数据格式（stub）            │
│  │  callgraph/  │──┐                                   │
│  │  types.go    │  │                                   │
│  └──────────────┘  │  ┌────────────────┐               │
│                     └─▶│   Module B     │               │
│                        │   store/       │               │
│                        │   Neo4j 图库    │               │
│                        │   + 索引        │               │
│                        └───────┬────────┘               │
│                                │                        │
│                                ▼                        │
│  ┌─────────────┐   ┌──────────────────┐   ┌──────────┐ │
│  │  用户输入    │──▶│    Module C      │──▶│ Module D │ │
│  │ (自然语言)   │   │    agent/ +      │   │ LLM 合成  │ │
│  └─────────────┘   │    tools/        │   │ 答案      │ │
│                     │  · 实体识别      │   └──────────┘ │
│                     │  · 工具选择      │                 │
│                     │  · Cypher 执行   │                 │
│                     └──────────────────┘                │
└────────────────────────────────────────────────────────┘

Module A = callgraph/types.go（数据格式定义）
Module B = store/ + loader/（Neo4j 存储层）
Module C = tools/ + agent/（eino ReAct 编排核心）
Module D = agent/agent.go 内的 claude.NewChatModel（薄 LLM 层）
```

**数据流：**

```
Go 静态分析工具
      │  生成 callgraph.json
      ▼
graphagent load -file callgraph.json
      │  batch MERGE
      ▼
   Neo4j 图库
      │  Cypher 查询（4 个 Tools）
      ▼
eino ReAct Agent ←──────── 用户自然语言输入
      │  工具调用循环
      ▼
Claude LLM 合成答案
      │
      ▼
  影响分析报告（分组 + 评级 + 建议）
```

---

## 项目结构

```
graphagent/
├── go.mod                    # 模块依赖
├── cmd/
│   └── main.go               # CLI 入口：load / query 两个子命令
├── config/
│   └── config.go             # 环境变量配置（Neo4j + LLM）
├── callgraph/
│   └── types.go              # Module A：CallGraph 导入数据格式定义（stub）
├── store/
│   ├── client.go             # Neo4j 客户端封装（RunQuery / RunWrite / QueryToJSON）
│   └── schema.go             # Schema 初始化：唯一约束 + 全文索引（幂等）
├── loader/
│   └── loader.go             # 从 JSON 文件批量 MERGE 导入（500条/批）
├── tools/
│   ├── base.go               # BaseTool：共享 Neo4j 客户端 + runCypher helper
│   ├── find_function.go      # Tool 1：全文搜索候选函数
│   ├── impact_analysis.go    # Tool 2：反向调用链遍历（核心）
│   ├── direct_callers.go     # Tool 3：单层直接调用者
│   ├── call_path.go          # Tool 4：两函数间最短路径
│   └── registry.go           # BuildTools()：组装工具列表
└── agent/
    └── agent.go              # eino ReAct Agent：模型配置 + 系统 Prompt + 运行循环
```

---

## Neo4j 图 Schema

### 节点类型

| 标签 | 唯一键 | 主要属性 |
|------|--------|---------|
| `Function` | `fqn` | `name`, `receiver`, `file`, `line_start`, `line_end`, `signature`, `exported`, `is_test` |
| `Package` | `path` | `name`, `dir` |

**`Function.fqn` 示例：**
```
github.com/yourorg/project/pkg/auth.(*TokenService).ValidateToken
```

### 关系类型

| 关系 | 方向 | 属性 |
|------|------|------|
| `CONTAINS` | `Package → Function` | — |
| `CALLS` | `Function → Function` | `line`（调用发生的行号） |

### 索引与约束

```cypher
-- 唯一性约束（自动建立 backing index）
CREATE CONSTRAINT unique_function_fqn IF NOT EXISTS
  FOR (f:Function) REQUIRE f.fqn IS UNIQUE;

CREATE CONSTRAINT unique_package_path IF NOT EXISTS
  FOR (p:Package) REQUIRE p.path IS UNIQUE;

-- 全文索引（支持 find_function 模糊搜索）
CREATE FULLTEXT INDEX func_search IF NOT EXISTS
  FOR (f:Function) ON EACH [f.name, f.fqn, f.signature];
```

索引通过 `store.InitSchema()` 自动创建，使用 `IF NOT EXISTS` 保证幂等——可在每次启动时安全执行。

---

## Agent Tools 与 Cypher

Agent 拥有 4 个 Tool，全部基于预定义 Cypher 模板（非 Text2Cypher）。预定义模板保证 100% 正确执行，不依赖 LLM 生成 Cypher。

### Tool 1：`find_function` — 模糊查找函数

用户输入的函数名可能不精确，LLM 会先调用此 Tool 将自然语言名称映射到图中的真实 `fqn`。

```cypher
CALL db.index.fulltext.queryNodes('func_search', $name)
YIELD node, score
WHERE score > 0.5
RETURN node.fqn       AS fqn,
       node.name      AS name,
       node.file      AS file,
       node.signature AS signature,
       score
ORDER BY score DESC LIMIT 5
```

**输入：** `name`（函数名片段）
**输出：** 最多 5 个候选函数，按相关度排序

---

### Tool 2：`impact_analysis` — 上游影响分析（核心）

从目标函数出发，反向遍历 `CALLS` 关系，找出所有（间接）调用它的上层函数。

```cypher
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
ORDER BY depth, pkg.name
```

**输入：** `target_fqn`（目标函数全限定名）、`max_depth`（最大遍历深度，1–10，默认 3）
**输出：** 所有受影响的上游函数，含调用深度和完整调用链路径

---

### Tool 3：`direct_callers` — 直接调用者（轻量版）

只查一层直接调用者，用于快速预览。

```cypher
MATCH (caller:Function)-[r:CALLS]->(target:Function {fqn: $target_fqn})
OPTIONAL MATCH (pkg:Package)-[:CONTAINS]->(caller)
RETURN caller.fqn  AS caller_fqn,
       caller.name AS caller_name,
       caller.file AS file,
       r.line      AS call_line,
       pkg.name    AS package
ORDER BY pkg.name
```

**输入：** `target_fqn`
**输出：** 直接调用者列表，含调用行号

---

### Tool 4：`call_path` — 调用路径查询

查找函数 A 到函数 B 之间的最短调用路径。

```cypher
MATCH path = shortestPath(
  (a:Function {fqn: $from_fqn})-[:CALLS*..10]->(b:Function {fqn: $to_fqn})
)
RETURN [n IN nodes(path) | n.fqn] AS path,
       length(path) AS hops
```

**输入：** `from_fqn`、`to_fqn`
**输出：** 最短调用路径（节点 fqn 列表）和跳数

---

## eino 框架集成

### 核心依赖

```
github.com/cloudwego/eino                          — 核心框架（Tool 接口、ReAct Agent、Schema）
github.com/cloudwego/eino-ext/components/model/claude — Claude 模型适配器
```

### Tool 接口实现

每个 Tool 实现 `tool.InvokableTool` 接口：

```go
// tool.InvokableTool 接口（来自 eino）
type InvokableTool interface {
    Info(ctx context.Context) (*schema.ToolInfo, error)
    InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error)
}
```

以 `ImpactAnalysisTool` 为例：

```go
func (t *ImpactAnalysisTool) Info(_ context.Context) (*schema.ToolInfo, error) {
    return &schema.ToolInfo{
        Name: "impact_analysis",
        Desc: "对指定函数进行变更影响分析...",
        ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
            "target_fqn": {Type: schema.String,  Required: true, Desc: "目标函数全限定名"},
            "max_depth":  {Type: schema.Integer, Required: true, Desc: "最大遍历深度"},
        }),
    }, nil
}

func (t *ImpactAnalysisTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
    var args impactAnalysisArgs
    json.Unmarshal([]byte(argumentsInJSON), &args)
    return t.runCypher(ctx, impactCypher, map[string]any{
        "target_fqn": args.TargetFQN,
        "max_depth":  args.MaxDepth,
    })
}
```

所有 Tool 共享 `BaseTool`，其中 `runCypher` 将数据库错误转为 JSON 错误对象返回给 LLM，而非 Go error——让 LLM 能读懂并自行决策是否重试。

### ReAct Agent 组装

```go
// agent/agent.go
chatModel, _ := claude.NewChatModel(ctx, &claude.Config{
    APIKey:    cfg.LLM.APIKey,
    Model:     cfg.LLM.Model,       // e.g. "claude-sonnet-4-6"
    MaxTokens: cfg.LLM.MaxTokens,
})

reactAgent, _ := react.NewAgent(ctx, &react.AgentConfig{
    ToolCallingModel: chatModel,
    ToolsConfig: compose.ToolsNodeConfig{
        Tools: baseTools,           // 4 个 Neo4j 工具
    },
    MessageModifier:       react.NewPersonaModifier(systemPrompt),
    MaxStep:               20,
    StreamToolCallChecker: claudeStreamToolCallChecker,
})
```

### Claude 流式响应特殊处理

Claude 在 streaming 模式下会**先输出文本、后输出 tool call**。eino 默认的 `StreamToolCallChecker` 只检查第一个 chunk，导致永远检测不到 tool call，Agent 陷入纯文本输出。

`agent.go` 中实现了自定义 checker 解决此问题：

```go
// claudeStreamToolCallChecker 消费所有 chunk，只要有任意一个含 tool call 就返回 true
func claudeStreamToolCallChecker(_ context.Context, sr *schema.StreamReader[*schema.Message]) (bool, error) {
    defer sr.Close()
    for {
        msg, err := sr.Recv()
        if err == io.EOF { break }
        if err != nil   { return false, err }
        if len(msg.ToolCalls) > 0 { return true, nil }
    }
    return false, nil
}
```

### Agent 运行循环

eino ReAct Agent 内部实现了完整的 LLM ↔ Tool 循环：

```
用户输入
   │
   ▼
Claude (with tools) ──── 决定调用哪个 Tool ────▶ Tool 执行（Cypher 查询）
   ▲                                                      │
   └──────────────── Tool 结果回传到对话上下文 ◀────────────┘
   │
   │ 当 LLM 决定不再调用 Tool
   ▼
最终答案（分组 + 评级 + 建议）
```

最大循环步数为 20（`MaxStep: 20`），防止无限循环。

---

## 快速开始

### 前置条件

- Go 1.22+
- Neo4j 5.x（本地或远程）
- Anthropic API Key

### 1. 克隆并构建

```bash
git clone https://github.com/yourorg/graphagent
cd graphagent
go build -o graphagent ./cmd
```

### 2. 配置环境变量

```bash
export NEO4J_URI=bolt://localhost:7687   # 默认值，可省略
export NEO4J_USER=neo4j                  # 默认值，可省略
export NEO4J_PASSWORD=your_password      # 必填

export ANTHROPIC_API_KEY=sk-ant-xxx      # 必填（query 子命令）
export LLM_MODEL=claude-sonnet-4-6       # 默认值，可省略
```

### 3. 准备 CallGraph 数据

使用你的 Go 静态分析工具（如基于 `golang.org/x/tools/go/callgraph` 的工具）分析目标项目，输出符合[数据格式](#callgraph-数据格式)的 JSON 文件。

### 4. 导入数据

```bash
# 初始化 Schema（幂等）并导入 CallGraph 数据
./graphagent load -file callgraph.json
```

输出示例：
```
2026/03/13 10:00:00 applying schema: unique_function_fqn
2026/03/13 10:00:00 applying schema: unique_package_path
2026/03/13 10:00:00 applying schema: func_search
2026/03/13 10:00:00 loading callgraph.json…
2026/03/13 10:00:00 loaded callgraph: 42 packages, 1283 functions, 4721 call edges
2026/03/13 10:00:01   wrote packages: 42 / 42
2026/03/13 10:00:02   wrote functions: 1283 / 1283
2026/03/13 10:00:03   wrote CONTAINS edges: 1283 / 1283
2026/03/13 10:00:05   wrote CALLS edges: 4721 / 4721
2026/03/13 10:00:05 import complete
```

### 5. 运行 Agent

**单次查询：**
```bash
./graphagent query -q "我要修改 ValidateToken 函数，会影响哪些服务？"
```

**交互模式（逐行输入）：**
```bash
./graphagent query
```

---

## CallGraph 数据格式

导入文件为 JSON，对应 `callgraph/types.go` 中定义的结构：

```json
{
  "packages": [
    {
      "path": "github.com/yourorg/project/pkg/auth",
      "name": "auth",
      "dir":  "/home/user/project/pkg/auth"
    }
  ],
  "functions": [
    {
      "fqn":        "github.com/yourorg/project/pkg/auth.(*TokenService).ValidateToken",
      "name":       "ValidateToken",
      "package":    "github.com/yourorg/project/pkg/auth",
      "receiver":   "*TokenService",
      "file":       "pkg/auth/token.go",
      "line_start": 45,
      "line_end":   82,
      "signature":  "func (s *TokenService) ValidateToken(token string) (bool, error)",
      "exported":   true,
      "is_test":    false
    }
  ],
  "calls": [
    {
      "caller_fqn": "github.com/yourorg/project/api/handler.(*AuthHandler).Login",
      "callee_fqn": "github.com/yourorg/project/pkg/auth.(*TokenService).ValidateToken",
      "line":       67
    }
  ]
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `packages[].path` | string | 完整 import 路径，作为唯一键 |
| `functions[].fqn` | string | 全限定名，作为图节点唯一键 |
| `functions[].package` | string | 所属包的 import 路径，用于建 CONTAINS 边 |
| `functions[].receiver` | string | 方法接收者类型，普通函数为空字符串 |
| `calls[].line` | int | 调用发生的行号，存储在 CALLS 边上 |

---

## 配置参考

所有配置通过环境变量读取（`config/config.go`）：

| 环境变量 | 默认值 | 说明 |
|----------|--------|------|
| `NEO4J_URI` | `bolt://localhost:7687` | Neo4j Bolt 连接地址 |
| `NEO4J_USER` | `neo4j` | Neo4j 用户名 |
| `NEO4J_PASSWORD` | 无（必填） | Neo4j 密码 |
| `ANTHROPIC_API_KEY` | 无（query 必填） | Anthropic API Key |
| `LLM_MODEL` | `claude-sonnet-4-6` | Claude 模型 ID |

---

## 交互示例

```
变更影响分析助手（输入问题后按 Enter，Ctrl-D 退出）
--------------------------------------------------

> 我要修改 pkg/auth 里的 ValidateToken 函数，加一个 token 过期时间的校验，会影响哪些地方？

[Agent 内部调用：find_function("ValidateToken")]
[Agent 内部调用：impact_analysis("pkg/auth.(*TokenService).ValidateToken", 5)]

分析了 ValidateToken 的上游调用链（共 3 层、12 个调用者），影响范围如下：

🔴 高风险 — HTTP 层（直接暴露给用户）
├── api/handler.(*AuthHandler).Login          (api/handler/auth.go:45)
├── api/handler.(*AuthHandler).RefreshToken   (api/handler/auth.go:112)
└── api/middleware.AuthMiddleware             (api/middleware/auth.go:23)
    └── 该中间件被 18 个路由使用

🟡 中风险 — Service 层
├── service/user.(*UserService).GetProfile
└── service/order.(*OrderService).PlaceOrder

🟢 低风险 — 内部工具
└── internal/admin.(*AdminTool).BatchVerify（仅内部使用）

建议：
1. 重点回归 AuthMiddleware —— 它是网关级函数，影响面最大
2. Login 和 RefreshToken Handler 需要补充过期 token 的测试用例
3. OrderService.PlaceOrder 是付款链路，建议做端到端测试
```

---

## 扩展方向

### Phase 1：能力增强

- 新增 `dead_code` Tool：查找未被任何函数调用的导出函数
- Schema 扩展：加入 `Interface` 节点和 `IMPLEMENTS` 关系，处理 Go 接口动态分发
- 向量嵌入：对函数签名生成 embedding，支持"处理 JWT 的那个函数"这类语义搜索

### Phase 2：工程化

- **增量更新**：Git commit hook 触发 CallGraph 重新分析，只更新变更的包
- **CI 集成**：GitHub Action 在 PR 提交时自动分析变更函数并在 PR 评论中附上影响报告
- **可观测性**：记录每次查询的 Tool 调用链、耗时、Token 用量

### Phase 3：高级特性

- **Text2Cypher**：允许 LLM 直接生成 Cypher，支持任意自然语言图查询（需只读用户 + Cypher 白名单）
- **MCP Server**：封装为 MCP Server，可被 Claude Desktop、Cursor 等 AI 客户端直接调用
- **多仓库支持**：微服务场景下跨仓库的调用链分析
