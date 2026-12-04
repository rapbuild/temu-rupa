package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type product struct {
	ID          int64  `json:"id"`
	SellerID    int64  `json:"seller_id"`
	Seller      string `json:"seller"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Price       int64  `json:"price"`
	Stock       int    `json:"stock"`
	Image       string `json:"image"`
	Version     int64  `json:"version"`
}
type productInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Price       int64  `json:"price"`
	Stock       int    `json:"stock"`
	Image       string `json:"image"`
	Upload      string `json:"upload"`
	Version     int64  `json:"version"`
}

var categories = map[string]bool{"Keramik": true, "Anyaman": true, "Tekstil": true, "Aroma": true, "Kayu": true}
var presets = map[string]bool{"mug": true, "vas": true, "rotan": true, "linen": true, "lilin": true, "mangkuk": true}

const catalogSelect = `SELECT p.id,p.seller_id,s.name,p.name,p.description,p.category,p.price,p.stock,p.image,p.version FROM products p JOIN accounts s ON s.id=p.seller_id WHERE p.active`

func scanProduct(row interface{ Scan(...any) error }) (product, error) {
	var p product
	e := row.Scan(&p.ID, &p.SellerID, &p.Seller, &p.Name, &p.Description, &p.Category, &p.Price, &p.Stock, &p.Image, &p.Version)
	return p, e
}
func (a *app) getProduct(w http.ResponseWriter, r *http.Request) error {
	id, e := numberID(r)
	if e != nil {
		return e
	}
	p, e := scanProduct(a.db.QueryRowContext(r.Context(), catalogSelect+" AND p.id=$1", id))
	if errors.Is(e, sql.ErrNoRows) {
		return fail(404, "Produk tidak tersedia.")
	}
	if e != nil {
		return e
	}
	return jsonOut(w, 200, p)
}

func (a *app) products(w http.ResponseWriter, r *http.Request) error {
	var owner int64
	if r.URL.Query().Get("mine") == "1" {
		u, e := a.require(r)
		if e != nil {
			return e
		}
		owner = u.ID
	}
	rows, e := a.db.QueryContext(r.Context(), catalogSelect+` AND ($1::bigint=0 OR p.seller_id=$1) ORDER BY p.id`, owner)
	if e != nil {
		return e
	}
	defer rows.Close()
	list := []product{}
	for rows.Next() {
		p, e := scanProduct(rows)
		if e != nil {
			return e
		}
		list = append(list, p)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	return jsonOut(w, 200, list)
}
func decodePhoto(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	prefix, encoded, ok := strings.Cut(s, ",")
	if !ok || (prefix != "data:image/jpeg;base64" && prefix != "data:image/png;base64") {
		return nil, fail(400, "Unggah foto JPG atau PNG.")
	}
	raw, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || len(raw) > 2<<20 {
		return nil, fail(400, "Ukuran foto maksimal 2 MB.")
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 5000000 {
		return nil, fail(400, "Gunakan foto JPG/PNG maksimal 5 megapiksel.")
	}
	im, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, fail(400, "Foto tidak dapat dibaca.")
	}
	var out bytes.Buffer
	if e = jpeg.Encode(&out, im, &jpeg.Options{Quality: 82}); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
func productBody(w http.ResponseWriter, r *http.Request, editing bool) (productInput, []byte, error) {
	var v productInput
	if e := readJSON(w, r, &v, 3<<20, true); e != nil {
		return v, nil, e
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Description = strings.TrimSpace(v.Description)
	if !validText(v.Name, 2, 90) || !validText(v.Description, 5, 1800) || !categories[v.Category] || v.Price < 1000 || v.Price > 100000000 || v.Stock < 0 || v.Stock > 1000000 {
		return v, nil, fail(400, "Periksa nama, deskripsi, kategori, harga (Rp1.000–100 juta), dan stok.")
	}
	pic, e := decodePhoto(v.Upload)
	if e != nil {
		return v, nil, e
	}
	if pic != nil {
		v.Image = "custom"
	}
	if !presets[v.Image] && !(v.Image == "custom" && (pic != nil || editing)) {
		return v, nil, fail(400, "Pilih atau unggah foto produk.")
	}
	return v, pic, nil
}
func (a *app) createProduct(w http.ResponseWriter, r *http.Request) error {
	u, e := a.require(r)
	if e != nil {
		return e
	}
	v, pic, e := productBody(w, r, false)
	if e != nil {
		return e
	}
	var id int64
	e = a.db.QueryRowContext(r.Context(), "INSERT INTO products(seller_id,name,description,category,price,stock,image,photo) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id", u.ID, v.Name, v.Description, v.Category, v.Price, v.Stock, v.Image, pic).Scan(&id)
	if e != nil {
		return e
	}
	return jsonOut(w, 201, map[string]int64{"id": id})
}
func (a *app) ownWriteError(r *http.Request, id, owner int64) error {
	var found bool
	e := a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM products WHERE id=$1 AND seller_id=$2 AND active)", id, owner).Scan(&found)
	if e != nil {
		return e
	}
	if !found {
		return fail(404, "Produk tidak ditemukan di toko Anda.")
	}
	return fail(409, "Produk atau stok telah berubah. Muat ulang data toko.")
}
func (a *app) updateProduct(w http.ResponseWriter, r *http.Request) error {
	u, e := a.require(r)
	if e != nil {
		return e
	}
	id, e := numberID(r)
	if e != nil {
		return e
	}
	v, pic, e := productBody(w, r, true)
	if e != nil {
		return e
	}
	res, e := a.db.ExecContext(r.Context(), `UPDATE products SET name=$1,description=$2,category=$3,price=$4,stock=$5,image=$6,photo=CASE WHEN $6='custom' THEN COALESCE($7::bytea,photo) ELSE NULL END,version=version+1 WHERE id=$8 AND seller_id=$9 AND active AND version=$10 AND ($6<>'custom' OR photo IS NOT NULL OR $7::bytea IS NOT NULL)`, v.Name, v.Description, v.Category, v.Price, v.Stock, v.Image, pic, id, u.ID, v.Version)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return a.ownWriteError(r, id, u.ID)
	}
	return jsonOut(w, 200, map[string]int64{"id": id})
}
func (a *app) deleteProduct(w http.ResponseWriter, r *http.Request) error {
	u, e := a.require(r)
	if e != nil {
		return e
	}
	id, e := numberID(r)
	if e != nil {
		return e
	}
	var v struct {
		Version int64 `json:"version"`
	}
	if e = readJSON(w, r, &v, 1024, true); e != nil {
		return e
	}
	res, e := a.db.ExecContext(r.Context(), "UPDATE products SET active=false,version=version+1 WHERE id=$1 AND seller_id=$2 AND active AND version=$3", id, u.ID, v.Version)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return a.ownWriteError(r, id, u.ID)
	}
	return jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) photo(w http.ResponseWriter, r *http.Request) error {
	id, e := numberID(r)
	if e != nil {
		return e
	}
	var data []byte
	e = a.db.QueryRowContext(r.Context(), "SELECT photo FROM products WHERE id=$1 AND active AND photo IS NOT NULL", id).Scan(&data)
	if errors.Is(e, sql.ErrNoRows) {
		return fail(404, "Foto tidak tersedia.")
	}
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=60")
	_, e = io.Copy(w, bytes.NewReader(data))
	return e
}
