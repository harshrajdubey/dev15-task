package policy

import (
	"fmt"
	"runtime"
	"sync"

	"mallops/internal/metrics"
	"mallops/internal/model"
	"mallops/internal/sim"
)

// Lookahead is a per-item backward induction over the known day.
// Shelves don't interact, so the cheapest day is the sum of the cheapest
// plans for each item. We keep the winning from_shelf for every shelf level,
// then walk forward from a full shelf and freeze one number per online line.
//
// On an exact cost tie we keep the smaller from_shelf (the loop goes upward
// and only replaces on a strict improvement). That prefers leaving stock
// when it does not change the objective.
type Lookahead struct {
	mu     sync.RWMutex
	choice map[uint64]int
}

func (p *Lookahead) Name() string { return "lookahead" }

func (p *Lookahead) Prepare(items []model.Item, events []model.Event) (int64, error) {
	groups := make(map[string][]occ, len(items))
	for i := range events {
		ev := &events[i]
		online := ev.Type == model.Online
		for li := range ev.Lines {
			ln := &ev.Lines[li]
			groups[ln.ItemID] = append(groups[ln.ItemID], occ{
				seq: ev.Seq, line: li, qty: ln.Qty, online: online,
			})
		}
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		total    int64
		firstErr error
		choice   = make(map[uint64]int)
	)

	for i := range items {
		it := items[i]
		rows := groups[it.ID]
		wg.Add(1)
		go func(it model.Item, got []occ) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			cost, local, err := solveItem(it, got)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			total += cost
			for k, v := range local {
				choice[k] = v
			}
		}(it, rows)
	}
	wg.Wait()
	if firstErr != nil {
		return 0, firstErr
	}

	p.mu.Lock()
	p.choice = choice
	p.mu.Unlock()
	return total, nil
}

func (p *Lookahead) FromShelf(seq, line int, _ string, qty, shelf int) int {
	p.mu.RLock()
	k, ok := p.choice[lineKey(seq, line)]
	p.mu.RUnlock()
	if !ok {
		return 0
	}
	return sim.Clamp(k, qty, shelf)
}

type occ struct {
	seq, line, qty int
	online         bool
}

func lineKey(seq, line int) uint64 {
	return (uint64(seq) << 8) | uint64(line)
}

func solveItem(it model.Item, occs []occ) (int64, map[uint64]int, error) {
	if len(occs) == 0 {
		return 0, nil, nil
	}
	capN := it.InitialShelf
	if capN < 1 {
		return 0, nil, fmt.Errorf("item %s has no shelf capacity", it.ID)
	}

	n := len(occs)
	actions := make([][]int32, n)
	next := make([]int64, capN+1)
	cur := make([]int64, capN+1)

	for i := n - 1; i >= 0; i-- {
		e := occs[i]
		if e.online {
			actions[i] = make([]int32, capN+1)
		}
		for s := 1; s <= capN; s++ {
			if !e.online {
				d := sim.StepWalk(s, capN, e.qty, it.UnitPrice, it.RefillPer)
				cur[s] = metrics.LineCost(d.RefillCost, d.PullCost, d.LostRevenue) + next[d.NewShelf]
				continue
			}
			maxK := e.qty
			if maxK > s {
				maxK = s
			}
			d, _ := sim.StepOnline(s, capN, e.qty, 0, it.UnitPrice, it.PullPer, it.RefillPer)
			best := metrics.LineCost(d.RefillCost, d.PullCost, d.LostRevenue) + next[d.NewShelf]
			bestK := 0
			for k := 1; k <= maxK; k++ {
				dk, _ := sim.StepOnline(s, capN, e.qty, k, it.UnitPrice, it.PullPer, it.RefillPer)
				total := metrics.LineCost(dk.RefillCost, dk.PullCost, dk.LostRevenue) + next[dk.NewShelf]
				if total < best {
					best = total
					bestK = k
				}
			}
			cur[s] = best
			actions[i][s] = int32(bestK)
		}
		next, cur = cur, next
	}

	start := next[capN]
	local := make(map[uint64]int)
	s := capN
	for i, e := range occs {
		if s < 1 || s > capN {
			return 0, nil, fmt.Errorf("item %s shelf %d left the legal range", it.ID, s)
		}
		if !e.online {
			d := sim.StepWalk(s, capN, e.qty, it.UnitPrice, it.RefillPer)
			s = d.NewShelf
			continue
		}
		k := int(actions[i][s])
		local[lineKey(e.seq, e.line)] = k
		d, _ := sim.StepOnline(s, capN, e.qty, k, it.UnitPrice, it.PullPer, it.RefillPer)
		s = d.NewShelf
	}
	return start, local, nil
}
