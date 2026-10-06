package policy

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"mallops/internal/model"
	"mallops/internal/sim"
)

func TestLookaheadWorkedExample(t *testing.T) {
	item := model.Item{
		ID: "X", Name: "Demo tin", Category: "grocery",
		UnitPrice: 100, InitialShelf: 5, RefillPer: 10, PullPer: 15,
	}
	events := []model.Event{
		{Seq: 1, Ts: 0, Type: model.WalkIn, OrderID: "w1", Lines: []model.Line{{ItemID: "X", Qty: 3}}},
		{Seq: 2, Ts: 1, Type: model.Online, OrderID: "o1", Lines: []model.Line{{ItemID: "X", Qty: 4}}},
		{Seq: 3, Ts: 2, Type: model.WalkIn, OrderID: "w2", Lines: []model.Line{{ItemID: "X", Qty: 6}}},
		{Seq: 4, Ts: 3, Type: model.WalkIn, OrderID: "w3", Lines: []model.Line{{ItemID: "X", Qty: 5}}},
	}
	var la Lookahead
	opt, err := la.Prepare([]model.Item{item}, events)
	if err != nil {
		t.Fatal(err)
	}
	if opt != 730 {
		t.Fatalf("opt %d, want 730", opt)
	}
	// Shelf is still full at the moment FromShelf is asked; the stored answer is 2.
	if got := la.FromShelf(2, 0, "X", 4, 5); got != 2 {
		t.Fatalf("from_shelf %d", got)
	}
	eng, _, err := sim.Replay([]model.Item{item}, events, la.FromShelf)
	if err != nil {
		t.Fatal(err)
	}
	if eng.Cost() != 730 {
		t.Fatalf("replay %d", eng.Cost())
	}

	sf, _, err := sim.Replay([]model.Item{item}, events, ShelfFirst{}.FromShelf)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Cost() != 730 {
		t.Fatalf("shelf-first %d", sf.Cost())
	}
	inv, _, err := sim.Replay([]model.Item{item}, events, InventoryOnly{}.FromShelf)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Cost() != 1160 {
		t.Fatalf("inventory-only %d", inv.Cost())
	}
}

// Online demand shows up before a small walk-in. Taking the whole shelf is
// worse than leaving enough for the walk-in and paying the warehouse for the rest.
func TestLookaheadLeavesStockForWalkIn(t *testing.T) {
	item := model.Item{
		ID: "X", Name: "X", Category: "c",
		UnitPrice: 100, InitialShelf: 5, RefillPer: 10, PullPer: 15,
	}
	events := []model.Event{
		{Seq: 1, Type: model.Online, OrderID: "o", Lines: []model.Line{{ItemID: "X", Qty: 4}}},
		{Seq: 2, Type: model.WalkIn, OrderID: "w", Lines: []model.Line{{ItemID: "X", Qty: 2}}},
	}
	var la Lookahead
	opt, err := la.Prepare([]model.Item{item}, events)
	if err != nil {
		t.Fatal(err)
	}
	if opt != 30 {
		t.Fatalf("opt %d", opt)
	}
	if got := la.FromShelf(1, 0, "X", 4, 5); got != 2 {
		t.Fatalf("from_shelf %d", got)
	}
	sf, _, _ := sim.Replay([]model.Item{item}, events, ShelfFirst{}.FromShelf)
	inv, _, _ := sim.Replay([]model.Item{item}, events, InventoryOnly{}.FromShelf)
	if sf.Cost() != 200 || inv.Cost() != 60 {
		t.Fatalf("baselines shelf %d inv %d", sf.Cost(), inv.Cost())
	}
	if opt >= sf.Cost() || opt >= inv.Cost() {
		t.Fatalf("lookahead should beat both baselines, got %d", opt)
	}
}

func TestTwoItemsMatchReplay(t *testing.T) {
	items := []model.Item{
		{ID: "A", Name: "A", Category: "c", UnitPrice: 100, InitialShelf: 4, RefillPer: 5, PullPer: 9},
		{ID: "B", Name: "B", Category: "c", UnitPrice: 80, InitialShelf: 3, RefillPer: 4, PullPer: 7},
	}
	events := []model.Event{
		{Seq: 1, Type: model.WalkIn, OrderID: "1", Lines: []model.Line{{ItemID: "A", Qty: 2}, {ItemID: "B", Qty: 1}}},
		{Seq: 2, Type: model.Online, OrderID: "2", Lines: []model.Line{{ItemID: "B", Qty: 3}, {ItemID: "A", Qty: 4}}},
		{Seq: 3, Type: model.WalkIn, OrderID: "3", Lines: []model.Line{{ItemID: "A", Qty: 3}}},
		{Seq: 4, Type: model.Online, OrderID: "4", Lines: []model.Line{{ItemID: "A", Qty: 1}, {ItemID: "B", Qty: 2}}},
	}
	var la Lookahead
	opt, err := la.Prepare(items, events)
	if err != nil {
		t.Fatal(err)
	}
	eng, _, err := sim.Replay(items, events, la.FromShelf)
	if err != nil {
		t.Fatal(err)
	}
	if eng.Cost() != opt {
		t.Fatalf("replay %d opt %d", eng.Cost(), opt)
	}
}

func TestLookaheadMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for trial := 0; trial < 25; trial++ {
		capN := 2 + rng.Intn(5)
		price := int64(40 + rng.Intn(180))
		refill := int64(1 + rng.Intn(12))
		pull := refill + int64(1+rng.Intn(20))
		n := 5 + rng.Intn(4)
		events := make([]model.Event, n)
		for i := 0; i < n; i++ {
			online := rng.Intn(2) == 0
			qty := 1 + rng.Intn(capN)
			typ := model.WalkIn
			if online {
				typ = model.Online
				qty = 1 + rng.Intn(4)
			}
			events[i] = model.Event{
				Seq: i + 1, Ts: i, Type: typ, OrderID: fmt.Sprintf("e%d", i),
				Lines: []model.Line{{ItemID: "A", Qty: qty}},
			}
		}
		item := model.Item{
			ID: "A", Name: "A", Category: "c",
			UnitPrice: price, InitialShelf: capN, RefillPer: refill, PullPer: pull,
		}
		var la Lookahead
		opt, err := la.Prepare([]model.Item{item}, events)
		if err != nil {
			t.Fatal(err)
		}
		brute := bruteCost(item, events)
		if opt != brute {
			t.Fatalf("trial %d opt %d brute %d", trial, opt, brute)
		}
		eng, _, err := sim.Replay([]model.Item{item}, events, la.FromShelf)
		if err != nil {
			t.Fatal(err)
		}
		if eng.Cost() != brute {
			t.Fatalf("trial %d replay %d brute %d", trial, eng.Cost(), brute)
		}
	}
}

func bruteCost(item model.Item, events []model.Event) int64 {
	best := int64(math.MaxInt64)
	var walk func(i, shelf int, cost int64)
	walk = func(i, shelf int, cost int64) {
		if i == len(events) {
			if cost < best {
				best = cost
			}
			return
		}
		ev := events[i]
		ln := ev.Lines[0]
		if ev.Type != model.Online {
			d := sim.StepWalk(shelf, item.InitialShelf, ln.Qty, item.UnitPrice, item.RefillPer)
			walk(i+1, d.NewShelf, cost+d.LostRevenue+d.RefillCost)
			return
		}
		maxK := ln.Qty
		if shelf < maxK {
			maxK = shelf
		}
		for k := 0; k <= maxK; k++ {
			d, _ := sim.StepOnline(shelf, item.InitialShelf, ln.Qty, k, item.UnitPrice, item.PullPer, item.RefillPer)
			walk(i+1, d.NewShelf, cost+d.PullCost+d.RefillCost)
		}
	}
	walk(0, item.InitialShelf, 0)
	return best
}
