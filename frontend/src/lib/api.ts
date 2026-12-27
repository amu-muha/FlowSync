import type { ApiResponse, TokenPair } from './types';

const API_BASE = '/api/v1';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export function getStoredAccessToken(): string | null {
  return localStorage.getItem('flowsync_access_token');
}

export function getStoredRefreshToken(): string | null {
  return localStorage.getItem('flowsync_refresh_token');
}

export function setStoredTokens(accessToken: string, refreshToken: string): void {
  localStorage.setItem('flowsync_access_token', accessToken);
  localStorage.setItem('flowsync_refresh_token', refreshToken);
}

export function clearStoredAuth(): void {
  localStorage.removeItem('flowsync_access_token');
  localStorage.removeItem('flowsync_refresh_token');
  localStorage.removeItem('flowsync_user');
}

async function tryRefresh(): Promise<string | null> {
  const refreshToken = getStoredRefreshToken();
  if (!refreshToken) return null;

  const res = await fetch(`${API_BASE}/auth/refresh`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ refreshToken }),
  });
  if (!res.ok) {
    clearStoredAuth();
    return null;
  }
  const body = (await res.json()) as ApiResponse<TokenPair>;
  if (!body.success || !body.data) {
    clearStoredAuth();
    return null;
  }
  setStoredTokens(body.data.accessToken, body.data.refreshToken);
  localStorage.setItem('flowsync_user', JSON.stringify(body.data.user));
  return body.data.accessToken;
}

export async function apiRequest<T>(path: string, init: RequestInit = {}, retryOn401 = true): Promise<T> {
  const headers = new Headers(init.headers);
  if (!headers.has('Content-Type') && init.body) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getStoredAccessToken();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });

  if (res.status === 401 && retryOn401 && getStoredRefreshToken()) {
    const newAccess = await tryRefresh();
    if (newAccess) {
      headers.set('Authorization', `Bearer ${newAccess}`);
      const retryRes = await fetch(`${API_BASE}${path}`, { ...init, headers });
      const retryBody = (await retryRes.json()) as ApiResponse<T>;
      if (!retryRes.ok || !retryBody.success) {
        throw new ApiError(retryRes.status, retryBody.message || 'Request failed');
      }
      return retryBody.data;
    }
  }

  const body = (await res.json()) as ApiResponse<T>;
  if (!res.ok || !body.success) {
    throw new ApiError(res.status, body.message || 'Request failed');
  }
  return body.data;
}

export function formatCents(cents: number): string {
  return `$${(cents / 100).toFixed(2)}`;
}

