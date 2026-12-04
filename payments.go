package main

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type notice struct {
	ID        string `json:"order_id"`
	Code      string `json:"status_code"`
	Gross     string `json:"gross_amount"`
	Signature string `json:"signature_key"`
	Status    string `json:"transaction_status"`
	Fraud     string `json:"fraud_status"`
	Currency  string `json:"currency"`
}

func (n notice) signed(secret string) bool {
	if secret == "" || !orderPattern.MatchString(n.ID) || len(n.Code) != 3 || len(n.Gross) > 24 {
		return false
	}
	sent, e := hex.DecodeString(n.Signature)
	if e != nil {
		return false
	}
	expected := sha512.Sum512([]byte(n.ID + n.Code + n.Gross + secret))
	return subtle.ConstantTimeCompare(sent, expected[:]) == 1
}
func rupiah(s string) (int64, bool) {
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || len(whole) > 15 || (dot && (frac != "00" && frac != "0")) {
		return 0, false
	}
	for _, c := range whole {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	v, e := strconv.ParseInt(whole, 10, 64)
	return v, e == nil
}
func (n notice) state() string {
	switch n.Status {
	case "settlement":
		if n.Code == "200" && (n.Fraud == "" || n.Fraud == "accept") {
			return "paid"
		}
	case "capture":
		if n.Code == "200" && n.Fraud == "accept" {
			return "paid"
		}
	case "cancel", "deny", "failure":
		return "cancelled"
	case "expire":
		return "expired"
	case "refund":
		return "refunded"
	case "partial_refund":
		return "partial_refund"
	}
	return "pending"
}
func (a *app) gateway(ctx context.Context, method, endpoint string, body any) (int, []byte, error) {
	var payload io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return 0, nil, e
		}
		payload = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, payload)
	if e != nil {
		return 0, nil, e
	}
	req.SetBasicAuth(a.cfg.serverKey, "")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := a.client.Do(req)
	if e != nil {
		return 0, nil, fail(502, "Midtrans belum dapat dihubungi. Coba lagi dari Pesanan saya.")
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if e != nil {
		return 0, nil, fail(502, "Respons Midtrans belum lengkap.")
	}
	return resp.StatusCode, b, nil
}
func (a *app) validRedirect(raw string) bool {
	u, e := url.Parse(raw)
	base, _ := url.Parse(a.cfg.snap)
	return e == nil && u.Scheme == "https" && u.User == nil && u.Host == base.Host && strings.HasPrefix(u.Path, "/snap/") && u.Fragment == ""
}
func (a *app) payment(w http.ResponseWriter, r *http.Request) error {
	id, e := a.ownsOrder(r)
	if e != nil {
		return e
	}
	// Keep the Snap URL even if the browser disconnects after submitting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 12*time.Second)
	defer cancel()
	if a.cfg.mode != "demo" {
		_, e = a.db.ExecContext(ctx, "UPDATE orders SET attempted=true WHERE id=$1 AND status='pending' AND NOT attempted AND expires_at>now()", id)
		if e != nil {
			return e
		}
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status, link string
	var total int64
	var created, expires time.Time
	e = tx.QueryRowContext(ctx, "SELECT status,total,pay_url,created_at,expires_at FROM orders WHERE id=$1 FOR UPDATE", id).Scan(&status, &total, &link, &created, &expires)
	if e != nil {
		return e
	}
	if status != "pending" {
		return fail(409, "Status pesanan sudah berubah. Perbarui riwayat pesanan.")
	}
	if !time.Now().Before(expires) {
		return fail(409, "Batas pembayaran terlewati. Perbarui status pesanan.")
	}
	if a.cfg.mode == "demo" {
		return jsonOut(w, 200, map[string]string{"mode": "demo", "id": id})
	}
	if link == "" {
		start := created.In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02 15:04:05 -0700")
		minutes := int(time.Until(expires) / time.Minute)
		if minutes < 1 {
			return fail(409, "Waktu pembuatan halaman pembayaran sudah habis.")
		}
		expiry := map[string]any{"start_time": start, "duration": 60, "unit": "minute"}
		body := map[string]any{"transaction_details": map[string]any{"order_id": id, "gross_amount": total}, "credit_card": map[string]bool{"secure": true}, "expiry": expiry, "page_expiry": map[string]any{"duration": minutes, "unit": "minute"}, "callbacks": map[string]string{"finish": a.cfg.origin + "/?pesanan=1"}, "enabled_payments": []string{"credit_card", "bca_va", "bni_va", "bri_va", "gopay", "shopeepay"}}
		code, b, e := a.gateway(ctx, "POST", a.cfg.snap+"/snap/v1/transactions", body)
		if e != nil {
			return e
		}
		var data struct {
			URL string `json:"redirect_url"`
		}
		if code != 201 || json.Unmarshal(b, &data) != nil || !a.validRedirect(data.URL) {
			return fail(502, "Halaman pembayaran belum tersedia. Periksa status atau coba lagi dari Pesanan saya.")
		}
		link = data.URL
		if _, e = tx.ExecContext(ctx, "UPDATE orders SET pay_url=$1 WHERE id=$2", link, id); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	return jsonOut(w, 200, map[string]string{"url": link, "mode": a.cfg.mode})
}
func (a *app) demoPayment(w http.ResponseWriter, r *http.Request) error {
	if a.cfg.mode != "demo" {
		return fail(404, "Endpoint tidak tersedia.")
	}
	id, e := a.ownsOrder(r)
	if e != nil {
		return e
	}
	var v struct {
		Result string `json:"result"`
	}
	if e = readJSON(w, r, &v, 1024, true); e != nil {
		return e
	}
	if v.Result != "paid" && v.Result != "cancelled" {
		return fail(400, "Hasil simulasi tidak valid.")
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var old string
	var expires time.Time
	if e = tx.QueryRowContext(ctx, "SELECT status,expires_at FROM orders WHERE id=$1 AND mode='demo' FOR UPDATE", id).Scan(&old, &expires); e != nil {
		return e
	}
	if old == "pending" {
		if !time.Now().Before(expires) {
			v.Result = "expired"
		}
		if e = setState(ctx, tx, id, old, v.Result); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	return jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) syncOrder(ctx context.Context, id string, incoming *notice) error {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var old string
	var total int64
	var expires time.Time
	var attempted bool
	e = tx.QueryRowContext(ctx, "SELECT status,total,expires_at,attempted FROM orders WHERE id=$1 AND mode=$2 FOR UPDATE", id, a.cfg.mode).Scan(&old, &total, &expires, &attempted)
	if errors.Is(e, sql.ErrNoRows) {
		return fail(404, "Pesanan tidak ditemukan.")
	}
	if e != nil {
		return e
	}
	if incoming != nil {
		v, ok := rupiah(incoming.Gross)
		if !ok || v != total {
			return fail(409, "Nominal notifikasi tidak sesuai.")
		}
	}
	now := time.Now()
	next := old
	if a.cfg.mode == "demo" || (!attempted && incoming == nil) {
		if now.After(expires) && old == "pending" {
			next = "expired"
		}
	} else {
		code, b, e := a.gateway(ctx, "GET", a.cfg.core+"/v2/"+url.PathEscape(id)+"/status", nil)
		if e != nil {
			return e
		}
		var n notice
		decodeErr := json.Unmarshal(b, &n)
		if (code == 404 || code == 200) && decodeErr == nil && n.Code == "404" {
			// A Snap page can exist before a payment method is chosen. Both page and payment expiry are anchored to creation.
			if incoming != nil {
				return fail(503, "Status Midtrans belum tersedia.")
			}
			if old == "pending" && now.After(expires.Add(15*time.Minute)) {
				next = "expired"
			}
		} else {
			if code != 200 || decodeErr != nil {
				return fail(502, "Status Midtrans belum dapat diverifikasi.")
			}
			v, ok := rupiah(n.Gross)
			if n.ID != id || !ok || v != total || n.Currency != "IDR" {
				return fail(409, "Identitas, mata uang, atau nominal pembayaran tidak sesuai.")
			}
			next = n.state()
		}
	}
	if e = setState(ctx, tx, id, old, next); e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "UPDATE orders SET checked_at=now() WHERE id=$1", id)
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (a *app) webhook(w http.ResponseWriter, r *http.Request) error {
	if a.cfg.mode == "demo" {
		return fail(404, "Endpoint tidak tersedia.")
	}
	var n notice
	if e := readJSON(w, r, &n, 64<<10, false); e != nil {
		return e
	}
	if !n.signed(a.cfg.signatureKey) {
		return fail(403, "Tanda tangan notifikasi tidak valid.")
	}
	if e := a.syncOrder(r.Context(), n.ID, &n); e != nil {
		return e
	}
	return jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) refresh(w http.ResponseWriter, r *http.Request) error {
	id, e := a.ownsOrder(r)
	if e != nil {
		return e
	}
	if !a.limits.allow("status:"+id, 5, time.Minute) {
		return fail(429, "Tunggu sebentar sebelum memeriksa kembali.")
	}
	if e = a.syncOrder(r.Context(), id, nil); e != nil {
		return e
	}
	return jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) reconcile(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_, _ = a.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=now()")
			rows, e := a.db.QueryContext(ctx, `SELECT id FROM orders WHERE status='pending' AND mode=$1 AND (expires_at<now() OR attempted) AND (checked_at IS NULL OR checked_at<now()-interval '5 minutes') ORDER BY checked_at NULLS FIRST,created_at LIMIT 40`, a.cfg.mode)
			if e != nil {
				continue
			}
			var ids []string
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				if e = a.syncOrder(ctx, id, nil); e != nil {
					_, _ = a.db.ExecContext(ctx, "UPDATE orders SET checked_at=now() WHERE id=$1", id)
					log.Printf("sinkronisasi %s akan diulang", id)
				}
			}
		}
	}
}
