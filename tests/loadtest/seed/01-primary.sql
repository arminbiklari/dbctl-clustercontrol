-- Load-test primary seed (MariaDB): app monitoring users, a replication user, a
-- seeded schema with enough rows, and query traffic so performance_schema digests
-- (used by slow-queries / advisor / query-analytics) are populated.
--
-- dbctl targets MariaDB; the throwaway cluster uses MariaDB to match production
-- (e.g. processlist exposes TIME_MS/ROWS_SENT, which MySQL lacks). Throwaway
-- only — credentials are intentionally simple. Never use on real data.

-- ── Replication account (used by the replica to pull binlog) ────────────────
CREATE USER IF NOT EXISTS 'repl'@'%' IDENTIFIED BY 'repl_pass';
GRANT REPLICATION SLAVE ON *.* TO 'repl'@'%';

-- ── dbctl monitoring user (config: replication_user) ────────────────────────
CREATE USER IF NOT EXISTS 'dbctl_repl'@'%' IDENTIFIED BY 'dbctl_repl_pass';
GRANT REPLICATION CLIENT, REPLICATION SLAVE, PROCESS, SELECT, SHOW VIEW, SHOW DATABASES ON *.* TO 'dbctl_repl'@'%';

-- ── dbctl management user (config: management_user) ─────────────────────────
CREATE USER IF NOT EXISTS 'dbctl_mgmt'@'%' IDENTIFIED BY 'dbctl_mgmt_pass';
GRANT PROCESS, REPLICATION CLIENT, SELECT, SHOW VIEW, SHOW DATABASES ON *.* TO 'dbctl_mgmt'@'%';

FLUSH PRIVILEGES;

-- ── Seed schema + data ──────────────────────────────────────────────────────
CREATE DATABASE IF NOT EXISTS loadtest;
USE loadtest;

CREATE TABLE IF NOT EXISTS customers (
  id        INT AUTO_INCREMENT PRIMARY KEY,
  name      VARCHAR(120) NOT NULL,
  email     VARCHAR(180) NOT NULL,
  region    VARCHAR(40)  NOT NULL,
  created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
  KEY idx_region (region)
);

CREATE TABLE IF NOT EXISTS orders (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  customer_id INT NOT NULL,
  amount      DECIMAL(10,2) NOT NULL,
  status      VARCHAR(20) NOT NULL,
  created_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
  KEY idx_customer (customer_id),
  KEY idx_status (status)
);

-- Populate ~5k customers and ~20k orders using MariaDB's built-in `sequence`
-- storage engine (seq_FROM_to_TO virtual tables) — no recursion limits.
INSERT INTO customers (name, email, region)
SELECT
  CONCAT('customer_', seq),
  CONCAT('customer_', seq, '@example.test'),
  ELT(1 + (seq % 4), 'us-east', 'us-west', 'eu', 'apac')
FROM seq_1_to_5000
WHERE NOT EXISTS (SELECT 1 FROM customers LIMIT 1);

INSERT INTO orders (customer_id, amount, status)
SELECT
  1 + (seq % 5000),
  ROUND(10 + (seq % 1000) * 1.5, 2),
  ELT(1 + (seq % 3), 'pending', 'paid', 'shipped')
FROM seq_1_to_20000
WHERE NOT EXISTS (SELECT 1 FROM orders LIMIT 1);

-- ── Generate query traffic so perf_schema digests exist ─────────────────────
SELECT COUNT(*) FROM orders WHERE amount > 500;
SELECT region, COUNT(*) FROM customers GROUP BY region;
SELECT o.status, SUM(o.amount) FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY o.status;
SELECT * FROM orders WHERE status = 'paid' ORDER BY created_at DESC LIMIT 50;
SELECT c.name, COUNT(o.id) FROM customers c LEFT JOIN orders o ON o.customer_id = c.id GROUP BY c.id LIMIT 100;
