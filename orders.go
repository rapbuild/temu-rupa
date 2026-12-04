package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

type cartLine struct {
	Expected int64 `json:"expected_price"`
	ID       int64 `json:"id"`
	Qty      int   `json:"qty"`
}
type purchase struct {
	Key       string     `json:"key"`
	Recipient string     `json:"recipient"`
	Phone     string     `json:"phone"`
	Address   string     `json:"address"`
	Items     []cartLine `json:"items"`
}
type orderLine struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Seller string `json:"seller"`
	Price  int64  `json:"price"`
	Qty    int    `json:"qty"`
}
type order struct {
	ID        string      `json:"id"`
	Status    string      `json:"status"`
	Mode      string      `json:"mode"`
	Total     int64       `json:"total"`
	Recipient string      `json:"recipient"`
	Phone     string      `json:"phone"`
	Address   string      `json:"address"`
	Created   time.Time   `json:"created"`
	Expires   time.Time   `json:"expires"`
	Items     []orderLine `json:"items"`
}

var keyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)
var phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{6,21}[0-9]$`)
var orderPattern = regexp.MustCompile(`^TR-[0-9A-F]{24}$`)

func cleanPurchase(v *purchase) error {
	v.Recipient = strings.TrimSpace(v.Recipient)
	v.Address = strings.TrimSpace(v.Address)
	v.Phone = strings.TrimSpace(v.Phone)
	if !keyPattern.MatchString(v.Key) || !validText(v.Recipient, 2, 80) || !validText(v.Address, 10, 600) || !phonePattern.MatchString(v.Phone) || len(v.Items) < 1 || len(v.Items) > 40 {
		return fail(400, "Lengkapi penerima, nomor telepon, alamat, dan keranjang.")
	}
	sort.Slice(v.Items, func(i, j int) bool { return v.Items[i].ID < v.Items[j].ID })
	var prev int64
	for _, i := range v.Items {
		if i.ID <= prev || i.Qty < 1 || i.Qty > 99 {
			return fail(400, "Jumlah atau produk di keranjang tidak valid.")
		}
		prev = i.ID
	}
	return nil
}
func (a *app) checkout(w http.ResponseWriter, r *http.Request) error {
	u, e := a.require(r)
	if e != nil {
		return e
	}
	var in purchase
	if e = readJSON(w, r, &in, 16<<10, true); e != nil {
		return e
	}
	if e = cleanPurchase(&in); e != nil {
		return e
	}
	ctx := r.Context()
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var owner int64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", u.ID).Scan(&owner); e != nil {
		return e
	}
	body, e := json.Marshal(in)
	if e != nil {
		return e
	}
	sig := sha256.Sum256(body)
	var id string
	var prior []byte
	e = tx.QueryRowContext(ctx, "SELECT id,fingerprint FROM orders WHERE buyer_id=$1 AND request_key=$2", u.ID, in.Key).Scan(&id, &prior)
	if e == nil {
		if !bytes.Equal(prior, sig[:]) {
			return fail(409, "Kode checkout sudah dipakai untuk keranjang lain.")
		}
		return jsonOut(w, 200, map[string]string{"id": id})
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	var pending int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE buyer_id=$1 AND status='pending' AND mode=$2", u.ID, a.cfg.mode).Scan(&pending); e != nil {
		return e
	}
	if pending >= 8 {
		return fail(409, "Selesaikan pesanan yang menunggu pembayaran terlebih dahulu.")
	}
	type reserved struct {
		cartLine
		name          string
		price, seller int64
	}
	lines := make([]reserved, 0, len(in.Items))
	var total int64
	for _, i := range in.Items {
		v := reserved{cartLine: i}
		var stock int
		e = tx.QueryRowContext(ctx, "SELECT name,price,stock,seller_id FROM products WHERE id=$1 AND active FOR UPDATE", i.ID).Scan(&v.name, &v.price, &stock, &v.seller)
		if errors.Is(e, sql.ErrNoRows) {
			return fail(409, "Salah satu produk sudah ditarik dari katalog.")
		}
		if e != nil {
			return e
		}
		if i.Expected != v.price {
			return fail(409, "Harga "+v.name+" berubah. Periksa kembali keranjang.")
		}
		if stock < i.Qty {
			return fail(409, "Stok "+v.name+" tidak mencukupi.")
		}
		total += v.price * int64(i.Qty)
		lines = append(lines, v)
	}
	if total > 999999999 {
		return fail(400, "Total checkout maksimal Rp999.999.999.")
	}
	id = "TR-" + strings.ToUpper(token(12))
	_, e = tx.ExecContext(ctx, "INSERT INTO orders(id,buyer_id,request_key,fingerprint,total,recipient,phone,address,mode) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", id, u.ID, in.Key, sig[:], total, in.Recipient, in.Phone, in.Address, a.cfg.mode)
	if e != nil {
		return e
	}
	for _, l := range lines {
		if _, e = tx.ExecContext(ctx, "UPDATE products SET stock=stock-$1,version=version+1 WHERE id=$2", l.Qty, l.ID); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO order_lines(order_id,product_id,seller_id,product_name,price,qty) VALUES($1,$2,$3,$4,$5,$6)", id, l.ID, l.seller, l.name, l.price, l.Qty); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	return jsonOut(w, 201, map[string]string{"id": id})
}
func (a *app) myOrders(w http.ResponseWriter, r *http.Request) error {
	return a.listOrders(w, r, false)
}
func (a *app) sales(w http.ResponseWriter, r *http.Request) error { return a.listOrders(w, r, true) }
func (a *app) listOrders(w http.ResponseWriter, r *http.Request, seller bool) error {
	u, e := a.require(r)
	if e != nil {
		return e
	}
	filter := "o.buyer_id=$1"
	fields := "o.recipient,o.phone,o.address"
	if seller {
		filter = "l.seller_id=$1"
		fields = `CASE WHEN o.status IN ('paid','partial_refund') THEN o.recipient ELSE '' END,CASE WHEN o.status IN ('paid','partial_refund') THEN o.phone ELSE '' END,CASE WHEN o.status IN ('paid','partial_refund') THEN o.address ELSE '' END`
	}
	rows, e := a.db.QueryContext(r.Context(), "SELECT o.id,o.status,o.mode,"+fields+",o.created_at,o.expires_at,l.product_id,l.product_name,a.name,l.price,l.qty FROM orders o JOIN order_lines l ON l.order_id=o.id JOIN accounts a ON a.id=l.seller_id WHERE "+filter+" AND o.mode=$2 ORDER BY o.created_at DESC,o.id,l.product_id", u.ID, a.cfg.mode)
	if e != nil {
		return e
	}
	defer rows.Close()
	list := []order{}
	for rows.Next() {
		var o order
		var l orderLine
		if e = rows.Scan(&o.ID, &o.Status, &o.Mode, &o.Recipient, &o.Phone, &o.Address, &o.Created, &o.Expires, &l.ID, &l.Name, &l.Seller, &l.Price, &l.Qty); e != nil {
			return e
		}
		if len(list) == 0 || list[len(list)-1].ID != o.ID {
			list = append(list, o)
		}
		dst := &list[len(list)-1]
		dst.Items = append(dst.Items, l)
		dst.Total += l.Price * int64(l.Qty)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	return jsonOut(w, 200, list)
}
func (a *app) ownsOrder(r *http.Request) (string, error) {
	u, e := a.require(r)
	if e != nil {
		return "", e
	}
	id := r.PathValue("id")
	if !orderPattern.MatchString(id) {
		return "", fail(404, "Pesanan tidak ditemukan.")
	}
	var yes bool
	e = a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM orders WHERE id=$1 AND buyer_id=$2 AND mode=$3)", id, u.ID, a.cfg.mode).Scan(&yes)
	if e != nil {
		return "", e
	}
	if !yes {
		return "", fail(404, "Pesanan tidak ditemukan.")
	}
	return id, nil
}

// The order row and every affected inventory row stay locked until the state and stock commit together.
func setState(ctx context.Context, tx *sql.Tx, id, old, next string) error {
	if old == next || next == "pending" {
		return nil
	}
	release := old == "pending" && (next == "expired" || next == "cancelled")
	late := (old == "expired" || old == "cancelled") && next == "paid"
	valid := release || late || (old == "pending" && next == "paid") || ((old == "paid" || old == "partial_refund" || old == "review" || old == "pending") && (next == "refunded" || next == "partial_refund"))
	if !valid {
		return nil
	}
	if release || late {
		rows, e := tx.QueryContext(ctx, "SELECT p.id,p.stock,l.qty FROM order_lines l JOIN products p ON p.id=l.product_id WHERE l.order_id=$1 ORDER BY p.id FOR UPDATE OF p", id)
		if e != nil {
			return e
		}
		var lines []cartLine
		enough := true
		for rows.Next() {
			var l cartLine
			var stock int
			if e = rows.Scan(&l.ID, &stock, &l.Qty); e != nil {
				rows.Close()
				return e
			}
			enough = enough && stock >= l.Qty
			lines = append(lines, l)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if late && !enough {
			next = "review"
		} else {
			for _, l := range lines {
				delta := l.Qty
				if late {
					delta = -delta
				}
				if _, e = tx.ExecContext(ctx, "UPDATE products SET stock=stock+$1,version=version+1 WHERE id=$2", delta, l.ID); e != nil {
					return e
				}
			}
		}
	}
	_, e := tx.ExecContext(ctx, "UPDATE orders SET status=$1 WHERE id=$2", next, id)
	return e
}
