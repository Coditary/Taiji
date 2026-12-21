export const UI_CACHE_BUST_PARAM = '_ui';

/**
 * Returns true when both build identifiers are present and differ, meaning the
 * server is now serving a newer embedded web UI bundle than the currently running page.
 */
export function shouldReloadForUIBuild(
  loadedBuild: string | null | undefined,
  serverBuild: string | null | undefined,
): boolean {
  const loaded = (loadedBuild ?? '').trim();
  const server = (serverBuild ?? '').trim();
  return loaded.length > 0 && server.length > 0 && loaded !== server;
}

/**
 * Produces a cache-busted URL for reloading the current page against a new UI build,
 * preserving all existing query parameters and hash fragments.
 */
export function buildCacheBustedReloadUrl(currentHref: string, serverBuild: string): string {
  const url = new URL(currentHref);
  url.searchParams.set(UI_CACHE_BUST_PARAM, serverBuild.trim());
  return url.toString();
}

/**
 * Removes the temporary `_ui` cache-bust query parameter and returns a clean
 * path + query + hash string suitable for `window.history.replaceState`.
 */
export function stripUiCacheBustParam(currentHref: string): string {
  const url = new URL(currentHref);
  url.searchParams.delete(UI_CACHE_BUST_PARAM);
  const qs = url.searchParams.toString();
  return `${url.pathname}${qs ? `?${qs}` : ''}${url.hash}`;
}

/**
 * Formats the visible version + build label shown in the ContextPanel footer.
 */
export function formatUiVersionLabel(version?: string | null, uiBuild?: string | null): string {
  const ver = (version ?? '').trim() || '0.1';
  const build = (uiBuild ?? '').trim();
  if (!build) return `taiji-ui v${ver}`;
  return `taiji-ui v${ver} · ${build.slice(0, 8)}`;
}
