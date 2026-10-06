package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mallops/internal/metrics"
	"mallops/internal/model"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when the day id is not in the ledger.
var ErrNotFound = errors.New("day not found")

type Store struct {
	db   *sql.DB
	mu   sync.Mutex
	buf  []EventWrite
	jobs chan writeJob
}

type writeJob struct {
	batch []EventWrite
	done  chan error
}

// The hot path only appends to buf. A background writer commits a few hundred
// orders at a time so the harness is not waiting on sqlite. The finishing
// order waits until that batch (and everything queued before it) is durable.
const eventBatch = 400

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, err
	}
	// Readers can run while a batch is committing. Pragmas are in the DSN so
	// every pooled connection picks them up, not just the first one.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(0)

	s := &Store{
		db:   db,
		jobs: make(chan writeJob, 4),
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	go s.loop()
	return s, nil
}

func sqliteDSN(path string) string {
	slash := filepath.ToSlash(path)
	return "file:" + slash + "?mode=rwc&_pragma=journal_mode(WAL)&_pragma=synchronous(OFF)&_pragma=busy_timeout(8000)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-20000)"
}

func (s *Store) Close() error {
	err := s.Flush()
	close(s.jobs)
	if cerr := s.db.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS days (
    day_id TEXT PRIMARY KEY,
    status TEXT NOT NULL,
    events_total INTEGER NOT NULL,
    events_processed INTEGER NOT NULL,
    policy_name TEXT NOT NULL,
    total_cost INTEGER NOT NULL,
    refill_cost INTEGER NOT NULL,
    online_pull_cost INTEGER NOT NULL,
    lost_revenue INTEGER NOT NULL,
    refill_count INTEGER NOT NULL,
    units_lost INTEGER NOT NULL,
    units_pulled INTEGER NOT NULL,
    walk_in_revenue INTEGER NOT NULL,
    online_revenue INTEGER NOT NULL,
    gross_revenue INTEGER NOT NULL,
    baseline_shelf_first INTEGER NOT NULL,
    baseline_inventory_only INTEGER NOT NULL,
    baseline_total INTEGER NOT NULL,
    baseline_name TEXT NOT NULL,
    savings_vs_baseline INTEGER NOT NULL,
    loaded_at TEXT NOT NULL,
    finished_at TEXT
);

CREATE TABLE IF NOT EXISTS day_items (
    day_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    name TEXT NOT NULL,
    category TEXT NOT NULL,
    pos INTEGER NOT NULL,
    shelf_qty INTEGER NOT NULL,
    refill_count INTEGER NOT NULL,
    units_lost INTEGER NOT NULL,
    lost_revenue INTEGER NOT NULL,
    units_pulled INTEGER NOT NULL,
    pull_cost INTEGER NOT NULL,
    refill_cost INTEGER NOT NULL,
    PRIMARY KEY (day_id, item_id)
);

CREATE TABLE IF NOT EXISTS ledger (
    day_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    ts INTEGER NOT NULL,
    event_type TEXT NOT NULL,
    order_id TEXT NOT NULL,
    lines_json TEXT NOT NULL,
    cost_after INTEGER NOT NULL,
    baseline_after INTEGER NOT NULL,
    PRIMARY KEY (day_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_days_finished ON days(status, finished_at);
`)
	return err
}

type DaySeed struct {
	DayID         string
	EventsTotal   int
	PolicyName    string
	ShelfFirst    int64
	InventoryOnly int64
	BaselineTotal int64
	BaselineName  string
	Items         []model.ItemSnap
}

func (s *Store) ResetDay(seed DaySeed) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM ledger WHERE day_id = ?`, seed.DayID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM day_items WHERE day_id = ?`, seed.DayID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM days WHERE day_id = ?`, seed.DayID); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.Exec(`
INSERT INTO days (
    day_id, status, events_total, events_processed, policy_name,
    total_cost, refill_cost, online_pull_cost, lost_revenue,
    refill_count, units_lost, units_pulled, walk_in_revenue, online_revenue, gross_revenue,
    baseline_shelf_first, baseline_inventory_only, baseline_total, baseline_name,
    savings_vs_baseline, loaded_at, finished_at
) VALUES (?, 'ready', ?, 0, ?, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, ?, ?, ?, ?, ?, ?, NULL)`,
		seed.DayID, seed.EventsTotal, seed.PolicyName,
		seed.ShelfFirst, seed.InventoryOnly, seed.BaselineTotal, seed.BaselineName,
		seed.BaselineTotal, now,
	)
	if err != nil {
		return err
	}

	stmt, err := tx.Prepare(`
INSERT INTO day_items (
    day_id, item_id, name, category, pos, shelf_qty,
    refill_count, units_lost, lost_revenue, units_pulled, pull_cost, refill_cost
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range seed.Items {
		if _, err := stmt.Exec(seed.DayID, it.ItemID, it.Name, it.Category, it.Pos, it.ShelfQty,
			it.RefillCount, it.UnitsLost, it.LostRevenue, it.UnitsPulled, it.PullCost, it.RefillCost); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type EventWrite struct {
	DayID         string
	Seq           int
	Ts            int
	Type          string
	OrderID       string
	Lines         []model.LedgerLine
	Status        string
	Processed     int
	Totals        metrics.Totals
	BaselineTotal int64
	BaselineAfter int64
	Items         []model.ItemSnap
}

func (s *Store) loop() {
	for job := range s.jobs {
		var err error
		if len(job.batch) > 0 {
			err = s.writeBatch(job.batch)
		}
		if job.done != nil {
			job.done <- err
		} else if err != nil {
			log.Printf("ledger write: %v", err)
		}
	}
}

// Flush waits until every buffered order is committed.
func (s *Store) Flush() error {
	s.mu.Lock()
	batch := s.buf
	s.buf = nil
	s.mu.Unlock()
	done := make(chan error, 1)
	s.jobs <- writeJob{batch: batch, done: done}
	return <-done
}

func (s *Store) WriteEvent(w EventWrite) error {
	s.mu.Lock()
	s.buf = append(s.buf, w)
	var batch []EventWrite
	if w.Status == "finished" || len(s.buf) >= eventBatch {
		batch = s.buf
		s.buf = nil
	}
	finished := w.Status == "finished"
	s.mu.Unlock()
	if batch == nil {
		return nil
	}
	if finished {
		done := make(chan error, 1)
		s.jobs <- writeJob{batch: batch, done: done}
		return <-done
	}
	s.jobs <- writeJob{batch: batch}
	return nil
}

func (s *Store) writeBatch(batch []EventWrite) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ins, err := tx.Prepare(`
INSERT INTO ledger (day_id, seq, ts, event_type, order_id, lines_json, cost_after, baseline_after)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()

	// Later lines in the batch overwrite earlier shelf counters for the same item.
	type itemKey struct {
		day, id string
	}
	latest := make(map[itemKey]model.ItemSnap, 64)
	last := batch[len(batch)-1]

	for _, w := range batch {
		raw, err := json.Marshal(w.Lines)
		if err != nil {
			return err
		}
		if _, err := ins.Exec(w.DayID, w.Seq, w.Ts, w.Type, w.OrderID, string(raw), w.Totals.Cost(), w.BaselineAfter); err != nil {
			return err
		}
		for _, it := range w.Items {
			latest[itemKey{w.DayID, it.ItemID}] = it
		}
	}

	updItem, err := tx.Prepare(`
UPDATE day_items SET
    shelf_qty = ?, refill_count = ?, units_lost = ?, lost_revenue = ?,
    units_pulled = ?, pull_cost = ?, refill_cost = ?
WHERE day_id = ? AND item_id = ?`)
	if err != nil {
		return err
	}
	defer updItem.Close()
	for key, it := range latest {
		res, err := updItem.Exec(
			it.ShelfQty, it.RefillCount, it.UnitsLost, it.LostRevenue,
			it.UnitsPulled, it.PullCost, it.RefillCost, key.day, key.id,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return fmt.Errorf("no item row for %s", key.id)
		}
	}

	var finished any
	if last.Status == "finished" {
		finished = time.Now().UTC().Format(time.RFC3339Nano)
	}
	_, err = tx.Exec(`
UPDATE days SET
    status = ?, events_processed = ?,
    total_cost = ?, refill_cost = ?, online_pull_cost = ?, lost_revenue = ?,
    refill_count = ?, units_lost = ?, units_pulled = ?,
    walk_in_revenue = ?, online_revenue = ?, gross_revenue = ?,
    savings_vs_baseline = ?, finished_at = ?
WHERE day_id = ?`,
		last.Status, last.Processed,
		last.Totals.Cost(), last.Totals.RefillCost, last.Totals.OnlinePullCost, last.Totals.LostRevenue,
		last.Totals.RefillCount, last.Totals.UnitsLost, last.Totals.UnitsPulled,
		last.Totals.WalkRevenue, last.Totals.OnlineRevenue, last.Totals.Gross(),
		last.Totals.Savings(last.BaselineTotal), finished, last.DayID,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) History() ([]model.HistoryRow, error) {
	rows, err := s.db.Query(`
SELECT day_id, total_cost, lost_revenue, savings_vs_baseline
FROM days
WHERE status = 'finished'
ORDER BY finished_at ASC, day_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.HistoryRow, 0)
	for rows.Next() {
		var r model.HistoryRow
		if err := rows.Scan(&r.DayID, &r.TotalCost, &r.LostRevenue, &r.Savings); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Summary(dayID string) (model.Summary, error) {
	var sum model.Summary
	err := s.db.QueryRow(`
SELECT day_id, status, events_processed, events_total,
       refill_cost, online_pull_cost, lost_revenue, total_cost,
       refill_count, units_lost, units_pulled,
       walk_in_revenue, online_revenue, gross_revenue,
       baseline_shelf_first, baseline_inventory_only, baseline_total,
       savings_vs_baseline
FROM days WHERE day_id = ?`, dayID).Scan(
		&sum.DayID, &sum.Status, &sum.EventsProcessed, &sum.EventsTotal,
		&sum.Totals.RefillCost, &sum.Totals.OnlinePullCost, &sum.Totals.LostRevenue, &sum.Totals.TotalCost,
		&sum.Totals.RefillCount, &sum.Totals.UnitsLost, &sum.Totals.UnitsPulled,
		&sum.Totals.WalkRevenue, &sum.Totals.OnlineRevenue, &sum.Totals.GrossRevenue,
		&sum.Baseline.ShelfFirst, &sum.Baseline.InventoryOnly, &sum.Baseline.Total,
		&sum.Savings,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Summary{}, ErrNotFound
	}
	if err != nil {
		return model.Summary{}, err
	}

	rows, err := s.db.Query(`
SELECT item_id, name, category, shelf_qty, refill_count, units_lost, lost_revenue,
       units_pulled, pull_cost, refill_cost
FROM day_items WHERE day_id = ? ORDER BY pos ASC`, dayID)
	if err != nil {
		return model.Summary{}, err
	}
	defer rows.Close()
	sum.Items = make([]model.SummaryItem, 0)
	for rows.Next() {
		var it model.SummaryItem
		if err := rows.Scan(&it.ItemID, &it.Name, &it.Category, &it.ShelfQty, &it.RefillCount,
			&it.UnitsLost, &it.LostRevenue, &it.UnitsPulled, &it.PullCost, &it.RefillCost); err != nil {
			return model.Summary{}, err
		}
		sum.Items = append(sum.Items, it)
	}
	return sum, rows.Err()
}

type EventQuery struct {
	Order     string
	Limit     int
	Offset    int
	Unlimited bool
}

type EventPage struct {
	Total  int
	Events []model.LedgerEvent
}

func (s *Store) Events(dayID string, q EventQuery) (EventPage, error) {
	var processed int
	err := s.db.QueryRow(`SELECT events_processed FROM days WHERE day_id = ?`, dayID).Scan(&processed)
	if errors.Is(err, sql.ErrNoRows) {
		return EventPage{}, ErrNotFound
	}
	if err != nil {
		return EventPage{}, err
	}

	dir := "ASC"
	if strings.EqualFold(q.Order, "desc") {
		dir = "DESC"
	}
	query := `SELECT seq, ts, event_type, order_id, lines_json FROM ledger WHERE day_id = ? ORDER BY seq ` + dir
	args := []any{dayID}
	if !q.Unlimited {
		limit := q.Limit
		if limit < 1 {
			limit = 50
		}
		if limit > 2000 {
			limit = 2000
		}
		offset := q.Offset
		if offset < 0 {
			offset = 0
		}
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, offset)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return EventPage{}, err
	}
	defer rows.Close()

	events := make([]model.LedgerEvent, 0)
	for rows.Next() {
		var ev model.LedgerEvent
		var raw string
		if err := rows.Scan(&ev.Seq, &ev.Ts, &ev.Type, &ev.OrderID, &raw); err != nil {
			return EventPage{}, err
		}
		if err := json.Unmarshal([]byte(raw), &ev.Lines); err != nil {
			return EventPage{}, err
		}
		if ev.Lines == nil {
			ev.Lines = []model.LedgerLine{}
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return EventPage{}, err
	}
	return EventPage{Total: processed, Events: events}, nil
}

// CurveRow is one stored point on the cost chart, indexed by seq.
type CurveRow struct {
	Seq      int
	Ts       int
	Cost     int64
	Baseline int64
}

type CurveDump struct {
	BaselineName string
	Processed    int
	Rows         []CurveRow
}

func (s *Store) Curve(dayID string) (CurveDump, error) {
	var dump CurveDump
	err := s.db.QueryRow(`SELECT baseline_name, events_processed FROM days WHERE day_id = ?`, dayID).
		Scan(&dump.BaselineName, &dump.Processed)
	if errors.Is(err, sql.ErrNoRows) {
		return CurveDump{}, ErrNotFound
	}
	if err != nil {
		return CurveDump{}, err
	}
	rows, err := s.db.Query(`
SELECT seq, ts, cost_after, baseline_after FROM ledger WHERE day_id = ? ORDER BY seq ASC`, dayID)
	if err != nil {
		return CurveDump{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CurveRow
		if err := rows.Scan(&r.Seq, &r.Ts, &r.Cost, &r.Baseline); err != nil {
			return CurveDump{}, err
		}
		dump.Rows = append(dump.Rows, r)
	}
	return dump, rows.Err()
}
