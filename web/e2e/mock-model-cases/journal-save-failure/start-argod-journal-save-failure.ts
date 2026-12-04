import { sendReply, startArgod } from "../../start-argod.ts";

await startArgod(() => ({
  async respond(_messages, response) {
    await sendReply(response, "固定测试的第一段。", { content: "固定测试的第二段。" }, 1200);
  },
}));
