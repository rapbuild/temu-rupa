package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/lib/pq"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

const rounds = 600000

type account struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}
type credentials struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func derive(p string, salt []byte) []byte {
	b, e := pbkdf2.Key(sha256.New, p, salt, rounds, 32)
	if e != nil {
		panic(e)
	}
	return b
}
func encodePassword(p string) string {
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		panic(e)
	}
	return hex.EncodeToString(salt) + "." + hex.EncodeToString(derive(p, salt))
}
func matches(p, stored string) bool {
	left, right, ok := strings.Cut(stored, ".")
	salt, e := hex.DecodeString(left)
	expected, e2 := hex.DecodeString(right)
	if !ok || e != nil || e2 != nil || len(salt) != 16 || len(expected) != 32 {
		_ = derive(p, make([]byte, 16))
		return false
	}
	return subtle.ConstantTimeCompare(derive(p, salt), expected) == 1
}
func (a *app) current(r *http.Request) (*account, error) {
	c, e := r.Cookie("temu_session")
	if errors.Is(e, http.ErrNoCookie) {
		return nil, nil
	}
	if e != nil || len(c.Value) != 64 {
		return nil, nil
	}
	hash := sha256.Sum256([]byte(c.Value))
	var u account
	e = a.db.QueryRowContext(r.Context(), "SELECT u.id,u.name,u.email FROM sessions s JOIN accounts u ON u.id=s.account_id WHERE s.token=$1 AND s.expires_at>now()", hash[:]).Scan(&u.ID, &u.Name, &u.Email)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	return &u, e
}
func (a *app) require(r *http.Request) (*account, error) {
	u, e := a.current(r)
	if e != nil {
		return nil, e
	}
	if u == nil {
		return nil, fail(401, "Masuk untuk melanjutkan.")
	}
	return u, nil
}
func (a *app) session(w http.ResponseWriter, r *http.Request) error {
	u, e := a.current(r)
	if e != nil {
		return e
	}
	return jsonOut(w, 200, map[string]any{"user": u, "mode": a.cfg.mode})
}
func (a *app) setCookie(w http.ResponseWriter, raw string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "temu_session", Value: raw, Path: "/", MaxAge: age, HttpOnly: true, Secure: a.cfg.secure, SameSite: http.SameSiteLaxMode})
}
func createSession(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	raw := token(32)
	hash := sha256.Sum256([]byte(raw))
	_, e := tx.ExecContext(ctx, "INSERT INTO sessions(token,account_id,expires_at) VALUES($1,$2,now()+interval '7 days')", hash[:], id)
	return raw, e
}
func (a *app) credentialInput(w http.ResponseWriter, r *http.Request) (credentials, error) {
	var v credentials
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.limits.allow("auth:"+ip, 240, 10*time.Minute) {
		return v, fail(429, "Terlalu banyak percobaan. Coba kembali dalam 10 menit.")
	}
	if e := readJSON(w, r, &v, 4096, true); e != nil {
		return v, e
	}
	v.Email = strings.ToLower(strings.TrimSpace(v.Email))
	v.Name = strings.TrimSpace(v.Name)
	addr, e := mail.ParseAddress(v.Email)
	if e != nil || addr.Address != v.Email || len(v.Email) > 254 || len(v.Password) > 128 || strings.ContainsRune(v.Password, '\x00') {
		return v, fail(400, "Periksa email dan kata sandi.")
	}
	if !a.limits.allow("email:"+v.Email, 12, 10*time.Minute) {
		return v, fail(429, "Terlalu banyak percobaan. Coba kembali dalam 10 menit.")
	}
	return v, nil
}
func (a *app) register(w http.ResponseWriter, r *http.Request) error {
	v, e := a.credentialInput(w, r)
	if e != nil {
		return e
	}
	if !validText(v.Name, 2, 65) || !validText(v.Password, 10, 128) {
		return fail(400, "Isi nama 2–65 karakter dan kata sandi minimal 10 karakter.")
	}
	hash := encodePassword(v.Password)
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	u := account{Name: v.Name, Email: v.Email}
	e = tx.QueryRowContext(r.Context(), "INSERT INTO accounts(name,email,password) VALUES($1,$2,$3) RETURNING id", v.Name, v.Email, hash).Scan(&u.ID)
	var pe *pq.Error
	if errors.As(e, &pe) && pe.Code == "23505" {
		return fail(409, "Email tersebut sudah digunakan.")
	}
	if e != nil {
		return e
	}
	raw, e := createSession(r.Context(), tx, u.ID)
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	a.setCookie(w, raw, 604800)
	return jsonOut(w, 201, u)
}
func (a *app) login(w http.ResponseWriter, r *http.Request) error {
	v, e := a.credentialInput(w, r)
	if e != nil {
		return e
	}
	var u account
	var hash string
	e = a.db.QueryRowContext(r.Context(), "SELECT id,name,email,password FROM accounts WHERE email=$1", v.Email).Scan(&u.ID, &u.Name, &u.Email, &hash)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	if !matches(v.Password, hash) {
		return fail(401, "Email atau kata sandi keliru.")
	}
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	raw, e := createSession(r.Context(), tx, u.ID)
	if e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	a.setCookie(w, raw, 604800)
	return jsonOut(w, 200, u)
}
func (a *app) logout(w http.ResponseWriter, r *http.Request) error {
	if c, e := r.Cookie("temu_session"); e == nil {
		hash := sha256.Sum256([]byte(c.Value))
		if _, e = a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=$1", hash[:]); e != nil {
			return e
		}
	}
	a.setCookie(w, "", -1)
	return jsonOut(w, 200, map[string]bool{"ok": true})
}
