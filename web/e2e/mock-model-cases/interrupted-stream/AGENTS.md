# 模型断流后恢复

按 [浏览器验收准备](../read-file/AGENTS.md#运行) 在 WSL 编译 `argod`，并在 Windows 安装 Web 依赖。随后从仓库根目录运行下列命令，把示例路径替换为实际的 WSL `argod` 路径。

```powershell
node --experimental-strip-types web/e2e/mock-model-cases/interrupted-stream/check.mts /tmp/示例目录/argod
```

模型对「测试模型断流」发一段正文就关闭响应，下一条消息正常分段回复。检查页面先提示「结果待确认」，刷新后恢复一份截断正文，并能在原会话发送消息、完成回合 `2`。以退出码 `0` 和 `PASS Chrome interrupted stream` 为通过条件。
