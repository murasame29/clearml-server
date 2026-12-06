import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  api,
  createLoginUser,
  getLoginMode,
  getLoginUsers,
  getToken,
  getSSOProvider,
  getWebCredentials,
  login as apiLogin,
  loginWithSessionCookie,
  logout as apiLogout,
  setSSOProvider,
  setToken,
  ssoLogoutUrl,
  type LoginMode,
  type LoginUser,
  type WebCredentials,
} from './api';
import type { User } from './types';

type AuthContextValue = {
  user: User | null;
  loading: boolean;
  loginMode: LoginMode | null;
  simpleUsers: LoginUser[];
  login: (username: string, password: string) => Promise<void>;
  simpleLogin: (name: string) => Promise<void>;
  /** Finishes an SSO login: the server has set the session cookie. */
  completeSSO: (provider: string) => Promise<void>;
  /** Signs out. It returns false when the browser is redirected to end an SSO session. */
  logout: () => Promise<boolean>;
};

const AuthContext = createContext<AuthContextValue | null>(null);

async function loginModeOrNull(): Promise<LoginMode | null> {
  try {
    return await getLoginMode();
  } catch {
    return null;
  }
}

/** Provides the signed-in user and the login and logout actions. */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const [loginMode, setLoginMode] = useState<LoginMode | null>(null);
  const [simpleUsers, setSimpleUsers] = useState<LoginUser[]>([]);
  const webCredentials = useRef<WebCredentials | null>(null);

  useEffect(() => {
    const scope = { cancelled: false };
    const initialize = async () => {
      const mode = await loginModeOrNull();
      if (!scope.cancelled) setLoginMode(mode);

      if (mode?.mode === 'simple') {
        try {
          const credentials = await getWebCredentials();
          webCredentials.current = credentials;
          const users = await getLoginUsers(credentials);
          if (!scope.cancelled) setSimpleUsers(users);
        } catch {
          if (!scope.cancelled) setSimpleUsers([]);
        }
      }

      if (getToken()) {
        try {
          const data = await api<{ user: User }>('users.get_current_user', {});
          if (!scope.cancelled) setUser(data.user);
        } catch {
          setToken(null);
          if (!scope.cancelled) setUser(null);
        }
      }
      if (!scope.cancelled) setLoading(false);
    };

    void initialize();
    const onUnauthorized = () => {
      setUser(null);
      setLoading(false);
    };
    window.addEventListener('clearml:unauthorized', onUnauthorized);
    return () => {
      scope.cancelled = true;
      window.removeEventListener('clearml:unauthorized', onUnauthorized);
    };
  }, []);

  const login = useCallback(async (username: string, password: string) => {
    const token = await apiLogin(username, password);
    setToken(token);
    const data = await api<{ user: User }>('users.get_current_user', {}, { token });
    setUser(data.user);
  }, []);

  const createUser = useCallback(async (credentials: WebCredentials, name: string) => {
    const id = await createLoginUser(credentials, name);
    setSimpleUsers((users) => [...users, { id, name }]);
    return id;
  }, []);

  const simpleLogin = useCallback(async (name: string) => {
    const credentials = webCredentials.current ?? await getWebCredentials();
    webCredentials.current = credentials;
    const existing = simpleUsers.find((candidate) => candidate.name === name);
    const userID = existing?.id ?? await createUser(credentials, name);
    const token = await apiLogin(credentials.userKey, credentials.userSecret, userID);
    setToken(token);
    const data = await api<{ user: User }>('users.get_current_user', {}, { token });
    setUser(data.user);
  }, [simpleUsers, createUser]);

  const completeSSO = useCallback(async (provider: string) => {
    const token = await loginWithSessionCookie();
    setToken(token);
    setSSOProvider(provider);
    const data = await api<{ user: User }>('users.get_current_user', {}, { token });
    setUser(data.user);
  }, []);

  const logout = useCallback(async () => {
    const provider = getSSOProvider();
    if (provider) {
      // The server revokes the session from its cookie and may continue to the identity provider.
      setToken(null);
      setSSOProvider(null);
      setUser(null);
      window.location.assign(ssoLogoutUrl(provider));
      return false;
    }
    try {
      await apiLogout();
    } catch {
      // Clear the local session even when the server cannot be reached.
    } finally {
      setUser(null);
    }
    return true;
  }, []);

  const value = useMemo(
    () => ({ user, loading, loginMode, simpleUsers, login, simpleLogin, completeSSO, logout }),
    [user, loading, loginMode, simpleUsers, login, simpleLogin, completeSSO, logout],
  );
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/** Returns the authentication context. */
export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (!context) throw new Error('useAuth must be used inside AuthProvider');
  return context;
}
