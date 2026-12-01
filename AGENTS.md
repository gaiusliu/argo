# Argo 项目指令

## Git 提交消息

- 使用 Conventional Commits。标题格式为 `type(scope): 中文描述`，`type` 和 `scope` 用小写英文。
- 按提交目的选择 `type`。新增功能用 `feat`，修复缺陷用 `fix`，内部重构用 `refactor`，文档改动用 `docs`，仓库维护用 `chore`。
- `scope` 用实际涉及的模块名，例如 `voyage` 或 `sight`。仓库级改动用 `repo`。
- 标题写明动作和对象。需要交代原因或影响时，空一行再写正文。

```text
chore(repo): 删除 src2/ 和 src_old/

当前后端和 CLI 的源码都在 src/。移除两套历史实现，
避免后续修复落到旧代码上。
```
