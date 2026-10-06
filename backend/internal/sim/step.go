package sim

// Delta is the effect of one order line on a single shelf.
type Delta struct {
	NewShelf      int
	RefillCost    int64
	RefillCount   int
	PullCost      int64
	Pulled        int
	LostRevenue   int64
	UnitsLost     int
	WalkRevenue   int64
	OnlineRevenue int64
	Lost          bool
	Refilled      bool
}

// Clamp is the harness rule for from_shelf: missing/negative becomes 0,
// and we never take more than the line or the shelf currently holds.
func Clamp(fromShelf, qty, shelf int) int {
	if fromShelf < 0 {
		fromShelf = 0
	}
	maxTake := qty
	if shelf < maxTake {
		maxTake = shelf
	}
	if maxTake < 0 {
		maxTake = 0
	}
	if fromShelf > maxTake {
		return maxTake
	}
	return fromShelf
}

// refillTriggered is the rule "refill exactly when the shelf hits zero".
// A live rule change (for example S <= K) starts here.
func refillTriggered(shelfAfter int) bool {
	return shelfAfter == 0
}

// applyRefill charges a full restock and puts the shelf back to its opening level.
// The charge and the restored quantity are the same today (initial_shelf_qty).
// If a refill ever delivered a fixed batch instead, both lines below change together.
func applyRefill(shelfAfter, initial int, refillPer int64, d *Delta) {
	if !refillTriggered(shelfAfter) {
		d.NewShelf = shelfAfter
		return
	}
	moved := initial
	d.Refilled = true
	d.RefillCount = 1
	d.RefillCost = int64(moved) * refillPer
	d.NewShelf = initial
}

// StepWalk sells the line only when the shelf can cover it. Otherwise the
// customer walks out with nothing and the shelf is left alone.
func StepWalk(shelf, initial, qty int, price, refillPer int64) Delta {
	var d Delta
	if qty <= shelf {
		d.WalkRevenue = int64(qty) * price
		applyRefill(shelf-qty, initial, refillPer, &d)
		return d
	}
	d.Lost = true
	d.UnitsLost = qty
	d.LostRevenue = int64(qty) * price
	d.NewShelf = shelf
	return d
}

// StepOnline always fulfils the line. `used` is what actually left the shelf
// after clamping, which is what we report back to the harness.
func StepOnline(shelf, initial, qty, fromShelf int, price, pullPer, refillPer int64) (Delta, int) {
	used := Clamp(fromShelf, qty, shelf)
	var d Delta
	pulled := qty - used
	d.Pulled = pulled
	d.PullCost = int64(pulled) * pullPer
	d.OnlineRevenue = int64(qty) * price
	applyRefill(shelf-used, initial, refillPer, &d)
	return d, used
}
