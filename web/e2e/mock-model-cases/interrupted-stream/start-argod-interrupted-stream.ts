import { sendDelta, sendReply, startArgod } from "../../start-argod.ts";

await startArgod(() => ({
  async respond(messages, response) {
    if (messages.at(-1)?.content === "测试模型断流") {
      response.writeHead(200, { "Content-Type": "text/event-stream" });
      sendDelta(response, { content: "中断前已收到的正文。" });
      response.end();
      return;
    }

    await sendReply(response, "续聊的第一段。", { content: "续聊的第二段。" }, 1200);
  },
}));
