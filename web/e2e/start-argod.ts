import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, writeFile } from "node:fs/promises";
import { createServer, type ServerResponse } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

type ToolCall = {
  id: string;
  function: { name: string; arguments: string };
};

type ModelMessage = {
  role: string;
  content: string;
  tool_calls?: ToolCall[];
  tool_call_id?: string;
};

type ModelDelta = { content: string } | { tool_calls: (ToolCall & { index: number })[] };

type MockModel = {
  iron?: { hand: string; pattern: string; action: "approve" }[];
  respond: (messages: ModelMessage[], response: ServerResponse) => void | Promise<void>;
};

export async function startArgod(prepare: (work: string) => MockModel | Promise<MockModel>) {
  const executable = process.argv[2];
  if (!executable) {
    throw new Error(`Usage: node --experimental-strip-types ${process.argv[1]} <argod executable>`);
  }

  const work = await mkdtemp(join(tmpdir(), "argo-web-e2e-"));
  const addr = `127.0.0.1:${process.env.ARGO_TEST_API_PORT || 14090}`;
  const { iron = [], respond } = await prepare(work);
  const model = createServer(async (request, response) => {
    try {
      request.setEncoding("utf8");
      let body = "";
      for await (const chunk of request) body += chunk;
      const { messages }: { messages: ModelMessage[] } = JSON.parse(body);
      await respond(messages, response);
    } catch (error) {
      console.error(error);
      if (!response.headersSent) response.writeHead(500);
      response.end(String(error));
    }
  });

  try {
    model.listen(0, "127.0.0.1");
    await once(model, "listening");
    const modelAddress = model.address();
    if (!modelAddress || typeof modelAddress === "string") throw new Error("Model did not bind a TCP port");

    await writeFile(join(work, "server.json"), JSON.stringify({ addr }));
    await writeFile(join(work, "agent.json"), JSON.stringify({
      board: { iron },
      sight: {
        default_model: "fixture",
        providers: {
          fixture: {
            protocol: "openai-completions",
            base_url: `http://127.0.0.1:${modelAddress.port}`,
            models: { fixture: true },
          },
        },
      },
    }));

    const argod = spawn(resolve(executable), [], {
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
    console.log(`Test workspace ${work}\nGo API http://${addr}`);
  } catch (error) {
    model.close();
    throw error;
  }
}

export function sendDelta(response: ServerResponse, value: ModelDelta) {
  response.write(`data: ${JSON.stringify({ choices: [{ delta: value }] })}\n\n`);
}

export async function sendReply(response: ServerResponse, first: string, next: ModelDelta, pauseMs: number) {
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  sendDelta(response, { content: first });
  await delay(pauseMs);
  sendDelta(response, next);
  response.end("data: [DONE]\n\n");
}
