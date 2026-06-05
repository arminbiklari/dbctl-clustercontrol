// Dashboard scenario — the "many idle users" baseline.
//
// Every endpoint here is served from the PostgreSQL store (populated by the
// background scheduler probes), so this load must NOT translate into MySQL
// connections. Watch the managed MySQL `Threads_connected` while this runs: it
// should stay at the scheduler's baseline regardless of VU count.
//
// Run: k6 run -e DBCTL_API_KEY=$KEY tests/loadtest/k6/scenarios/dashboard.js

import http from 'k6/http';
import { check, sleep } from 'k6';
import { BASE_URL, CLUSTER, PEAK_VUS } from '../lib/config.js';
import { authHeaders } from '../lib/auth.js';

export const options = {
  scenarios: {
    dashboard: {
      executor: 'ramping-vus',
      startVUs: 1,
      stages: [
        { duration: '30s', target: PEAK_VUS },
        { duration: '1m', target: PEAK_VUS },
        { duration: '15s', target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    'http_req_duration{kind:pg}': ['p(95)<500'],
    // No false rate-limiting at the target concurrency.
    checks: ['rate>0.99'],
  },
};

function get(path) {
  const res = http.get(`${BASE_URL}${path}`, {
    headers: authHeaders(),
    tags: { kind: 'pg' },
  });
  check(res, {
    'status 2xx': (r) => r.status >= 200 && r.status < 300,
    'not rate-limited': (r) => r.status !== 429,
  });
  return res;
}

export default function () {
  // One poll tick of a user staring at the dashboard + jobs/tasks panels.
  get(`/clusters/${CLUSTER}/status`);
  get(`/clusters/${CLUSTER}/metrics`);
  get(`/jobs`);
  get(`/jobs/scheduled/tasks`);
  get(`/audit/log?cluster=${CLUSTER}&limit=100`);
  // Fastest real poll cadence is ~3s (OperationsList); approximate it.
  sleep(3);
}
