package main

// Offline support: the service worker file and a retry-safe way to add an
// entry that was saved on the phone while there was no internet.

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func setupOffline(mux *http.ServeMux) {
	if db != nil {
		// Remembers which saved entries have arrived, so none is added twice.
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS offline_entries (
				user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
				client_id TEXT NOT NULL,
				received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
				PRIMARY KEY (user_id, client_id))`,
			`ALTER TABLE offline_entries ENABLE ROW LEVEL SECURITY`,
		} {
			if _, err := db.Exec(q); err != nil {
				log.Printf("offline entries: %v", err)
				break
			}
		}
	}
	mux.HandleFunc("/sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		http.ServeFile(w, r, "static/sw.js")
	})
	mux.HandleFunc("/api/offline-user", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, name, _ := currentUser(r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]string{"user": name})
	}))
	mux.HandleFunc("/api/offline-add", requireAuth(offlineAddHandler))
}

func offlineAddHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !sameSite(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !requireDB(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	userID, name, _ := currentUser(r)
	// Never put one person's saved entry into another person's account.
	if r.PostFormValue("owner") != name {
		http.Error(w, "saved by a different account", http.StatusConflict)
		return
	}
	clientID := r.PostFormValue("client_id")
	if len(clientID) < 8 || len(clientID) > 64 {
		http.Error(w, "bad entry id", http.StatusBadRequest)
		return
	}
	raw := strings.ReplaceAll(r.PostFormValue("amount"), ",", "")
	amount, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || !(amount >= 0 && amount < 1e12) {
		http.Error(w, "enter a valid amount", http.StatusBadRequest)
		return
	}
	createdAt := time.Now()
	if d, ok := parseExpenseDate(r.PostFormValue("date")); ok {
		createdAt = d
	}
	tx, err := db.Begin()
	if err != nil {
		http.Error(w, "try again", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO offline_entries (user_id, client_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, clientID)
	var fresh int64
	if err == nil {
		fresh, err = res.RowsAffected()
	}
	if err == nil && fresh == 1 {
		_, err = tx.Exec(
			"INSERT INTO expenses (user_id, description, amount, category, kind, created_at) VALUES ($1, $2, $3, $4, $5, $6)",
			userID, strings.TrimSpace(r.PostFormValue("description")), amount,
			strings.TrimSpace(r.PostFormValue("category")), normalizeKind(r.PostFormValue("kind")), createdAt)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		log.Printf("offline add: %v", err)
		http.Error(w, "try again", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"month": createdAt.Format("2006-01")})
}
