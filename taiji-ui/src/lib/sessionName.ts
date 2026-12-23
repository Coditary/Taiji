import type { ProjectsSidebar } from '../types/protocol';
import { USER_WORKSPACE_ALIAS } from './auth';

function normRoot(p: string): string {
  return p.replace(/\\/g, '/').replace(/\/+$/, '');
}

function basename(p: string): string {
  const cleaned = normRoot(p);
  const idx = cleaned.lastIndexOf('/');
  return idx >= 0 ? cleaned.slice(idx + 1) : cleaned;
}

function findSession(
  sidebar: ProjectsSidebar | null,
  sessionId: string,
): { name: string; projectRoot: string } | null {
  if (!sidebar || !sessionId) return null;
  const groups = [...(sidebar?.folders ?? []), ...(sidebar?.projects ?? [])];
  for (const g of groups) {
    const match = (g.sessions ?? []).find((s) => s.id === sessionId);
    if (match) {
      return {
        name: match.name?.trim() || sessionId.slice(0, 8),
        projectRoot: g.root,
      };
    }
  }
  const chatMatch = (sidebar?.chats ?? []).find((s) => s.id === sessionId);
  if (chatMatch) {
    return {
      name: chatMatch.name?.trim() || sessionId.slice(0, 8),
      projectRoot: USER_WORKSPACE_ALIAS,
    };
  }
  return null;
}

export function sessionDisplayName(
  sidebar: ProjectsSidebar | null,
  projectRoot: string,
  sessionId: string,
): string {
  if (!sessionId) return '';
  const root = normRoot(projectRoot);
  if (root === USER_WORKSPACE_ALIAS) {
    const match = (sidebar?.chats ?? []).find((s) => s.id === sessionId);
    if (match) return match.name?.trim() || sessionId.slice(0, 8);
  }
  const groups = [...(sidebar?.folders ?? []), ...(sidebar?.projects ?? [])];
  for (const g of groups) {
    if (normRoot(g.root) !== root) continue;
    const match = (g.sessions ?? []).find((s) => s.id === sessionId);
    if (match) return match.name?.trim() || sessionId.slice(0, 8);
  }
  const anywhere = findSession(sidebar, sessionId);
  return anywhere?.name ?? sessionId.slice(0, 8);
}

export function projectDisplayName(
  sidebar: ProjectsSidebar | null,
  projectRoot: string,
): string {
  if (!projectRoot) return 'Taiji';
  const root = normRoot(projectRoot);
  if (root === USER_WORKSPACE_ALIAS) {
    return 'Chats';
  }
  const groups = [...(sidebar?.folders ?? []), ...(sidebar?.projects ?? [])];
  for (const g of groups) {
    if (normRoot(g.root) === root) {
      return (g.name || '').trim() || basename(root);
    }
  }
  return basename(root);
}

export function headerCrumbLabel(
  sidebar: ProjectsSidebar | null,
  projectRoot: string,
  sessionId: string,
  fallbackSessionName: string,
): { project: string; session: string } {
  const session =
    fallbackSessionName.trim() ||
    sessionDisplayName(sidebar, projectRoot, sessionId);
  const hit = findSession(sidebar, sessionId);
  const projectRootForCrumb = hit?.projectRoot || projectRoot;
  return {
    project: projectDisplayName(sidebar, projectRootForCrumb),
    session,
  };
}