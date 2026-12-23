import type { AuthMeResponse, EffectivePolicy } from '../types/protocol';

export const USER_WORKSPACE_ALIAS = 'user:chats';

export function isAdminAuth(auth: AuthMeResponse | null | undefined): boolean {
  return !!auth?.authenticated && (auth.is_admin === true || auth.role === 'admin');
}

export function isChatOnlyAuth(auth: AuthMeResponse | null | undefined): boolean {
  return !!auth?.authenticated && !isAdminAuth(auth);
}

export function getEffectivePolicy(auth: AuthMeResponse | null | undefined): EffectivePolicy | undefined {
  return auth?.effective_policy;
}

export function canCreateProjects(auth: AuthMeResponse | null | undefined): boolean {
  if (isAdminAuth(auth)) return true;
  return !!auth?.effective_policy?.capabilities?.projects?.create;
}

export function canSignOut(auth: AuthMeResponse | null | undefined): boolean {
  if (!auth?.authenticated) return false;
  if (auth.auth_method === 'user' || auth.auth_method === 'pair') return true;
  return !auth.local;
}

export function validateNewUserInput(username: string, password: string): string | null {
  const u = username.trim();
  if (u.length < 2 || u.length > 64 || !/^[A-Za-z0-9._-]+$/.test(u)) {
    return 'Username must be 2–64 characters (letters, digits, ., _, -).';
  }
  if (password.length < 4) {
    return 'Password must be at least 4 characters.';
  }
  return null;
}
