import { useEffect, type FormEvent } from "react";
import { BrowserRouter, Link, Route, Routes, useParams } from "react-router";
import { emptySession, loadingSession, useVoyages, VoyageProvider } from "./voyages";

const phaseLabels = {
  ready: "",
  loading: "正在读取历史",
  creating: "正在创建会话",
  streaming: "正在接收回复",
  saving: "正在读取保存结果",
  unconfirmed: "结果待确认",
};

function Conversation() {
  const { voyageID = "" } = useParams();
  const { sessions, setDraft, load, send } = useVoyages();
  const cached = sessions.get(voyageID);
  const session = cached ?? (voyageID ? loadingSession : emptySession);
  const messages = [...session.saved, ...session.live];
  const tools = new Map<string, string>();
  const canSend = session.phase === "ready" && session.draft.trim() !== "";

  useEffect(() => {
    if (voyageID && !cached) void load(voyageID);
  }, [voyageID, cached, load]);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (canSend) void send(voyageID, session.draft.trim());
  }

  return (
    <main className="workspace">
      <header className="workspace-header">
        <h1>Argo</h1>
        <Link to="/">新建</Link>
      </header>
      <section className="transcript" aria-label="对话">
        {messages.map((message, index) => {
          const turn = message.TurnID ?? "";
          for (const tool of message.Omens ?? []) tools.set(`${turn}:${tool.ID}`, tool.Name);
          if (!message.Content && message.Role !== "tool") return null;

          let label = message.Role === "user" ? "你" : "Argo";
          if (message.Role === "tool") {
            const name = tools.get(`${turn}:${message.OmenID}`);
            label = name ? `工具结果 · ${name}` : "工具结果";
          }
          return (
            <article key={index} className="message" data-role={message.Role}
              data-turn-id={message.TurnID} data-tool-id={message.OmenID || undefined}>
              <h2>{label}</h2>
              <pre>{message.Content || "无输出"}</pre>
            </article>
          );
        })}
      </section>
      <section className="composer">
        <div role="status" className="status">
          {phaseLabels[session.phase]}{session.notice && ` · ${session.notice}`}
        </div>
        <form onSubmit={submit}>
          <label htmlFor="message">消息</label>
          <textarea id="message" rows={3} placeholder="输入消息" value={session.draft}
            onChange={(event) => setDraft(voyageID, event.target.value)} />
          <button type="submit" disabled={!canSend}>发送</button>
        </form>
      </section>
    </main>
  );
}

export function Workbench() {
  return (
    <BrowserRouter>
      <VoyageProvider>
        <Routes>
          <Route path="/" element={<Conversation />} />
          <Route path="/voyages/:voyageID" element={<Conversation />} />
        </Routes>
      </VoyageProvider>
    </BrowserRouter>
  );
}
