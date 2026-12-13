import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { EventEmitter, once } from "node:events";
import { posix } from "node:path";
import { runBrowserCheck } from "../../run-browser-check.ts";

await runBrowserCheck(new URL("./start-argod-navigation.ts", import.meta.url), async (page, output) => {
  page.setDefaultTimeout(5000);
  const input = page.getByLabel("消息");
  const send = page.getByRole("button", { name: "发送" });
  const sidebar = page.getByRole("navigation", { name: "会话" });
  const newVoyage = page.getByRole("link", { name: "新建" });
  const cli = (input: string) => execFileSync("wsl.exe", [
    "--distribution", "Ubuntu-24.04", "--exec", posix.join(posix.dirname(process.argv[2]), "argo"),
    "-addr", `127.0.0.1:${process.argv[3] ?? "14091"}`,
  ], { input, encoding: "utf8", windowsHide: true, timeout: 5000 });

  async function create(prompt: string) {
    await input.fill(prompt);
    const saved = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));
    await send.click();
    await saved;
    await page.getByText("收到" + prompt, { exact: true }).waitFor();
    return page.url();
  }

  const first = cli("消息 A\n");
  assert.match(first, /收到消息 A/);
  const id = first.match(/voyage (v_\w+) 已就绪/)?.[1];
  assert.ok(id);
  const a = new URL(`/voyages/${id}`, page.url()).href;
  const link = (url: string) => sidebar.locator(`a[href="${new URL(url).pathname}"]`);
  await page.reload();
  await link(a).click();
  await page.getByText("收到消息 A", { exact: true }).waitFor();
  await newVoyage.click();
  const b = await create("消息 B");
  assert.notEqual(a, b);
  await link(a).click();
  assert.equal(page.url(), a);
  await page.getByText("收到消息 A", { exact: true }).waitFor();
  assert.equal(await page.getByText("收到消息 B").count(), 0);

  async function rename(name: string) {
    await sidebar.locator("li").filter({ has: page.locator('[aria-current="page"]') })
      .getByRole("button", { name: "会话操作" }).click();
    await page.getByRole("button", { name: "改名", exact: true }).click();
    await page.getByLabel("会话名称").fill(name);
    await page.getByRole("button", { name: "保存" }).click();
    await page.getByRole("heading", { name, exact: true }).waitFor();
  }

  async function checkA() {
    assert.equal(page.url(), a);
    await page.getByRole("heading", { name: "项目 A", exact: true }).waitFor();
    assert.equal(await page.title(), "项目 A · Argo");
    assert.equal(await link(a).getAttribute("aria-current"), "page");
    await sidebar.getByRole("link", { name: "项目 A", exact: true }).waitFor();
    await page.getByText("收到消息 A", { exact: true }).waitFor();
  }

  await rename("项目 A");
  await link(b).click();
  await page.goBack();
  await checkA();
  await page.goForward();
  await page.getByText("收到消息 B", { exact: true }).waitFor();
  assert.equal(page.url(), b);
  await page.goto(a);
  await checkA();
  console.log("PASS sidebar, rename, back, forward and direct link");

  const control = output.match(/Model control (http:\/\/127\.0\.0\.1:\d+)/)?.[1];
  assert.ok(control);
  await input.fill("分段回复");
  await send.click();
  await page.getByText("第一段。", { exact: true }).waitFor();
  await link(b).click();
  await page.getByText("收到消息 B", { exact: true }).waitFor();
  await input.fill("B 的草稿");
  assert.ok((await page.request.post(control + "/next")).ok());
  const transcript = page.getByRole("region", { name: "对话" }).locator("pre");
  assert.deepEqual(await transcript.allTextContents(), ["消息 B", "收到消息 B"]);
  await link(a).click();
  await page.getByText("第一段。离开时的第二段。", { exact: true }).waitFor();
  assert.equal(await input.inputValue(), "");
  assert.equal(await page.getByRole("status").textContent(), "正在接收回复");
  await rename("运行中的 A");
  await link(b).click();
  assert.deepEqual(await transcript.allTextContents(), ["消息 B", "收到消息 B"]);
  assert.equal(await input.inputValue(), "B 的草稿");
  await input.press("End");
  await input.press("!");
  const completed = page.waitForResponse((res) => res.url().endsWith("/voyage/resume") &&
    res.request().postDataJSON().voyageID === id);
  assert.ok((await page.request.post(control + "/finish")).ok());
  await completed;
  assert.equal(await page.getByText(/第一段。/).count(), 0);
  assert.equal(await input.inputValue(), "B 的草稿!");
  await page.reload();
  await page.getByText("收到消息 B", { exact: true }).waitFor();
  assert.equal(await input.inputValue(), "");
  await sidebar.getByRole("link", { name: "运行中的 A" }).waitFor();
  console.log("PASS background output, draft isolation and refresh");

  await link(a).click();
  await page.getByText("第一段。离开时的第二段。", { exact: true }).waitFor();
  await input.fill("A 的草稿");
  const bLoaded = page.waitForResponse((res) => res.url().endsWith("/voyage/resume") &&
    res.request().postDataJSON().voyageID === new URL(b).pathname.split("/").at(-1));
  await link(b).click();
  await bLoaded;
  // 暂扣一次真实历史响应，模拟快速切换时旧查询迟到。
  const gate = new EventEmitter();
  const snapshot = once(gate, "snapshot", { signal: AbortSignal.timeout(5000) });
  await page.route("**/voyage/resume", async (route) => {
    const response = await route.fetch();
    gate.emit("snapshot");
    await once(gate, "release");
    await route.fulfill({ response });
  }, { times: 1 });
  await link(a).click();
  await snapshot;
  await page.getByText("第一段。离开时的第二段。", { exact: true }).waitFor();
  await link(b).click();
  const reopened = cli("1\n来自终端\n");
  assert.ok(reopened.includes(`voyage ${id} 已就绪`));
  assert.match(reopened, /第一段。离开时的第二段。/);
  assert.match(reopened, /收到来自终端/);
  await link(a).click();
  await page.getByText("收到来自终端", { exact: true }).waitFor();
  const late = page.waitForResponse((res) => res.url().endsWith("/voyage/resume") &&
    res.request().postDataJSON().voyageID === id);
  gate.emit("release");
  await (await late).finished();
  await input.focus();
  assert.equal(await transcript.last().textContent(), "收到来自终端");
  assert.equal(await input.inputValue(), "A 的草稿");
  console.log("PASS CLI → Web → CLI and refresh on return");

  await newVoyage.click();
  await input.fill("分段回复");
  await send.click();
  await page.getByText("第一段。", { exact: true }).waitFor();
  const c = page.url();
  await newVoyage.click();
  const d = await create("消息 D");
  assert.notEqual(c, d);
  await link(c).click();
  assert.equal(await page.getByRole("status").textContent(), "正在接收回复");
  const done = page.waitForResponse((res) => res.url().endsWith("/voyage/resume"));
  assert.ok((await page.request.post(control + "/finish")).ok());
  await done;
  console.log("PASS independent first turns");

  await page.route("**/voyage/rename", async (route) => {
    await route.fetch();
    await route.abort();
  }, { times: 1 });
  await rename("已保存的 C");
  await page.getByRole("alert").waitFor();
  await page.getByRole("button", { name: "取消" }).click();
  await sidebar.getByRole("link", { name: "已保存的 C" }).waitFor();
  console.log("PASS rename reconciled after losing the response");

  await newVoyage.click();
  await page.route("**/voyage/new", async (route) => {
    await once(gate, "create");
    await route.continue();
  }, { times: 1 });
  await input.fill("延迟创建");
  const creating = page.waitForRequest("**/voyage/new");
  await send.click();
  await creating;
  await link(b).click();
  await page.getByText("收到消息 B", { exact: true }).waitFor();
  const created = page.waitForResponse("**/voyage/new");
  gate.emit("create");
  const { voyageID } = await (await created).json();
  const pending = link(new URL(`/voyages/${voyageID}`, b).href);
  await pending.waitFor();
  assert.equal(page.url(), b);
  await pending.click();
  await page.getByText("收到延迟创建", { exact: true }).waitFor();
  console.log("PASS creating a voyage in the background keeps the current URL");
});
