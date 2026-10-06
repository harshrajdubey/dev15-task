package policy

import "mallops/internal/model"

// ShelfFirst takes as much as the shelf currently holds. Cheap per order,
// and it is one of the two yardsticks we score against.
type ShelfFirst struct{}

func (ShelfFirst) Name() string { return "shelf_first" }

func (ShelfFirst) Prepare([]model.Item, []model.Event) (int64, error) { return 0, nil }

func (ShelfFirst) FromShelf(_, _ int, _ string, qty, shelf int) int {
	if qty < shelf {
		return qty
	}
	return shelf
}

// InventoryOnly never touches the shelf. Walk-ins keep whatever was there;
// every online unit pays the warehouse price.
type InventoryOnly struct{}

func (InventoryOnly) Name() string { return "inventory_only" }

func (InventoryOnly) Prepare([]model.Item, []model.Event) (int64, error) { return 0, nil }

func (InventoryOnly) FromShelf(_, _ int, _ string, _, _ int) int { return 0 }
