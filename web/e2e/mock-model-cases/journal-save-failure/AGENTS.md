# 历史落盘失败

按 [浏览器验收准备](../read-file/AGENTS.md#运行) 在 WSL 编译 `argod`，并在 Windows 安装 Web 依赖。随后从仓库根目录运行下列命令，把示例路径替换为实际的 WSL `argod` 路径。

```powershell
node --experimental-strip-types web/e2e/mock-model-cases/journal-save-failure/check.mts /tmp/示例目录/argod
```

模拟模型在两段回复间暂停 1.2 秒。检查脚本看到首段后，将本次临时会话的 `journal.jsonl` 改名为 `journal.jsonl.backup`，再建一个同名目录，使回合收尾时的保存失败。

以退出码 `0` 和 `PASS Chrome journal failure` 为通过条件。页面保留完整正文，显示「结果待确认」和保存错误，发送按钮保持禁用。
