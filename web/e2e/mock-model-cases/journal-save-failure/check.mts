import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { runBrowserCheck } from "../../run-browser-check.ts";

await runBrowserCheck(new URL("./start-argod-journal-save-failure.ts", import.meta.url), async (page, fixtureOutput) => {
  const send = page.getByRole("button", { name: "发送" });
  const input = page.getByLabel("消息");
  await input.fill("请给我两段文字");
  await send.click();
  await page.waitForURL("**/voyages/*");
  await page.getByText("固定测试的第一段。", { exact: true }).waitFor();

  const workspace = fixtureOutput.match(/^Test workspace (\/tmp\/argo-web-e2e-[A-Za-z0-9]+)\r?$/m)?.[1];
  const voyage = new URL(page.url()).pathname.split("/").at(-1);
  assert.ok(workspace, "Missing isolated test workspace");
  assert.ok(voyage && /^v_\d+_[0-9a-f]+$/.test(voyage), "Unexpected test voyage ID");
  const journal = `${workspace}/voyages/${voyage}/journal.jsonl`;
  for (const command of [["mv", "--", journal, `${journal}.backup`], ["mkdir", "--", journal]]) {
    const blockSave = spawn("wsl.exe", ["--distribution", "Ubuntu-24.04", "--exec", ...command], { windowsHide: true });
    const [exitCode] = await once(blockSave, "exit");
    assert.equal(exitCode, 0, `Failed to run ${command[0]} on the test journal`);
  }

  await input.fill("准备下一条消息");
  assert.equal(await send.isDisabled(), true);
  const status = page.getByRole("status").filter({ hasText: "结果待确认" });
  await status.waitFor({ timeout: 4000 });
  assert.match(await status.textContent() ?? "", /save turn messages/);
  assert.equal(await send.isDisabled(), true);
  const reply = page.getByText("固定测试的第一段。固定测试的第二段。", { exact: true });
  await reply.waitFor();
  assert.equal(await reply.count(), 1);
  console.log("PASS Chrome journal failure, streamed reply preserved and sending disabled");
});
