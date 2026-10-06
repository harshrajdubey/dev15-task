import { useMemo, useState } from "react";
import {
  ArrowDownWideNarrow,
  BadgeIndianRupee,
  BarChart3,
  Boxes,
  CalendarDays,
  ClipboardList,
  Footprints,
  LayoutList,
  LineChart,
  PackageX,
  PieChart,
  RefreshCw,
  Repeat,
  Rows3,
  Scale,
  Truck,
  Warehouse,
} from "lucide-react";
import { count, num, rupees } from "./format.js";

const moneyCards = [
  ["kpi-total-cost", "Total cost", "total_cost", BadgeIndianRupee],
  ["kpi-refill-cost", "Refill cost", "refill_cost", RefreshCw],
  ["kpi-online-pull-cost", "Warehouse pull", "online_pull_cost", Warehouse],
  ["kpi-lost-revenue", "Lost revenue", "lost_revenue", PackageX],
  ["kpi-gross-revenue", "Gross revenue", "gross_revenue", BarChart3],
  ["kpi-baseline-cost", "Baseline", "baseline", Scale],
  ["kpi-baseline-shelf-first", "Shelf-first", "shelf_first", Rows3],
  ["kpi-baseline-inventory-only", "Inventory-only", "inventory_only", Boxes],
  ["kpi-savings", "Savings", "savings", BadgeIndianRupee],
];

export function Kpis({ summary }) {
  const totals = summary?.totals || {};
  const base = summary?.baseline || {};
  const values = {
    total_cost: num(totals.total_cost),
    refill_cost: num(totals.refill_cost),
    online_pull_cost: num(totals.online_pull_cost),
    lost_revenue: num(totals.lost_revenue),
    gross_revenue: num(totals.gross_revenue),
    baseline: num(base.total_cost),
    shelf_first: num(base.shelf_first_cost),
    inventory_only: num(base.inventory_only_cost),
    savings: num(summary?.savings_vs_baseline),
    refills: num(totals.refill_count),
    units: num(totals.units_lost),
  };

  const cards = [
    ...moneyCards.map(([id, label, key, Icon]) => ({
      id, label, Icon, text: rupees(values[key]), value: values[key], savings: id === "kpi-savings",
    })),
    { id: "kpi-refill-count", label: "Refills", Icon: Repeat, text: count(values.refills), value: values.refills },
    { id: "kpi-units-lost", label: "Units lost", Icon: PackageX, text: count(values.units), value: values.units },
  ];

  return (
    <section className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6 gap-3">
      {cards.map(({ id, label, Icon, text, value, savings }) => (
        <article key={id} className={`bg-white border rounded-md px-3 py-2.5 flex items-center gap-3 ${savings ? "border-blue-200 bg-blue-50" : "border-slate-200"}`}>
          <span className={`w-8 h-8 shrink-0 rounded grid place-items-center ${savings ? "bg-white text-blue-700" : "bg-blue-50 text-blue-700"}`}>
            <Icon className="w-4 h-4" aria-hidden="true" />
          </span>
          <div className="min-w-0">
            <h2 className="text-[11px] text-slate-500 font-medium truncate">{label}</h2>
            <p data-testid={id} data-value={value} className="text-sm font-semibold text-slate-900 tabular-nums truncate">{text}</p>
          </div>
        </article>
      ))}
    </section>
  );
}

export function ItemsTable({ items }) {
  const [search, setSearch] = useState("");
  const [sortLost, setSortLost] = useState(false);

  const rows = useMemo(() => {
    const q = search.trim().toLowerCase();
    let list = items;
    if (q) {
      list = items.filter((it) => {
        const id = (it.item_id || "").toLowerCase();
        const name = (it.name || "").toLowerCase();
        return id.includes(q) || name.includes(q);
      });
    } else {
      list = items.slice();
    }
    if (sortLost) {
      list = list.slice().sort((a, b) => {
        const d = num(b.lost_revenue) - num(a.lost_revenue);
        if (d !== 0) return d;
        return String(a.item_id).localeCompare(String(b.item_id));
      });
    }
    return list;
  }, [items, search, sortLost]);

  return (
    <section className="panel">
      <div className="panel-head">
        <h2><LayoutList className="w-4 h-4 text-blue-700" aria-hidden="true" /> Shelves</h2>
        <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
          <input
            data-testid="item-search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Find by id or name"
            aria-label="Filter items"
            className="w-full sm:w-44 border border-slate-300 rounded px-2 py-1.5 text-sm bg-white"
          />
          <button
            type="button"
            data-testid="sort-lost"
            aria-pressed={sortLost}
            onClick={() => setSortLost(true)}
            className="btn"
          >
            <ArrowDownWideNarrow className="w-3.5 h-3.5" aria-hidden="true" />
            {sortLost ? "Lost, high to low" : "Sort by lost revenue"}
          </button>
        </div>
      </div>
      <div className="max-h-[520px] overflow-auto">
        <table data-testid="items-table" className="w-full min-w-[640px] text-sm border-collapse">
          <thead>
            <tr className="text-left text-xs text-slate-500">
              <th className="th">Item</th>
              <th className="th text-right">On shelf</th>
              <th className="th text-right">Lost</th>
              <th className="th text-right">Refills</th>
              <th className="th text-right">Pulled</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((it) => {
              const id = it.item_id;
              return (
                <tr key={id} data-testid={`item-row-${id}`} className="border-t border-slate-100">
                  <td className="td">
                    <div className="font-medium text-slate-900">{id}</div>
                    <div>{it.name}</div>
                    <div className="text-xs text-slate-500">{it.category}</div>
                  </td>
                  <td data-testid={`item-shelf-${id}`} data-value={num(it.shelf_qty)} className="td num">{count(it.shelf_qty)}</td>
                  <td data-testid={`item-lost-${id}`} data-value={num(it.lost_revenue)} className="td num">{rupees(it.lost_revenue)}</td>
                  <td data-testid={`item-refills-${id}`} data-value={num(it.refill_count)} className="td num">{count(it.refill_count)}</td>
                  <td data-testid={`item-pulled-${id}`} data-value={num(it.units_pulled)} className="td num">{count(it.units_pulled)}</td>
                </tr>
              );
            })}
            {rows.length === 0 && (
              <tr>
                <td colSpan={5} className="td text-slate-500">
                  {items.length === 0 ? "Shelves show up once a day is loaded." : "Nothing on the floor matches."}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </section>
  );
}

export function Chart({ points, baselineName }) {
  const label = baselineName === "inventory_only" ? "inventory only" : baselineName === "shelf_first" ? "shelf first" : "baseline";
  const w = 640;
  const h = 220;
  const padL = 64;
  const padR = 12;
  const padT = 16;
  const padB = 28;
  const seqs = points.map((p) => num(p.seq));
  const minSeq = seqs.length ? Math.min(...seqs) : 0;
  const maxSeq = seqs.length ? Math.max(...seqs) : 1;
  const span = Math.max(1, maxSeq - minSeq);
  let maxY = 1;
  for (const p of points) {
    maxY = Math.max(maxY, num(p.cost), num(p.baseline));
  }
  const xOf = (seq) => padL + ((num(seq) - minSeq) / span) * (w - padL - padR);
  const yOf = (v) => padT + (1 - num(v) / maxY) * (h - padT - padB);
  const line = (key) => points.map((p) => `${xOf(p.seq).toFixed(1)},${yOf(p[key]).toFixed(1)}`).join(" ");

  const ticks = [0, 0.5, 1].map((f) => {
    const v = Math.round(maxY * f);
    return { v, y: yOf(v) };
  });

  return (
    <section className="panel" data-testid="cost-chart">
      <div className="panel-head">
        <h2><LineChart className="w-4 h-4 text-blue-700" aria-hidden="true" /> Cost so far</h2>
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-slate-500">
          <span className="inline-flex items-center gap-1.5"><i className="w-3 h-0.5 bg-blue-700" /> Your cost</span>
          <span className="inline-flex items-center gap-1.5"><i className="w-3 h-0.5 bg-slate-400" /> Baseline · {label}</span>
        </div>
      </div>
      <div className="px-3 pb-3">
        <svg viewBox={`0 0 ${w} ${h}`} className="w-full h-auto" role="img" aria-label="Cumulative cost against the cheaper baseline">
          {ticks.map((t) => (
            <g key={t.v}>
              <line x1={padL} x2={w - padR} y1={t.y} y2={t.y} stroke="#e2e8f0" strokeWidth="1" />
              <text x={padL - 6} y={t.y + 3} textAnchor="end" fill="#64748b" fontSize="11">{compact(t.v)}</text>
            </g>
          ))}
          {points.length > 1 && (
            <>
              <polyline fill="none" stroke="#94a3b8" strokeWidth="2" points={line("baseline")} />
              <polyline fill="none" stroke="#1d4ed8" strokeWidth="2.4" points={line("cost")} />
            </>
          )}
          {points.length === 1 && (
            <circle cx={xOf(points[0].seq)} cy={yOf(points[0].cost)} r="3" fill="#1d4ed8" />
          )}
          {points.length === 0 && (
            <text x={w / 2} y={h / 2} textAnchor="middle" fill="#64748b" fontSize="12">Waiting for the first order</text>
          )}
        </svg>
      </div>
    </section>
  );
}

function compact(paise) {
  const r = paise / 100;
  if (Math.abs(r) >= 1e7) return (r / 1e7).toFixed(1) + " Cr";
  if (Math.abs(r) >= 1e5) return (r / 1e5).toFixed(1) + " L";
  if (Math.abs(r) >= 1000) return (r / 1000).toFixed(1) + "k";
  return String(Math.round(r));
}

export function EventFeed({ events, page, historical, onPage }) {
  const from = page.total === 0 ? 0 : page.offset + 1;
  const to = Math.min(page.offset + events.length, page.total);
  const canPrev = historical && page.offset > 0;
  const canNext = historical && page.offset + page.limit < page.total;

  return (
    <section className="panel" data-testid="event-feed">
      <div className="panel-head">
        <h2><ClipboardList className="w-4 h-4 text-blue-700" aria-hidden="true" /> {historical ? "Day ledger" : "Latest orders"}</h2>
        <span className="text-xs text-slate-500">
          {historical
            ? (page.total ? `${from}–${to} of ${count(page.total)}` : "No orders yet")
            : "Newest first, last 50"}
        </span>
      </div>
      <ul className="max-h-80 overflow-auto">
        {events.map((ev) => (
          <li key={ev.seq} className="px-4 py-2 border-t border-slate-100 text-sm">
            <div className="flex items-baseline gap-2">
              <b className="text-slate-900">#{ev.seq}</b>
              <span className={ev.type === "online" ? "tag bg-blue-50 text-blue-800" : "tag bg-slate-100 text-slate-600"}>
                {ev.type === "online" ? <Truck className="w-3 h-3" aria-hidden="true" /> : <Footprints className="w-3 h-3" aria-hidden="true" />}
                {ev.type === "online" ? "online" : "walk-in"}
              </span>
              <span className="text-slate-500">{ev.order_id}</span>
              <span className="text-slate-400 text-xs">{ev.ts}s</span>
            </div>
            <div className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-slate-600">
              {(ev.lines || []).map((ln) => (
                <span key={ln.item_id}>
                  {ln.item_id} ×{ln.qty}
                  {ev.type === "online" ? ` · shelf ${ln.from_shelf}` : ln.lost ? " · lost" : " · sold"}
                  {ln.refilled ? " · refill" : ""}
                </span>
              ))}
            </div>
          </li>
        ))}
        {events.length === 0 && <li className="px-4 py-4 text-sm text-slate-500">Waiting for the first order.</li>}
      </ul>
      {historical && page.total > page.limit && (
        <div className="flex justify-end gap-2 px-4 py-2 border-t border-slate-100">
          <button type="button" className="btn" disabled={!canPrev} onClick={() => onPage(Math.max(0, page.offset - page.limit))}>Prev</button>
          <button type="button" className="btn" disabled={!canNext} onClick={() => onPage(page.offset + page.limit)}>Next</button>
        </div>
      )}
    </section>
  );
}

export function History({ rows, activeId, onOpen }) {
  return (
    <section className="panel">
      <div className="panel-head">
        <h2><CalendarDays className="w-4 h-4 text-blue-700" aria-hidden="true" /> Finished days</h2>
        <span className="text-xs text-slate-500">{rows.length ? `${rows.length} on file` : "None yet"}</span>
      </div>
      <div className="overflow-auto">
        <table data-testid="history-table" className="w-full min-w-[560px] text-sm border-collapse">
          <thead>
            <tr className="text-left text-xs text-slate-500">
              <th className="th">Day</th>
              <th className="th text-right">Total cost</th>
              <th className="th text-right">Lost revenue</th>
              <th className="th text-right">Savings</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr
                key={row.day_id}
                data-testid={`history-row-${row.day_id}`}
                className={`border-t border-slate-100 cursor-pointer hover:bg-slate-50 ${row.day_id === activeId ? "bg-blue-50" : ""}`}
                onClick={() => onOpen(row.day_id)}
              >
                <td className="td font-medium">{row.day_id}</td>
                <td data-testid={`history-cost-${row.day_id}`} data-value={num(row.total_cost)} className="td num">{rupees(row.total_cost)}</td>
                <td data-testid={`history-lost-${row.day_id}`} data-value={num(row.lost_revenue)} className="td num">{rupees(row.lost_revenue)}</td>
                <td data-testid={`history-savings-${row.day_id}`} data-value={num(row.savings_vs_baseline)} className="td num">{rupees(row.savings_vs_baseline)}</td>
              </tr>
            ))}
            {rows.length === 0 && (
              <tr>
                <td colSpan={4} className="td text-slate-500">Finished days show up here after the last order.</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </section>
  );
}

export function Reports({ summary }) {
  const items = summary?.items || [];
  const totals = summary?.totals || {};
  const mix = [
    { name: "Refill", v: num(totals.refill_cost), tone: "bg-blue-700" },
    { name: "Warehouse pull", v: num(totals.online_pull_cost), tone: "bg-blue-500" },
    { name: "Lost sales", v: num(totals.lost_revenue), tone: "bg-slate-400" },
  ];

  const byCategory = useMemo(() => {
    const acc = new Map();
    for (const it of items) {
      const name = it.category || "Other";
      acc.set(name, (acc.get(name) || 0) + num(it.lost_revenue));
    }
    return [...acc.entries()]
      .map(([name, v]) => ({ name, v, tone: "bg-blue-700" }))
      .sort((a, b) => b.v - a.v || a.name.localeCompare(b.name));
  }, [items]);

  const topLost = useMemo(() => {
    return items
      .map((it) => ({ key: it.item_id, name: it.name || it.item_id, v: num(it.lost_revenue), title: it.item_id, tone: "bg-blue-700" }))
      .filter((row) => row.v > 0)
      .sort((a, b) => b.v - a.v || a.name.localeCompare(b.name))
      .slice(0, 6);
  }, [items]);

  return (
    <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <section className="panel">
        <div className="panel-head">
          <h2><PieChart className="w-4 h-4 text-blue-700" aria-hidden="true" /> Where the cost went</h2>
        </div>
        <div className="px-4 pb-4"><Bars rows={mix} format={rupees} /></div>
      </section>
      <section className="panel">
        <div className="panel-head">
          <h2><BarChart3 className="w-4 h-4 text-blue-700" aria-hidden="true" /> Lost sales by category</h2>
        </div>
        <div className="px-4 pb-4">
          {byCategory.length === 0
            ? <p className="text-sm text-slate-500">Categories show up once a day is loaded.</p>
            : <Bars rows={byCategory} format={rupees} />}
        </div>
      </section>
      <section className="panel">
        <div className="panel-head">
          <h2><PackageX className="w-4 h-4 text-blue-700" aria-hidden="true" /> Items with lost sales</h2>
        </div>
        <div className="px-4 pb-4">
          {topLost.length === 0
            ? <p className="text-sm text-slate-500">No lost walk-in sales on this day.</p>
            : <Bars rows={topLost} format={rupees} />}
        </div>
      </section>
    </div>
  );
}

function Bars({ rows, format }) {
  const max = Math.max(1, ...rows.map((r) => r.v));
  return (
    <ul className="space-y-2">
      {rows.map((r) => (
        <li key={r.key || r.name} title={r.title || r.name} className="text-xs">
          <div className="flex justify-between gap-3 mb-1">
            <span className="truncate text-slate-600">{r.name}</span>
            <span className="tabular-nums text-slate-700 shrink-0">{format(r.v)}</span>
          </div>
          <span className="block h-1.5 rounded-full bg-slate-100 overflow-hidden">
            <span className={`block h-full rounded-full ${r.tone || "bg-blue-700"}`} style={{ width: r.v > 0 ? `${(r.v / max) * 100}%` : "0%" }} />
          </span>
        </li>
      ))}
    </ul>
  );
}
