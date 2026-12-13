import { memo, useEffect, useRef, useState, type FormEvent } from "react";
import { BrowserRouter, Link, NavLink, Route, Routes, useParams } from "react-router";
import { listVoyages, renameVoyage, type VoyageInfo } from "./api";
import { emptySession, loadingSession, useVoyages, VoyageProvider } from "./voyages";

const phaseLabels = {
  ready: "",
  loading: "正在读取历史",
  creating: "正在创建会话",
  streaming: "正在接收回复",
  saving: "正在读取保存结果",
  unconfirmed: "结果待确认",
};

function voyageTitle(info: VoyageInfo) {
  return info.name || `会话 ${info.id.slice(-6)}`;
}

const dateFormat = new Intl.DateTimeFormat("zh-CN", {
  month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
});

const VoyageRow = memo(function VoyageRow({ info, streaming, edit }: {
  info: VoyageInfo; streaming: boolean; edit(info: VoyageInfo): void;
}) {
  const title = voyageTitle(info);
  const menu = `menu-${info.id}`;
  return (
    <li>
      <NavLink to={`/voyages/${encodeURIComponent(info.id)}`} aria-label={title} title={info.name || info.id}>
        <span>{title}</span>
        {streaming ? <small>正在接收回复</small> :
          <time dateTime={info.lastActiveAt}>{dateFormat.format(new Date(info.lastActiveAt))}</time>}
      </NavLink>
      <button className="more" aria-label={`会话操作 · ${title}`} popoverTarget={menu}>•••</button>
      <div className="menu" id={menu} popover="auto">
        <button popoverTarget={menu} popoverTargetAction="hide" onClick={() => edit(info)}>改名</button>
      </div>
    </li>
  );
});

function RenameDialog({ info, close, refresh }: { info: VoyageInfo; close(): void; refresh(): void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [name, setName] = useState(info.name ?? "");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => { dialog.current?.showModal(); }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving || !name.trim()) return;
    setSaving(true);
    try {
      await renameVoyage(info.id, name.trim());
      dialog.current?.close();
    } catch (err) {
      setError(`未收到改名确认，已重新查询会话列表。\n${err instanceof Error ? err.message : String(err)}`);
      setSaving(false);
    } finally {
      refresh();
    }
  }

  return (
    <dialog ref={dialog} onClose={close} aria-labelledby="rename-title">
      <form onSubmit={submit}>
        <h2 id="rename-title">会话改名</h2>
        <label htmlFor="name">会话名称</label>
        <input id="name" autoFocus value={name} placeholder={voyageTitle(info)}
          onChange={(event) => setName(event.target.value)} disabled={saving} />
        {error && <p role="alert">{error}</p>}
        <div className="actions">
          <button type="button" onClick={() => dialog.current?.close()}>取消</button>
          <button type="submit" disabled={saving || !name.trim()}>保存</button>
        </div>
      </form>
    </dialog>
  );
}

function Workspace() {
  const { voyageID = "" } = useParams();
  const { sessions, listVersion, refreshList } = useVoyages();
  const [list, setList] = useState<VoyageInfo[]>();
  const [editing, setEditing] = useState<VoyageInfo>();
  const [error, setError] = useState("");
  const current = list?.find((info) => info.id === voyageID) ?? sessions.get(voyageID)?.info;

  useEffect(() => {
    let ignore = false;
    setError("");
    listVoyages().then(
      (infos) => { if (!ignore) setList(infos); },
      (err) => { if (!ignore) setError(err.message); },
    );
    return () => { ignore = true; };
  }, [voyageID, listVersion]);

  return (
    <div className="workbench">
      <nav aria-label="会话">
        <div className="brand">
          <svg width="30" height="30" viewBox="0 0 32 32" fill="currentColor" aria-hidden="true">
            <path d="M14 4v16H3L14 4Zm3-2 11 18H17V2ZM2 23h28l-5 6H8l-6-6Z"/>
          </svg>
          Argo
        </div>
        <Link className="new-voyage" to="/"><span aria-hidden="true">＋</span>新建</Link>
        <h2>历史会话</h2>
        {error ? <p role="alert">读取列表失败 · {error} <button onClick={refreshList}>重试</button></p>
          : !list?.length && <p>{list ? "暂无历史会话" : "正在读取…"}</p>}
        <ul>
          {list?.map((info) => (
            <VoyageRow key={info.id} info={info} edit={setEditing}
              streaming={sessions.get(info.id)?.phase === "streaming"} />
          ))}
        </ul>
      </nav>
      {editing && <RenameDialog info={editing} close={() => setEditing(undefined)} refresh={refreshList} />}
      <Conversation voyageID={voyageID} title={current ? voyageTitle(current) : voyageID ? "会话" : "新会话"} />
    </div>
  );
}

function Conversation({ voyageID, title }: { voyageID: string; title: string }) {
  const { sessions, setDraft, load, send } = useVoyages();
  const cached = sessions.get(voyageID);
  const session = cached ?? (voyageID ? loadingSession : emptySession);
  const messages = [...session.saved, ...session.live];
  const tools = new Map<string, string>();
  const canSend = session.phase === "ready" && session.draft.trim() !== "";

  useEffect(() => {
    if (voyageID) return load(voyageID);
  }, [voyageID, load]);

  useEffect(() => { document.title = `${title} · Argo`; }, [title]);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (canSend) void send(voyageID, session.draft.trim());
  }

  return (
    <main className="workspace">
      <header className="workspace-header">
        <h1 title={title}>{title}</h1>
      </header>
      <section className="history" key={voyageID} aria-label="对话">
        <div className="transcript">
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
        </div>
      </section>
      <section className="composer">
        <div role="status" className="status">
          {phaseLabels[session.phase]}{session.notice && ` · ${session.notice}`}
        </div>
        <form onSubmit={submit}>
          <label htmlFor="message">消息</label>
          <textarea id="message" rows={3} placeholder="输入消息" value={session.draft}
            disabled={session.phase === "creating"}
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
          <Route path="/" element={<Workspace />} />
          <Route path="/voyages/:voyageID" element={<Workspace />} />
        </Routes>
      </VoyageProvider>
    </BrowserRouter>
  );
}
