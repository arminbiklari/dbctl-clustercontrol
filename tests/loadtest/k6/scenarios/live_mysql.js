// Live-MySQL scenario — the dangerous path.
//
// Every endpoint here queries the managed MySQL cluster on each request. This is
// the test that validates the connection-pool cache (A1): with caching on, the
// MySQL `Threads_connected` must stay bounded by the configured per-node
// MaxOpenConns no matter how many VUs hammer these endpoints — instead of one
// fresh pool (+ TCP/auth handshake + ping) per request.
//
// Run: k6 run -e DBCTL_API_KEY=$KEY tests/loadtest/k6/scenarios/live_mysql.js

import http from 'k6/http';
import { check, sleep } from 'k6';
import { BASE_URL, CLUSTER, PRIMARY, REPLICA, PEAK_VUS } from '../lib/config.js';
import { authHeaders } from '../lib/auth.js';

export const options = {
  scenarios: {
    live: {
      executor: 'ramping-vus',
      startVUs: 1,
      stages: [
        { duration: '30s', target: PEAK_VUS },
        { duration: '1m', target: PEAK_VUS * 2 },
        { duration: '15s', target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.02'],
    'http_req_duration{kind:live}': ['p(95)<2000'],
    'http_req_duration{kind:heavy}': ['p(95)<8000'],
    checks: ['rate>0.98'],
  },
};

function get(path, kind) {
  const res = http.get(`${BASE_URL}${path}`, {
    headers: authHeaders(),
    tags: { kind },
  });
  check(res, {
    'status 2xx': (r) => r.status >= 200 && r.status < 300,
    'not rate-limited': (r) => r.status !== 429,
  });
  return res;
}

export default function () {
  const node = Math.random() < 0.5 ? PRIMARY : REPLICA;

  // Live endpoints that query the managed DB on every request. (processlist and
  // slow-queries are intentionally omitted from the default mix: their SQL uses
  // columns that vary by DB flavor/version — ROWS_SENT in PROCESSLIST,
  // QUERY_SAMPLE_TEXT in perf_schema — so they 500 on stock MariaDB 11.4 / MySQL
  // 8. They still open a live connection and can be added back against a matching
  // production flavor.)
  get(`/clusters/${CLUSTER}/nodes/${node}`, 'live');
  get(`/clusters/${CLUSTER}/replication`, 'live');
  get(`/clusters/${CLUSTER}/nodes/${node}/schemas`, 'live');

  // Advisor is an expensive full introspection — sample it sparsely like the UI
  // (it never auto-polls).
  if (Math.random() < 0.1) {
    get(`/clusters/${CLUSTER}/nodes/${node}/advisor`, 'heavy');
  }

  sleep(2);
}
