package service

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"mallops/internal/model"
	"mallops/internal/policy"
	"mallops/internal/sim"
	"mallops/internal/store"
)

// Service ties the mirror, the policy and the ledger together.
// Orders for the live day run under one lock, in seq order. A burst may
// arrive together: each seq waits its turn. A real gap, with no earlier
// seq already in flight, is still rejected. Reads of finished days go
// straight to sqlite.
type Service struct {
	db  *store.Store
	pol policy.Planner

	mu     sync.Mutex
	active *activeDay
	curves map[string]*curve

	// queued counts in-flight posts by seq. bells wakes waiters when the
	// set changes or the next seq is applied.
	queued map[int]int
	bells  []chan struct{}
}

type activeDay struct {
	id        string
	status    string
	total     int
	decide    sim.Decide
	eng       *sim.Engine
	curve     *curve
	baseCost  int64
	shelfCost int64
	invCost   int64
	log       []model.LedgerEvent
}

type curve struct {
	baselineName string
	processed    int
	ts           []int
	our          []int64
	base         []int64
}

func New(db *store.Store, pol policy.Planner) *Service {
	if pol == nil {
		pol = &policy.Lookahead{}
	}
	return &Service{
		db:     db,
		pol:    pol,
		curves: make(map[string]*curve),
		queued: make(map[int]int),
	}
}

// aheadGrace is how long a seq ahead of the mirror waits for an earlier
// one from the same burst to show up. After that, a lone skip is 409.
const aheadGrace = 200 * time.Millisecond

// aheadHard is the cap while an earlier seq is actually in flight.
const aheadHard = 15 * time.Second

type Session struct {
	DayID  string `json:"day_id"`
	Status string `json:"status"`
}

func (s *Service) Session() Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		return Session{Status: "idle"}
	}
	return Session{DayID: s.active.id, Status: s.active.status}
}

// Load throws away the in-memory day, plans the new one, and records baselines.
// Previous finished days stay in the database. Reloading the same id replaces that row.
func (s *Service) Load(dayID string, items []model.Item, events []model.Event) (int, error) {
	if strings.TrimSpace(dayID) == "" {
		return 0, fmt.Errorf("%w: day_id is required", ErrBadInput)
	}
	if len(items) == 0 {
		return 0, fmt.Errorf("%w: items is empty", ErrBadInput)
	}

	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		if it.ID == "" {
			return 0, fmt.Errorf("%w: item is missing an id", ErrBadInput)
		}
		if _, ok := seen[it.ID]; ok {
			return 0, fmt.Errorf("%w: duplicate item %s", ErrBadInput, it.ID)
		}
		seen[it.ID] = struct{}{}
		if it.InitialShelf < 1 {
			return 0, fmt.Errorf("%w: %s has initial_shelf_qty < 1", ErrBadInput, it.ID)
		}
	}

	evs := make([]model.Event, len(events))
	copy(evs, events)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Seq < evs[j].Seq })
	for i := range evs {
		ev := &evs[i]
		if ev.Type != model.WalkIn && ev.Type != model.Online {
			return 0, fmt.Errorf("%w: seq %d has type %q", ErrBadInput, ev.Seq, ev.Type)
		}
		if len(ev.Lines) == 0 {
			return 0, fmt.Errorf("%w: seq %d has no lines", ErrBadInput, ev.Seq)
		}
		for _, ln := range ev.Lines {
			if _, ok := seen[ln.ItemID]; !ok {
				return 0, fmt.Errorf("%w: seq %d mentions unknown item %s", ErrBadInput, ev.Seq, ln.ItemID)
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	started := time.Now()
	shelfEng, shelfCum, err := sim.Replay(items, evs, policy.ShelfFirst{}.FromShelf)
	if err != nil {
		return 0, err
	}
	invEng, invCum, err := sim.Replay(items, evs, policy.InventoryOnly{}.FromShelf)
	if err != nil {
		return 0, err
	}
	shelfCost := shelfEng.Cost()
	invCost := invEng.Cost()
	baseCost := shelfCost
	baseCum := shelfCum
	baseName := "shelf_first"
	if invCost < shelfCost {
		baseCost = invCost
		baseCum = invCum
		baseName = "inventory_only"
	}

	opt, err := s.pol.Prepare(items, evs)
	if err != nil {
		return 0, err
	}
	decide := s.pol.FromShelf
	used := s.pol.Name()
	if used == "lookahead" {
		check, _, err := sim.Replay(items, evs, decide)
		if err != nil {
			return 0, err
		}
		got := check.Cost()
		if got != opt {
			return 0, fmt.Errorf("planner replay mismatch: reported %d replayed %d", opt, got)
		}
		if got > baseCost {
			// Should not happen if the search is right. Still refuse to ship
			// a plan that loses to the cheaper yardstick.
			if invCost < shelfCost {
				decide = policy.InventoryOnly{}.FromShelf
				used = "inventory_only"
			} else {
				decide = policy.ShelfFirst{}.FromShelf
				used = "shelf_first"
			}
			log.Printf("lookahead cost %d lost to baseline %d, serving %s", got, baseCost, used)
		}
	}

	n := len(evs)
	ts := make([]int, n+1)
	for i := range evs {
		seq := evs[i].Seq
		if seq >= 0 && seq < len(ts) {
			ts[seq] = evs[i].Ts
		}
	}
	our := make([]int64, n+1)
	base := make([]int64, n+1)
	copy(base, baseCum)

	eng := sim.NewEngine(items)
	seed := store.DaySeed{
		DayID:         dayID,
		EventsTotal:   n,
		PolicyName:    used,
		ShelfFirst:    shelfCost,
		InventoryOnly: invCost,
		BaselineTotal: baseCost,
		BaselineName:  baseName,
		Items:         eng.Snaps(),
	}
	if err := s.db.Flush(); err != nil {
		return 0, err
	}
	if err := s.db.ResetDay(seed); err != nil {
		return 0, err
	}

	c := &curve{
		baselineName: baseName,
		processed:    0,
		ts:           ts,
		our:          our,
		base:         base,
	}
	s.curves[dayID] = c
	s.active = &activeDay{
		id:        dayID,
		status:    "ready",
		total:     n,
		decide:    decide,
		eng:       eng,
		curve:     c,
		baseCost:  baseCost,
		shelfCost: shelfCost,
		invCost:   invCost,
		log:       make([]model.LedgerEvent, 0, n),
	}

	log.Printf("day %s ready events=%d policy=%s opt=%d shelf_first=%d inventory_only=%d base=%s %d in %s",
		dayID, n, used, opt, shelfCost, invCost, baseName, baseCost, time.Since(started).Round(time.Millisecond))
	return n, nil
}

type WalkResult struct {
	Seq    int    `json:"seq"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

type OnlineLine struct {
	ItemID    string `json:"item_id"`
	FromShelf int    `json:"from_shelf"`
}

type OnlineResult struct {
	Seq   int          `json:"seq"`
	Type  string       `json:"type"`
	Lines []OnlineLine `json:"lines"`
}

// Ingest applies one event and writes the ledger row before returning.
// Calls for seq N+1, N+2, ... may overlap. They queue and run in order.
func (s *Service) Ingest(ev model.Event) (any, error) {
	if ev.Type != model.WalkIn && ev.Type != model.Online {
		return nil, fmt.Errorf("%w: type %q", ErrBadInput, ev.Type)
	}
	if err := s.waitTurn(ev.Seq); err != nil {
		return nil, err
	}
	defer s.unlockTurn(ev.Seq)
	want := ev.Seq
	for _, ln := range ev.Lines {
		if _, ok := s.active.eng.Shelf(ln.ItemID); !ok {
			return nil, fmt.Errorf("%w: unknown item %s", ErrBadInput, ln.ItemID)
		}
	}

	var (
		lines []model.LedgerLine
		err   error
		resp  any
	)
	if ev.Type == model.WalkIn {
		lines, err = s.active.eng.ApplyWalk(ev.Lines)
		resp = WalkResult{Seq: ev.Seq, Type: model.WalkIn, Status: "ok"}
	} else {
		ks := make([]int, len(ev.Lines))
		for i, ln := range ev.Lines {
			shelf, ok := s.active.eng.Shelf(ln.ItemID)
			if !ok {
				return nil, fmt.Errorf("%w: unknown item %s", ErrBadInput, ln.ItemID)
			}
			ks[i] = s.active.decide(ev.Seq, i, ln.ItemID, ln.Qty, shelf)
		}
		lines, err = s.active.eng.ApplyOnline(ev.Lines, ks)
		ol := make([]OnlineLine, len(lines))
		for i, ln := range lines {
			ol[i] = OnlineLine{ItemID: ln.ItemID, FromShelf: ln.FromShelf}
		}
		resp = OnlineResult{Seq: ev.Seq, Type: model.Online, Lines: ol}
	}
	if err != nil {
		if errors.Is(err, sim.ErrUnknownItem) {
			return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
		}
		return nil, err
	}

	status := "running"
	if want == s.active.total {
		status = "finished"
	}
	cost := s.active.eng.Cost()
	if ev.Seq >= 0 && ev.Seq < len(s.active.curve.our) {
		s.active.curve.our[ev.Seq] = cost
	}
	s.active.curve.processed = want
	s.active.status = status

	baseAfter := int64(0)
	if ev.Seq >= 0 && ev.Seq < len(s.active.curve.base) {
		baseAfter = s.active.curve.base[ev.Seq]
	}

	snaps := make([]model.ItemSnap, 0, len(ev.Lines))
	seen := make(map[string]struct{}, len(ev.Lines))
	for _, ln := range ev.Lines {
		if _, ok := seen[ln.ItemID]; ok {
			continue
		}
		seen[ln.ItemID] = struct{}{}
		snap, ok := s.active.eng.Snap(ln.ItemID)
		if ok {
			snaps = append(snaps, snap)
		}
	}

	if lines == nil {
		lines = []model.LedgerLine{}
	}
	s.active.log = append(s.active.log, model.LedgerEvent{
		Seq: ev.Seq, Ts: ev.Ts, Type: ev.Type, OrderID: ev.OrderID, Lines: lines,
	})

	err = s.db.WriteEvent(store.EventWrite{
		DayID:         s.active.id,
		Seq:           ev.Seq,
		Ts:            ev.Ts,
		Type:          ev.Type,
		OrderID:       ev.OrderID,
		Lines:         lines,
		Status:        status,
		Processed:     want,
		Totals:        s.active.eng.Totals(),
		BaselineTotal: s.active.baseCost,
		BaselineAfter: baseAfter,
		Items:         snaps,
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// waitTurn returns with s.mu held when seq is the next order to apply.
func (s *Service) waitTurn(seq int) error {
	s.mu.Lock()
	s.queued[seq]++
	s.ring()
	grace := time.Now().Add(aheadGrace)
	hard := time.Now().Add(aheadHard)
	for {
		if s.active == nil || s.active.eng == nil {
			s.drop(seq)
			s.mu.Unlock()
			return ErrNoDay
		}
		want := s.active.curve.processed + 1
		if seq == want {
			return nil
		}
		if seq < want {
			s.drop(seq)
			s.mu.Unlock()
			return &OrderError{Expected: want}
		}
		waitingOn := s.earlier(seq)
		deadline := grace
		if waitingOn {
			deadline = hard
		}
		if !waitingOn && time.Now().After(grace) {
			s.drop(seq)
			s.mu.Unlock()
			return &OrderError{Expected: want}
		}
		if time.Now().After(hard) {
			s.drop(seq)
			s.mu.Unlock()
			return &OrderError{Expected: want}
		}
		s.park(deadline)
	}
}

func (s *Service) earlier(seq int) bool {
	for q, n := range s.queued {
		if q < seq && n > 0 {
			return true
		}
	}
	return false
}

func (s *Service) drop(seq int) {
	s.queued[seq]--
	if s.queued[seq] <= 0 {
		delete(s.queued, seq)
	}
	s.ring()
}

func (s *Service) unlockTurn(seq int) {
	s.drop(seq)
	s.mu.Unlock()
}

// park waits until ring or the deadline. Caller holds s.mu.
func (s *Service) park(until time.Time) {
	ch := make(chan struct{}, 1)
	s.bells = append(s.bells, ch)
	s.mu.Unlock()
	timer := time.NewTimer(time.Until(until))
	select {
	case <-ch:
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	case <-timer.C:
	}
	s.mu.Lock()
	kept := s.bells[:0]
	for _, b := range s.bells {
		if b != ch {
			kept = append(kept, b)
		}
	}
	s.bells = kept
}

func (s *Service) ring() {
	for _, ch := range s.bells {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.bells = nil
}

func (s *Service) Summary(dayID string) (model.Summary, error) {
	s.mu.Lock()
	if s.active != nil && s.active.id == dayID {
		sum := s.active.summary()
		s.mu.Unlock()
		return sum, nil
	}
	s.mu.Unlock()
	sum, err := s.db.Summary(dayID)
	if errors.Is(err, store.ErrNotFound) {
		return model.Summary{}, ErrNotFound
	}
	return sum, err
}

func (a *activeDay) summary() model.Summary {
	tot := a.eng.Totals()
	snaps := a.eng.Snaps()
	items := make([]model.SummaryItem, len(snaps))
	for i, sn := range snaps {
		items[i] = model.SummaryItem{
			ItemID:      sn.ItemID,
			Name:        sn.Name,
			Category:    sn.Category,
			ShelfQty:    sn.ShelfQty,
			RefillCount: sn.RefillCount,
			UnitsLost:   sn.UnitsLost,
			LostRevenue: sn.LostRevenue,
			UnitsPulled: sn.UnitsPulled,
			PullCost:    sn.PullCost,
			RefillCost:  sn.RefillCost,
		}
	}
	return model.Summary{
		DayID:           a.id,
		Status:          a.status,
		EventsProcessed: a.curve.processed,
		EventsTotal:     a.total,
		Totals: model.SummaryTotals{
			RefillCost:     tot.RefillCost,
			OnlinePullCost: tot.OnlinePullCost,
			LostRevenue:    tot.LostRevenue,
			TotalCost:      tot.Cost(),
			RefillCount:    tot.RefillCount,
			UnitsLost:      tot.UnitsLost,
			UnitsPulled:    tot.UnitsPulled,
			WalkRevenue:    tot.WalkRevenue,
			OnlineRevenue:  tot.OnlineRevenue,
			GrossRevenue:   tot.Gross(),
		},
		Baseline: model.SummaryBaseline{
			ShelfFirst:    a.shelfCost,
			InventoryOnly: a.invCost,
			Total:         a.baseCost,
		},
		Savings: tot.Savings(a.baseCost),
		Items:   items,
	}
}

func (s *Service) History() ([]model.HistoryRow, error) {
	rows, err := s.db.History()
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []model.HistoryRow{}
	}
	return rows, nil
}

type EventPage struct {
	DayID  string              `json:"day_id"`
	Order  string              `json:"order"`
	Offset int                 `json:"offset"`
	Limit  int                 `json:"limit"`
	Total  int                 `json:"total"`
	Events []model.LedgerEvent `json:"events"`
}

func pageLog(log []model.LedgerEvent, order string, limit, offset int, unlimited bool) ([]model.LedgerEvent, int, int, int) {
	total := len(log)
	if unlimited {
		limit = total
		offset = 0
	}
	if limit < 1 {
		limit = 50
	}
	if !unlimited && limit > 2000 {
		limit = 2000
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	if log == nil {
		log = []model.LedgerEvent{}
	}
	var out []model.LedgerEvent
	if order == "desc" {
		hi := total - offset
		lo := hi - limit
		if hi < 0 {
			hi = 0
		}
		if lo < 0 {
			lo = 0
		}
		out = make([]model.LedgerEvent, 0, hi-lo)
		for i := hi - 1; i >= lo; i-- {
			out = append(out, log[i])
		}
	} else {
		hi := offset + limit
		if hi > total {
			hi = total
		}
		out = append([]model.LedgerEvent(nil), log[offset:hi]...)
	}
	if out == nil {
		out = []model.LedgerEvent{}
	}
	return out, total, limit, offset
}

func (s *Service) Events(dayID, order string, limit, offset int, unlimited bool) (EventPage, error) {
	if order != "desc" {
		order = "asc"
	}
	s.mu.Lock()
	if s.active != nil && s.active.id == dayID {
		evs, total, lim, off := pageLog(s.active.log, order, limit, offset, unlimited)
		s.mu.Unlock()
		return EventPage{
			DayID: dayID, Order: order, Offset: off, Limit: lim, Total: total, Events: evs,
		}, nil
	}
	s.mu.Unlock()

	page, err := s.db.Events(dayID, store.EventQuery{
		Order: order, Limit: limit, Offset: offset, Unlimited: unlimited,
	})
	if errors.Is(err, store.ErrNotFound) {
		return EventPage{}, ErrNotFound
	}
	if err != nil {
		return EventPage{}, err
	}
	if unlimited {
		limit = page.Total
		offset = 0
	}
	if page.Events == nil {
		page.Events = []model.LedgerEvent{}
	}
	return EventPage{
		DayID:  dayID,
		Order:  order,
		Offset: offset,
		Limit:  limit,
		Total:  page.Total,
		Events: page.Events,
	}, nil
}

type Point struct {
	Seq      int   `json:"seq"`
	Ts       int   `json:"ts"`
	Cost     int64 `json:"cost"`
	Baseline int64 `json:"baseline"`
}

type Series struct {
	DayID        string  `json:"day_id"`
	BaselineName string  `json:"baseline_name"`
	Points       []Point `json:"points"`
}

func (s *Service) Series(dayID string, maxPoints int) (Series, error) {
	s.mu.Lock()
	if c := s.curves[dayID]; c != nil {
		out := Series{DayID: dayID, BaselineName: c.baselineName, Points: c.points(maxPoints)}
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()

	dump, err := s.db.Curve(dayID)
	if errors.Is(err, store.ErrNotFound) {
		return Series{}, ErrNotFound
	}
	if err != nil {
		return Series{}, err
	}
	built := curveFromDump(dump)

	s.mu.Lock()
	if existing := s.curves[dayID]; existing != nil {
		built = existing
	} else {
		s.curves[dayID] = built
	}
	out := Series{DayID: dayID, BaselineName: built.baselineName, Points: built.points(maxPoints)}
	s.mu.Unlock()
	return out, nil
}

func curveFromDump(d store.CurveDump) *curve {
	n := d.Processed
	if n < 0 {
		n = 0
	}
	c := &curve{
		baselineName: d.BaselineName,
		processed:    n,
		ts:           make([]int, n+1),
		our:          make([]int64, n+1),
		base:         make([]int64, n+1),
	}
	for _, row := range d.Rows {
		if row.Seq < 0 || row.Seq > n {
			continue
		}
		c.ts[row.Seq] = row.Ts
		c.our[row.Seq] = row.Cost
		c.base[row.Seq] = row.Baseline
	}
	return c
}

func (c *curve) points(max int) []Point {
	if max < 2 {
		max = 240
	}
	n := c.processed
	if n < 0 {
		n = 0
	}
	if n == 0 {
		return []Point{{Seq: 0, Ts: 0, Cost: 0, Baseline: 0}}
	}
	// Small days: send every event, the chart can draw it.
	if n+1 <= max {
		out := make([]Point, 0, n+1)
		for i := 0; i <= n; i++ {
			out = append(out, c.point(i))
		}
		return out
	}
	out := make([]Point, 0, max)
	prev := -1
	for i := 0; i < max; i++ {
		idx := i * n / (max - 1)
		if i == max-1 {
			idx = n
		}
		if idx == prev {
			continue
		}
		prev = idx
		out = append(out, c.point(idx))
	}
	return out
}

func (c *curve) point(i int) Point {
	p := Point{Seq: i}
	if i >= 0 && i < len(c.ts) {
		p.Ts = c.ts[i]
		p.Cost = c.our[i]
		p.Baseline = c.base[i]
	}
	return p
}
