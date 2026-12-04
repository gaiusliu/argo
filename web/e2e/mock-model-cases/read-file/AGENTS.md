# 读文件工具回合

用 `check.mts` 自动验收浏览器。它会启动同目录的 `start-argod-read-file.ts`、真实 `argod`、Vite 和 Chrome。手工验收时，按 [工具回合验收](../../tool-turn.md) 操作。

## 运行

Windows 和 WSL 都使用 Node.js 22.12 或以上版本。Windows 安装 Chrome 和 npm，WSL 安装 Go 1.25 或以上版本。

1. 在 WSL 的 Ubuntu 24.04 中，从仓库根目录构建 Linux 版 `argod`，记下输出路径。

   ```sh
   argo_e2e_dir=$(mktemp -d)
   go build -o "$argo_e2e_dir/argod" ./src/cmd/argod
   printf '%s\n' "$argo_e2e_dir/argod"
   ```

2. 在 Windows PowerShell 中，从仓库根目录安装 Web 依赖并执行检查。把示例中的 `argod` 路径替换为上一步打印的 WSL 路径。

   ```powershell
   npm --prefix web ci
   node --experimental-strip-types web/e2e/mock-model-cases/read-file/check.mts /tmp/示例目录/argod
   ```

3. 以退出码 `0` 和 `PASS Chrome tool turn` 为通过条件。

## 模型和检查的约定

- 模型检查 `fixture_read` 调用的工具名、参数和真实文件内容。浏览器检查用历史中的工具结果核对正文。
- 模型发出「我会读取测试文件。」后暂停 1.2 秒，再发工具调用。浏览器看到这段提示后检查发送按钮仍禁用。
- 最终回复先显示「文件里的内容是」，然后接上实际内容。SSE 以 `done` 收尾，历史返回相同的 `TurnID` 和 `idle`。
- 重读历史后及刷新后，工具结果和最终正文各显示一次，网页上的工具结果与历史记录逐字一致。
