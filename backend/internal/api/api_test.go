package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"mallops/internal/model"
	"mallops/internal/service"
	"mallops/internal/store"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "mall.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := service.New(db, nil)
	return httptest.NewServer(New(svc))
}

func TestHealthAndOutOfOrder(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	res, err := http.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("health %d", res.StatusCode)
	}

	ev := model.Event{Seq: 2, Ts: 0, Type: model.WalkIn, OrderID: "w", Lines: []model.Line{{ItemID: "X", Qty: 1}}}
	res = postJSON(t, ts.URL+"/api/v1/day/events", ev)
	if res.StatusCode != 400 {
		t.Fatalf("events before load: %d", res.StatusCode)
	}

	body := map[string]any{
		"day_id": "tiny",
		"items": []model.Item{{
			ID: "X", Name: "Demo", Category: "c",
			UnitPrice: 100, InitialShelf: 5, RefillPer: 10, PullPer: 15,
		}},
		"events": []model.Event{
			{Seq: 1, Ts: 0, Type: model.WalkIn, OrderID: "w1", Lines: []model.Line{{ItemID: "X", Qty: 3}}},
			{Seq: 2, Ts: 1, Type: model.Online, OrderID: "o1", Lines: []model.Line{{ItemID: "X", Qty: 4}}},
			{Seq: 3, Ts: 2, Type: model.WalkIn, OrderID: "w2", Lines: []model.Line{{ItemID: "X", Qty: 6}}},
			{Seq: 4, Ts: 3, Type: model.WalkIn, OrderID: "w3", Lines: []model.Line{{ItemID: "X", Qty: 5}}},
		},
	}
	res = postJSON(t, ts.URL+"/api/v1/day/load", body)
	if res.StatusCode != 200 {
		t.Fatalf("load %d", res.StatusCode)
	}

	res = postJSON(t, ts.URL+"/api/v1/day/events", body["events"].([]model.Event)[1])
	if res.StatusCode != 409 {
		t.Fatalf("want 409, got %d", res.StatusCode)
	}
	var order map[string]any
	if err := json.NewDecoder(res.Body).Decode(&order); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if order["error"] != "out_of_order" || order["expected"] != float64(1) {
		t.Fatalf("order body %#v", order)
	}

	for _, ev := range body["events"].([]model.Event) {
		res = postJSON(t, ts.URL+"/api/v1/day/events", ev)
		if res.StatusCode != 200 {
			t.Fatalf("seq %d -> %d", ev.Seq, res.StatusCode)
		}
		var raw map[string]any
		json.NewDecoder(res.Body).Decode(&raw)
		res.Body.Close()
		if ev.Type == model.Online {
			lines := raw["lines"].([]any)
			fs := lines[0].(map[string]any)["from_shelf"]
			if fs != float64(2) {
				t.Fatalf("from_shelf %v", fs)
			}
		}
	}

	res, err = http.Get(ts.URL + "/api/v1/day/tiny/summary")
	if err != nil {
		t.Fatal(err)
	}
	var sum model.Summary
	if err := json.NewDecoder(res.Body).Decode(&sum); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if sum.Status != "finished" || sum.Totals.TotalCost != 730 || sum.Totals.LostRevenue != 600 {
		t.Fatalf("summary %+v totals %+v", sum, sum.Totals)
	}
	if sum.Totals.GrossRevenue != 1200 || sum.Baseline.Total != 730 || sum.Savings != 0 {
		t.Fatalf("money %+v base %+v savings %d", sum.Totals, sum.Baseline, sum.Savings)
	}
	if len(sum.Items) != 1 || sum.Items[0].ShelfQty != 5 || sum.Items[0].Name != "Demo" {
		t.Fatalf("items %+v", sum.Items)
	}

	res, err = http.Get(ts.URL + "/api/v1/days")
	if err != nil {
		t.Fatal(err)
	}
	var days []model.HistoryRow
	json.NewDecoder(res.Body).Decode(&days)
	res.Body.Close()
	if len(days) != 1 || days[0].DayID != "tiny" || days[0].TotalCost != 730 {
		t.Fatalf("history %+v", days)
	}
}

func TestBurstIngest(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	const n = 500
	const workers = 40
	items := []model.Item{{
		ID: "X", Name: "X", Category: "c",
		UnitPrice: 100, InitialShelf: 30, RefillPer: 5, PullPer: 9,
	}}
	events := make([]model.Event, n)
	for i := 0; i < n; i++ {
		typ := model.WalkIn
		if i%2 == 0 {
			typ = model.Online
		}
		events[i] = model.Event{
			Seq: i + 1, Ts: i, Type: typ, OrderID: "b",
			Lines: []model.Line{{ItemID: "X", Qty: 1}},
		}
	}
	res := postJSON(t, ts.URL+"/api/v1/day/load", map[string]any{
		"day_id": "burst", "items": items, "events": events,
	})
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("load %d", res.StatusCode)
	}

	var next atomic.Int64
	next.Store(1)
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	client := ts.Client()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				seq := int(next.Add(1) - 1)
				if seq > n {
					return
				}
				raw, _ := json.Marshal(events[seq-1])
				resp, err := client.Post(ts.URL+"/api/v1/day/events", "application/json", bytes.NewReader(raw))
				if err != nil {
					errCh <- err
					return
				}
				resp.Body.Close()
				if resp.StatusCode != 200 {
					errCh <- fmt.Errorf("seq %d -> %d", seq, resp.StatusCode)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	res, err := http.Get(ts.URL + "/api/v1/day/burst/summary")
	if err != nil {
		t.Fatal(err)
	}
	var sum model.Summary
	json.NewDecoder(res.Body).Decode(&sum)
	res.Body.Close()
	if sum.Status != "finished" || sum.EventsProcessed != n {
		t.Fatalf("status %s processed %d", sum.Status, sum.EventsProcessed)
	}
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return res
}
