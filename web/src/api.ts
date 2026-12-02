import { createParser } from "eventsource-parser";

export type Message = {
  Role: string;
  Content: string;
  TurnID?: string;
  OmenID?: string;
  Omens?: { ID: string; Name: string }[] | null;
};

export type VoyageHistory = {
  messages: Message[] | null;
  turnID?: string;
  turnStatus: "idle" | "running" | "awaitingApproval";
};

export type TurnEvent = {
  Type: string;
  TurnID: string;
  Delta: string;
  error?: string;
};

async function post(path: string, body?: object) {
  const response = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error((await response.text()).trim() || `HTTP ${response.status}`);
  return response;
}

export async function newVoyage(): Promise<{ voyageID: string }> {
  return (await post("/voyage/new")).json();
}

export async function readVoyage(voyageID: string): Promise<VoyageHistory> {
  return (await post("/voyage/resume", { voyageID })).json();
}

export async function sendPrompt(voyageID: string, prompt: string, onEvent: (event: TurnEvent) => void) {
  const response = await post("/prompt", { voyageID, prompt });
  if (!response.body) throw new Error("未收到回复流");

  let turnID: string | undefined;
  let done = false;
  const parser = createParser({
    onEvent({ data }) {
      const event: TurnEvent = JSON.parse(data);
      if (!event.TurnID) throw new Error("回复缺少回合 ID");
      turnID ??= event.TurnID;
      if (event.TurnID !== turnID || done) return;

      if (event.Type === "error") throw new Error(event.error || "Go 报告回合失败");
      if (event.Type === "ask") throw new Error("等待工具审批");
      done = event.Type === "done";
      onEvent(event);
    },
  });

  for await (const chunk of response.body.pipeThrough(new TextDecoderStream())) {
    parser.feed(chunk);
  }
  if (!done || !turnID) throw new Error("回复流结束时未收到回合终态");
  return turnID;
}
