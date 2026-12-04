# Issue #2 工具回合验收

## 前置条件

- 安装 Go 1.25 或以上版本、Node.js 22.12 或以上版本及 npm。从仓库根目录执行以下命令。
- 测试程序启动真实 `argod` 和一个固定模型。它在独立临时目录写入 `fixture.txt`，打印本轮预期内容，并只放行对该文件的 `read` 调用。所有测试会话写到同一临时目录。

## 启动

在第一个终端构建并启动测试服务。下面是 Windows PowerShell 命令。

```powershell
$argoE2eBinary = Join-Path ([IO.Path]::GetTempPath()) "argod-e2e-$([Guid]::NewGuid()).exe"
go build -o $argoE2eBinary ./src/cmd/argod
node --experimental-strip-types web/e2e/mock-model-cases/read-file/start-argod-read-file.ts $argoE2eBinary
```

在 Linux、macOS 或 WSL 中，可以用下面的命令启动同一套服务。

```sh
argo_e2e_dir=$(mktemp -d)
go build -o "$argo_e2e_dir/argod" ./src/cmd/argod
node --experimental-strip-types web/e2e/mock-model-cases/read-file/start-argod-read-file.ts "$argo_e2e_dir/argod"
```

在第二个终端启动 Web。PowerShell 用下列设置指定代理地址。在 POSIX shell 中用 `export ARGO_WEB_API_TARGET=http://127.0.0.1:14090`。

```powershell
$env:ARGO_WEB_API_TARGET = "http://127.0.0.1:14090"
npm --prefix web ci
npm --prefix web run dev
```

## 操作与通过条件

| 操作 | 通过条件 |
| --- | --- |
| 在 Chrome 或 Edge 打开 Vite 打印的本机地址。点击「新建」，输入「读取 fixture.txt 并复述内容」，点击「发送」。 | 发送前对话为空。首发后地址切到 `/voyages/:id`，页面先显示「我会读取测试文件。」再收到分段到达的最终回复。回复进行时，输入下一条草稿也不能发送。 |
| 看固定模型的终端输出。在浏览器「网络」面板检查 `/prompt` 和随后的 `/voyage/resume`。 | 模型打印 `Verified fixture_read received actual file content`，并带有启动时打印的文件内容。`/prompt` 最后一个事件是 `done`。它和同一流里的其他事件具有相同 `TurnID`，`/voyage/resume` 返回相同 `turnID` 和 `turnStatus: idle`，表示会话可以继续发送。 |
| 等待网页重读历史，查看对话，再刷新同一地址。 | 历史确认后可以发送下一条。最终正文复述了实际文件内容，「工具结果 · read」显示带行号的同一份内容。重读和刷新后，最终正文与工具结果都各显示一次。 |

验收后用 Ctrl+C 停止两个终端的服务。测试会话和文件在第一个终端打印的 `Test workspace` 目录中，可独立清理。
