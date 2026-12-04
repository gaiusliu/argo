import assert from "node:assert/strict";
import { runBrowserCheck } from "../../run-browser-check.ts";
import type { TurnEvent, VoyageHistory } from "../../../src/api.ts";

const turns = [
  { id: "1", prompt: "请给我两段文字", first: "固定测试的第一段。", second: "固定测试的第二段。" },
  { id: "2", prompt: "再给我两段文字", first: "续聊的第一段。", second: "续聊的第二段。" },
];

await runBrowserCheck(new URL("./start-argod-plain-text.ts", import.meta.url), async (page) => {
  assert.equal(await page.locator(".message").count(), 0);
  const send = page.getByRole("button", { name: "发送" });
  const input = page.getByLabel("消息");
  let voyageURL: string | undefined;

  for (const turn of turns) {
    const prompt = page.waitForResponse((res) => res.url().endsWith("/prompt"));
    const reloadedHistory = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));
    await input.fill(turn.prompt);
    await send.click();
    await page.waitForURL("**/voyages/*");
    voyageURL ??= page.url();
    assert.equal(page.url(), voyageURL);
    await page.getByText(turn.first, { exact: true }).waitFor();
    await input.fill("准备下一条消息");
    assert.equal(await send.isDisabled(), true);

    const stream: TurnEvent[] = (await (await prompt).text()).split("\n").filter((line) => line.startsWith("data: "))
      .map((line) => JSON.parse(line.slice(6)));
    assert.equal(stream.at(-1)?.Type, "done");
    assert.ok(stream.every((event) => event.TurnID === turn.id));
    assert.deepEqual(stream.filter((event) => event.Type === "textDelta").map((event) => event.Delta),
      [turn.first, turn.second]);

    const history: VoyageHistory = await (await reloadedHistory).json();
    assert.equal(history.turnID, turn.id);
    assert.equal(history.turnStatus, "idle");
    assert.equal(history.messages?.at(-1)?.Content, turn.first + turn.second);
    await page.getByText(turn.first + turn.second, { exact: true }).waitFor();
    await page.waitForFunction(() => document.querySelector<HTMLButtonElement>("button[type=submit]")?.disabled === false);
  }

  await page.reload();
  for (const turn of turns) {
    const reply = page.getByText(turn.first + turn.second, { exact: true });
    await reply.waitFor();
    assert.equal(await reply.count(), 1);
  }
  assert.equal(await page.locator('[data-role="assistant"]').count(), turns.length);
  console.log("PASS Chrome plain text, turns 1 and 2 in one voyage");
});
