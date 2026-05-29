import axios, { AxiosInstance, AxiosRequestConfig } from 'axios';
import { APIResponse } from '@/types';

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

  async get<T>(url: string, config?: AxiosRequestConfig): Promise<APIResponse<T>> {
    const response = await this.axiosInstance.get<APIResponse<T>>(url, config);
    return response.data;
  }

  async post<T>(
    url: string,
    data?: any,
    config?: AxiosRequestConfig
  ): Promise<APIResponse<T>> {
    const response = await this.axiosInstance.post<APIResponse<T>>(url, data, config);
    return response.data;
  }

  async put<T>(
    url: string,
    data?: any,
    config?: AxiosRequestConfig
  ): Promise<APIResponse<T>> {
    const response = await this.axiosInstance.put<APIResponse<T>>(url, data, config);
    return response.data;
  }

  async delete<T>(url: string, config?: AxiosRequestConfig): Promise<APIResponse<T>> {
    const response = await this.axiosInstance.delete<APIResponse<T>>(url, config);
    return response.data;
  }

  setApiKey(key: string) {
    this.apiKey = key;
  }

  setHmacSecret(secret: string) {
    this.hmacSecret = secret;
  }
}

// Singleton instance
const apiClient = new APIClient({
  apiKey: localStorage.getItem('apiKey') || undefined,
  hmacSecret: localStorage.getItem('hmacSecret') || undefined,
});

export default apiClient;
