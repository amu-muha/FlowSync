import { createContext, useContext, useState, type ReactNode } from 'react';
import { apiRequest, clearStoredAuth, setStoredTokens } from '../lib/api';
import type { TokenPair, User } from '../lib/types';

interface AuthContextValue {
  user: User | null;
  login: (email: string, password: string) => Promise<User>;
  register: (email: string, password: string, fullName: string) => Promise<User>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

function loadInitialUser(): User | null {
  try {
    const raw = localStorage.getItem('flowsync_user');
    return raw ? (JSON.parse(raw) as User) : null;
  } catch {
    return null;
  }
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(loadInitialUser);

  const persistSession = (pair: TokenPair): User => {
    setStoredTokens(pair.accessToken, pair.refreshToken);
    localStorage.setItem('flowsync_user', JSON.stringify(pair.user));
    setUser(pair.user);
    return pair.user;
  };

  const login = async (email: string, password: string): Promise<User> => {
    const pair = await apiRequest<TokenPair>(
      '/auth/login',
      { method: 'POST', body: JSON.stringify({ email, password }) },
      false
    );
    return persistSession(pair);
  };

  const register = async (email: string, password: string, fullName: string): Promise<User> => {
    const pair = await apiRequest<TokenPair>(
      '/auth/register',
      { method: 'POST', body: JSON.stringify({ email, password, fullName }) },
      false
    );
    return persistSession(pair);
  };

  const logout = async () => {
    try {
      const refreshToken = localStorage.getItem('flowsync_refresh_token');
      await apiRequest('/auth/logout', {
        method: 'POST',
        body: JSON.stringify({ refreshToken }),
      });
    } catch {
      // Clear local session even if backend token already expired.
    } finally {
      clearStoredAuth();
      setUser(null);
    }
  };

  return (
    <AuthContext.Provider value={{ user, login, register, logout }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside AuthProvider');
  }
  return ctx;
}

