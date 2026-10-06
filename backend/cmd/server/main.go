package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"mallops/internal/api"
	"mallops/internal/policy"
	"mallops/internal/service"
	"mallops/internal/store"
)

func main() {
	addr := listenAddr(env("PORT", "8080"))
	dbPath := env("DATABASE_PATH", filepath.Join("data", "mall.db"))
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("data dir: %v", err)
	}

	db, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	svc := service.New(db, plannerFromEnv())
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.New(svc),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		log.Printf("listening on %s (db %s, policy %s)", addr, dbPath, env("POLICY", "dp"))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func plannerFromEnv() policy.Planner {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("POLICY"))) {
	case "shelf", "shelf_first":
		return policy.ShelfFirst{}
	case "inventory", "inventory_only":
		return policy.InventoryOnly{}
	default:
		return &policy.Lookahead{}
	}
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func listenAddr(port string) string {
	if strings.Contains(port, ":") {
		return port
	}
	return ":" + port
}
