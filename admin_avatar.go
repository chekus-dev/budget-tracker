package main

import (
	"log"
	"net/http"
	"strconv"
	"strings"
)

// adminAvatarHandler serves any user's photo. Admins only.
func adminAvatarHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/admin/avatar/"))
	if err != nil || !requireDB(w) {
		http.NotFound(w, r)
		return
	}
	var img []byte
	if err := db.QueryRow(`SELECT image FROM user_avatars WHERE user_id = $1`, id).Scan(&img); err != nil {
		if err.Error() != "sql: no rows in result set" {
			log.Printf("admin photo read: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(img)
}
