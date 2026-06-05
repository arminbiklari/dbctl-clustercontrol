// Shared config for k6 load tests. All values come from environment variables
// (pass with `k6 run -e NAME=value` or export them) so the scenarios stay
// environment-agnostic.

export const BASE_URL = __ENV.DBCTL_API || 'http://localhost:8081/api/v1';
export const API_KEY = __ENV.DBCTL_API_KEY || '';
export const CLUSTER = __ENV.LT_CLUSTER || 'loadtest';
export const PRIMARY = __ENV.LT_PRIMARY || 'mysql-primary';
export const REPLICA = __ENV.LT_REPLICA || 'mysql-replica';

// Auth mode: 'apikey' (default, machine principal) or 'login' (interactive JWT).
// Login mode is what proves the per-user rate-limit fix behind a shared IP.
export const AUTH_MODE = __ENV.LT_AUTH_MODE || 'apikey';
export const USERNAME = __ENV.LT_USERNAME || 'admin';
export const PASSWORD = __ENV.LT_PASSWORD || '';

// Peak virtual users for the ramping scenarios.
export const PEAK_VUS = parseInt(__ENV.LT_PEAK_VUS || '100', 10);
