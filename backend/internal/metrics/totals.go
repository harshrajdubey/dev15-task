package metrics

// LineCost is the objective for a single line: refill + warehouse pull + lost sales.
// Revenue is not part of it. The day total is the same sum over the whole day.
func LineCost(refill, pull, lost int64) int64 {
	return refill + pull + lost
}

// Totals are the running day figures. Shelf quantities live on the simulation,
// not here — this struct only adds money and counts.
type Totals struct {
	RefillCost     int64
	OnlinePullCost int64
	LostRevenue    int64
	RefillCount    int64
	UnitsLost      int64
	UnitsPulled    int64
	WalkRevenue    int64
	OnlineRevenue  int64
}

func (t *Totals) Add(refillCost int64, refillN int, pull int64, pulled int, lost int64, unitsLost int, walk, online int64) {
	t.RefillCost += refillCost
	t.RefillCount += int64(refillN)
	t.OnlinePullCost += pull
	t.UnitsPulled += int64(pulled)
	t.LostRevenue += lost
	t.UnitsLost += int64(unitsLost)
	t.WalkRevenue += walk
	t.OnlineRevenue += online
}

func (t Totals) Cost() int64 {
	return LineCost(t.RefillCost, t.OnlinePullCost, t.LostRevenue)
}

func (t Totals) Gross() int64 {
	return t.WalkRevenue + t.OnlineRevenue
}

func (t Totals) Savings(baseline int64) int64 {
	return baseline - t.Cost()
}
