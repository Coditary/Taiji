import { useEffect, useState } from 'react';
import {
  buildAndroidOpenAppIntentUrl,
  getNativeAppVersion,
  hasNativeAppUpdate,
  isAndroidBrowser,
  isTaijiNativeApp,
  triggerNativeAppUpdate,
  type MobileStatus,
  type NativeUpdateEventDetail,
} from '../lib/mobile';

interface MobileAppBannerProps {
  status: MobileStatus | null;
  dismissed: boolean;
  onDismiss: () => void;
}

export function MobileAppBanner({ status, dismissed, onDismiss }: MobileAppBannerProps) {
  const [downloading, setDownloading] = useState(false);
  const [updateState, setUpdateState] = useState<NativeUpdateEventDetail | null>(null);
  const [copiedLink, setCopiedLink] = useState(false);

  useEffect(() => {
    const handler = (ev: Event) => {
      const detail = (ev as CustomEvent<NativeUpdateEventDetail>).detail;
      if (detail && detail.state) {
        setUpdateState(detail);
      }
    };
    window.addEventListener('taiji:update-state', handler);
    return () => window.removeEventListener('taiji:update-state', handler);
  }, []);

  if (dismissed || !status || !status.apk_available) {
    return null;
  }

  // Mode 1: Running inside the Taiji Android App -> show in-app update banner if server has a newer APK
  if (isTaijiNativeApp()) {
    const installed = getNativeAppVersion();
    if (!hasNativeAppUpdate(status, installed)) {
      return null;
    }

    const versionLabel = status.apk_version_name ? ` (v${status.apk_version_name})` : '';
    const canInAppUpdate = Boolean(installed?.supportsInAppUpdate);
    const isBusy = updateState?.state === 'downloading';

    const copyText = (() => {
      if (updateState?.state === 'downloading') {
        return updateState.message || 'Lade neue Taiji-APK…';
      }
      if (updateState?.state === 'permission_required') {
        return updateState.message || 'Bitte App-Installationen für Taiji erlauben…';
      }
      if (updateState?.state === 'installing') {
        return 'Android-Installer geöffnet — bitte Update bestätigen.';
      }
      if (updateState?.state === 'error') {
        return `Update fehlgeschlagen: ${updateState.message}`;
      }
      if (!canInAppUpdate) {
        return copiedLink
          ? 'Link kopiert — kurz im Browser öffnen & „Installieren“ tippen (ab dann direkt in der App).'
          : `Neue Taiji-App verfügbar${versionLabel} — einmalig im Browser aktualisieren, ab dann direkt hier in der App.`;
      }
      return `Neue Taiji-App verfügbar${versionLabel}`;
    })();

    const handleUpdateClick = () => {
      if (canInAppUpdate) {
        setUpdateState({ state: 'downloading', message: 'Lade neue Taiji-APK…' });
        triggerNativeAppUpdate();
        return;
      }
      const url = `${window.location.origin}/?web=1`;
      if (navigator.clipboard?.writeText) {
        void navigator.clipboard.writeText(url).then(
          () => setCopiedLink(true),
          () => setCopiedLink(false),
        );
      }
    };

    return (
      <div
        className="mobile-install-banner mobile-update-banner"
        data-testid="mobile.update-banner"
        role="region"
        aria-label="Taiji Android App Update verfügbar"
      >
        <div className="mobile-install-copy">
          <span className="mobile-install-badge mobile-update-badge" aria-hidden>
            Update
          </span>
          <span className="mobile-install-text">{copyText}</span>
        </div>
        <div className="mobile-install-actions">
          <button
            type="button"
            className="mobile-install-btn"
            data-testid="mobile.update-btn"
            disabled={isBusy}
            onClick={handleUpdateClick}
          >
            {isBusy
              ? 'Lädt…'
              : canInAppUpdate
                ? updateState?.state === 'error'
                  ? 'Erneut versuchen'
                  : 'Update installieren'
                : copiedLink
                  ? 'Link kopiert'
                  : 'Link kopieren'}
          </button>
          <button
            type="button"
            className="mobile-install-dismiss"
            onClick={onDismiss}
            aria-label="Update-Banner schließen"
          >
            ✕
          </button>
        </div>
      </div>
    );
  }

  // Mode 2: Running in Android browser -> show Install / Open-in-App banner
  if (!isAndroidBrowser()) {
    return null;
  }

  const openIntentUrl = buildAndroidOpenAppIntentUrl(
    status.app_scheme || 'taiji',
    status.app_package || 'dev.coditary.taiji',
  );

  const handleInstall = () => {
    setDownloading(true);
    const link = document.createElement('a');
    link.href = '/api/v1/mobile/taiji.apk';
    link.download = 'Taiji.apk';
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
  };

  return (
    <div
      className="mobile-install-banner"
      data-testid="mobile.install-banner"
      role="region"
      aria-label="Install Taiji Android App"
    >
      <div className="mobile-install-copy">
        <span className="mobile-install-badge" aria-hidden>
          Taiji
        </span>
        <span className="mobile-install-text">
          {downloading
            ? 'Taiji.apk wird geladen — danach öffnen & installieren (Verbindung wird übernommen).'
            : 'Als Android-App installieren (immer verbunden + eingebauter QR-Scanner)'}
        </span>
      </div>
      <div className="mobile-install-actions">
        <a
          className="mobile-install-open"
          data-testid="mobile.open-app-btn"
          href={openIntentUrl}
        >
          Öffnen
        </a>
        <button
          type="button"
          className="mobile-install-btn"
          data-testid="mobile.install-btn"
          onClick={handleInstall}
        >
          {downloading ? 'Erneut laden' : 'Installieren'}
        </button>
        <button
          type="button"
          className="mobile-install-dismiss"
          onClick={onDismiss}
          aria-label="Banner schließen"
        >
          ✕
        </button>
      </div>
    </div>
  );
}
