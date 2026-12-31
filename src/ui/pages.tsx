import { createContext, type ReactNode, useContext, useEffect, useId, useMemo, useRef, useState } from "react";

/** What a page has going on. "finished" is work that ended while you were on another page. */
export type Doing = "running" | "finished";

const PageContext = createContext<{ visible: boolean; report(id: string, running: boolean): void }>({ visible: true, report: () => {} });

/** Tells the app that this page has work going on, so that the page is kept when you open another one. */
export function useRunning(running: boolean): void {
  const { report } = useContext(PageContext);
  const id = useId();
  useEffect(() => {
    report(id, running);
    return () => report(id, false);
  }, [report, id, running]);
}

/** Called when you come back to a page that was kept: what it shows may have changed on the others. */
export function useReturn(refresh: () => void): void {
  const { visible } = useContext(PageContext);
  const before = useRef(visible);
  useEffect(() => {
    if (visible && !before.current) refresh();
    before.current = visible;
  }, [visible]);
}

/** One page. It is only hidden, not closed, while it works and you are on another. */
function Page({ path, visible, onRunning, children }: { path: string; visible: boolean; onRunning(path: string, running: boolean): void; children: ReactNode }) {
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const [report] = useState(() => (id: string, running: boolean) =>
    setBusy((all) => {
      if (all.has(id) === running) return all;
      const next = new Set(all);
      if (!next.delete(id)) next.add(id);
      return next;
    }));
  const running = busy.size > 0;
  useEffect(() => onRunning(path, running), [path, running]);
  const context = useMemo(() => ({ visible, report }), [visible, report]);
  return <PageContext.Provider value={context}><div hidden={!visible}>{children}</div></PageContext.Provider>;
}

/** Which pages have to stay, besides the one you are on. */
export function useKept(current: string) {
  const [doing, setDoing] = useState<Readonly<Record<string, Doing>>>({});
  const at = useRef(current);
  at.current = current;
  const [onRunning] = useState(() => (path: string, running: boolean) =>
    setDoing((all) => {
      if (running) return { ...all, [path]: "running" };
      if (!all[path]) return all;
      const { [path]: _, ...others } = all;
      return path === at.current ? others : { ...others, [path]: "finished" };
    }));
  // Its result is seen now, so the page can close when you leave it.
  useEffect(() => setDoing((all) => {
    if (all[current] !== "finished") return all;
    const { [current]: _, ...others } = all;
    return others;
  }), [current]);
  return { doing, onRunning };
}

/** The page you are on, and the hidden ones that still work or have something to show. */
export function Pages({ current, doing, onRunning, render }: { current: string; doing: Readonly<Record<string, Doing>>; onRunning(path: string, running: boolean): void; render(path: string): ReactNode }) {
  const paths = [...new Set([...Object.keys(doing), current])].sort(); // in a fixed order, so that none is moved
  return paths.map((path) => <Page key={path} path={path} visible={path === current} onRunning={onRunning}>{render(path)}</Page>);
}
