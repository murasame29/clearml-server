import { useMemo } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { useAuth } from '../../lib/auth';

// Request and response shapes follow docs/auth/rbac.md sections 2.3 and 4.1.

export type GrantLevel = 'view' | 'edit' | 'manage';
export type AccessLevel = 'none' | GrantLevel;

export const GRANT_LEVELS: { value: GrantLevel; label: string }[] = [
  { value: 'view', label: 'Read Only' },
  { value: 'edit', label: 'Read & Modify' },
  { value: 'manage', label: 'Manage' },
];

const LEVEL_RANK: Record<AccessLevel, number> = { none: 0, view: 1, edit: 2, manage: 3 };

/** Returns the label shown for a permission level. */
export function levelLabel(level: string): string {
  return GRANT_LEVELS.find((item) => item.value === level)?.label ?? level;
}

/** True when `level` grants at least `needed`. */
export function atLeast(level: AccessLevel | undefined, needed: AccessLevel): boolean {
  return LEVEL_RANK[level ?? 'none'] >= LEVEL_RANK[needed];
}

export type AccessRule = {
  id: string;
  project: string;
  group: string;
  level: GrantLevel;
};

export type UserGroup = { name: string; source?: string; members?: number };

export type UserCompany = {
  id: string;
  name?: string;
  user_id?: string;
  role?: string;
  current?: boolean;
};

/** Lists grants, optionally limited to projects, a group or a level. */
export async function listAccessRules(filter: { project?: string[]; group?: string; level?: GrantLevel } = {}): Promise<AccessRule[]> {
  const data = await api<{ rules?: AccessRule[] }>('access_rules.get_all', filter);
  return data.rules ?? [];
}

/** Grants `level` on a project to each group. */
export async function createAccessRules(input: { project: string; groups: string[]; level: GrantLevel }): Promise<void> {
  await api('access_rules.create', input);
}

/** Changes the level of one grant. */
export async function updateAccessRule(id: string, level: GrantLevel): Promise<void> {
  await api('access_rules.update', { id, level });
}

/** Revokes grants. */
export async function deleteAccessRules(ids: string[]): Promise<void> {
  await api('access_rules.delete', { ids });
}

/** Reads the caller's effective level for each project. */
export async function getMyAccess(projects: string[]): Promise<Record<string, AccessLevel>> {
  const data = await api<{ access?: Record<string, AccessLevel> }>('access_rules.get_my_access', { projects });
  return data.access ?? {};
}

/** Lists the groups known to the company. */
export async function listUserGroups(): Promise<UserGroup[]> {
  const data = await api<{ groups?: UserGroup[] }>('user_groups.get_all', {});
  return data.groups ?? [];
}

/** Whether the server enforces RBAC, as reported by users.get_current_user; `pending` while the user loads. */
export function useRbacStatus(): { enabled: boolean; pending: boolean } {
  const { user, loading } = useAuth();
  return { enabled: user?.rbacEnabled === true, pending: loading };
}

/** Whether RBAC is on; false when it is off. */
export function useRbacEnabled(): boolean {
  return useRbacStatus().enabled;
}

/** Effective levels for the given project ids; empty when RBAC is off. */
export function useMyAccess(projectIds: string[]): { levels: Record<string, AccessLevel>; enabled: boolean } {
  const enabled = useRbacEnabled();
  const ids = useMemo(() => [...new Set(projectIds.filter((id) => id && id !== '*'))].sort(), [projectIds]);
  const query = useQuery({
    queryKey: ['my-access', ids],
    enabled: enabled && ids.length > 0,
    queryFn: () => getMyAccess(ids),
  });
  return { levels: query.data ?? {}, enabled };
}

/** Level for one project: unrestricted when RBAC is off or the server did not report it. */
export function useProjectLevel(projectId?: string): AccessLevel | 'unrestricted' {
  const ids = useMemo(() => (projectId ? [projectId] : []), [projectId]);
  const { levels, enabled } = useMyAccess(ids);
  if (!enabled || !projectId) return 'unrestricted';
  return levels[projectId] ?? 'unrestricted';
}

/** True when the caller may create, change or delete inside the project. */
export function canModify(level: AccessLevel | 'unrestricted'): boolean {
  return level === 'unrestricted' || atLeast(level, 'edit');
}

/** Companies the person belongs to; more than one only when multi-company is on. */
export function useUserCompanies() {
  return useQuery({
    queryKey: ['user-companies'],
    staleTime: 60_000,
    queryFn: async () => {
      const data = await api<{ companies?: UserCompany[] }>('organization.get_user_companies', {});
      return data.companies ?? [];
    },
  });
}

/** Refreshes everything that depends on grants after a change. */
export function useInvalidateAccess() {
  const queryClient = useQueryClient();
  return async () => {
    await queryClient.invalidateQueries({ queryKey: ['access-rules'] });
    await queryClient.invalidateQueries({ queryKey: ['my-access'] });
  };
}

const ADMIN_ROLES = ['admin', 'root', 'system'];

/** True for the roles RBAC treats as administrators. */
export function isAdminRole(role?: string): boolean {
  return ADMIN_ROLES.includes(role ?? '');
}

/** True when RBAC is on and the caller can see and change the project's grants. */
export function useCanManageAccess(projectId: string): boolean {
  const { user } = useAuth();
  const { enabled } = useMyAccess([projectId]);
  const level = useProjectLevel(projectId);
  return enabled && (isAdminRole(user?.role) || level === 'manage');
}

/** True when company-wide resources such as queues may be changed: RBAC is off or the caller is an admin. */
export function useCanAdminister(): boolean {
  const { user } = useAuth();
  const { enabled } = useRbacStatus();
  return !enabled || isAdminRole(user?.role);
}
