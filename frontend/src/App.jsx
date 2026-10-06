import { useEffect, useRef, useState } from "react";
import { Store } from "lucide-react";
import { getDays, getEvents, getSeries, getSession, getSummary } from "./api.js";
import { Chart, EventFeed, History, ItemsTable, Kpis, Reports } from "./panels.jsx";

const emptySession = { day_id: "", status: "idle" };

export default function App() {
  const [session, setSession] = useState(emptySession);
  const [mode, setMode] = useState("live");
  const [pastId, setPastId] = useState("");
  const [summary, setSummary] = useState(null);
  const [events, setEvents] = useState([]);
  const [page, setPage] = useState({ total: 0, offset: 0, limit: 50, order: "desc" });
  const [series, setSeries] = useState([]);
  const [baselineName, setBaselineName] = useState("");
  const [history, setHistory] = useState([]);

  const modeRef = useRef("live");
  const pastRef = useRef("");

  async function pullLive() {
    const sess = await getSession();
    if (modeRef.current === "past") return;
    setSession(sess);
    if (!sess.day_id) {
      setSummary(null);
      setEvents([]);
      setSeries([]);
      setBaselineName("");
      setPage({ total: 0, offset: 0, limit: 50, order: "desc" });
      return;
    }
    const [sum, ev, ser] = await Promise.all([
      getSummary(sess.day_id),
      getEvents(sess.day_id, { limit: "50", order: "desc" }),
      getSeries(sess.day_id),
    ]);
    if (modeRef.current === "past") return;
    setSummary(sum);
    setEvents(ev.events || []);
    setPage({
      total: ev.total || 0,
      offset: 0,
      limit: 50,
      order: "desc",
    });
    setSeries(ser.points || []);
    setBaselineName(ser.baseline_name || "");
  }

  async function pullPast(dayId, offset) {
    const limit = 100;
    const [sum, ev, ser] = await Promise.all([
      getSummary(dayId),
      getEvents(dayId, { limit: String(limit), offset: String(offset), order: "asc" }),
      getSeries(dayId),
    ]);
    if (modeRef.current !== "past" || pastRef.current !== dayId) return;
    setSummary(sum);
    setEvents(ev.events || []);
    setPage({ total: ev.total || 0, offset, limit, order: "asc" });
    setSeries(ser.points || []);
    setBaselineName(ser.baseline_name || "");
  }

  useEffect(() => {
    let stop = false;
    async function tick() {
      try {
        const days = await getDays();
        if (stop) return;
        setHistory(Array.isArray(days) ? days : []);
        if (modeRef.current === "past") return;
        await pullLive();
      } catch {
        // Keep the last good snapshot. The API is down only while the server boots.
      }
    }
    tick();
    const id = setInterval(tick, 500);
    return () => {
      stop = true;
      clearInterval(id);
    };
  }, []);

  function openPast(dayId) {
    modeRef.current = "past";
    pastRef.current = dayId;
    setMode("past");
    setPastId(dayId);
    pullPast(dayId, 0).catch(() => {});
  }

  function backToLive() {
    modeRef.current = "live";
    pastRef.current = "";
    setMode("live");
    setPastId("");
    pullLive().catch(() => {});
  }

  function turnPage(nextOffset) {
    const id = pastRef.current;
    if (!id) return;
    pullPast(id, nextOffset).catch(() => {});
  }

  const viewingPast = mode === "past" && pastId;
  const dayId = viewingPast ? pastId : session.day_id || summary?.day_id || "";
  const status = summary?.status || (viewingPast ? "finished" : session.status || "idle");

  useEffect(() => {
    document.title = dayId ? `${dayId} · floor desk` : "floor desk";
  }, [dayId]);

  return (
    <div className="min-h-screen bg-slate-100 text-slate-800">
      <header className="bg-white border-b border-slate-200">
        <div className="max-w-[1280px] mx-auto px-3 sm:px-5 py-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-3 min-w-0">
            <span className="w-8 h-8 shrink-0 rounded bg-blue-700 text-white grid place-items-center">
              <Store className="w-4 h-4" aria-hidden="true" />
            </span>
            <div className="leading-tight">
              <h1 className="text-sm font-semibold text-slate-900">Floor desk</h1>
              <p className="text-xs text-slate-500">Mall operations</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
            <Meta label="Day">
              <strong data-testid="day-id" className="text-sm font-medium text-slate-900">{dayId || "—"}</strong>
            </Meta>
            <Meta label="Status">
              <strong data-testid="run-status" data-state={status} className={statusClass(status)}>{status}</strong>
            </Meta>
            <Progress summary={summary} />
          </div>
        </div>
      </header>

      <main className="max-w-[1280px] mx-auto px-3 sm:px-5 py-4 sm:py-5 space-y-4">
        {viewingPast && (
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between bg-blue-50 border border-blue-200 rounded-md px-3 py-2 text-sm">
            <span>Looking at a finished day. The live counter keeps running in the background.</span>
            <button type="button" data-testid="back-to-live" onClick={backToLive} className="btn">
              Back to live
            </button>
          </div>
        )}

        <Kpis summary={summary} />

        <div className="grid grid-cols-1 xl:grid-cols-5 gap-4 items-start">
          <div className="xl:col-span-3">
            <ItemsTable items={summary?.items || []} />
          </div>
          <div className="xl:col-span-2 space-y-4">
            <Chart points={series} baselineName={baselineName} />
            <EventFeed
              events={events}
              page={page}
              historical={Boolean(viewingPast)}
              onPage={turnPage}
            />
          </div>
        </div>

        <Reports summary={summary} />
        <History rows={history} activeId={viewingPast ? pastId : ""} onOpen={openPast} />
      </main>
    </div>
  );
}

function Meta({ label, children }) {
  return (
    <div className="flex flex-col leading-tight">
      <span className="text-[11px] text-slate-500">{label}</span>
      {children}
    </div>
  );
}

function statusClass(status) {
  const base = "text-xs font-medium px-2 py-0.5 rounded";
  if (status === "running") return `${base} bg-blue-50 text-blue-800`;
  if (status === "finished") return `${base} bg-slate-100 text-slate-700`;
  if (status === "ready") return `${base} bg-blue-50 text-blue-700`;
  return `${base} bg-slate-100 text-slate-500`;
}

function Progress({ summary }) {
  const total = summary?.events_total || 0;
  const done = summary?.events_processed || 0;
  let pct = 0;
  if (total > 0) pct = Math.floor((done * 100) / total);
  if (pct < 0) pct = 0;
  if (pct > 100) pct = 100;
  return (
    <div className="w-full min-w-36 sm:w-36" data-testid="progress" data-value={pct}>
      <div className="flex justify-between text-[11px] text-slate-500 mb-1">
        <span>Progress</span>
        <span className="tabular-nums text-slate-700">{pct}%</span>
      </div>
      <div className="h-1.5 rounded-full bg-slate-200 overflow-hidden">
        <div className="h-full bg-blue-600" style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}
