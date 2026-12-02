import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

if (!process.argv[2]) throw new Error("Usage: node web/e2e/fixture.mjs <argod executable>");

const work = await mkdtemp(join(tmpdir(), "argo-web-e2e-"));
const addr = `127.0.0.1:${process.env.ARGO_TEST_API_PORT || 14090}`;
const filename = "fixture.txt";
const content = `argo-fixture-${randomUUID()}`;
const callID = "fixture_read";
const args = JSON.stringify({ path: filename });
await writeFile(join(work, filename), `${content}\n`);

const model = createServer(async (request, response) => {
  try {
    request.setEncoding("utf8");
    let body = "";
    for await (const chunk of request) body += chunk;
    const { messages } = JSON.parse(body);
    const last = messages.at(-1);

    if (last.role === "tool") {
      const call = messages.at(-2).tool_calls?.[0];
      const expected = `    1\t${content}\n`;
      if (call?.id !== callID || call.function.name !== "read" || call.function.arguments !== args ||
          last.tool_call_id !== callID || last.content !== expected) {
        throw new Error("Go did not return the expected read call ID and file content");
      }
      console.log(`Verified ${callID} received actual file content ${content}`);
      await reply(response, "文件里的内容是 ", `${last.content.split("\t")[1].trimEnd()}。`);
    } else if (last.content.includes(filename)) {
      response.writeHead(200, { "Content-Type": "text/event-stream" });
      delta(response, { content: "我会读取测试文件。" });
      await delay(1200);
      delta(response, { tool_calls: [{ index: 0, id: callID, function: { name: "read", arguments: args } }] });
      response.end("data: [DONE]\n\n");
    } else {
      await reply(response, "固定测试的第一段。", "固定测试的第二段。");
    }
  } catch (error) {
    console.error(error);
    if (!response.headersSent) response.writeHead(500);
    response.end(String(error));
  }
});
model.listen(0, "127.0.0.1");
await once(model, "listening");

await writeFile(join(work, "server.json"), JSON.stringify({ addr }));
await writeFile(join(work, "agent.json"), JSON.stringify({
  board: { iron: [{ hand: "read", pattern: args, action: "approve" }] },
  sight: {
    default_model: "fixture",
    providers: {
      fixture: {
        protocol: "openai-completions",
        base_url: `http://127.0.0.1:${model.address().port}`,
        models: { fixture: true },
      },
    },
  },
}));

const argod = spawn(resolve(process.argv[2]), [], {
  cwd: work,
  env: { ...process.env, ARGO_HOME: work, ARGO_CONFIG_DIR: work },
  stdio: "inherit",
});

argod.on("error", (error) => {
  console.error(error);
  process.exitCode = 1;
  model.close();
});
argod.on("close", (code) => {
  process.exitCode ||= code ?? 0;
  model.close();
});
process.once("SIGINT", () => argod.kill());
process.once("SIGTERM", () => argod.kill());
console.log(`Test workspace ${work}\nGo API http://${addr}\nExpected file content ${content}`);

async function reply(response, first, second) {
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  delta(response, { content: first });
  await delay(1200);
  delta(response, { content: second });
  response.end("data: [DONE]\n\n");
}

function delta(response, value) {
  response.write(`data: ${JSON.stringify({ choices: [{ delta: value }] })}\n\n`);
}
