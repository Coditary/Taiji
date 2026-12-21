import type { ConnectionState } from './ws';

export interface MobileStatus {
  lan: boolean;
  apk_available: boolean;
  apk_version_code?: number;
  apk_version_name?: string;
  apk_build_id?: string;
  server_id: string;
  server_name: string;
  app_package: string;
  app_scheme: string;
}

export interface NativeAppVersion {
  versionCode: number;
  versionName: string;
  buildId: string;
  supportsInAppUpdate: boolean;
}

export interface NativeUpdateEventDetail {
  state: 'downloading' | 'permission_required' | 'installing' | 'error';
  message: string;
}

export interface TaijiNativeBridge {
  openQrScanner?: () => void;
  getServerInfo?: () => string;
  getAppVersionInfo?: () => string;
  downloadAndInstallUpdate?: () => void;
  onConnectionState?: (state: string) => void;
  onAuthExpired?: () => void;
}

declare global {
  interface Window {
    TaijiNative?: TaijiNativeBridge;
  }
}

export function isTaijiNativeApp(): boolean {
  if (typeof window === 'undefined') return false;
  return Boolean(window.TaijiNative) || /TaijiAndroid/i.test(navigator.userAgent);
}

export function isAndroidBrowser(): boolean {
  if (typeof navigator === 'undefined') return false;
  return /Android/i.test(navigator.userAgent) && !isTaijiNativeApp();
}

export function getNativeAppVersion(): NativeAppVersion | null {
  if (!isTaijiNativeApp()) return null;
  const bridge = window.TaijiNative;
  const supportsInAppUpdate = typeof bridge?.downloadAndInstallUpdate === 'function';
  if (typeof bridge?.getAppVersionInfo === 'function') {
    try {
      const parsed = JSON.parse(bridge.getAppVersionInfo()) as Partial<{
        versionCode: number;
        versionName: string;
        buildId: string;
      }>;
      return {
        versionCode: typeof parsed.versionCode === 'number' ? parsed.versionCode : 1,
        versionName: typeof parsed.versionName === 'string' ? parsed.versionName : '',
        buildId: typeof parsed.buildId === 'string' ? parsed.buildId : '',
        supportsInAppUpdate,
      };
    } catch {
      // Fallback below
    }
  }
  // Older pre-updater TaijiAndroid build without getAppVersionInfo()
  return {
    versionCode: 1,
    versionName: '0.1.0',
    buildId: '',
    supportsInAppUpdate,
  };
}

export function hasNativeAppUpdate(
  status: MobileStatus | null,
  installed: NativeAppVersion | null,
): boolean {
  if (!status || !status.apk_available || !installed) return false;
  const srvCode = status.apk_version_code ?? 0;
  const srvBuild = (status.apk_build_id ?? '').trim();
  if (srvCode > installed.versionCode) return true;
  if (srvBuild && srvBuild !== installed.buildId && (srvCode <= 0 || srvCode >= installed.versionCode)) {
    return true;
  }
  return false;
}

export function triggerNativeAppUpdate(): boolean {
  try {
    if (typeof window.TaijiNative?.downloadAndInstallUpdate === 'function') {
      window.TaijiNative.downloadAndInstallUpdate();
      return true;
    }
  } catch {
    // Ignore
  }
  return false;
}

export function buildAndroidOpenAppIntentUrl(appScheme: string, appPackage: string): string {
  const host = window.location.host;
  const fallback = encodeURIComponent(window.location.href);
  return `intent://${host}/#Intent;scheme=${appScheme};package=${appPackage};S.browser_fallback_url=${fallback};end`;
}

export function notifyNativeConnectionState(state: ConnectionState): void {
  try {
    window.TaijiNative?.onConnectionState?.(state);
  } catch {
    // Ignore native bridge errors
  }
}

export function notifyNativeAuthExpired(): void {
  try {
    window.TaijiNative?.onAuthExpired?.();
  } catch {
    // Ignore native bridge errors
  }
}

export function openNativeQrScanner(): boolean {
  try {
    if (window.TaijiNative?.openQrScanner) {
      window.TaijiNative.openQrScanner();
      return true;
    }
  } catch {
    // Ignore
  }
  return false;
}
