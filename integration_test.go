package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fixture struct {
	a *app
	h http.Handler
	t *testing.T
}

func fresh(t *testing.T, mode string) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to exercise PostgreSQL integration")
	}
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "test_" + token(8)
	if _, e = admin.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		_, e := admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		if e != nil {
			t.Error(e)
		}
		admin.Close()
	})
	u, e := url.Parse(dsn)
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, e := sql.Open("postgres", u.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	a := &app{db: db, cfg: config{mode: mode, origin: "http://localhost:8080", serverKey: "fake-api-key", signatureKey: "fake-signature-secret"}, client: &http.Client{Timeout: 2 * time.Second}}
	if e = a.migrate(context.Background()); e != nil {
		t.Fatal(e)
	}
	return &fixture{a, a.routes(), t}
}
func (f *fixture) call(method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if method != "GET" {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", f.a.cfg.origin)
		r.Header.Set("X-Temu-Request", "1")
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}
func check(t *testing.T, w *httptest.ResponseRecorder, code int, dst any) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("want HTTP %d, got %d: %s", code, w.Code, w.Body.String())
	}
	if dst != nil {
		if e := json.Unmarshal(w.Body.Bytes(), dst); e != nil {
			t.Fatal(e)
		}
	}
}
func (f *fixture) user(name string) *http.Cookie {
	f.t.Helper()
	w := f.call("POST", "/api/register", credentials{Name: name, Email: name + "@example.test", Password: "contoh-password-123"}, nil)
	check(f.t, w, 201, nil)
	return w.Result().Cookies()[0]
}
func (f *fixture) list(c *http.Cookie, mine bool) []product {
	f.t.Helper()
	path := "/api/products"
	if mine {
		path += "?mine=1"
	}
	var p []product
	check(f.t, f.call("GET", path, nil, c), 200, &p)
	return p
}
func (f *fixture) create(c *http.Cookie, name string, stock int) product {
	f.t.Helper()
	v := productInput{Name: name, Description: "Sampel uji katalog", Category: "Kayu", Price: 10000, Stock: stock, Image: "mangkuk"}
	var out struct{ ID int64 }
	check(f.t, f.call("POST", "/api/products", v, c), 201, &out)
	for _, p := range f.list(c, true) {
		if p.ID == out.ID {
			return p
		}
	}
	f.t.Fatal("missing product")
	return product{}
}
func basket(p product, qty int) purchase {
	return purchase{Key: token(16), Recipient: "Pembeli Contoh", Phone: "081200000000", Address: "Jl. Contoh 12, Yogyakarta", Items: []cartLine{{ID: p.ID, Qty: qty, Expected: p.Price}}}
}
func (f *fixture) buy(v purchase, c *http.Cookie) string {
	f.t.Helper()
	var out struct{ ID string }
	check(f.t, f.call("POST", "/api/orders", v, c), 201, &out)
	return out.ID
}
func (f *fixture) stock(id int64) int {
	f.t.Helper()
	var n int
	if e := f.a.db.QueryRow("SELECT stock FROM products WHERE id=$1", id).Scan(&n); e != nil {
		f.t.Fatal(e)
	}
	return n
}
func (f *fixture) state(id string) string {
	f.t.Helper()
	var s string
	if e := f.a.db.QueryRow("SELECT status FROM orders WHERE id=$1", id).Scan(&s); e != nil {
		f.t.Fatal(e)
	}
	return s
}

func TestAuthAndCatalogCRUD(t *testing.T) {
	f := fresh(t, "demo")
	if e := f.a.migrate(context.Background()); e != nil {
		t.Fatal(e)
	}
	if len(f.list(nil, false)) != 6 {
		t.Fatal("seed must be idempotent")
	}
	for _, url := range []string{"/", "/style.css", "/app.js", "/ui.js", "/shop.js", "/orders.js", "/assets/studio.webp", "/api/health"} {
		check(t, f.call("GET", url, nil, nil), 200, nil)
	}
	check(t, f.call("POST", "/api/products", productInput{}, nil), 401, nil)
	owner := f.user("penjual")
	other := f.user("pembeli")
	if !owner.HttpOnly || owner.SameSite != http.SameSiteLaxMode {
		t.Fatal("session flags")
	}
	req := httptest.NewRequest("POST", "/api/logout", strings.NewReader("{}"))
	req.AddCookie(owner)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	check(t, w, 403, nil)
	req.Header.Set("X-Temu-Request", "1")
	req.Header.Set("Origin", "https://unrelated.example")
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	check(t, w, 403, nil)
	p := f.create(owner, "Baki Jati", 3)
	path := "/api/products/" + strconv.FormatInt(p.ID, 10)
	check(t, f.call("GET", path, nil, nil), 200, nil)
	v := productInput{Name: "Baki Jati Besar", Description: "Baki ukuran besar", Category: "Kayu", Price: 20000, Stock: 7, Image: p.Image, Version: p.Version}
	check(t, f.call("PUT", path, v, other), 404, nil)
	check(t, f.call("DELETE", path, map[string]int64{"version": p.Version}, other), 404, nil)
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.White)
	var data bytes.Buffer
	if e := png.Encode(&data, img); e != nil {
		t.Fatal(e)
	}
	v.Upload = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	check(t, f.call("PUT", path, v, owner), 200, nil)
	check(t, f.call("PUT", path, v, owner), 409, nil)
	p = f.list(owner, true)[0]
	if p.Name != v.Name || p.Price != 20000 || p.Image != "custom" {
		t.Fatal(p)
	}
	foto := f.call("GET", fmt.Sprintf("/api/photos/%d", p.ID), nil, nil)
	check(t, foto, 200, nil)
	if foto.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("sanitized image expected")
	}
	check(t, f.call("DELETE", path, map[string]int64{"version": p.Version}, owner), 200, nil)
	check(t, f.call("GET", path, nil, nil), 404, nil)
	if len(f.list(owner, true)) != 0 || len(f.list(nil, false)) != 6 {
		t.Fatal("archived product still visible")
	}
	check(t, f.call("POST", "/api/logout", map[string]any{}, owner), 200, nil)
	check(t, f.call("GET", "/api/orders", nil, owner), 401, nil)
	check(t, f.call("POST", "/api/login", credentials{Email: "penjual@example.test", Password: "unmatched-password"}, nil), 401, nil)
	check(t, f.call("POST", "/api/login", credentials{Email: "penjual@example.test", Password: "contoh-password-123"}, nil), 200, nil)
}
func TestCheckoutAtomicAndIdempotent(t *testing.T) {
	f := fresh(t, "demo")
	seller, buyer := f.user("perajin"), f.user("buyer")
	p := f.create(seller, "Baki Kecil", 2)
	v := basket(p, 2)
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- f.call("POST", "/api/orders", v, buyer) }()
	}
	wg.Wait()
	close(results)
	created := 0
	id := ""
	for w := range results {
		if w.Code == 201 {
			created++
		} else if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var out struct{ ID string }
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		if id != "" && out.ID != id {
			t.Fatal("different orders for same request")
		}
		id = out.ID
	}
	if created != 1 || f.stock(p.ID) != 0 {
		t.Fatal("duplicate sale")
	}
	changed := v
	changed.Address = "Alamat pengganti 123"
	check(t, f.call("POST", "/api/orders", changed, buyer), 409, nil)
	check(t, f.call("POST", "/api/orders/"+id+"/pay", nil, seller), 404, nil)
	check(t, f.call("POST", "/api/orders/"+id+"/demo", map[string]string{"result": "cancelled"}, buyer), 200, nil)
	check(t, f.call("POST", "/api/orders/"+id+"/demo", map[string]string{"result": "cancelled"}, buyer), 200, nil)
	if f.stock(p.ID) != 2 || f.state(id) != "cancelled" {
		t.Fatal("release must happen once")
	}
	a := f.list(nil, false)[0]
	in := basket(a, 1)
	in.Items = append(in.Items, cartLine{ID: p.ID, Expected: p.Price, Qty: 3})
	check(t, f.call("POST", "/api/orders", in, buyer), 409, nil)
	if f.stock(a.ID) != a.Stock || f.stock(p.ID) != 2 {
		t.Fatal("partial checkout")
	}
	in = basket(p, 1)
	in.Items[0].Expected = 1
	check(t, f.call("POST", "/api/orders", in, buyer), 409, nil)
}
func TestLastUnitAndSellerPrivacy(t *testing.T) {
	f := fresh(t, "demo")
	s1, s2, b1, b2 := f.user("studioa"), f.user("studiob"), f.user("pembelia"), f.user("pembelib")
	p := f.create(s1, "Produk Tunggal", 1)
	r := make(chan int, 2)
	for _, c := range []*http.Cookie{b1, b2} {
		go func(c *http.Cookie) { r <- f.call("POST", "/api/orders", basket(p, 1), c).Code }(c)
	}
	a, b := <-r, <-r
	if !((a == 201 && b == 409) || (b == 201 && a == 409)) || f.stock(p.ID) != 0 {
		t.Fatal("last unit", a, b)
	}
	p1, p2 := f.create(s1, "Produk Pertama", 4), f.create(s2, "Produk Kedua", 2)
	v := basket(p1, 2)
	v.Items = append(v.Items, cartLine{ID: p2.ID, Expected: p2.Price, Qty: 1})
	id := f.buy(v, b1)
	var sales []order
	check(t, f.call("GET", "/api/sales", nil, s2), 200, &sales)
	if len(sales) != 1 || sales[0].Address != "" || sales[0].Total != p2.Price {
		t.Fatal("pending sale scope")
	}
	check(t, f.call("POST", "/api/orders/"+id+"/demo", map[string]string{"result": "paid"}, b1), 200, nil)
	check(t, f.call("GET", "/api/sales", nil, s2), 200, &sales)
	if len(sales[0].Items) != 1 || sales[0].Items[0].ID != p2.ID || sales[0].Address != v.Address {
		t.Fatal("confirmed sale scope")
	}
	latest := f.list(s2, true)[0]
	check(t, f.call("DELETE", fmt.Sprintf("/api/products/%d", p2.ID), map[string]int64{"version": latest.Version}, s2), 200, nil)
	var orders []order
	check(t, f.call("GET", "/api/orders", nil, b1), 200, &orders)
	if len(orders[0].Items) != 2 || orders[0].Total != 30000 {
		t.Fatal("order snapshot lost")
	}
}
func TestVerifiedMidtransLifecycle(t *testing.T) {
	f := fresh(t, "sandbox")
	c := f.user("pembelisandbox")
	p := f.list(nil, false)[0]
	id := f.buy(basket(p, 1), c)
	var calls atomic.Int32
	var current atomic.Value
	current.Store(notice{ID: id, Code: "201", Gross: "145000.00", Currency: "IDR", Status: "pending"})
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "fake-api-key" || p != "" {
			w.WriteHeader(401)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/snap/v1/transactions" {
			calls.Add(1)
			var b struct {
				Transaction struct {
					ID    string `json:"order_id"`
					Gross int64  `json:"gross_amount"`
				} `json:"transaction_details"`
			}
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil || b.Transaction.ID != id || b.Transaction.Gross != 145000 {
				t.Error("wrong charge")
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]string{"redirect_url": server.URL + "/snap/v3/redirection/example"})
			return
		}
		if r.Method == "GET" && r.URL.Path == "/v2/"+id+"/status" {
			_ = json.NewEncoder(w).Encode(current.Load())
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	f.a.client = server.Client()
	f.a.cfg.core = server.URL
	f.a.cfg.snap = server.URL
	check(t, f.call("POST", "/api/orders/"+id+"/pay", nil, c), 200, nil)
	check(t, f.call("POST", "/api/orders/"+id+"/pay", nil, c), 200, nil)
	if calls.Load() != 1 {
		t.Fatal("duplicate Snap session")
	}
	check(t, f.call("POST", "/api/orders/"+id+"/demo", map[string]string{"result": "paid"}, c), 404, nil)
	event := notice{ID: id, Code: "200", Gross: "145000.00", Status: "settlement", Currency: "IDR"}
	check(t, f.call("POST", "/api/payments/midtrans", event, nil), 403, nil)
	sign(&event, f.a.cfg.signatureKey)
	check(t, f.call("POST", "/api/payments/midtrans", event, nil), 200, nil)
	if f.state(id) != "pending" {
		t.Fatal("provider is authoritative")
	}
	wrong := event
	wrong.Gross = "1.00"
	sign(&wrong, f.a.cfg.signatureKey)
	check(t, f.call("POST", "/api/payments/midtrans", wrong, nil), 409, nil)
	bad := event
	bad.Currency = "USD"
	current.Store(bad)
	check(t, f.call("POST", "/api/payments/midtrans", event, nil), 409, nil)
	current.Store(event)
	for i := 0; i < 2; i++ {
		check(t, f.call("POST", "/api/payments/midtrans", event, nil), 200, nil)
	}
	if f.state(id) != "paid" || f.stock(p.ID) != p.Stock-1 {
		t.Fatal("verified payment")
	}
	stale := event
	stale.Status = "expire"
	current.Store(stale)
	check(t, f.call("POST", "/api/orders/"+id+"/refresh", nil, c), 200, nil)
	if f.state(id) != "paid" {
		t.Fatal("paid state regressed")
	}
	refund := event
	refund.Status = "refund"
	current.Store(refund)
	check(t, f.call("POST", "/api/payments/midtrans", event, nil), 200, nil)
	if f.state(id) != "refunded" {
		t.Fatal("refund missing")
	}
}
func TestExpiryAndLateSettlement(t *testing.T) {
	f := fresh(t, "sandbox")
	c := f.user("cekstatus")
	p := f.list(nil, false)[0]
	id := f.buy(basket(p, 1), c)
	var paid atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !paid.Load() {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(notice{Code: "404"})
			return
		}
		_ = json.NewEncoder(w).Encode(notice{ID: id, Code: "200", Gross: "145000.00", Currency: "IDR", Status: "settlement"})
	}))
	defer server.Close()
	f.a.client = server.Client()
	f.a.cfg.core = server.URL
	if _, e := f.a.db.Exec("UPDATE orders SET attempted=true WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if e := f.a.syncOrder(ctx, id, nil); e != nil {
		t.Fatal(e)
	}
	if f.state(id) != "pending" {
		t.Fatal("unselected payment method must stay payable")
	}
	if _, e := f.a.db.Exec("UPDATE orders SET expires_at=now()-interval '20 minutes' WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := f.a.syncOrder(ctx, id, nil); e != nil {
			t.Fatal(e)
		}
	}
	if f.state(id) != "expired" || f.stock(p.ID) != p.Stock {
		t.Fatal("expiry did not release exactly once")
	}
	paid.Store(true)
	if e := f.a.syncOrder(ctx, id, nil); e != nil {
		t.Fatal(e)
	}
	if f.state(id) != "paid" || f.stock(p.ID) != p.Stock-1 {
		t.Fatal("late verified settlement")
	}
}

func TestUnsafeGatewayResponseKeepsReservation(t *testing.T) {
	f := fresh(t, "sandbox")
	c := f.user("cobaulang")
	p := f.list(nil, false)[0]
	id := f.buy(basket(p, 1), c)
	var attempts atomic.Int32
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if attempts.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]string{"redirect_url": server.URL + "/snap/v3/redirection/restored"})
			return
		}
		// A generic reverse-proxy 404 has no verified Midtrans payload.
		http.NotFound(w, r)
	}))
	defer server.Close()
	f.a.client = server.Client()
	f.a.cfg.snap = server.URL
	f.a.cfg.core = server.URL
	check(t, f.call("POST", "/api/orders/"+id+"/pay", nil, c), 502, nil)
	check(t, f.call("POST", "/api/orders/"+id+"/pay", nil, c), 200, nil)
	if _, e := f.a.db.Exec("UPDATE orders SET expires_at=now()-interval '20 minutes' WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	check(t, f.call("POST", "/api/orders/"+id+"/refresh", nil, c), 502, nil)
	if attempts.Load() != 2 || f.stock(p.ID) != p.Stock-1 || f.state(id) != "pending" {
		t.Fatal("retry or ambiguous upstream status released stock")
	}
}
func TestProductionCatalogHasOnlyRealSellers(t *testing.T) {
	f := fresh(t, "production")
	if len(f.list(nil, false)) != 0 {
		t.Fatal("sample products available in production")
	}
	g := fresh(t, "sandbox")
	vendor := g.user("miliktoko")
	p := g.create(vendor, "Vas Toko", 2)
	g.a.cfg.mode = "production"
	if e := g.a.migrate(context.Background()); e != nil {
		t.Fatal(e)
	}
	products := g.list(nil, false)
	if len(products) != 1 || products[0].ID != p.ID {
		t.Fatal("only the real seller should remain")
	}
}
