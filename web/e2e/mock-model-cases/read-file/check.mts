import assert from "node:assert/strict";
import { runBrowserCheck } from "../../run-browser-check.ts";
import type { TurnEvent, VoyageHistory } from "../../../src/api.ts";

await runBrowserCheck(new URL("./start-argod-read-file.ts", import.meta.url), async (page) => {
  assert.equal(await page.locator(".message").count(), 0);
  const send = page.getByRole("button", { name: "发送" });
  const input = page.getByLabel("消息");
  const prompt = page.waitForResponse((res) => res.url().endsWith("/prompt"));
  const reloadedHistory = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));

  await input.fill("读取 fixture.txt 并复述内容");
  await send.click();
  await page.waitForURL("**/voyages/*");
  await page.getByText("我会读取测试文件。", { exact: true }).waitFor();
  await input.fill("准备下一条消息");
  assert.equal(await send.isDisabled(), true);
  await page.getByText("文件里的内容是", { exact: true }).waitFor({ timeout: 5000 });

  const stream: TurnEvent[] = (await (await prompt).text()).split("\n").filter((line) => line.startsWith("data: "))
    .map((line) => JSON.parse(line.slice(6)));
  const snapshot: VoyageHistory = await (await reloadedHistory).json();
  const done = stream.at(-1);
  assert.equal(done?.Type, "done");
  assert.equal(new Set(stream.map((event) => event.TurnID)).size, 1);
  assert.equal(snapshot.turnID, done.TurnID);
  if (process.env.ARGO_TEST_SEQUENTIAL === "1") assert.equal(snapshot.turnID, "1");
  assert.equal(snapshot.turnStatus, "idle");
  await page.waitForFunction(() => document.querySelector<HTMLButtonElement>("button[type=submit]")?.disabled === false);

  const tool = snapshot.messages?.find((message) => message.Role === "tool");
  assert.equal(tool?.OmenID, "fixture_read");
  const toolContent = tool.Content;
  const value = toolContent.split("\t")[1].trim();
  assert.match(value, /^argo-fixture-/);
  const reply = `文件里的内容是 ${value}。`;
  assert.equal(snapshot.messages?.at(-1)?.Content, reply);
  const finalReply = page.getByText(reply, { exact: true });
  const toolResult = page.locator('[data-role="tool"]');

  await assertSavedResultVisible();
  await page.reload();
  await assertSavedResultVisible();
  console.log(`PASS Chrome tool turn ${snapshot.turnID}, tool ID ${tool.OmenID}, actual file ${value}`);

  async function assertSavedResultVisible() {
    await page.getByRole("heading", { name: "工具结果 · read", exact: true }).waitFor({ timeout: 3000 });
    await finalReply.waitFor();
    assert.equal(await finalReply.count(), 1);
    assert.equal(await toolResult.count(), 1);
    assert.equal(await toolResult.locator("pre").textContent(), toolContent);
  }
});
