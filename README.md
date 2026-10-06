# Mall floor desk

Backend on port 8080, owner dashboard on port 3000. `docker compose up --build` starts both, plus the sqlite file on a volume.

```bash
docker compose up --build
```

Locally, without Docker:

```bash
cd backend && go run ./cmd/server
cd frontend && npm install && npm run dev
```

`POLICY` selects the online split: `dp` (default), `shelf_first`, or `inventory_only`. See `.env.example`.

Replay a day with the harness (Python 3.10+ and `requests`):

```bash
python mall-task/harness/run_day.py \
  --base-url http://127.0.0.1:8080 \
  --items mall-task/data/items.csv \
  --day mall-task/days/sample_day_1.json \
  --rate 0 \
  --out results/
```

## 1. System Architecture & Data Model

### 1.1 Tech Stack Justification

- **Backend:** Go 1.23, standard-library `net/http`.
  The harness sends one event at a time and waits. Go is a comfortable fit: the hot path is a shelf update plus a map lookup, and the process stays up across days without a framework in the way. Money is `int64` paise end to end.
- **Database:** SQLite (WAL, `synchronous=OFF`) via `modernc.org/sqlite`, so the binary has no cgo and the Docker image does not need a second service.
  There is a single writer. A row-per-event ledger in a SQL file is enough, and history survives for the whole process lifetime. Postgres would add a network round trip on a path that is already one request per order; that cost is not buying isolation we need.
- **Frontend:** React 18 on Vite, styled with Tailwind, with Lucide for the small icons. The page polls `/summary`, `/events?limit=50&order=desc`, and `/series` every 500ms. Search and sort live in the table's own state, so typing does not wait on the poll. The extra bar charts are rolled up from the same summary (cost split, lost sales by category, top items). Fifty item rows and fifty feed rows are cheap; nothing is virtualized because nothing is large enough to need it.

### 1.2 Database Schema & Ledger Storage

Three tables:

- `days` — one row per loaded day: status, running totals, both baseline costs, and the cheaper baseline's name.
- `day_items` — shelf quantity and per-item counters, ordered by the position in the load payload.
- `ledger` — one row per processed event, primary key `(day_id, seq)`, with the line outcomes as JSON plus the cumulative cost after that event.

Writes are buffered. The request path appends the order to a slice and returns. A background goroutine commits about 400 orders in one transaction, and only the last order of the day waits until that commit (and every batch ahead of it) has landed. Several orders may be in flight at once: each `seq` waits until it is the next one, then the shelf update runs. A skipped `seq`, with nothing earlier already on its way, is still `409`. The live dashboard reads the in-memory mirror, so it does not sit behind the batch. `GET /api/v1/day/:day_id/events` for the day currently in memory is served from that log; once another day is loaded, the same route reads `ledger` ordered by `seq`.

### 1.3 High-Rate UI State Management (50 events/s)

The harness can send 50 events per second. The page does not render per event. One poll every half second replaces the KPI snapshot, the latest 50 orders, and a downsampled cost series (at most a few hundred points). That is the batching. Reloading the tab calls `GET /api/v1/session` and paints whatever day is loaded.

## 2. Algorithmic Decision Policy (Core Defense)

### 2.1 Problem Formulation

Shelves do not share stock, and a line never repeats an item inside one order. The day's cost is the sum of per-item costs, so during `POST /api/v1/day/load` each item is solved on its own.

For one item the state is the shelf level at the start of its next line, an integer from 1 to `initial_shelf_qty`. We walk the item's lines backwards. A walk-in line has one legal outcome. An online line tries every `from_shelf` in `0..min(qty, S)` and keeps the cheapest. The cost of a line is refill cost + warehouse pull + lost revenue, from the same step function the live mirror uses. Stock left at close is worth nothing, so the value after the last line is 0.

That is exact dynamic programming with perfect information, not a heuristic. The opening shelf is free; a refill is paid only when a line lands on zero, and it always restores `initial_shelf_qty`.

### 2.2 Decision Rule & Invariant

`Prepare` stores, for each online line, the `from_shelf` that won when the shelf was on the optimal trajectory. When the order actually arrives, `FromShelf` returns that integer, clamped to `min(qty, S)` so a drifted mirror cannot ask for stock that is not there.

The trade-off the search is making, line by line:

1. Units taken from the shelf avoid `online_pull_cost_per_unit_paise`.
2. Units left on the shelf are what keep a later walk-in from paying `unit_price_paise` on the whole line. That price is larger than either handling cost, so a lost walk-in dominates.
3. Emptying the shelf pays for a full refill (`initial_shelf_qty * refill_cost_per_unit_paise`) and then the shelf is full again. Sometimes that is cheaper than pulling, sometimes it strands a walk-in that needed the last few units. The backward pass prices both.

On an exact tie the smaller `from_shelf` wins, so we do not spend shelf stock when it does not change the cost.

Both yardsticks (shelf-first and inventory-only) are replayed through the same engine. If the search ever came back more expensive than the cheaper yardstick, the day would be served with that yardstick instead. On the sample days it does not.

### 2.3 Algorithmic Complexity Analysis

Let `L_i` be the number of lines that mention item `i`, `C_i` its opening shelf, `Q` the maximum online quantity on a line (15 in the published bounds).

- **Planning (`POST /day/load`):** time `O(Σ_i L_i · C_i · Q)`, space `O(max_i L_i · C_i)` while the action table for one item is alive, then `O(number of online lines)` for the frozen decisions. Items run with up to 4 workers. On sample day 1 this was about 0.4 seconds.
- **Dispatch (`POST /day/events`):** time `O(lines in the order)`, which is at most 6. The decision is a map lookup. Space for the live day is `O(N)` for the ledger and the two cumulative cost series.

## 3. Empirical Benchmark Results

Both sample days were replayed with `harness/run_day.py --rate 0`. The harness totals matched the reference optimum on each day, with zero clamped lines and zero failures.

| Metric | Sample Day 1 (30k events) | Sample Day 2 (35k events) |
|---|---:|---:|
| **Total Cost (C)** | 973,284,900 paise | 1,353,975,950 paise |
| **Refill Cost** | 777,272,500 paise | 974,970,200 paise |
| **Online Pull Cost** | 177,687,600 paise | 223,612,650 paise |
| **Lost Revenue** | 18,324,800 paise | 155,393,100 paise |
| **Cheaper Baseline (C_base)** | 2,485,934,450 paise | 4,431,194,650 paise |
| **Reference Optimal (C_opt)** | 973,284,900 paise | 1,353,975,950 paise |
| **Net Savings (C_base − C)** | 1,512,649,550 paise | 3,077,218,700 paise |
| **Day Score (0 – 100)** | **100 / 100** | **100 / 100** |
| **Planning Time (`/day/load`)** | 0.42 s | 0.12 s |
| **Throughput (`/day/events`)** | ~79 events/s in the local Python harness; ~8,600 events/s server-side | ~80 events/s in the same harness |
| **Clamped Lines Count** | 0 | 0 |

The Python harness calls `requests.post` once per event. On this Windows machine that opens a fresh connection and sits around 80 events/s, which is the client, not the handler. A Go client against the same API completed 4,000 mixed events in 462ms (about 8,600/s), including the background sqlite batches.

Planning times are what `/day/load` printed: 0.42 s for day 1 (`opt=973284900`) and 0.12 s for day 2 (`opt=1353975950`). The harness then scored both days at 100, with the component split in the table and zero clamped lines.

## 4. Modularity & Live Interview Defense (R1 & R5)

### 4.1 Architecture & Policy Decoupling (R1 Compliance)

- **Policy interface:** `backend/internal/policy/policy.go` — `Planner`
- **Implementation:** `backend/internal/policy/dp.go` — `Lookahead`
- **Yardsticks:** `backend/internal/policy/baseline.go` — `ShelfFirst`, `InventoryOnly`
- **Rules:** `backend/internal/sim/step.go` — `StepWalk`, `StepOnline`, `applyRefill`
- **Mirror:** `backend/internal/sim/engine.go`
- **Objective:** `backend/internal/metrics/totals.go` — `LineCost`, `Totals.Cost`
- **HTTP:** `backend/internal/api/api.go`
- **Ledger:** `backend/internal/store/store.go`

`POLICY=shelf_first` or `POLICY=inventory_only` swaps the planner in `cmd/server/main.go`. HTTP, the mirror, and the tables do not change. Baselines used for the KPI cards are always computed by replaying those same two types through `sim.Replay`.

### 4.2 Live Code Modification Readiness

1. **Refill when `S <= K` instead of `S == 0`.**
   Change `refillTriggered` in `backend/internal/sim/step.go`. `StepWalk` and `StepOnline` both call `applyRefill`, and the backward pass calls those steps, so the mirror, the yardsticks, and the plan pick up the new rule together. Tests in `engine_test.go` and `dp_test.go` are the ones to update.

2. **Dropping an online line when the pull is not worth it.**
   The harness always sells the whole online line and always adds `qty * price` to revenue. A variant that could refuse a line would add an action in `solveItem` (`backend/internal/policy/dp.go`) and a branch in `StepOnline`. The response shape the harness reads (`from_shelf` per line) would not, by itself, express a refusal.

3. **Refill delivers a fixed 50 units instead of restoring `initial_shelf_qty`.**
   That is the body of `applyRefill`: the `moved` quantity (what we pay for) and `NewShelf` (where the shelf ends up). Today both are `initial`. A fixed batch changes those two lines and nothing else in the engine.

## 5. Deployment Information

Live at `https://hrd.sanghtech.com`.