# Issue #3 会话导航验收

沿用 [工具回合的环境准备](../read-file/AGENTS.md#运行)。在 WSL Ubuntu 24.04 的仓库根目录，把 `argod` 和 CLI 编译到同一个临时目录。记录输出的 `argod` 绝对路径。

```sh
argo_e2e_dir=$(mktemp -d /var/tmp/argo-e2e-XXXXXXXX)
go build -o "$argo_e2e_dir/" ./src/cmd/argod ./src/cmd/argo
printf '%s\n' "$argo_e2e_dir/argod"
```

在 Windows PowerShell 的仓库根目录执行以下命令。把示例路径替换成上一步的输出。每次执行都会启动真实的 Go 服务、固定模型、Vite 和浏览器，并使用独立的临时会话目录。

```powershell
$argod = "/var/tmp/argo-e2e-示例/argod"
$env:ARGO_TEST_BROWSER = "chrome"
node --experimental-strip-types web/e2e/mock-model-cases/navigation/check.mts $argod
$env:ARGO_TEST_BROWSER = "edge"
node --experimental-strip-types web/e2e/mock-model-cases/navigation/check.mts $argod
Remove-Item Env:ARGO_TEST_BROWSER
```

## 操作与通过条件

脚本用 CLI 创建 A，Web 创建 B。固定模型收到「分段回复」后，等检查脚本在 B 写好草稿才发送第二段，等脚本再次切到 B 才结束回合。两次执行均须退出码为 0，并通过以下检查。

| 操作 | 通过条件 |
| --- | --- |
| 从侧栏选中 A 并改名，切到 B，后退、前进，再直达 A 的 URL。 | 选中项、会话标题、标签页标题、地址和对话内容一致，直达时仍为新名称。 |
| A 收到首段后切到 B 写草稿。模型发出第二段后切回 A，在回合结束前再改名。 | A 仍在接收回复且显示两段正文。B 只有自己的消息，草稿可以续写。A 在后台完成，刷新后新名称保留，B 的草稿清空。 |
| CLI 重开 A，查看 Web 续写的内容并发送新消息。Web 从 B 切回空闲的 A。 | CLI 选中同一 ID 并回显已保存回复。Web 先显示缓存，再展示 CLI 新消息，迟到的旧查询不能覆盖新历史，A 的草稿保留。 |
| 在新会话首轮收流期间再新建并发送。另模拟改名响应丢失、创建请求延迟时切到 B。 | 两个新会话可独立发送。改名按 Go 的实际记录更新。延迟创建的会话出现在侧栏并完成回复，当前地址仍指向 B。 |
