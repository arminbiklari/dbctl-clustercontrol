// Mixed scenario — models a real company: mostly people watching dashboards,
// some drilling into live node views, a few running the advisor. Weighted
// ~70% dashboard / ~25% live / ~5% advisor, ramping 1 → PEAK → 2×PEAK VUs.
//
// This is the closest approximation of production load and the best single run
// for capturing a pprof profile (see README).
//
// Run: k6 run -e DBCTL_API_KEY=$KEY tests/loadtest/k6/scenarios/mixed.js

import http from 'k6/http';
import { check, sleep } from 'k6';
import { BASE_URL, CLUSTER, PRIMARY, REPLICA, PEAK_VUS } from '../lib/config.js';
import { authHeaders } from '../lib/auth.js';

export const options = {
  scenarios: {
    mixed: {
      executor: 'ramping-vus',
      startVUs: 1,
      stages: [
        { duration: '45s', target: PEAK_VUS },
        { duration: '1m30s', target: PEAK_VUS * 2 },
        { duration: '20s', target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.02'],
    'http_req_duration{kind:pg}': ['p(95)<500'],
    'http_req_duration{kind:live}': ['p(95)<2000'],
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

function dashboardTick() {
  get(`/clusters/${CLUSTER}/status`, 'pg');
  get(`/clusters/${CLUSTER}/metrics`, 'pg');
  get(`/jobs`, 'pg');
}

function liveTick() {
  // See live_mysql.js for why processlist/slow-queries are omitted (DB-flavor SQL).
  const node = Math.random() < 0.5 ? PRIMARY : REPLICA;
  get(`/clusters/${CLUSTER}/nodes/${node}`, 'live');
  get(`/clusters/${CLUSTER}/replication`, 'live');
  get(`/clusters/${CLUSTER}/nodes/${node}/schemas`, 'live');
}

function advisorTick() {
  const node = Math.random() < 0.5 ? PRIMARY : REPLICA;
  get(`/clusters/${CLUSTER}/nodes/${node}/advisor`, 'heavy');
}

export default function () {
  const r = Math.random();
  if (r < 0.7) {
    dashboardTick();
  } else if (r < 0.95) {
    liveTick();
  } else {
    advisorTick();
  }
  sleep(2 + Math.random() * 2);
}
