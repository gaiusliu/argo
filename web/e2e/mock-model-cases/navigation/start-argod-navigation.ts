import { createServer, type ServerResponse } from "node:http";
import { sendDelta, sendReply, startArgod } from "../../start-argod.ts";

// 由浏览器检查推进模型，切换页面的速度不会影响分段时机。
let stream: ServerResponse | undefined;
const control = createServer((request, response) => {
  if (stream && request.url === "/next") {
    sendDelta(stream, { content: "离开时的第二段。" });
  } else if (stream && request.url === "/finish") {
    stream.end("data: [DONE]\n\n");
    stream = undefined;
  } else {
    response.writeHead(400);
  }
  response.end();
});
control.listen(0, "127.0.0.1", () => {
  const addr = control.address();
  if (addr && typeof addr !== "string") console.log(`Model control http://127.0.0.1:${addr.port}`);
});
control.unref();

await startArgod(() => ({
  async respond(messages, response) {
    const prompt = messages.at(-1)!.content;
    if (prompt === "分段回复") {
      stream = response;
      response.writeHead(200, { "Content-Type": "text/event-stream" });
      sendDelta(response, { content: "第一段。" });
      return;
    }
    await sendReply(response, "收到", { content: prompt }, 50);
  },
}));
