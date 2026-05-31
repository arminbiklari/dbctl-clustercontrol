import axios, { AxiosInstance, AxiosRequestConfig } from 'axios';

const API_BASE = import.meta.env.VITE_API_BASE || '/api/v1';

export interface ClientConfig {
  apiKey?: string;
  hmacSecret?: string;
  timeout?: number;
}

class APIClient {
  private axiosInstance: AxiosInstance;
  private apiKey?: string;
  private hmacSecret?: string;

  constructor(config: ClientConfig = {}) {
    this.apiKey = config.apiKey;
    this.hmacSecret = config.hmacSecret;

    this.axiosInstance = axios.create({
      baseURL: API_BASE,
      timeout: config.timeout || 30000,
      headers: {
        'Content-Type': 'application/json',
      },
    });

    // Request interceptor: add auth headers
    this.axiosInstance.interceptors.request.use(
      async (config) => {
        if (this.apiKey) {
          config.headers['X-API-Key'] = this.apiKey;
        }

        // Add HMAC signature if configured
        if (this.hmacSecret && config.method !== 'get') {
          const signature = await this.signRequest(
            config.method?.toUpperCase() || 'GET',
            config.url || '',
            config.data
          );
          config.headers['X-Signature'] = signature;
          config.headers['X-Timestamp'] = new Date().toISOString();
        }

        return config;
      },
      (error) => Promise.reject(error)
    );

    // Response interceptor: handle errors
    this.axiosInstance.interceptors.response.use(
      (response) => response,
      (error) => {
        if (error.response?.status === 401) {
          // Handle auth error — redirect to login
          window.location.href = '/login';
        }
        return Promise.reject(error);
      }
    );
  }

  private async signRequest(method: string, url: string, data?: any): Promise<string> {
    if (!this.hmacSecret) return '';

    const timestamp = new Date().toISOString();
    const body = data ? JSON.stringify(data) : '';
    const message = `${method}\n${url}\n${body}\n${timestamp}`;

    // Use Web Crypto API for HMAC
    const encoder = new TextEncoder();
    const key = await crypto.subtle.importKey(
      'raw',
      encoder.encode(this.hmacSecret),
      { name: 'HMAC', hash: 'SHA-256' },
      false,
      ['sign']
    );

    const signature = await crypto.subtle.sign('HMAC', key, encoder.encode(message));
    return btoa(String.fromCharCode(...new Uint8Array(signature)));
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

  setApiKey(key: string) {
    this.apiKey = key;
  }

  setHmacSecret(secret: string) {
    this.hmacSecret = secret;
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

// Singleton instance
const apiClient = new APIClient({
  apiKey: localStorage.getItem('apiKey') || undefined,
  hmacSecret: localStorage.getItem('hmacSecret') || undefined,
});

export default apiClient;
