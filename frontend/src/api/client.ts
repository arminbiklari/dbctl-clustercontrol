import axios, { AxiosInstance, AxiosRequestConfig } from 'axios';

const API_BASE = import.meta.env.VITE_API_BASE || '/api/v1';

export interface ClientConfig {
  timeout?: number;
}

class APIClient {
  private axiosInstance: AxiosInstance;
  // Access token is held in memory only (never localStorage) so it is not
  // readable by XSS-injected scripts (CWE-312). It is lost on a full page
  // reload and re-obtained via the httpOnly refresh cookie on app start.
  private accessToken: string | null = null;
  // refreshHandler is registered by the auth store. It uses the httpOnly
  // refresh cookie to obtain a new access token. Returns the new token or null.
  private refreshHandler: (() => Promise<string | null>) | null = null;
  // onAuthFailure is invoked when authentication cannot be recovered.
  private onAuthFailure: (() => void) | null = null;
  // Guards against concurrent refreshes — all 401s share one in-flight refresh.
  private refreshing: Promise<string | null> | null = null;
  // getSuperuserCreds is registered by the superuser store after init.
  // Returns current in-memory DB superuser creds or null when not set / expired.
  private getSuperuserCreds: (() => { username: string; password: string } | null) | null = null;

  constructor(config: ClientConfig = {}) {
    this.axiosInstance = axios.create({
      baseURL: API_BASE,
      timeout: config.timeout || 30000,
      headers: {
        'Content-Type': 'application/json',
      },
      // Send the httpOnly refresh cookie on same-origin requests so /auth/refresh
      // and /auth/logout receive it.
      withCredentials: true,
    });

    // Request interceptor: attach Bearer token; attach DB superuser creds on write requests.
    this.axiosInstance.interceptors.request.use(
      (config) => {
        if (this.accessToken) {
          config.headers['Authorization'] = `Bearer ${this.accessToken}`;
        }
        const method = (config.method || '').toLowerCase();
        if (method !== 'get' && method !== 'head' && this.getSuperuserCreds) {
          const su = this.getSuperuserCreds();
          if (su) {
            config.headers['X-DB-Username'] = su.username;
            config.headers['X-DB-Password'] = su.password;
          }
        }
        return config;
      },
      (error) => Promise.reject(error)
    );

    // Response interceptor: on 401, transparently try a single token refresh and
    // replay the original request. If refresh fails, surface the auth failure.
    this.axiosInstance.interceptors.response.use(
      (response) => response,
      async (error) => {
        const original = error.config as (AxiosRequestConfig & { _retried?: boolean }) | undefined;
        const status = error.response?.status;
        const url: string = original?.url || '';
        const isAuthEndpoint = url.includes('/auth/login') || url.includes('/auth/refresh');

        if (status === 401 && original && !original._retried && !isAuthEndpoint && this.refreshHandler) {
          original._retried = true;
          const newToken = await this.tryRefresh();
          if (newToken) {
            original.headers = { ...(original.headers || {}), Authorization: `Bearer ${newToken}` };
            return this.axiosInstance(original);
          }
          this.handleAuthFailure();
        }
        return Promise.reject(error);
      }
    );
  }

  // tryRefresh de-duplicates concurrent refreshes into one in-flight call.
  private tryRefresh(): Promise<string | null> {
    if (!this.refreshHandler) return Promise.resolve(null);
    if (!this.refreshing) {
      this.refreshing = this.refreshHandler()
        .catch(() => null)
        .finally(() => { this.refreshing = null; });
    }
    return this.refreshing;
  }

  private handleAuthFailure() {
    this.accessToken = null;
    if (this.onAuthFailure) {
      this.onAuthFailure();
    } else if (!window.location.pathname.startsWith('/login')) {
      window.location.href = '/login';
    }
  }

  // Note: the dbctld API returns bare JSON values (no { data } envelope),
  // so these helpers resolve to the response body directly.
  async get<T>(url: string, config?: AxiosRequestConfig): Promise<T> {
    const response = await this.axiosInstance.get<T>(url, config);
    return response.data;
  }

  async post<T>(
    url: string,
    data?: any,
    config?: AxiosRequestConfig
  ): Promise<T> {
    const response = await this.axiosInstance.post<T>(url, data, config);
    return response.data;
  }

  async put<T>(
    url: string,
    data?: any,
    config?: AxiosRequestConfig
  ): Promise<T> {
    const response = await this.axiosInstance.put<T>(url, data, config);
    return response.data;
  }

  async delete<T>(url: string, config?: AxiosRequestConfig): Promise<T> {
    const response = await this.axiosInstance.delete<T>(url, config);
    return response.data;
  }

  // setAccessToken updates the in-memory Bearer token (empty string clears it).
  setAccessToken(token: string | null) {
    this.accessToken = token || null;
  }

  // setRefreshHandler registers the callback used to obtain a new access token
  // from the httpOnly refresh cookie when a request returns 401.
  setRefreshHandler(fn: (() => Promise<string | null>) | null) {
    this.refreshHandler = fn;
  }

  // setOnAuthFailure registers a callback invoked when re-authentication fails.
  setOnAuthFailure(fn: (() => void) | null) {
    this.onAuthFailure = fn;
  }

  // setSuperuserCredsGetter registers the function that returns the current in-memory
  // DB superuser credentials (from the superuser Zustand store). Called once at startup.
  setSuperuserCredsGetter(fn: (() => { username: string; password: string } | null) | null) {
    this.getSuperuserCreds = fn;
  }

  // ── Cluster CRUD ────────────────────────────────────────────────────────────

  async createCluster(data: import('../types').ClusterCreateInput): Promise<import('../types').ClusterFull> {
    return this.post('/clusters', data);
  }

  async updateCluster(name: string, data: import('../types').ClusterUpdateInput): Promise<import('../types').ClusterFull> {
    return this.put(`/clusters/${name}`, data);
  }

  async deleteCluster(name: string): Promise<void> {
    return this.delete(`/clusters/${name}`);
  }

  async addNode(clusterName: string, node: import('../types').NodeInput): Promise<import('../types').NodeRecord> {
    return this.post(`/clusters/${clusterName}/nodes`, node);
  }

  async updateNode(clusterName: string, hostname: string, node: import('../types').NodeInput): Promise<import('../types').NodeRecord> {
    return this.put(`/clusters/${clusterName}/nodes/${hostname}`, node);
  }

  async deleteNode(clusterName: string, hostname: string): Promise<void> {
    return this.delete(`/clusters/${clusterName}/nodes/${hostname}`);
  }

  async setCredentials(clusterName: string, creds: import('../types').CredentialInput): Promise<{ message: string }> {
    return this.put(`/clusters/${clusterName}/credentials`, creds);
  }

  async testCredentials(clusterName: string): Promise<import('../types').CredentialTestResult> {
    return this.get(`/clusters/${clusterName}/credentials/test`);
  }

  async getAdminStatus(): Promise<import('../types').AdminStatus> {
    return this.get('/admin/status');
  }
}

// Clear credentials persisted by older builds so they no longer linger in
// browser storage (tokens are now memory-only; the refresh token is an
// httpOnly cookie the JS cannot read).
localStorage.removeItem('hmacSecret');
localStorage.removeItem('apiKey');
localStorage.removeItem('authToken');
localStorage.removeItem('user');

// Singleton instance
const apiClient = new APIClient();

export default apiClient;
