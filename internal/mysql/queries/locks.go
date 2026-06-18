package queries

// SelectDataLockWaits8 queries the current lock wait graph on MySQL 8.0+
// using performance_schema.data_lock_waits. Returns columns:
// waiting_pid, blocking_pid, tbl_schema, tbl_name, lock_type, lock_mode,
// waiter_query, blocker_query, wait_age_sec.
const SelectDataLockWaits8 = `
SELECT
  r.PROCESSLIST_ID,
  b.PROCESSLIST_ID,
  COALESCE(r.OBJECT_SCHEMA, ''),
  COALESCE(r.OBJECT_NAME, ''),
  COALESCE(r.LOCK_TYPE, ''),
  COALESCE(r.LOCK_MODE, ''),
  COALESCE(rp.INFO, ''),
  COALESCE(bp.INFO, ''),
  COALESCE(rp.TIME, 0)
FROM performance_schema.data_lock_waits w
JOIN performance_schema.data_locks r ON w.REQUESTING_ENGINE_LOCK_ID = r.ENGINE_LOCK_ID
JOIN performance_schema.data_locks b ON w.BLOCKING_ENGINE_LOCK_ID   = b.ENGINE_LOCK_ID
LEFT JOIN information_schema.PROCESSLIST rp ON rp.ID = r.PROCESSLIST_ID
LEFT JOIN information_schema.PROCESSLIST bp ON bp.ID = b.PROCESSLIST_ID`

// SelectInnoDBLockWaits57 is the MySQL 5.7 / MariaDB 10.x fallback using
// information_schema.INNODB_LOCK_WAITS. Returns the same column order as
// SelectDataLockWaits8 so callers can use a single scan path.
const SelectInnoDBLockWaits57 = `
SELECT
  r.trx_mysql_thread_id,
  b.trx_mysql_thread_id,
  COALESCE(l.lock_table, ''),
  '',
  COALESCE(l.lock_type, ''),
  COALESCE(l.lock_mode, ''),
  COALESCE(r.trx_query, ''),
  COALESCE(b.trx_query, ''),
  TIMESTAMPDIFF(SECOND, r.trx_wait_started, NOW())
FROM information_schema.INNODB_LOCK_WAITS w
JOIN information_schema.INNODB_TRX r ON w.requesting_trx_id = r.trx_id
JOIN information_schema.INNODB_TRX b ON w.blocking_trx_id   = b.trx_id
LEFT JOIN information_schema.INNODB_LOCKS l ON w.requested_lock_id = l.lock_id`

// SelectInnoDBTrxWaits is the universal fallback for MariaDB 10.5+ (which
// removed INNODB_LOCK_WAITS/INNODB_LOCKS) and any version where the two
// queries above fail. It self-joins INNODB_TRX to match waiting transactions
// (trx_state='LOCK WAIT') against all other concurrent transactions, producing
// one candidate blocker per waiter. Returns the same column order as the
// other two queries. Table/schema are empty since INNODB_TRX does not expose
// them without the removed INNODB_LOCKS table.
const SelectInnoDBTrxWaits = `
SELECT
  r.trx_mysql_thread_id,
  b.trx_mysql_thread_id,
  '',
  '',
  'ROW',
  '',
  COALESCE(r.trx_query, ''),
  COALESCE(b.trx_query, ''),
  TIMESTAMPDIFF(SECOND, r.trx_wait_started, NOW())
FROM information_schema.INNODB_TRX r
JOIN information_schema.INNODB_TRX b
  ON r.trx_id != b.trx_id
  AND b.trx_state != 'LOCK WAIT'
WHERE r.trx_state = 'LOCK WAIT'
  AND r.trx_wait_started IS NOT NULL`

// SelectActiveTrxCount returns the total number of InnoDB transactions currently
// in-flight. Works on MySQL 5.7+, MySQL 8.x, and MariaDB 10.x.
const SelectActiveTrxCount = `SELECT COUNT(*) FROM information_schema.INNODB_TRX`
