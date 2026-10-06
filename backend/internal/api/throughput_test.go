package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"mallops/internal/model"
	"mallops/internal/service"
	"mallops/internal/store"
)

// Measures the server without the Python harness in the way.
func TestEventThroughput(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mall.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ts := httptest.NewServer(New(service.New(db, nil)))
	defer ts.Close()

	const n = 4000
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
			Seq: i + 1, Ts: i, Type: typ, OrderID: fmt.Sprintf("e%05d", i),
			Lines: []model.Line{{ItemID: "X", Qty: 1 + (i % 3)}},
		}
	}
	body := map[string]any{"day_id": "bench", "items": items, "events": events}
	res := postJSON(t, ts.URL+"/api/v1/day/load", body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("load %d", res.StatusCode)
	}

	client := ts.Client()
	start := time.Now()
	for _, ev := range events {
		raw, _ := json.Marshal(ev)
		resp, err := client.Post(ts.URL+"/api/v1/day/events", "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("seq %d -> %d", ev.Seq, resp.StatusCode)
		}
	}
	elapsed := time.Since(start)
	t.Logf("%d events in %s (%.0f /s)", n, elapsed.Round(time.Millisecond), float64(n)/elapsed.Seconds())
}
