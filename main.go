package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	_ "github.com/lib/pq"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

//go:embed web schema.sql
var files embed.FS

type config struct {
	origin, mode, serverKey, signatureKey, snap, core string
	secure                                            bool
}
type app struct {
	db     *sql.DB
	cfg    config
	client *http.Client
	limits limiter
}
type problem struct {
	status  int
	message string
}

func (e *problem) Error() string      { return e.message }
func fail(code int, msg string) error { return &problem{code, msg} }

type endpoint func(http.ResponseWriter, *http.Request) error

func jsonOut(w http.ResponseWriter, code int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	return json.NewEncoder(w).Encode(v)
}
func readJSON(w http.ResponseWriter, r *http.Request, dst any, max int64, strict bool) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		return fail(400, "Data tidak valid atau terlalu besar.")
	}
	if dec.Decode(new(any)) != io.EOF {
		return fail(400, "Kirim satu objek JSON.")
	}
	return nil
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func configFromEnv() (config, error) {
	c := config{origin: env("APP_BASE_URL", "http://localhost:8080"), mode: env("PAYMENT_MODE", "demo"), serverKey: os.Getenv("MIDTRANS_SERVER_KEY"), signatureKey: os.Getenv("MIDTRANS_SIGNATURE_KEY")}
	u, e := url.Parse(c.origin)
	if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return c, errors.New("APP_BASE_URL harus berupa origin HTTP(S) yang valid")
	}
	c.origin = u.Scheme + "://" + u.Host
	c.secure = u.Scheme == "https"
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if !c.secure && !local {
		return c, errors.New("gunakan HTTPS untuk domain eksternal")
	}
	switch c.mode {
	case "demo":
		if !local {
			return c, errors.New("mode demo memerlukan APP_BASE_URL loopback")
		}
	case "sandbox", "production":
		if c.mode == "production" && (!c.secure || local) {
			return c, errors.New("mode production memerlukan origin HTTPS publik")
		}
		if c.serverKey == "" || c.signatureKey == "" {
			return c, errors.New("isi MIDTRANS_SERVER_KEY dan MIDTRANS_SIGNATURE_KEY")
		}
		if c.mode == "sandbox" {
			c.snap = "https://app.sandbox.midtrans.com"
			c.core = "https://api.sandbox.midtrans.com"
		} else {
			c.snap = "https://app.midtrans.com"
			c.core = "https://api.midtrans.com"
		}
	default:
		return c, errors.New("PAYMENT_MODE harus demo, sandbox, atau production")
	}
	return c, nil
}
func token(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func validText(v string, min, max int) bool {
	n := utf8.RuneCountInString(v)
	return n >= min && n <= max && !strings.ContainsRune(v, '\x00')
}
func numberID(r *http.Request) (int64, error) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id < 1 {
		return 0, fail(404, "Produk tidak ditemukan.")
	}
	return id, nil
}
func (a *app) migrate(ctx context.Context) error {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(84512901)"); e != nil {
		return e
	}
	schema, e := files.ReadFile("schema.sql")
	if e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, string(schema)); e != nil {
		return e
	}
	result, e := tx.ExecContext(ctx, "INSERT INTO schema_versions(version) VALUES(1) ON CONFLICT DO NOTHING")
	if e != nil {
		return e
	}
	fresh, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if fresh == 1 && a.cfg.mode != "production" {
		data, e := files.ReadFile("web/catalog.json")
		if e != nil {
			return e
		}
		var products []product
		if e = json.Unmarshal(data, &products); e != nil {
			return e
		}
		for _, p := range products {
			var seller int64
			if e = tx.QueryRowContext(ctx, "INSERT INTO accounts(name,seed_name) VALUES($1,$1) ON CONFLICT(seed_name) DO UPDATE SET name=excluded.name RETURNING id", p.Seller).Scan(&seller); e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO products(seller_id,name,description,category,price,stock,image) VALUES($1,$2,$3,$4,$5,$6,$7)", seller, p.Name, p.Description, p.Category, p.Price, p.Stock, p.Image); e != nil {
				return e
			}
		}
	}
	if a.cfg.mode == "production" {
		_, e = tx.ExecContext(ctx, "UPDATE products p SET active=false, version=version+1 FROM accounts a WHERE p.seller_id=a.id AND a.seed_name IS NOT NULL AND p.active")
		if e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (a *app) routes() http.Handler {
	m := http.NewServeMux()
	add := func(path string, fn endpoint) {
		m.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if e := fn(w, r); e != nil {
				var p *problem
				if !errors.As(e, &p) {
					log.Printf("%s %s: %T", r.Method, r.Pattern, e)
					p = &problem{500, "Terjadi kendala server. Silakan coba lagi."}
				}
				_ = jsonOut(w, p.status, map[string]string{"error": p.message})
			}
		})
	}
	add("GET /api/health", func(w http.ResponseWriter, r *http.Request) error {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if e := a.db.PingContext(ctx); e != nil {
			return fail(503, "Database belum siap.")
		}
		return jsonOut(w, 200, map[string]bool{"ok": true})
	})
	add("GET /api/session", a.session)
	add("POST /api/register", a.register)
	add("POST /api/login", a.login)
	add("POST /api/logout", a.logout)
	add("GET /api/products", a.products)
	add("GET /api/products/{id}", a.getProduct)
	add("POST /api/products", a.createProduct)
	add("PUT /api/products/{id}", a.updateProduct)
	add("DELETE /api/products/{id}", a.deleteProduct)
	add("GET /api/photos/{id}", a.photo)
	add("POST /api/orders", a.checkout)
	add("GET /api/orders", a.myOrders)
	add("GET /api/sales", a.sales)
	add("POST /api/orders/{id}/pay", a.payment)
	add("POST /api/orders/{id}/refresh", a.refresh)
	add("POST /api/orders/{id}/demo", a.demoPayment)
	add("POST /api/payments/midtrans", a.webhook)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		_ = jsonOut(w, 404, map[string]string{"error": "Endpoint tidak ditemukan."})
	})
	static, _ := fs.Sub(files, "web")
	handler := http.FileServer(http.FS(static))
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Metode tidak tersedia.", 405)
			return
		}
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; font-src 'self'")
		if a.cfg.secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/payments/midtrans" {
			origin := r.Header.Get("Origin")
			if r.Header.Get("X-Temu-Request") != "1" || (origin != "" && origin != a.cfg.origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				_ = jsonOut(w, 403, map[string]string{"error": "Asal permintaan tidak sesuai."})
				return
			}
			if strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0])) != "application/json" {
				_ = jsonOut(w, 415, map[string]string{"error": "Gunakan application/json."})
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}

type bucket struct {
	count int
	until time.Time
}
type limiter struct {
	mu      sync.Mutex
	buckets map[string]bucket
}

func (l *limiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.buckets == nil {
		l.buckets = make(map[string]bucket)
	}
	b, ok := l.buckets[key]
	if !ok || !b.until.After(now) {
		if len(l.buckets) >= 2048 {
			for k, v := range l.buckets {
				if !v.until.After(now) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= 2048 && !ok {
				return false
			}
		}
		b = bucket{until: now.Add(window)}
	}
	if b.count >= max {
		return false
	}
	b.count++
	l.buckets[key] = b
	return true
}
func main() {
	addr := env("LISTEN_ADDR", ":8080")
	if len(os.Args) > 1 && os.Args[1] == "-health" {
		client := http.Client{Timeout: 3 * time.Second}
		r, e := client.Get("http://127.0.0.1:8080/api/health")
		if e != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		r.Body.Close()
		return
	}
	cfg, e := configFromEnv()
	if e != nil {
		log.Fatal(e)
	}
	db, e := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal("konfigurasi database tidak valid")
	}
	defer db.Close()
	db.SetMaxOpenConns(24)
	db.SetMaxIdleConns(6)
	db.SetConnMaxLifetime(30 * time.Minute)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	for db.PingContext(startup) != nil {
		if startup.Err() != nil {
			log.Fatal("PostgreSQL tidak dapat dihubungi")
		}
		time.Sleep(time.Second)
	}
	a := &app{db: db, cfg: cfg, client: &http.Client{Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if e = a.migrate(startup); e != nil {
		log.Fatal("migrasi database gagal: ", e)
	}
	cancel()
	srv := http.Server{Addr: addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	go a.reconcile(ctx)
	go func() {
		<-ctx.Done()
		c, done := context.WithTimeout(context.Background(), 12*time.Second)
		defer done()
		_ = srv.Shutdown(c)
	}()
	log.Printf("Temu Rupa siap di %s (mode %s)", addr, cfg.mode)
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
