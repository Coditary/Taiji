import { Component, StrictMode, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import '@fontsource/jetbrains-mono/400.css';
import '@fontsource/jetbrains-mono/500.css';
import '@fontsource/jetbrains-mono/600.css';
import '@fontsource/jetbrains-mono/700.css';
import './index.css';
import { App } from './App';
import { applyWebAppearance, DEFAULT_APPEARANCE } from './lib/appearance';

applyWebAppearance(DEFAULT_APPEARANCE);

// Keep the app locked to the visible viewport height when a mobile soft
// keyboard opens (fallback for browsers that ignore interactive-widget).
function syncAppViewportHeight() {
  const vv = window.visualViewport;
  const height = vv ? Math.round(vv.height) : window.innerHeight;
  if (height > 0) {
    document.documentElement.style.setProperty('--app-height', `${height}px`);
  }
  if (vv && (window.scrollY !== 0 || vv.offsetTop !== 0)) {
    window.scrollTo(0, 0);
  }
}

syncAppViewportHeight();
window.addEventListener('resize', syncAppViewportHeight);
window.visualViewport?.addEventListener('resize', syncAppViewportHeight);
window.visualViewport?.addEventListener('scroll', syncAppViewportHeight);

class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (this.state.error) {
      return (
        <div
          style={{
            padding: '2rem',
            fontFamily: 'var(--font-mono)',
            color: '#f05a5a',
            background: '#1a1b26',
            minHeight: '100dvh',
          }}
        >
          <h2 style={{ color: '#cba6f7', marginTop: 0 }}>Taiji UI Error</h2>
          <pre style={{ whiteSpace: 'pre-wrap' }}>
            {this.state.error.message}
            {'\n'}
            {this.state.error.stack}
          </pre>
        </div>
      );
    }
    return this.props.children;
  }
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ErrorBoundary>
      <App />
    </ErrorBoundary>
  </StrictMode>,
);
