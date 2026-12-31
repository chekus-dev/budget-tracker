package main

// Sign-up verification and password reset use links emailed by Supabase Auth.
// Needs SUPABASE_URL and SUPABASE_ANON_KEY.

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var supabaseMailClient = &http.Client{Timeout: 10 * time.Second}

func supabaseAuthCall(ctx context.Context, method, path, token string, body any) (int, []byte, error) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("SUPABASE_URL")), "/")
	key := strings.TrimSpace(os.Getenv("SUPABASE_ANON_KEY"))
	if base == "" || key == "" {
		return 0, nil, errors.New("SUPABASE_URL or SUPABASE_ANON_KEY is not set")
	}
	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		payload = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/auth/v1"+path, payload)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := supabaseMailClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, out, err
}

func appAddress() string {
	for _, env := range []string{"APP_BASE_URL", "RENDER_EXTERNAL_URL"} {
		if base := strings.TrimRight(strings.TrimSpace(os.Getenv(env)), "/"); base != "" {
			return base
		}
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "5050"
	}
	return "http://localhost:" + port
}

// sendSupabaseLink emails a one-time link. purpose is "verify" or "reset".
// Reset uses Supabase's "Reset password" email; sign-up uses "Confirm sign up".
func sendSupabaseLink(email, purpose string) error {
	ctx := context.Background()
	back := "?redirect_to=" + url.QueryEscape(appAddress()+"/auth/email-link/"+purpose)

	// Supabase can only email an address it knows, so register it first. A new
	// address gets the "Confirm sign up" email straight away.
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	status, out, err := supabaseAuthCall(ctx, http.MethodPost, "/signup"+back, "",
		map[string]any{"email": email, "password": "Aa1!" + base64.RawURLEncoding.EncodeToString(secret)})
	if err != nil {
		return err
	}
	var made struct {
		AccessToken string            `json:"access_token"`
		Identities  []json.RawMessage `json:"identities"`
	}
	_ = json.Unmarshal(out, &made)
	if status == http.StatusOK && made.AccessToken == "" && len(made.Identities) > 0 {
		return nil // the confirmation email is on its way
	}
	if status == http.StatusTooManyRequests {
		return fmt.Errorf("supabase send link: too many emails: %s", out)
	}

	// Supabase already knows this address.
	path, body := "/recover", map[string]any{"email": email}
	if purpose == "verify" {
		path, body = "/otp", map[string]any{"email": email, "create_user": false}
	}
	status, out, err = supabaseAuthCall(ctx, http.MethodPost, path+back, "", body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("supabase send link: status %d: %s", status, out)
	}
	return nil
}

// supabaseLinkEmail returns the address proven by the token from an email link.
// Supabase checks the token; we also require that it came from an email link or
// code (not, say, a password sign-up) within the last hour.
func supabaseLinkEmail(ctx context.Context, token string) (string, error) {
	status, out, err := supabaseAuthCall(ctx, http.MethodGet, "/user", token, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("supabase check link: status %d", status)
	}
	var user struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(out, &user); err != nil || user.Email == "" {
		return "", errors.New("supabase check link: no email")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("bad token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims struct {
		AMR []struct {
			Method    string `json:"method"`
			Timestamp int64  `json:"timestamp"`
		} `json:"amr"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return "", err
	}
	for _, m := range claims.AMR {
		if (m.Method == "otp" || m.Method == "magiclink" || m.Method == "recovery" || m.Method == "email/signup") && time.Since(time.Unix(m.Timestamp, 0)) < time.Hour {
			return strings.ToLower(user.Email), nil
		}
	}
	return "", errors.New("token did not come from a recent email link")
}

// sameSite stops another website from posting a token into this browser.
func sameSite(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" {
		return s == "same-origin"
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Host == r.Host
}

const emailLinkPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Budget Tracker</title></head>
<body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#0b2a57;color:#fff;font-family:system-ui,sans-serif;text-align:center;padding:24px">
<main><p id="msg">Opening your link&hellip;</p><p><a href="/login" style="color:#f2bd30">Back to log in</a></p></main>
<form method="POST" id="f"><input type="hidden" name="access_token" id="t"></form>
<script src="/static/js/email-link.js?v=1"></script>
</body></html>`

func setupSupabaseLinks(mux *http.ServeMux) {
	mux.HandleFunc("/auth/email-link/verify", emailLinkHandler("verify"))
	mux.HandleFunc("/auth/email-link/reset", emailLinkHandler("reset"))
}

func emailLinkHandler(purpose string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireDB(w) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, emailLinkPage)
			return
		}
		if !sameSite(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		email, err := supabaseLinkEmail(r.Context(), r.FormValue("access_token"))
		if err != nil {
			log.Printf("email link: %v", err)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		session := getSession(r)
		if purpose == "reset" {
			var id int
			err := db.QueryRow("SELECT id FROM users WHERE lower(email) = $1", email).Scan(&id)
			if err == sql.ErrNoRows {
				http.Redirect(w, r, "/register", http.StatusSeeOther)
				return
			}
			if err != nil {
				serverError(w, err)
				return
			}
			session.Values["reset_email"] = email
			session.Values["reset_user_id"] = id
			session.Values["reset_verified"] = true
			if err := session.Save(r, w); err != nil {
				serverError(w, err)
				return
			}
			http.Redirect(w, r, "/reset-password", http.StatusSeeOther)
			return
		}

		var id, version int
		var username string
		err = db.QueryRow(
			`UPDATE users
			 SET email_verified_at = CURRENT_TIMESTAMP,
			     email_verification_token = NULL,
			     email_verification_expires = NULL
			 WHERE lower(email) = $1 AND email_verified_at IS NULL
			 RETURNING id, username, session_version`,
			email,
		).Scan(&id, &username, &version)
		if err == sql.ErrNoRows {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		session.Values["user_id"] = id
		session.Values["username"] = username
		session.Values["sv"] = version
		clearSignupVerification(session)
		if err := session.Save(r, w); err != nil {
			serverError(w, err)
			return
		}
		http.Redirect(w, r, "/welcome", http.StatusSeeOther)
	}
}

// checkSupabaseCode is no longer reachable: the code forms were removed.
func checkSupabaseCode(ctx context.Context, email, code string) (bool, error) {
	return false, nil
}
