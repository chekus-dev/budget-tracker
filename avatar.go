package main

// Profile photos: one small JPEG per user, kept in the database so it
// survives redeploys.

import (
	"bytes"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
)

const avatarSide = 256

func setupAvatar(mux *http.ServeMux) {
	if db != nil {
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS user_avatars (
				user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
				image BYTEA NOT NULL,
				updated_at TIMESTAMPTZ NOT NULL DEFAULT now())`,
			// Keeps Supabase's public data API away from the photos.
			`ALTER TABLE user_avatars ENABLE ROW LEVEL SECURITY`,
		} {
			if _, err := db.Exec(q); err != nil {
				log.Printf("profile photos: %v", err)
				break
			}
		}
	}
	mux.HandleFunc("/account/avatar", requireAuth(avatarHandler))
	mux.HandleFunc("/admin/avatar/", requireAdmin(adminAvatarHandler))
}

func avatarHandler(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := currentUser(r)
	if !ok || !requireDB(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		var img []byte
		err := db.QueryRow(`SELECT image FROM user_avatars WHERE user_id = $1`, userID).Scan(&img)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			log.Printf("profile photo read: %v", err)
			http.Error(w, "could not load photo", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Write(img)
	case http.MethodPost:
		if !sameSite(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		file, _, err := r.FormFile("photo")
		if err != nil {
			http.Error(w, "choose a photo under 2 MB", http.StatusBadRequest)
			return
		}
		defer file.Close()
		small, err := squareJPEG(file)
		if err != nil {
			http.Error(w, "that file is not a usable picture", http.StatusBadRequest)
			return
		}
		_, err = db.Exec(`INSERT INTO user_avatars (user_id, image) VALUES ($1, $2)
			ON CONFLICT (user_id) DO UPDATE SET image = EXCLUDED.image, updated_at = now()`, userID, small)
		if err != nil {
			log.Printf("profile photo save: %v", err)
			http.Error(w, "could not save photo", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// squareJPEG re-encodes an upload as a centred square, which also drops
// hidden details such as the location a phone stores in its photos.
func squareJPEG(f io.ReadSeeker) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 4_000_000 {
		return nil, errors.New("picture is too large")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	out := image.NewRGBA(image.Rect(0, 0, avatarSide, avatarSide))
	for y := 0; y < avatarSide; y++ {
		for x := 0; x < avatarSide; x++ {
			r, g, bl, a := src.At(x0+x*side/avatarSide, y0+y*side/avatarSide).RGBA()
			white := 0xffff - a // see-through areas become white
			out.Set(x, y, color.RGBA{uint8((r + white) >> 8), uint8((g + white) >> 8), uint8((bl + white) >> 8), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
