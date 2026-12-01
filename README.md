# Argo

Argo 是一个用 Go 编写的命令行编程助手。`argo` 在终端接收输入并显示流式回复。`argod` 调用模型、审批和执行工具，并在本地保存会话。

## 快速开始

需要 Go 1.25 或更新版本，以及一个支持 OpenAI Chat Completions 流式接口的模型。

### 1. 构建

在 Argo 仓库根目录运行以下命令，将客户端和服务端构建到 `bin/`。

```sh
go build -o bin/ ./src/cmd/argo ./src/cmd/argod
```

### 2. 配置

在 `~/.argo/` 下创建两个文件。Windows 上对应 `%USERPROFILE%\.argo\`。

**`server.json`**

```json
{
  "addr": "127.0.0.1:4090"
}
```

**`agent.json`**

```json
{
  "sight": {
    "default_model": "your-model-id",
    "providers": {
      "my-provider": {
        "protocol": "openai-completions",
        "base_url": "https://api.example.com",
        "api_key": "your-api-key",
        "models": {
          "your-model-id": true
        }
      }
    }
  }
}
```

用实际的服务地址、密钥和模型 ID 替换占位值。两处模型 ID 要一致。Argo 会在 `base_url` 后拼接 `/v1/chat/completions`。

#### 默认工具审批规则

配好模型后，在仓库根目录运行一次。

```sh
go run ./scripts/init-board
```

脚本会在 `~/.argo/agent.json` 缺少 `board` 时填入默认规则，并保留其他配置项。已有 `board` 时，脚本会跳过。要更新已有规则，把模板中选定的条目合并到 `board.iron` 或 `board.cord`。Argo 在下一次收到消息时读取更新后的配置。[默认规则模板](scripts/init-board/board.defaults.json)

每条规则用 `hand` 指定工具、`pattern` 指定匹配条件、`action` 指定动作。动作可以是 `deny`（拒绝）、`ask`（询问）或 `approve`（放行）。先匹配 `iron`，再匹配 `cord`，每组按顺序取第一个命中。没有规则命中时，Argo 检查已有许可，再决定是否询问。

模板覆盖旧规则中的部分命令、关键路径和敏感文件读取。当前 `pattern` 匹配原始参数 JSON 文本，空格和转义会影响命中。按 URL 主机名等字段完整迁移旧规则，需要 Board 支持对解析后的参数匹配。

### 3. 启动

先在一个终端启动服务端，再开一个终端启动客户端。

| | Windows PowerShell | macOS / Linux |
|---|---|---|
| 启动服务端 | `.\bin\argod.exe` | `./bin/argod` |
| 连接客户端 | `.\bin\argo.exe -addr 127.0.0.1:4090` | `./bin/argo -addr 127.0.0.1:4090` |

进入 CLI 后，输入「请直接回复 OK」，确认终端能收到模型回复。

## 会话与工具

没有会话时，CLI 会自动新建一个。已有会话时，输入序号可以继续，输入 `/new` 可以新建。输入 `/quit` 退出。

内置工具包括读文件（`read`）、搜索文件（`grep`）、写文件（`write`）、执行命令（`bash`）和获取网页内容（`web_fetch`）。工具的相对路径以 `argod` 的工作目录为准。要操作其他项目，可以进入该项目目录，再用绝对路径启动 `argod`。

出现工具审批提示时，输入 `a` 批准或 `d` 拒绝这批调用。获准的工具执行后，Argo 会把结果交回模型，继续当前回合。

## 配置与数据

| 位置 | 用途 |
|---|---|
| `~/.argo/server.json` | `argod` 启动时读取，配置监听地址和日志。日志默认写到服务端工作目录下的 `logs/`，可通过 `log.dir` 修改。 |
| `~/.argo/agent.json` | 每次收到 `POST /prompt` 时读取。`sight` 配置模型，`board` 配置工具审批规则。切换模型时，更新 `sight.default_model` 并在对应提供商的 `models` 中启用该模型。 |
| `~/.argo/voyages/` | 默认会话目录。设置 `ARGO_HOME` 可以指定会话、用户级技能和用户指令 `ARGO.md` 的存放目录。 |

## 架构

```text
argo（CLI）
  │ HTTP 请求 / SSE 事件
argod（server）
  │ /prompt、/voyage/*
voyage（会话管理与回合状态机）
  ├─ sight         LLM 调用
  ├─ board         工具审批
  ├─ deck          工具执行
  ├─ vault         消息日志
  └─ press / lore  历史摘要与技能发现
```

`argod` 通过 `/voyage/*` 提供会话的创建、列表、历史读取、重命名和删除。`POST /prompt` 接收用户输入或审批决定，按会话 ID 载入记录，再以 SSE 返回回合事件。

| 模块 | 职责 |
|---|---|
| `sight` | 调用模型接口，将流式响应解析成文本增量和工具调用事件。 |
| `board` | 根据审批规则决定放行、拒绝或询问用户。 |
| `deck` | 注册、查找和执行内置工具，并截断过长的工具输出。 |
| `voyage` / `vault` | `voyage` 将会话名称、创建时间和最后活跃时间保存在 `voyage.json`，通过 `vault` 读写 `journal.jsonl` 中的消息和工具调用记录。 |
| `press` / `lore` | `press` 在上下文达到阈值时调用模型生成历史摘要。`lore` 发现用户级和项目级技能，为系统提示提供技能名称和描述。 |

### 回合状态机

`voyage` 在服务端驱动一轮对话。六个状态的主要路径如下。

```text
普通回复   PhaseSight → PhaseDock
工具放行   PhaseSight → PhaseRead → PhaseHeave → PhaseSight
人工审批   PhaseRead  → PhaseSteer → PhaseCall
```

- **普通回复** `PhaseSight` 调用模型并转发流式回复。没有工具调用时，进入 `PhaseDock` 保存记录并结束回合。
- **工具放行** `PhaseRead` 通过 `board` 检查工具调用。在无需等待人工审批时，`PhaseHeave` 通过 `deck` 执行获准的调用，随后回到 `PhaseSight`。
- **人工审批** `PhaseSteer` 检查是否还有待审批项。有的话，`PhaseCall` 先写入待审批记录，再发出 `ask` 并结束当前 SSE 流。服务端收到带审批决定的新 `POST /prompt` 后，从消息日志恢复工具调用，回到 `PhaseSteer`。决定齐全后，有获准的调用就进入 `PhaseHeave`，全部拒绝就回到 `PhaseSight`。
