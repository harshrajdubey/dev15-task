package policy

import "mallops/internal/model"

// Planner decides how many units of an online line come off the shelf.
// Prepare may look at the whole day. FromShelf is what the live event path calls.
// Swap the implementation in main (or with POLICY=) without touching HTTP or the mirror.
type Planner interface {
	Name() string
	Prepare(items []model.Item, events []model.Event) (int64, error)
	FromShelf(seq, line int, itemID string, qty, shelf int) int
}
