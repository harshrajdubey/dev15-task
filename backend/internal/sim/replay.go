package sim

import "mallops/internal/model"

// Decide picks from_shelf for one online line given the shelf right now.
type Decide func(seq, line int, itemID string, qty, shelf int) int

// Replay runs a whole day through a fresh engine. The returned curve is
// cumulative cost indexed by seq, with index 0 equal to zero (before open).
// Walk-in lines ignore decide. Unknown event types are treated as walk-ins
// only when the caller already checked them; we still route on the type string.
func Replay(items []model.Item, events []model.Event, decide Decide) (*Engine, []int64, error) {
	eng := NewEngine(items)
	cum := make([]int64, len(events)+1)
	for i := range events {
		ev := &events[i]
		if ev.Type == model.Online {
			ks := make([]int, len(ev.Lines))
			for li := range ev.Lines {
				shelf, _ := eng.Shelf(ev.Lines[li].ItemID)
				if decide != nil {
					ks[li] = decide(ev.Seq, li, ev.Lines[li].ItemID, ev.Lines[li].Qty, shelf)
				}
			}
			if _, err := eng.ApplyOnline(ev.Lines, ks); err != nil {
				return nil, nil, err
			}
		} else {
			if _, err := eng.ApplyWalk(ev.Lines); err != nil {
				return nil, nil, err
			}
		}
		// Prefer the event's own seq when it lines up with 1..N.
		idx := i + 1
		if ev.Seq > 0 && ev.Seq < len(cum) {
			idx = ev.Seq
		}
		cum[idx] = eng.Cost()
	}
	return eng, cum, nil
}
