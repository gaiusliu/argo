# 纯文本回合与续聊

按 [浏览器验收准备](../read-file/AGENTS.md#运行) 在 WSL 编译 `argod`，并在 Windows 安装 Web 依赖。随后从仓库根目录运行下列命令，把示例路径替换为实际的 WSL `argod` 路径。

```powershell
node --experimental-strip-types web/e2e/mock-model-cases/plain-text/check.mts /tmp/示例目录/argod
```

模型对首条消息和续聊各发两段不同文字。检查在同一个会话里完成回合 `1`、再次点发送完成回合 `2`，刷新后两条回复各显示一次。以退出码 `0` 和 `PASS Chrome plain text` 为通过条件。
