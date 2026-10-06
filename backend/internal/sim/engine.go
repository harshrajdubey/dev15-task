package sim

import (
	"fmt"

	"mallops/internal/metrics"
	"mallops/internal/model"
)

// ErrUnknownItem means an order mentioned a product that was not in the load payload.
var ErrUnknownItem = fmt.Errorf("unknown item")

type shelfItem struct {
	id, name, category string
	pos                int
	cap                int
	price              int64
	refillPer          int64
	pullPer            int64

	shelf       int
	refillCount int64
	refillCost  int64
	unitsLost   int64
	lostRevenue int64
	unitsPulled int64
	pullCost    int64
}

// Engine is the mirror of the mall: one shelf per item, updated with the same
// line rules the harness uses. It does not choose from_shelf; the policy does.
type Engine struct {
	items []shelfItem
	index map[string]int
	tot   metrics.Totals
}

func NewEngine(items []model.Item) *Engine {
	e := &Engine{
		items: make([]shelfItem, len(items)),
		index: make(map[string]int, len(items)),
	}
	for i, it := range items {
		e.items[i] = shelfItem{
			id:        it.ID,
			name:      it.Name,
			category:  it.Category,
			pos:       i,
			cap:       it.InitialShelf,
			price:     it.UnitPrice,
			refillPer: it.RefillPer,
			pullPer:   it.PullPer,
			shelf:     it.InitialShelf,
		}
		e.index[it.ID] = i
	}
	return e
}

func (e *Engine) Cost() int64 { return e.tot.Cost() }

func (e *Engine) Totals() metrics.Totals { return e.tot }

func (e *Engine) Shelf(id string) (int, bool) {
	i, ok := e.index[id]
	if !ok {
		return 0, false
	}
	return e.items[i].shelf, true
}

func (e *Engine) ApplyWalk(lines []model.Line) ([]model.LedgerLine, error) {
	out := make([]model.LedgerLine, len(lines))
	for i, ln := range lines {
		it, err := e.item(ln.ItemID)
		if err != nil {
			return nil, err
		}
		d := StepWalk(it.shelf, it.cap, ln.Qty, it.price, it.refillPer)
		e.absorb(it, d)
		from := 0
		if !d.Lost {
			from = ln.Qty
		}
		out[i] = model.LedgerLine{
			ItemID:    ln.ItemID,
			Qty:       ln.Qty,
			FromShelf: from,
			Lost:      d.Lost,
			Refilled:  d.Refilled,
		}
	}
	return out, nil
}

func (e *Engine) ApplyOnline(lines []model.Line, fromShelf []int) ([]model.LedgerLine, error) {
	out := make([]model.LedgerLine, len(lines))
	for i, ln := range lines {
		it, err := e.item(ln.ItemID)
		if err != nil {
			return nil, err
		}
		ask := 0
		if i < len(fromShelf) {
			ask = fromShelf[i]
		}
		d, used := StepOnline(it.shelf, it.cap, ln.Qty, ask, it.price, it.pullPer, it.refillPer)
		e.absorb(it, d)
		out[i] = model.LedgerLine{
			ItemID:    ln.ItemID,
			Qty:       ln.Qty,
			FromShelf: used,
			Pulled:    d.Pulled,
			Lost:      false,
			Refilled:  d.Refilled,
		}
	}
	return out, nil
}

func (e *Engine) item(id string) (*shelfItem, error) {
	i, ok := e.index[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownItem, id)
	}
	return &e.items[i], nil
}

func (e *Engine) absorb(it *shelfItem, d Delta) {
	it.shelf = d.NewShelf
	it.refillCount += int64(d.RefillCount)
	it.refillCost += d.RefillCost
	it.unitsLost += int64(d.UnitsLost)
	it.lostRevenue += d.LostRevenue
	it.unitsPulled += int64(d.Pulled)
	it.pullCost += d.PullCost
	e.tot.Add(d.RefillCost, d.RefillCount, d.PullCost, d.Pulled, d.LostRevenue, d.UnitsLost, d.WalkRevenue, d.OnlineRevenue)
}

func (e *Engine) Snap(id string) (model.ItemSnap, bool) {
	i, ok := e.index[id]
	if !ok {
		return model.ItemSnap{}, false
	}
	return snapOf(&e.items[i]), true
}

func (e *Engine) Snaps() []model.ItemSnap {
	out := make([]model.ItemSnap, len(e.items))
	for i := range e.items {
		out[i] = snapOf(&e.items[i])
	}
	return out
}

func snapOf(it *shelfItem) model.ItemSnap {
	return model.ItemSnap{
		ItemID:      it.id,
		Name:        it.name,
		Category:    it.category,
		Pos:         it.pos,
		ShelfQty:    it.shelf,
		RefillCount: it.refillCount,
		UnitsLost:   it.unitsLost,
		LostRevenue: it.lostRevenue,
		UnitsPulled: it.unitsPulled,
		PullCost:    it.pullCost,
		RefillCost:  it.refillCost,
	}
}
