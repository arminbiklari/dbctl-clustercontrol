// Auth helpers for k6. Two modes (see config.js):
//   apikey — send X-API-Key on every request (machine principal, simplest).
//   login  — POST /auth/login once per VU and reuse the Bearer access token.
//            Use distinct users to exercise the per-principal rate limiter.

import http from 'k6/http';
import { check } from 'k6';
import { BASE_URL, API_KEY, AUTH_MODE, USERNAME, PASSWORD } from './config.js';

// Per-VU token cache (login mode). __VU is unique per virtual user.
let cachedToken = null;

export function authHeaders() {
  if (AUTH_MODE === 'login') {
    if (!cachedToken) {
      cachedToken = login(USERNAME, PASSWORD);
    }
    return {
      Authorization: `Bearer ${cachedToken}`,
      'Content-Type': 'application/json',
    };
  }
  return {
    'X-API-Key': API_KEY,
    'Content-Type': 'application/json',
  };
}

export function login(username, password) {
  const res = http.post(
    `${BASE_URL}/auth/login`,
    JSON.stringify({ username, password }),
    { headers: { 'Content-Type': 'application/json' } }
  );
  check(res, { 'login 200': (r) => r.status === 200 });
  return res.json('access_token');
}
