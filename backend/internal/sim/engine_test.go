package sim

import (
	"testing"

	"mallops/internal/model"
)

func demoItem() model.Item {
	return model.Item{
		ID: "X", Name: "Demo tin", Category: "grocery",
		UnitPrice: 100, InitialShelf: 5, RefillPer: 10, PullPer: 15,
	}
}

func demoEvents() []model.Event {
	return []model.Event{
		{Seq: 1, Ts: 0, Type: model.WalkIn, OrderID: "w1", Lines: []model.Line{{ItemID: "X", Qty: 3}}},
		{Seq: 2, Ts: 1, Type: model.Online, OrderID: "o1", Lines: []model.Line{{ItemID: "X", Qty: 4}}},
		{Seq: 3, Ts: 2, Type: model.WalkIn, OrderID: "w2", Lines: []model.Line{{ItemID: "X", Qty: 6}}},
		{Seq: 4, Ts: 3, Type: model.WalkIn, OrderID: "w3", Lines: []model.Line{{ItemID: "X", Qty: 5}}},
	}
}

// The worked example from the rules: from_shelf = 2 on the only online line.
func TestWorkedExample(t *testing.T) {
	decide := func(seq, line int, itemID string, qty, shelf int) int {
		if seq == 2 {
			return 2
		}
		return 0
	}
	eng, _, err := Replay([]model.Item{demoItem()}, demoEvents(), decide)
	if err != nil {
		t.Fatal(err)
	}
	tot := eng.Totals()
	if tot.Cost() != 730 {
		t.Fatalf("cost %d", tot.Cost())
	}
	if tot.RefillCost != 100 || tot.RefillCount != 2 {
		t.Fatalf("refill %+v", tot)
	}
	if tot.OnlinePullCost != 30 || tot.UnitsPulled != 2 {
		t.Fatalf("pull %+v", tot)
	}
	if tot.LostRevenue != 600 || tot.UnitsLost != 6 {
		t.Fatalf("lost %+v", tot)
	}
	if tot.WalkRevenue != 800 || tot.OnlineRevenue != 400 || tot.Gross() != 1200 {
		t.Fatalf("revenue %+v gross %d", tot, tot.Gross())
	}
	shelf, _ := eng.Shelf("X")
	if shelf != 5 {
		t.Fatalf("shelf ended at %d", shelf)
	}
}

func TestRefillOnlyWhenEmpty(t *testing.T) {
	d := StepWalk(5, 5, 4, 100, 10)
	if d.Refilled || d.NewShelf != 1 || d.RefillCost != 0 {
		t.Fatalf("partial sale should not refill: %+v", d)
	}
	d = StepWalk(1, 5, 1, 100, 10)
	if !d.Refilled || d.NewShelf != 5 || d.RefillCost != 50 || d.WalkRevenue != 100 {
		t.Fatalf("last unit should refill: %+v", d)
	}
}

func TestLostLineLeavesShelf(t *testing.T) {
	d := StepWalk(5, 5, 6, 100, 10)
	if !d.Lost || d.NewShelf != 5 || d.Refilled || d.LostRevenue != 600 || d.UnitsLost != 6 {
		t.Fatalf("%+v", d)
	}
}

func TestLinesAreIndependent(t *testing.T) {
	items := []model.Item{
		{ID: "A", Name: "A", Category: "c", UnitPrice: 100, InitialShelf: 5, RefillPer: 10, PullPer: 15},
		{ID: "B", Name: "B", Category: "c", UnitPrice: 50, InitialShelf: 5, RefillPer: 8, PullPer: 12},
	}
	eng := NewEngine(items)
	lines := []model.Line{{ItemID: "A", Qty: 6}, {ItemID: "B", Qty: 2}}
	got, err := eng.ApplyWalk(lines)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Lost || got[1].Lost {
		t.Fatalf("lines: %+v", got)
	}
	a, _ := eng.Shelf("A")
	b, _ := eng.Shelf("B")
	if a != 5 || b != 3 {
		t.Fatalf("shelves A=%d B=%d", a, b)
	}
	if eng.Totals().LostRevenue != 600 || eng.Totals().WalkRevenue != 100 {
		t.Fatalf("%+v", eng.Totals())
	}
}

func TestClamp(t *testing.T) {
	cases := []struct {
		from, qty, shelf, want int
	}{
		{0, 4, 5, 0},
		{-3, 4, 5, 0},
		{9, 4, 2, 2},
		{3, 4, 5, 3},
		{4, 4, 5, 4},
		{4, 4, 4, 4},
	}
	for _, c := range cases {
		if got := Clamp(c.from, c.qty, c.shelf); got != c.want {
			t.Errorf("clamp(%d,%d,%d)=%d want %d", c.from, c.qty, c.shelf, got, c.want)
		}
	}

	d, used := StepOnline(2, 5, 4, 99, 100, 15, 10)
	if used != 2 || d.Pulled != 2 || d.PullCost != 30 || !d.Refilled || d.NewShelf != 5 {
		t.Fatalf("used %d delta %+v", used, d)
	}
	d, used = StepOnline(5, 5, 4, -7, 100, 15, 10)
	if used != 0 || d.Pulled != 4 || d.Refilled || d.NewShelf != 5 || d.OnlineRevenue != 400 {
		t.Fatalf("used %d delta %+v", used, d)
	}
}
