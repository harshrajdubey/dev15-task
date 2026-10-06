package model

// Summary is the day KPI payload. Extra item fields (name, category) are
// there so the floor desk can search without a second request.
type Summary struct {
	DayID           string          `json:"day_id"`
	Status          string          `json:"status"`
	EventsProcessed int             `json:"events_processed"`
	EventsTotal     int             `json:"events_total"`
	Totals          SummaryTotals   `json:"totals"`
	Baseline        SummaryBaseline `json:"baseline"`
	Savings         int64           `json:"savings_vs_baseline"`
	Items           []SummaryItem   `json:"items"`
}

type SummaryTotals struct {
	RefillCost     int64 `json:"refill_cost"`
	OnlinePullCost int64 `json:"online_pull_cost"`
	LostRevenue    int64 `json:"lost_revenue"`
	TotalCost      int64 `json:"total_cost"`
	RefillCount    int64 `json:"refill_count"`
	UnitsLost      int64 `json:"units_lost"`
	UnitsPulled    int64 `json:"units_pulled_from_inventory"`
	WalkRevenue    int64 `json:"walk_in_revenue_captured"`
	OnlineRevenue  int64 `json:"online_revenue"`
	GrossRevenue   int64 `json:"gross_revenue"`
}

type SummaryBaseline struct {
	ShelfFirst    int64 `json:"shelf_first_cost"`
	InventoryOnly int64 `json:"inventory_only_cost"`
	Total         int64 `json:"total_cost"`
}

type SummaryItem struct {
	ItemID      string `json:"item_id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	ShelfQty    int    `json:"shelf_qty"`
	RefillCount int64  `json:"refill_count"`
	UnitsLost   int64  `json:"units_lost"`
	LostRevenue int64  `json:"lost_revenue"`
	UnitsPulled int64  `json:"units_pulled"`
	PullCost    int64  `json:"pull_cost"`
	RefillCost  int64  `json:"refill_cost"`
}

type HistoryRow struct {
	DayID       string `json:"day_id"`
	TotalCost   int64  `json:"total_cost"`
	LostRevenue int64  `json:"lost_revenue"`
	Savings     int64  `json:"savings_vs_baseline"`
}
