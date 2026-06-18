-- Load-test replica setup (MariaDB): point the replica at the primary and start
-- replication using GTID. Run AFTER 01-primary.sql created the 'repl' account.
-- Host 'mysql-primary' resolves on the shared compose network.

STOP SLAVE;
RESET SLAVE ALL;

CHANGE MASTER TO
  MASTER_HOST = 'mysql-primary',
  MASTER_PORT = 3306,
  MASTER_USER = 'repl',
  MASTER_PASSWORD = 'repl_pass',
  MASTER_USE_GTID = slave_pos;

START SLAVE;
