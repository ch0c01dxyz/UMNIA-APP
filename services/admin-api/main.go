package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const stateDirectory = "/etc/umnia/admin-state"

// Only a provisioned normal state permits Admin traffic. Never initialize host state here.
func normalState(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "normal" {
		return false
	}
	info, err = os.Lstat(filepath.Join(dir, "normal"))
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

func requireNormalState(dir string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !normalState(dir) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	if !normalState(stateDirectory) {
		log.Print("Admin host state is closed or unavailable")
		os.Exit(78)
	}
	if os.Getenv("PGPASSWORD") == "" {
		log.Fatal("missing admin database password")
	}
	db, err := sql.Open("pgx", "user=umnia_admin dbname=umnia_admin")
	if err != nil {
		log.Fatal("invalid admin database configuration")
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var ready bool
		err := db.QueryRowContext(ctx, `SELECT current_database() = 'umnia_admin'
            AND current_user = 'umnia_admin' AND session_user = current_user
            AND NOT (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication)
            FROM pg_catalog.pg_roles WHERE rolname = current_user`).Scan(&ready)
		if err != nil || !ready {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	addr := os.Getenv("UMNIA_ADMIN_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	server := &http.Server{Addr: addr, Handler: requireNormalState(stateDirectory, mux), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServe())
}
