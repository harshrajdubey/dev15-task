package model

// Item is one product the mall sells. Money fields are paise.
type Item struct {
	ID           string `json:"item_id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	UnitPrice    int64  `json:"unit_price_paise"`
	InitialShelf int    `json:"initial_shelf_qty"`
	RefillPer    int64  `json:"refill_cost_per_unit_paise"`
	PullPer      int64  `json:"online_pull_cost_per_unit_paise"`
}

type Line struct {
	ItemID string `json:"item_id"`
	Qty    int    `json:"qty"`
}

type Event struct {
	Seq     int    `json:"seq"`
	Ts      int    `json:"ts"`
	Type    string `json:"type"`
	OrderID string `json:"order_id"`
	Lines   []Line `json:"lines"`
}

const (
	WalkIn = "walk_in"
	Online = "online"
)

// LedgerLine is what we keep for one order line after it has been applied.
type LedgerLine struct {
	ItemID    string `json:"item_id"`
	Qty       int    `json:"qty"`
	FromShelf int    `json:"from_shelf"`
	Pulled    int    `json:"pulled"`
	Lost      bool   `json:"lost"`
	Refilled  bool   `json:"refilled"`
}

type LedgerEvent struct {
	Seq     int          `json:"seq"`
	Ts      int          `json:"ts"`
	Type    string       `json:"type"`
	OrderID string       `json:"order_id"`
	Lines   []LedgerLine `json:"lines"`
}

// ItemSnap is the per-product counters the dashboard table reads.
type ItemSnap struct {
	ItemID      string
	Name        string
	Category    string
	Pos         int
	ShelfQty    int
	RefillCount int64
	UnitsLost   int64
	LostRevenue int64
	UnitsPulled int64
	PullCost    int64
	RefillCost  int64
}
