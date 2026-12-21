import type { ClientWsMessage, ServerWsMessage } from '../types/protocol';

export type ConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export interface TaijiWsOptions {
  onMessage: (msg: ServerWsMessage) => void;
  onStateChange: (state: ConnectionState) => void;
}

export class TaijiWsClient {
  private ws: WebSocket | null = null;
  private closed = false;
  private retryMs = 500;
  private retryTimer: number | null = null;
  private pingTimer: number | null = null;
  private projectRoot = '';
  private sessionId = '';
  private opts: TaijiWsOptions;

  constructor(opts: TaijiWsOptions) {
    this.opts = opts;
  }

  connect(projectRoot: string, sessionId: string) {
    this.projectRoot = projectRoot;
    this.sessionId = sessionId;
    this.closed = false;

    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.send({
        type: 'subscribe',
        payload: { project_root: projectRoot, session_id: sessionId },
      });
      return;
    }

    this.openSocket();
  }

  send(msg: ClientWsMessage): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return false;
    }
    this.ws.send(JSON.stringify(msg));
    return true;
  }

  close() {
    this.closed = true;
    this.clearTimers();
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
    this.opts.onStateChange('disconnected');
  }

  private openSocket() {
    this.clearTimers();
    if (this.ws) {
      this.ws.onclose = null;
      this.ws.onerror = null;
      this.ws.onmessage = null;
      this.ws.close();
      this.ws = null;
    }

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const params = new URLSearchParams();
    if (this.projectRoot) params.set('project_root', this.projectRoot);
    if (this.sessionId) params.set('session_id', this.sessionId);
    const url = `${proto}//${window.location.host}/api/v1/ws?${params.toString()}`;

    this.opts.onStateChange(this.retryMs > 500 ? 'reconnecting' : 'connecting');
    const ws = new WebSocket(url);
    this.ws = ws;

    ws.onopen = () => {
      this.retryMs = 500;
      this.opts.onStateChange('connected');
      this.pingTimer = window.setInterval(() => {
        this.send({ type: 'ping', payload: {} });
      }, 25000);
    };

    ws.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(String(ev.data)) as ServerWsMessage;
        this.opts.onMessage(parsed);
      } catch {
        // Ignore malformed frames
      }
    };

    ws.onclose = () => {
      this.clearTimers();
      if (this.closed) {
        this.opts.onStateChange('disconnected');
        return;
      }
      this.opts.onStateChange('reconnecting');
      const delay = this.retryMs;
      this.retryMs = Math.min(this.retryMs * 2, 5000);
      this.retryTimer = window.setTimeout(() => this.openSocket(), delay);
    };

    ws.onerror = () => {
      ws.close();
    };
  }

  private clearTimers() {
    if (this.retryTimer !== null) {
      window.clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
    if (this.pingTimer !== null) {
      window.clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }
}
