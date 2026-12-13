import { createContext, useCallback, useContext, useReducer, useRef, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { newVoyage, readVoyage, sendPrompt, type Message, type TurnEvent, type VoyageHistory, type VoyageInfo } from "./api";

type Phase = "ready" | "loading" | "creating" | "streaming" | "saving" | "unconfirmed";

type Session = {
  info?: VoyageInfo;
  saved: Message[];
  live: Message[];
  draft: string;
  phase: Phase;
  notice?: string;
};

export const emptySession: Session = { saved: [], live: [], draft: "", phase: "ready" };
export const loadingSession: Session = { ...emptySession, phase: "loading" };

type Sessions = ReadonlyMap<string, Session>;
type Update = { id: string; patch: Partial<Session> } | { id: string; event: TurnEvent };

function reducer(sessions: Sessions, update: Update): Sessions {
  const session = sessions.get(update.id) ?? emptySession;
  if ("patch" in update) return new Map(sessions).set(update.id, { ...session, ...update.patch });

  const { event } = update;
  if (event.Type === "done") {
    return new Map(sessions).set(update.id, { ...session, phase: "saving" });
  }
  if (event.Type !== "textStart" && event.Type !== "textDelta") return sessions;

  const live = [...session.live];
  const last = live.at(-1);
  if (event.Type === "textDelta" && last?.Role === "assistant") {
    live[live.length - 1] = { ...last, Content: last.Content + event.Delta };
  } else {
    live.push({ Role: "assistant", Content: event.Delta, TurnID: event.TurnID });
  }
  return new Map(sessions).set(update.id, { ...session, live });
}

type Voyages = {
  sessions: Sessions;
  listVersion: number;
  refreshList(): void;
  setDraft(id: string, draft: string): void;
  load(id: string): (() => void) | undefined;
  send(id: string, prompt: string): Promise<void>;
};

const VoyageContext = createContext<Voyages | null>(null);

function fromHistory(history: VoyageHistory): Partial<Session> {
  const ready = history.turnStatus === "idle";
  return {
    info: history.info,
    saved: history.messages ?? [],
    live: [],
    phase: ready ? "ready" : "unconfirmed",
    notice: history.turnStatus === "awaitingApproval" ? "等待工具审批" : undefined,
  };
}

export function VoyageProvider({ children }: { children: ReactNode }) {
  const [sessions, dispatch] = useReducer(reducer, new Map<string, Session>());
  const [listVersion, refreshList] = useReducer((n: number) => n + 1, 0);
  const busy = useRef(new Set<string>());
  const navigate = useNavigate();

  const load = useCallback((id: string) => {
    if (busy.current.has(id)) return;
    let ignore = false;
    dispatch({ id, patch: { phase: "loading", notice: undefined } });
    readVoyage(id).then(
      (history) => { if (!ignore) dispatch({ id, patch: fromHistory(history) }); },
      (error) => {
        if (!ignore) dispatch({ id, patch: { phase: "unconfirmed", notice: errorMessage(error) } });
      },
    );
    // 离开页面只丢弃本次查询，send 持有的流连接继续接收输出。
    return () => { ignore = true; };
  }, []);

  async function send(id: string, prompt: string) {
    if (!prompt || busy.current.has(id)) return;
    busy.current.add(id);
    let target = id;
    try {
      if (!target) {
        dispatch({ id, patch: { phase: "creating", notice: undefined } });
        target = (await newVoyage()).voyageID;
        busy.current.delete(id);
        busy.current.add(target);
        dispatch({ id, patch: { draft: "", phase: "ready" } });
        if (window.location.pathname === "/") navigate(`/voyages/${encodeURIComponent(target)}`);
        else refreshList();
      }
      dispatch({ id: target, patch: {
        draft: "", phase: "streaming", notice: undefined, live: [{ Role: "user", Content: prompt }],
      } });
      const turnID = await sendPrompt(target, prompt, (event) => dispatch({ id: target, event }));
      const history = await readVoyage(target);
      if (history.turnID !== turnID || history.turnStatus !== "idle") {
        throw new Error("重读的历史与刚完成的回合不一致");
      }
      dispatch({ id: target, patch: fromHistory(history) });
      refreshList();
    } catch (error) {
      dispatch({ id: target, patch: { phase: target ? "unconfirmed" : "ready", notice: errorMessage(error) } });
    } finally {
      busy.current.delete(target);
    }
  }

  const setDraft = (id: string, draft: string) => dispatch({ id, patch: { draft } });
  return (
    <VoyageContext.Provider value={{ sessions, listVersion, refreshList, setDraft, load, send }}>
      {children}
    </VoyageContext.Provider>
  );
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

export function useVoyages() {
  const voyages = useContext(VoyageContext);
  if (!voyages) throw new Error("VoyageProvider is missing");
  return voyages;
}
