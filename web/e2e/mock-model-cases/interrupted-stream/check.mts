import assert from "node:assert/strict";
import { runBrowserCheck } from "../../run-browser-check.ts";
import type { VoyageHistory } from "../../../src/api.ts";

await runBrowserCheck(new URL("./start-argod-interrupted-stream.ts", import.meta.url), async (page) => {
  const send = page.getByRole("button", { name: "发送" });
  const input = page.getByLabel("消息");
  const partialText = "中断前已收到的正文。";
  const partial = page.getByText(partialText, { exact: true });
  await input.fill("测试模型断流");
  await send.click();
  await page.waitForURL("**/voyages/*");
  const voyageURL = page.url();
  await partial.waitFor();
  await input.fill("准备下一条消息");
  assert.equal(await send.isDisabled(), true);
  await page.getByRole("status").filter({ hasText: "结果待确认" }).waitFor();

  const reload = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));
  await page.reload();
  const history: VoyageHistory = await (await reload).json();
  assert.equal(history.turnStatus, "idle");
  assert.equal(history.turnID, "1");
  assert.equal(history.messages?.at(-1)?.Content, partialText);
  await partial.waitFor();
  assert.equal(await partial.count(), 1);

  await input.fill("继续测试下一条消息");
  await page.waitForFunction(() => document.querySelector<HTMLButtonElement>("button[type=submit]")?.disabled === false);
  const reloadedHistory = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));
  await send.click();
  const next: VoyageHistory = await (await reloadedHistory).json();
  assert.equal(page.url(), voyageURL);
  assert.equal(next.turnStatus, "idle");
  assert.equal(next.turnID, "2");
  assert.ok(next.messages?.some((message) => message.Content === partialText));
  const finalText = "续聊的第一段。续聊的第二段。";
  assert.equal(next.messages?.at(-1)?.Content, finalText);
  await page.getByText(finalText, { exact: true }).waitFor();
  console.log("PASS Chrome interrupted stream, partial reply restored and next turn completed");
});
