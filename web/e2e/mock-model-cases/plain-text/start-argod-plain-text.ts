import { sendReply, startArgod } from "../../start-argod.ts";

await startArgod(() => ({
  async respond(messages, response) {
    const replyPrefix = messages.at(-1)?.content === "再给我两段文字" ? "续聊的" : "固定测试的";
    await sendReply(response, `${replyPrefix}第一段。`, { content: `${replyPrefix}第二段。` }, 1200);
  },
}));
