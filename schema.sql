CREATE TABLE IF NOT EXISTS accounts (
 id bigserial PRIMARY KEY, name text NOT NULL, email text UNIQUE, password text, seed_name text UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
 token bytea PRIMARY KEY, account_id bigint NOT NULL REFERENCES accounts(id), expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS session_expiry ON sessions(expires_at);
CREATE TABLE IF NOT EXISTS products (
 id bigserial PRIMARY KEY, seller_id bigint NOT NULL REFERENCES accounts(id), name text NOT NULL,
 description text NOT NULL, category text NOT NULL, price bigint NOT NULL CHECK(price BETWEEN 1 AND 100000000),
 stock integer NOT NULL CHECK(stock >= 0), image text NOT NULL, photo bytea,
 active boolean NOT NULL DEFAULT true, version bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS products_seller ON products(seller_id);
CREATE TABLE IF NOT EXISTS orders (
 id text PRIMARY KEY, buyer_id bigint NOT NULL REFERENCES accounts(id), request_key text NOT NULL, fingerprint bytea NOT NULL,
 mode text NOT NULL CHECK(mode IN ('demo','sandbox','production')),
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','paid','cancelled','expired','refunded','partial_refund','review')),
 total bigint NOT NULL CHECK(total > 0), recipient text NOT NULL, phone text NOT NULL, address text NOT NULL,
 attempted boolean NOT NULL DEFAULT false, pay_url text NOT NULL DEFAULT '', checked_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL DEFAULT(now() + interval '1 hour'),
 UNIQUE(buyer_id,request_key)
);
CREATE INDEX IF NOT EXISTS orders_buyer ON orders(buyer_id,created_at DESC);
CREATE INDEX IF NOT EXISTS pending_check ON orders(mode,checked_at) WHERE status='pending';
CREATE TABLE IF NOT EXISTS order_lines (
 order_id text NOT NULL REFERENCES orders(id), product_id bigint NOT NULL REFERENCES products(id),
 seller_id bigint NOT NULL REFERENCES accounts(id), product_name text NOT NULL, price bigint NOT NULL CHECK(price > 0),
 qty integer NOT NULL CHECK(qty BETWEEN 1 AND 99), PRIMARY KEY(order_id,product_id)
);
CREATE INDEX IF NOT EXISTS lines_seller ON order_lines(seller_id,order_id);
CREATE TABLE IF NOT EXISTS schema_versions (version integer PRIMARY KEY);
