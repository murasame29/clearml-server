import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  api,
  createLoginUser,
  getLoginMode,
  getLoginUsers,
  getToken,
  TOKEN_STORAGE_KEY,
  getSSOProvider,
  getWebCredentials,
  login as apiLogin,
  loginWithSessionCookie,
  logout as apiLogout,
  setSSOProvider,
  setToken,
  ssoLogout,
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
  /** Switches to another company the person belongs to; the page reloads on success. */
  switchCompany: (company: string) => Promise<void>;
};

const AuthContext = createContext<AuthContextValue | null>(null);

type CurrentUserResponse = { user: User; rbac?: { enabled?: boolean } };

function userFrom(data: CurrentUserResponse): User {
  return { ...data.user, rbacEnabled: data.rbac?.enabled === true };
}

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
          const data = await api<CurrentUserResponse>('users.get_current_user', {});
          if (!scope.cancelled) setUser(userFrom(data));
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
    // Tabs share one token, so a company switch in another tab reloads this one.
    const onStorage = (event: StorageEvent) => {
      if (event.key === TOKEN_STORAGE_KEY && event.newValue) window.location.reload();
    };
    window.addEventListener('clearml:unauthorized', onUnauthorized);
    window.addEventListener('storage', onStorage);
    return () => {
      scope.cancelled = true;
      window.removeEventListener('clearml:unauthorized', onUnauthorized);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  const login = useCallback(async (username: string, password: string) => {
    const token = await apiLogin(username, password);
    setToken(token);
    const data = await api<CurrentUserResponse>('users.get_current_user', {}, { token });
    setUser(userFrom(data));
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
    const data = await api<CurrentUserResponse>('users.get_current_user', {}, { token });
    setUser(userFrom(data));
  }, [simpleUsers, createUser]);

  const completeSSO = useCallback(async (provider: string) => {
    const token = await loginWithSessionCookie();
    setToken(token);
    setSSOProvider(provider);
    const data = await api<CurrentUserResponse>('users.get_current_user', {}, { token });
    setUser(userFrom(data));
  }, []);

  const switchCompany = useCallback(async (company: string) => {
    const data = await api<{ token: string }>('auth.login', { company });
    if (!data.token) throw new Error('Company switch failed');
    setToken(data.token);
    window.location.reload();
  }, []);

  const logout = useCallback(async () => {
    const provider = getSSOProvider();
    if (provider) {
      const token = getToken();
      setToken(null);
      setSSOProvider(null);
      setUser(null);
      ssoLogout(provider, token);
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
    () => ({ user, loading, loginMode, simpleUsers, login, simpleLogin, completeSSO, logout, switchCompany }),
    [user, loading, loginMode, simpleUsers, login, simpleLogin, completeSSO, logout, switchCompany],
  );
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/** Returns the authentication context. */
export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (!context) throw new Error('useAuth must be used inside AuthProvider');
  return context;
}
