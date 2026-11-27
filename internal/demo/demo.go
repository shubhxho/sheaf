// Package demo builds a small but realistic SQLite shop database so sheaf
// can be tried without pointing it at anything real.
package demo

import (
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE categories (
  id    INTEGER PRIMARY KEY,
  name  TEXT NOT NULL UNIQUE,
  slug  TEXT NOT NULL
);
CREATE TABLE customers (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL,
  email       TEXT NOT NULL UNIQUE,
  country     TEXT,
  vip         BOOLEAN NOT NULL DEFAULT 0,
  created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  notes       TEXT
);
CREATE INDEX customers_country_idx ON customers(country);
CREATE TABLE products (
  id           INTEGER PRIMARY KEY,
  category_id  INTEGER NOT NULL REFERENCES categories(id),
  name         TEXT NOT NULL,
  sku          TEXT NOT NULL UNIQUE,
  price        NUMERIC(10,2) NOT NULL,
  stock        INTEGER NOT NULL DEFAULT 0,
  attributes   JSON,
  active       BOOLEAN NOT NULL DEFAULT 1
);
CREATE INDEX products_category_idx ON products(category_id);
CREATE TABLE orders (
  id           INTEGER PRIMARY KEY,
  customer_id  INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
  status       TEXT NOT NULL DEFAULT 'pending',
  total        NUMERIC(10,2) NOT NULL DEFAULT 0,
  placed_at    DATETIME NOT NULL,
  shipped_at   DATETIME,
  shipping     JSON
);
CREATE INDEX orders_customer_idx ON orders(customer_id);
CREATE INDEX orders_status_placed_idx ON orders(status, placed_at);
CREATE TABLE order_items (
  order_id    INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  product_id  INTEGER NOT NULL REFERENCES products(id),
  quantity    INTEGER NOT NULL DEFAULT 1,
  unit_price  NUMERIC(10,2) NOT NULL,
  PRIMARY KEY (order_id, product_id)
);
CREATE TABLE reviews (
  id           INTEGER PRIMARY KEY,
  product_id   INTEGER NOT NULL REFERENCES products(id),
  customer_id  INTEGER REFERENCES customers(id) ON DELETE SET NULL,
  rating       INTEGER NOT NULL,
  body         TEXT,
  created_at   DATETIME NOT NULL
);
CREATE TABLE events (
  id          INTEGER PRIMARY KEY,
  kind        TEXT NOT NULL,
  customer_id INTEGER REFERENCES customers(id),
  payload     JSON,
  at          DATETIME NOT NULL
);
CREATE VIEW customer_totals AS
  SELECT c.id, c.name, c.country, count(o.id) AS orders, round(coalesce(sum(o.total), 0), 2) AS spent
  FROM customers c LEFT JOIN orders o ON o.customer_id = c.id
  GROUP BY c.id;
`

var (
	first     = strings.Fields("Ada Grace Alan Linus Ken Barbara Margaret Edsger Donald Radia Frances John Leslie Shafi Tim Katherine Dennis Bjarne Guido Yukihiro Rob Anders Niklaus Hedy Sophie Priya Arjun Mei Lars Ines Omar Zainab Kofi Elena Mateo Aiko")
	last      = strings.Fields("Lovelace Hopper Turing Torvalds Thompson Liskov Hamilton Dijkstra Knuth Perlman Allen Backus Lamport Goldwasser Lee Johnson Ritchie Stroustrup Rossum Matsumoto Pike Hejlsberg Wirth Lamarr Wilson Patel Sharma Chen Nilsson Duarte Haddad Okafor Mensah Petrova Rossi Tanaka")
	countries = []string{"IN", "US", "GB", "DE", "FR", "JP", "BR", "NG", "SE", "CA", "AU", "NL"}
	cats      = []string{"Keyboards", "Mice", "Monitors", "Cables", "Audio", "Storage", "Desks", "Lighting"}
	adjs      = strings.Fields("Compact Pro Silent Wireless Mechanical Ergonomic Ultra Mini Studio Travel Classic Matte")
	nouns     = map[string][]string{
		"Keyboards": {"Keyboard", "Keypad", "Keycap Set"},
		"Mice":      {"Mouse", "Trackball", "Mouse Pad"},
		"Monitors":  {"Monitor", "Display", "Monitor Arm"},
		"Cables":    {"USB-C Cable", "HDMI Cable", "Dock"},
		"Audio":     {"Headphones", "Microphone", "Speakers"},
		"Storage":   {"SSD", "Card Reader", "NAS Drive"},
		"Desks":     {"Standing Desk", "Desk Mat", "Shelf"},
		"Lighting":  {"Desk Lamp", "Light Bar", "LED Strip"},
	}
	statuses = []string{"pending", "paid", "shipped", "shipped", "shipped", "delivered", "delivered", "refunded", "cancelled"}
	reviewsT = []string{"Does what it says.", "Great build quality, a bit pricey.", "Stopped working after a month.", "Exactly what I needed for my desk.", "Shipping took forever but the product is fine.", "Would buy again.", "The colour is off compared to the photos.", "Surprisingly good for the price."}
	events   = []string{"page_view", "add_to_cart", "checkout", "login", "search", "logout"}
)

// Create writes the demo database to path, replacing any existing file.
func Create(path string) error {
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(OFF)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	r := rand.New(rand.NewSource(42))
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	ts := func(t time.Time) string { return t.Format("2006-01-02 15:04:05") }

	for i, c := range cats {
		if _, err := tx.Exec(`INSERT INTO categories VALUES (?,?,?)`, i+1, c, strings.ToLower(c)); err != nil {
			return err
		}
	}

	const nCustomers = 500
	for i := 1; i <= nCustomers; i++ {
		fn, ln := first[r.Intn(len(first))], last[r.Intn(len(last))]
		var country, notes any = countries[r.Intn(len(countries))], nil
		if r.Intn(15) == 0 {
			country = nil
		}
		if r.Intn(8) == 0 {
			notes = []string{"Prefers email contact", "Wholesale buyer", "Asked about bulk pricing", "Do not call before 10am"}[r.Intn(4)]
		}
		email := fmt.Sprintf("%s.%s%d@example.com", strings.ToLower(fn), strings.ToLower(ln), i)
		created := base.Add(time.Duration(r.Intn(300*24)) * time.Hour)
		if _, err := tx.Exec(`INSERT INTO customers VALUES (?,?,?,?,?,?,?)`,
			i, fn+" "+ln, email, country, r.Intn(9) == 0, ts(created), notes); err != nil {
			return err
		}
	}

	type product struct{ price float64 }
	var products []product
	pid := 0
	for ci, c := range cats {
		for range 15 {
			pid++
			noun := nouns[c][r.Intn(len(nouns[c]))]
			price := float64(r.Intn(40000)+499) / 100
			attrs := fmt.Sprintf(`{"color":%q,"weight_g":%d,"warranty_months":%d,"tags":[%q,%q]}`,
				[]string{"black", "white", "graphite", "sand", "olive"}[r.Intn(5)], 50+r.Intn(4000),
				[]int{6, 12, 24}[r.Intn(3)], strings.ToLower(c), []string{"new", "bestseller", "eco", "limited"}[r.Intn(4)])
			var attrsV any = attrs
			if r.Intn(10) == 0 {
				attrsV = nil
			}
			if _, err := tx.Exec(`INSERT INTO products VALUES (?,?,?,?,?,?,?,?)`, pid, ci+1,
				adjs[r.Intn(len(adjs))]+" "+noun, fmt.Sprintf("SKU-%04d", 1000+pid), fmt.Sprintf("%.2f", price),
				r.Intn(250), attrsV, r.Intn(12) != 0); err != nil {
				return err
			}
			products = append(products, product{price})
		}
	}

	const nOrders = 4000
	for o := 1; o <= nOrders; o++ {
		cust := 1 + r.Intn(nCustomers)
		placed := base.Add(time.Duration(r.Intn(330*24*60)) * time.Minute)
		status := statuses[r.Intn(len(statuses))]
		var shipped, shipping any
		if status == "shipped" || status == "delivered" {
			shipped = ts(placed.Add(time.Duration(12+r.Intn(96)) * time.Hour))
			shipping = fmt.Sprintf(`{"carrier":%q,"tracking":"%d","address":{"city":%q,"zip":"%05d"}}`,
				[]string{"DHL", "UPS", "FedEx", "BlueDart", "Royal Mail"}[r.Intn(5)], 100000000+r.Intn(899999999),
				[]string{"Pune", "Berlin", "Austin", "Leeds", "Osaka", "Lagos", "Lyon"}[r.Intn(7)], r.Intn(99999))
		}
		var total float64
		n := 1 + r.Intn(4)
		seen := map[int]bool{}
		for range n {
			p := 1 + r.Intn(len(products))
			if seen[p] {
				continue
			}
			seen[p] = true
			q := 1 + r.Intn(3)
			total += float64(q) * products[p-1].price
			if _, err := tx.Exec(`INSERT INTO order_items VALUES (?,?,?,?)`, o, p, q, fmt.Sprintf("%.2f", products[p-1].price)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO orders VALUES (?,?,?,?,?,?,?)`, o, cust, status,
			fmt.Sprintf("%.2f", total), ts(placed), shipped, shipping); err != nil {
			return err
		}
	}

	for i := 1; i <= 1500; i++ {
		var cust, body any = 1 + r.Intn(nCustomers), reviewsT[r.Intn(len(reviewsT))]
		if r.Intn(20) == 0 {
			cust = nil
		}
		if r.Intn(6) == 0 {
			body = nil
		}
		if _, err := tx.Exec(`INSERT INTO reviews VALUES (?,?,?,?,?,?)`, i, 1+r.Intn(len(products)), cust,
			1+r.Intn(5), body, ts(base.Add(time.Duration(r.Intn(330*24))*time.Hour))); err != nil {
			return err
		}
	}

	stmt, err := tx.Prepare(`INSERT INTO events VALUES (?,?,?,?,?)`)
	if err != nil {
		return err
	}
	for i := 1; i <= 50000; i++ {
		var cust any = 1 + r.Intn(nCustomers)
		if r.Intn(4) == 0 {
			cust = nil
		}
		kind := events[r.Intn(len(events))]
		payload := fmt.Sprintf(`{"path":"/p/%d","ms":%d,"ua":%q}`, r.Intn(120), 20+r.Intn(900),
			[]string{"firefox", "chrome", "safari", "curl"}[r.Intn(4)])
		if _, err := stmt.Exec(i, kind, cust, payload, ts(base.Add(time.Duration(i*9)*time.Minute))); err != nil {
			return err
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec(`PRAGMA journal_mode=DELETE`)
	return err
}
