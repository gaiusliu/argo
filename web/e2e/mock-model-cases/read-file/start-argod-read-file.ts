import { randomUUID } from "node:crypto";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { sendReply, startArgod } from "../../start-argod.ts";

const filename = "fixture.txt";
const callID = "fixture_read";
const args = JSON.stringify({ path: filename });
const replyPauseMs = 1200;

await startArgod(async (work) => {
  const content = `argo-fixture-${randomUUID()}`;
  await writeFile(join(work, filename), `${content}\n`);
  console.log(`Expected file content ${content}`);

  return {
    iron: [{ hand: "read", pattern: args, action: "approve" }],
    async respond(messages, response) {
      const last = messages.at(-1);
      if (!last) throw new Error("Model request has no messages");

      if (last.role === "tool") {
        const call = messages.at(-2)?.tool_calls?.[0];
        const expected = `    1\t${content}\n`;
        if (call?.id !== callID || call.function.name !== "read" || call.function.arguments !== args ||
            last.tool_call_id !== callID || last.content !== expected) {
          throw new Error("Go did not return the expected read call ID and file content");
        }
        console.log(`Verified ${callID} received actual file content ${content}`);
        await sendReply(response, "文件里的内容是 ", {
          content: `${last.content.split("\t")[1].trimEnd()}。`,
        }, replyPauseMs);
        return;
      }

      if (!last.content.includes(filename)) throw new Error(`Expected a prompt about ${filename}`);
      await sendReply(response, "我会读取测试文件。", {
        tool_calls: [{ index: 0, id: callID, function: { name: "read", arguments: args } }],
      }, replyPauseMs);
    },
  };
});
