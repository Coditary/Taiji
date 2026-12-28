import { useCallback, useEffect, useRef, useState } from 'react';
import type {
  AuthMeResponse,
  ChatTurn,
  HealthResponse,
  InFlightTurn,
  ProjectsSidebar,
  ProviderModelOption,
  QuestionRequest,
  ServerWsMessage,
} from './types/protocol';
import { api, consumePairingCode } from './lib/api';
import { createLiveTranscriptionController, mergeTranscript } from './lib/liveStt';
import {
  computeAnalyserLevel,
  shiftLevelBars,
} from './lib/audioLevel';

const WAVEFORM_BARS = 48;
import { toSpokenScript } from './lib/speechScript';
import { runTTSStreamQueue, splitSpokenSentences } from './lib/ttsStream';
import { isAdminAuth, isChatOnlyAuth, USER_WORKSPACE_ALIAS } from './lib/auth';
import { TaijiWsClient, type ConnectionState } from './lib/ws';
import { LoginScreen } from './components/LoginScreen';
import { Sidebar } from './components/Sidebar';
import { ChatFeed } from './components/ChatFeed';
import { ChatHeader } from './components/ChatHeader';
import { ApprovalCard } from './components/ApprovalCard';
import { ContextPanel } from './components/ContextPanel';
import { StatusFooter } from './components/StatusFooter';
import { AccountModal } from './components/AccountModal';
import { SettingsModal } from './components/SettingsModal';
import { SearchModal } from './components/SearchModal';
import { ChatInspectorDrawer } from './components/ChatInspectorDrawer';
import { AdminConsoleModal } from './components/AdminConsoleModal';
import { AgentTranscriptModal } from './components/AgentTranscriptModal';
import { buildModelPickerItems, findCurrentModelIndex } from './lib/modelPicker';
import {
  applyAgentEventToStatuses,
  createEmptyAgentLiveState,
  type AgentLiveState,
} from './lib/agentTree';
import type { ContextPanelSnapshot } from './types/protocol';
import { headerCrumbLabel, sessionDisplayName } from './lib/sessionName';
import { applyWebAppearance, DEFAULT_APPEARANCE, type AppearancePrefs } from './lib/appearance';
import { AppearanceProvider } from './lib/appearanceContext';
import { Composer, type ComposerChip, type ComposerImage, type ComposerOverlay } from './components/Composer';
import { GraphPanel } from './components/GraphPanel';
import { QueueBar } from './components/QueueBar';
import { SessionContextMenu, type SessionMenuState } from './components/SessionContextMenu';
import { webSettingsToDraft } from './lib/settingsDraft';
import { applyTaijiTheme } from './lib/themes';
import {
  isTaijiNativeApp,
  notifyNativeConnectionState,
  openNativeQrScanner,
  type MobileStatus,
} from './lib/mobile';
import { MobileAppBanner } from './components/MobileAppBanner';
import {
  buildCacheBustedReloadUrl,
  shouldReloadForUIBuild,
  stripUiCacheBustParam,
  UI_CACHE_BUST_PARAM,
} from './lib/uiBuild';

interface SpeechRec {
  lang: string;
  continuous: boolean;
  interimResults?: boolean;
  start: () => void;
  stop: () => void;
  onresult: ((ev: { results?: ArrayLike<ArrayLike<{ transcript?: string }>> }) => void) | null;
  onend: (() => void) | null;
  onerror: (() => void) | null;
}

function basename(p: string): string {
  if (!p) return '';
  const cleaned = p.replace(/\/+$/, '');
  const idx = cleaned.lastIndexOf('/');
  return idx >= 0 ? cleaned.slice(idx + 1) : cleaned;
}

export function App() {
  const [auth, setAuth] = useState<AuthMeResponse | null>(null);
  const [authLoading, setAuthLoading] = useState(true);
  const [authEpoch, setAuthEpoch] = useState(0);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [sidebar, setSidebar] = useState<ProjectsSidebar | null>(null);
  const [activeProject, setActiveProject] = useState('');
  const [activeSession, setActiveSession] = useState('');
  const [sessionName, setSessionName] = useState('');
  const [providerLabel, setProviderLabel] = useState('');
  const [turns, setTurns] = useState<ChatTurn[]>([]);
  const [inFlight, setInFlight] = useState<InFlightTurn | null>(null);
  const [running, setRunning] = useState(false);
  const [pendingQuestions, setPendingQuestions] = useState<QuestionRequest[]>([]);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [contextDrawerOpen, setContextDrawerOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [projectSettingsRoot, setProjectSettingsRoot] = useState<string | null>(null);
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const [adminOpen, setAdminOpen] = useState(false);
  const [accountOpen, setAccountOpen] = useState(false);
  const [modelPickerProvider, setModelPickerProvider] = useState('');
  const [modelPickerModels, setModelPickerModels] = useState<ProviderModelOption[]>([]);
  const [modelPickerLoading, setModelPickerLoading] = useState(false);
  const [modelPickerSaving, setModelPickerSaving] = useState(false);
  const [modelPickerError, setModelPickerError] = useState<string | null>(null);
  const [modelPickerQuery, setModelPickerQuery] = useState('');
  const [modelPickerActiveIndex, setModelPickerActiveIndex] = useState(0);
  const [contextPanel, setContextPanel] = useState<ContextPanelSnapshot | null>(null);
  const [selectedAgentId, setSelectedAgentId] = useState('');
  const [liveAgentState, setLiveAgentState] = useState<AgentLiveState>(() => createEmptyAgentLiveState());
  const primaryAgentIdRef = useRef('');
  useEffect(() => {
    const firstRoot = contextPanel?.agents?.find((ag) => !ag.parent_id)?.id ?? contextPanel?.agents?.[0]?.id ?? '';
    if (firstRoot) primaryAgentIdRef.current = firstRoot;
  }, [contextPanel?.agents]);
  const [transcriptAgent, setTranscriptAgent] = useState<string | null>(null);
  const [transcriptText, setTranscriptText] = useState('');
  const [transcriptLoading, setTranscriptLoading] = useState(false);
  const [draft, setDraft] = useState('');
  const [appearance, setAppearance] = useState<AppearancePrefs>(DEFAULT_APPEARANCE);
  const [error, setError] = useState<string | null>(null);
  const [overlay, setOverlay] = useState<ComposerOverlay>(null);
  const [images, setImages] = useState<ComposerImage[]>([]);
  const [chips, setChips] = useState<ComposerChip[]>([]);
  const [queue, setQueue] = useState<string[]>([]);
  const [graphOpen, setGraphOpen] = useState(false);
  const [menu, setMenu] = useState<SessionMenuState | null>(null);
  const [openImageId, setOpenImageId] = useState<string | null>(null);
  const [recording, setRecording] = useState(false);
  const [transcribing, setTranscribing] = useState(false);
  const [recordingSeconds, setRecordingSeconds] = useState(0);
  const [recordingLevels, setRecordingLevels] = useState<number[]>(() => Array(WAVEFORM_BARS).fill(0));
  const [recordingSpeaking, setRecordingSpeaking] = useState(false);
  const [sttEnabled, setSttEnabled] = useState(true);
  const [sttLanguage, setSttLanguage] = useState('auto');
  const [sttIndicatorMode, setSttIndicatorMode] = useState<'visual' | 'text'>('visual');
  const [sttActiveBackend, setSttActiveBackend] = useState('auto');
  const [ttsEnabled, setTtsEnabled] = useState(true);
  const [ttsVoice, setTtsVoice] = useState('');
  const [ttsLanguage, setTtsLanguage] = useState('auto');
  const [ttsSpeed, setTtsSpeed] = useState(1.0);
  const [speakingTurnKey, setSpeakingTurnKey] = useState<string | null>(null);
  const ttsAudioRef = useRef<{ stop: () => void } | null>(null);
  const [themeKey, setThemeKey] = useState('Ctrl+T');
  const [themes, setThemes] = useState<string[]>(['dark']);
  const [thinkingChoices, setThinkingChoices] = useState<string[]>(['off', 'prompt', 'full']);
  const [mobileStatus, setMobileStatus] = useState<MobileStatus | null>(null);
  const [installBannerDismissed, setInstallBannerDismissed] = useState(false);
  const recRef = useRef<{ stop: () => void } | null>(null);
  const sttCancelRef = useRef(false);
  const sttBaseDraftRef = useRef('');
  const audioCtxRef = useRef<AudioContext | null>(null);
  const levelRafRef = useRef<number | null>(null);
  const timerIntervalRef = useRef<number | null>(null);

  const stopAudioMeter = useCallback(() => {
    if (levelRafRef.current !== null) {
      window.cancelAnimationFrame(levelRafRef.current);
      levelRafRef.current = null;
    }
    if (timerIntervalRef.current !== null) {
      window.clearInterval(timerIntervalRef.current);
      timerIntervalRef.current = null;
    }
    if (audioCtxRef.current) {
      void audioCtxRef.current.close().catch(() => {});
      audioCtxRef.current = null;
    }
    setRecordingSeconds(0);
    setRecordingLevels(Array(WAVEFORM_BARS).fill(0));
    setRecordingSpeaking(false);
  }, []);

  const startRecordingTimer = useCallback(() => {
    if (timerIntervalRef.current !== null) {
      window.clearInterval(timerIntervalRef.current);
    }
    const startedAt = Date.now();
    setRecordingSeconds(0);
    timerIntervalRef.current = window.setInterval(() => {
      setRecordingSeconds(Math.floor((Date.now() - startedAt) / 1000));
    }, 250);
  }, []);

  const startAudioMeter = useCallback((stream: MediaStream) => {
    stopAudioMeter();
    startRecordingTimer();
    const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!AudioCtx) return;
    try {
      const ctx = new AudioCtx();
      const source = ctx.createMediaStreamSource(stream);
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 256;
      source.connect(analyser);
      audioCtxRef.current = ctx;
      const buf = new Uint8Array(analyser.frequencyBinCount);
      let lastUpdate = 0;
      const sample = (now: number) => {
        if (!audioCtxRef.current) return;
        if (now - lastUpdate >= 90) {
          lastUpdate = now;
          analyser.getByteTimeDomainData(buf);
          const { level, speaking } = computeAnalyserLevel(buf);
          setRecordingSpeaking(speaking);
          setRecordingLevels((prev) => shiftLevelBars(prev, level, WAVEFORM_BARS));
        }
        levelRafRef.current = window.requestAnimationFrame(sample);
      };
      levelRafRef.current = window.requestAnimationFrame(sample);
    } catch {
      // Keep the elapsed timer running even if Web Audio meter setup fails.
    }
  }, [startRecordingTimer, stopAudioMeter]);

  useEffect(() => () => {
    stopAudioMeter();
  }, [stopAudioMeter]);

  useEffect(() => {
    if (!recording) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') {
        ev.preventDefault();
        sttCancelRef.current = true;
        recRef.current?.stop();
        recRef.current = null;
        stopAudioMeter();
        setDraft(sttBaseDraftRef.current);
        setRecording(false);
      } else if (ev.key === 'Enter' && sttIndicatorMode === 'visual' && !ev.shiftKey && !ev.ctrlKey && !ev.metaKey) {
        ev.preventDefault();
        sttCancelRef.current = false;
        recRef.current?.stop();
        recRef.current = null;
        stopAudioMeter();
        setRecording(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [recording, sttIndicatorMode, stopAudioMeter]);

  const wsRef = useRef<TaijiWsClient | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const loadedUiBuildRef = useRef<string>('');

  const refreshSidebar = useCallback(async (proj?: string, sess?: string) => {
    try {
      const sb = await api.sidebar(proj, sess);
      setSidebar(sb);
      return sb;
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      return null;
    }
  }, []);

  const refreshContext = useCallback(async (proj?: string, sess?: string) => {
    const p = proj ?? activeProject;
    const s = sess ?? activeSession;
    if (!p || !s) return;
    try {
      const ctx = await api.getContext(p, s);
      setContextPanel(ctx);
      setSelectedAgentId((prev) => {
        if (prev && ctx.agents.some((a) => a.id === prev)) return prev;
        return ctx.agents[0]?.id ?? '';
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [activeProject, activeSession]);

  const refreshAppearance = useCallback(async (proj?: string, sess?: string) => {
    const p = proj ?? activeProject;
    const s = sess ?? activeSession;
    if (!p || !s) return;
    try {
      const settings = await api.getSettings(p, s);
      setAppearance(applyWebAppearance(settings));
      setSttEnabled(settings.stt_enabled !== false);
      setSttLanguage(settings.stt_language || 'auto');
      setSttIndicatorMode(settings.stt_indicator_mode === 'text' ? 'text' : 'visual');
      setSttActiveBackend(settings.stt_active_backend || settings.stt_backend || 'auto');
      setTtsEnabled(settings.tts_enabled !== false);
      setTtsVoice(settings.tts_voice || '');
      setTtsLanguage(settings.tts_language || 'auto');
      setTtsSpeed(settings.tts_speed && settings.tts_speed > 0 ? settings.tts_speed : 1.0);
      setThemeKey(settings.key_open_theme_picker || 'Ctrl+T');
      setThemes(settings.theme_options?.length ? settings.theme_options : ['dark']);
      const levels = settings.thinking_levels?.length ? settings.thinking_levels : ['off', 'prompt', 'full'];
      setThinkingChoices(Array.from(new Set(['off', 'prompt', 'full', ...levels])));
    } catch {
      setAppearance(applyWebAppearance(DEFAULT_APPEARANCE));
    }
  }, [activeProject, activeSession]);

  const handleWsMessage = useCallback(
    (msg: ServerWsMessage) => {
      switch (msg.type) {
        case 'snapshot': {
          const snap = msg.payload;
          setActiveProject(snap.project_root);
          setActiveSession(snap.session_id);
          if (snap.name?.trim()) {
            setSessionName(snap.name.trim());
          }
          if (snap.provider) setProviderLabel(snap.provider);
          setTurns(snap.turns ?? []);
          setRunning(!!snap.running);
          setInFlight(
            snap.in_flight
              ? {
                  ...snap.in_flight,
                  answer_text: snap.in_flight.answer_text ?? '',
                  thinking_text: snap.in_flight.thinking_text ?? '',
                  events: snap.in_flight.events ?? [],
                }
              : null,
          );
          setPendingQuestions(snap.pending_questions ?? []);
          break;
        }
        case 'turn_start': {
          setRunning(true);
          const primaryId = primaryAgentIdRef.current;
          if (primaryId) {
            setLiveAgentState((prev) => ({
              ...prev,
              statuses: {
                ...prev.statuses,
                [primaryId]: { kind: 'running', label: 'THINKING' },
              },
            }));
          }
          setInFlight({
            run_id: msg.payload.run_id,
            goal: msg.payload.goal,
            answer_text: '',
            thinking_text: '',
            events: [],
            user_sent_at: new Date().toISOString(),
          });
          break;
        }
        case 'delta': {
          const chunk = msg.payload.text;
          if (!chunk) break;
          setInFlight((prev) =>
            prev
              ? { ...prev, answer_text: prev.answer_text + chunk }
              : {
                  run_id: '',
                  goal: '',
                  answer_text: chunk,
                  thinking_text: '',
                  events: [],
                },
          );
          break;
        }
        case 'think_delta': {
          const chunk = msg.payload.text;
          if (!chunk) break;
          setInFlight((prev) =>
            prev
              ? { ...prev, thinking_text: prev.thinking_text + chunk }
              : {
                  run_id: '',
                  goal: '',
                  answer_text: '',
                  thinking_text: chunk,
                  events: [],
                },
          );
          break;
        }
        case 'event': {
          const ev = msg.payload;
          setLiveAgentState((prev) =>
            applyAgentEventToStatuses(prev, primaryAgentIdRef.current, ev),
          );
          setInFlight((prev) =>
            prev
              ? { ...prev, events: [...(prev.events ?? []), ev] }
              : {
                  run_id: '',
                  goal: '',
                  answer_text: '',
                  thinking_text: '',
                  events: [ev],
                },
          );
          break;
        }
        case 'question_asked': {
          const req = msg.payload;
          const primaryId = primaryAgentIdRef.current;
          if (primaryId) {
            setLiveAgentState((prev) => ({
              ...prev,
              statuses: {
                ...prev.statuses,
                [primaryId]: { kind: 'waiting', label: 'WAITING' },
              },
            }));
          }
          setPendingQuestions((prev) =>
            prev.some((q) => q.id === req.id) ? prev : [...prev, req],
          );
          break;
        }
        case 'question_resolved': {
          const id = msg.payload.request_id;
          const primaryId = primaryAgentIdRef.current;
          if (primaryId) {
            setLiveAgentState((prev) => ({
              ...prev,
              statuses: {
                ...prev.statuses,
                [primaryId]: { kind: 'running', label: 'THINKING' },
              },
            }));
          }
          setPendingQuestions((prev) => prev.filter((q) => q.id !== id));
          break;
        }
        case 'turn_done': {
          const done = msg.payload;
          setRunning(false);
          const primaryId = primaryAgentIdRef.current;
          if (primaryId) {
            setLiveAgentState((prev) => {
              const nextChildren = { ...prev.activeChildren };
              delete nextChildren[primaryId];
              return {
                ...prev,
                activeChildren: nextChildren,
                statuses: {
                  ...prev.statuses,
                  [primaryId]: done.ok
                    ? { kind: 'done', label: 'DONE' }
                    : { kind: 'error', label: 'ERROR' },
                },
              };
            });
          }
          setInFlight((prev) => {
            const committed: ChatTurn = {
              user: prev?.goal ?? '',
              assistant: done.answer || prev?.answer_text || '',
              user_sent_at: prev?.user_sent_at || new Date().toISOString(),
              activity: prev?.events,
              metrics: done.metrics,
            };
            if (committed.user || committed.assistant) {
              setTurns((t) => {
                const last = t[t.length - 1];
                if (
                  last &&
                  last.user === committed.user &&
                  last.assistant === committed.assistant
                ) {
                  return t;
                }
                return [...t, committed];
              });
            }
            return null;
          });
          if (!done.ok && done.error) {
            setError(done.error);
          }
          void refreshContext();
          break;
        }
        case 'sidebar_updated': {
          void refreshSidebar();
          break;
        }
        case 'context_updated': {
          void refreshContext();
          break;
        }
        case 'error': {
          setError(msg.payload.message);
          break;
        }
        default:
          break;
      }
    },
    [refreshContext, refreshSidebar],
  );

  const handleWsMessageRef = useRef(handleWsMessage);
  useEffect(() => {
    handleWsMessageRef.current = handleWsMessage;
  }, [handleWsMessage]);

  const ensureWsClient = useCallback(() => {
    if (wsRef.current) return wsRef.current;
    const client = new TaijiWsClient({
      onMessage: (msg) => handleWsMessageRef.current(msg),
      onStateChange: (state) => {
        setConnection(state);
        notifyNativeConnectionState(state);
      },
    });
    wsRef.current = client;
    return client;
  }, []);

  // Tear down WebSocket on unmount
  useEffect(() => {
    return () => {
      wsRef.current?.close();
      wsRef.current = null;
    };
  }, []);

  // Strip any temporary `_ui` cache-bust parameter after an automatic UI reload
  useEffect(() => {
    try {
      const params = new URLSearchParams(window.location.search);
      if (params.has(UI_CACHE_BUST_PARAM)) {
        window.history.replaceState({}, '', stripUiCacheBustParam(window.location.href));
      }
    } catch {
      // Ignore invalid URL environments
    }
  }, []);

  // Reload automatically when the server begins serving a newer embedded web UI build
  const checkServerUiBuild = useCallback(async () => {
    if (!auth?.authenticated) return;
    try {
      const h = await api.health();
      const serverBuild = (h.ui_build ?? '').trim();
      if (!serverBuild) return;
      if (shouldReloadForUIBuild(loadedUiBuildRef.current, serverBuild)) {
        window.location.replace(buildCacheBustedReloadUrl(window.location.href, serverBuild));
        return;
      }
      if (!loadedUiBuildRef.current) {
        loadedUiBuildRef.current = serverBuild;
      }
      setHealth(h);
    } catch {
      // Ignore transient offline errors
    }
  }, [auth?.authenticated]);

  // Fetch mobile app availability & APK version (on mount and whenever WS reconnects)
  useEffect(() => {
    let cancelled = false;
    void api.mobileStatus()
      .then((st) => {
        if (cancelled) return;
        setMobileStatus((prev) => {
          if (prev && st.apk_build_id && prev.apk_build_id !== st.apk_build_id) {
            setInstallBannerDismissed(false);
          }
          return st;
        });
      })
      .catch(() => {
        // Optional endpoint; ignore when unavailable
      });
    if (connection === 'connected') {
      void checkServerUiBuild();
    }
    return () => {
      cancelled = true;
    };
  }, [connection === 'connected', checkServerUiBuild]);

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        void checkServerUiBuild();
      }
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, [checkServerUiBuild]);

  // Initial bootstrap: auth check -> health + sidebar + attach to first/current session
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        try {
          await consumePairingCode();
        } catch (pairErr) {
          if (!cancelled) {
            setError(pairErr instanceof Error ? pairErr.message : String(pairErr));
          }
        }
        const me = await api.authMe();
        if (cancelled) return;
        setAuth(me);
        setAuthLoading(false);

        if (!me.authenticated) {
          wsRef.current?.close();
          wsRef.current = null;
          setConnection('disconnected');
          return;
        }

        const [h, sb] = await Promise.all([api.health(), api.sidebar()]);
        if (cancelled) return;
        if (h.ui_build) {
          loadedUiBuildRef.current = h.ui_build.trim();
        }
        setHealth(h);
        setProviderLabel(h.default_provider || (h.providers ?? [])[0] || '');
        setSidebar(sb);

        let proj = sb.current_project || h.work_dir;
        let sess = sb.current_session;

        const allGroups = [...(sb.folders ?? []), ...(sb.projects ?? [])];
        if (!sess) {
          const matching = allGroups.find((g) => g.root === proj) ?? allGroups[0];
          if (matching) {
            proj = matching.root;
            const sessions = matching.sessions ?? [];
            if (sessions.length > 0) {
              sess = sessions[0].id;
            }
          }
        }

        if (!sess && proj) {
          const created = await api.createSession(proj);
          if (cancelled) return;
          sess = created.session_id;
          proj = created.project_root;
          await refreshSidebar(proj, sess);
        }

        if (proj && sess) {
          setActiveProject(proj);
          setActiveSession(sess);
          ensureWsClient().connect(proj, sess);
        }
      } catch (e) {
        if (!cancelled) {
          setAuthLoading(false);
          setError(e instanceof Error ? e.message : String(e));
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [authEpoch, ensureWsClient, refreshSidebar]);

  const handleLogin = useCallback(async (username: string, password: string) => {
    await api.login(username, password);
    setError(null);
    setAuthLoading(true);
    setAuthEpoch((n) => n + 1);
  }, []);

  const handleRegister = useCallback(async (username: string, password: string) => {
    await api.register(username, password);
  }, []);

  const handlePair = useCallback(async (code: string) => {
    await api.pairWithCode(code);
    setError(null);
    setAuthLoading(true);
    setAuthEpoch((n) => n + 1);
  }, []);

  const handleLogout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // Ignore transient errors when clearing session
    }
    wsRef.current?.close();
    wsRef.current = null;
    setConnection('disconnected');
    setSidebar(null);
    setActiveProject('');
    setActiveSession('');
    setSessionName('');
    setTurns([]);
    setInFlight(null);
    setRunning(false);
    setPendingQuestions([]);
    setContextPanel(null);
    setLiveAgentState(createEmptyAgentLiveState());
    setSettingsOpen(false);
    setError(null);
    setAuthLoading(true);
    setAuthEpoch((n) => n + 1);
  }, []);

  const closeModelPicker = useCallback(() => {
    setOverlay((cur) => (cur === 'model' ? null : cur));
    setModelPickerQuery('');
    setModelPickerError(null);
  }, []);

  const openModelPicker = useCallback(() => {
    if (!activeProject || !activeSession) return;
    setModelPickerQuery('');
    setModelPickerError(null);
    setModelPickerActiveIndex(0);
    setOverlay('model');
    if (typeof window !== 'undefined' && window.matchMedia?.('(pointer: fine)').matches) {
      window.requestAnimationFrame(() => textareaRef.current?.focus());
    }
  }, [activeProject, activeSession]);

  const toggleModelPicker = useCallback(() => {
    if (overlay === 'model') {
      closeModelPicker();
    } else {
      openModelPicker();
    }
  }, [overlay, closeModelPicker, openModelPicker]);

  const handleSelectModel = useCallback(
    async (modelId: string) => {
      const trimmed = modelId.trim();
      if (!activeProject || !activeSession || !trimmed || modelPickerSaving) return;
      setModelPickerSaving(true);
      setModelPickerError(null);
      try {
        const settings = await api.getSettings(activeProject, activeSession, 'chat');
        const targetProvider =
          modelPickerProvider || contextPanel?.provider_label || settings.provider || providerLabel || '';
        const draftSettings = webSettingsToDraft(settings, activeProject, activeSession, 'chat');
        await api.applySettings({
          ...draftSettings,
          provider: targetProvider || draftSettings.provider,
          model: trimmed,
        });
        setOverlay(null);
        setModelPickerQuery('');
        await Promise.all([
          refreshContext(activeProject, activeSession),
          refreshSidebar(activeProject, activeSession),
          refreshAppearance(activeProject, activeSession),
        ]);
      } catch (e) {
        setModelPickerError(e instanceof Error ? e.message : String(e));
      } finally {
        setModelPickerSaving(false);
      }
    },
    [
      activeProject,
      activeSession,
      modelPickerSaving,
      modelPickerProvider,
      contextPanel?.provider_label,
      providerLabel,
      refreshContext,
      refreshSidebar,
      refreshAppearance,
    ],
  );

  // Load models for the active provider when the inline model picker opens
  useEffect(() => {
    if (overlay !== 'model' || !activeProject || !activeSession) return;
    let cancelled = false;
    (async () => {
      setModelPickerLoading(true);
      setModelPickerError(null);
      try {
        let resolvedProvider =
          contextPanel?.provider_label || providerLabel || health?.default_provider || '';
        let currentModel = contextPanel?.model_label || '';
        let models: ProviderModelOption[] = [];

        if (resolvedProvider) {
          setModelPickerProvider(resolvedProvider);
          const res = await api.listProviderModels(resolvedProvider);
          if (cancelled) return;
          models = res.models ?? [];
          if (res.error && models.length === 0) {
            setModelPickerError(res.error);
          }
        } else {
          const settings = await api.getSettings(activeProject, activeSession, 'chat');
          if (cancelled) return;
          resolvedProvider = settings.provider || '';
          currentModel = settings.model || currentModel;
          setModelPickerProvider(resolvedProvider);
          models =
            settings.model_options && settings.model_options.length > 0
              ? settings.model_options
              : (settings.provider_models ?? []).map((id) => ({ id, name: id }));
        }

        setModelPickerModels(models);
        setModelPickerActiveIndex(
          findCurrentModelIndex(buildModelPickerItems(models, ''), currentModel),
        );
      } catch (e) {
        if (!cancelled) {
          setModelPickerModels([]);
          setModelPickerError(e instanceof Error ? e.message : String(e));
        }
      } finally {
        if (!cancelled) setModelPickerLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [
    overlay,
    activeProject,
    activeSession,
    contextPanel?.provider_label,
    contextPanel?.model_label,
    providerLabel,
    health?.default_provider,
  ]);

  // Close inline model picker when clicking outside the composer
  useEffect(() => {
    if (overlay !== 'model') return;
    const onPointerDown = (e: Event) => {
      const target = e.target as HTMLElement | null;
      if (!target) return;
      if (target.closest('[data-testid="chat.input-bar"]') || target.closest('.header-model-pill')) {
        return;
      }
      closeModelPicker();
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [overlay, closeModelPicker]);

  // Auto-grow composer textarea
  useEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 180)}px`;
  }, [draft, overlay, modelPickerQuery]);

  // Ctrl+M opens the quick model picker (mirrors taiji-tui)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'm') {
        e.preventDefault();
        toggleModelPicker();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [toggleModelPicker]);

  const handleSelectSession = useCallback(
    (projectRoot: string, sessionId: string) => {
      setError(null);
      setActiveProject(projectRoot);
      setActiveSession(sessionId);
      setSessionName(sessionDisplayName(sidebar, projectRoot, sessionId));
      setInFlight(null);
      setLiveAgentState(createEmptyAgentLiveState());
      ensureWsClient().connect(projectRoot, sessionId);
      void refreshContext(projectRoot, sessionId);
      void refreshAppearance(projectRoot, sessionId);
    },
    [ensureWsClient, refreshContext, refreshAppearance, sidebar],
  );

  const handleNewSession = useCallback(
    async (projectRoot: string) => {
      try {
        setError(null);
        const created = await api.createSession(projectRoot);
        setActiveProject(created.project_root);
        setActiveSession(created.session_id);
        setSessionName(created.name || 'New session');
        setTurns([]);
        setInFlight(null);
        setPendingQuestions([]);
        ensureWsClient().connect(created.project_root, created.session_id);
        await refreshSidebar(created.project_root, created.session_id);
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    [ensureWsClient, refreshSidebar],
  );

  const handleDeleteSession = useCallback(
    async (projectRoot: string, sessionId: string) => {
      if (!window.confirm('Delete this chat?')) {
        return;
      }
      try {
        await api.deleteSession(projectRoot, sessionId);
        const sb = await refreshSidebar();
        if (sessionId === activeSession && projectRoot === activeProject) {
          const all = [...(sb?.folders ?? []), ...(sb?.projects ?? [])];
          const next =
            projectRoot === USER_WORKSPACE_ALIAS
              ? (sb?.chats ?? [])[0]
              : (all.find((g) => g.root === projectRoot)?.sessions ?? [])[0];
          if (next) {
            handleSelectSession(projectRoot, next.id);
          } else {
            await handleNewSession(projectRoot);
          }
        }
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    [activeProject, activeSession, handleNewSession, handleSelectSession, refreshSidebar],
  );

  const handleOpenWorkspace = useCallback(
    async (path: string) => {
      const sb = await api.openWorkspace(path);
      setSidebar(sb);
    },
    [],
  );

  const deliverGoal = useCallback(
    async (goal: string) => {
      if (!goal) return;
      setError(null);

      let proj = activeProject || health?.work_dir || '';
      let sess = activeSession;
      if (!sess && proj) {
        const created = await api.createSession(proj);
        proj = created.project_root;
        sess = created.session_id;
        setActiveProject(proj);
        setActiveSession(sess);
        ensureWsClient().connect(proj, sess);
      }
      if (!proj || !sess) {
        setError('No active workspace or session.');
        return;
      }

      setDraft('');
      try {
        await api.sendChat(proj, sess, goal);
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    [activeProject, activeSession, health?.work_dir],
  );

  const sendGoal = useCallback(
    async (text: string) => {
      const imageNote = images.map((img) => img.name).join(', ');
      const chipNote = chips.map((chip) => chip.label).join(', ');
      const goal = [text.trim(), chipNote ? `Context: ${chipNote}` : '', imageNote ? `Attached images: ${imageNote}` : ''].filter(Boolean).join('\n\n');
      if (!goal) return;
      if (running) {
        setQueue((prev) => [...prev, goal]);
        setDraft('');
        setImages([]);
        setChips([]);
        return;
      }
      setDraft('');
      setImages([]);
      setChips([]);
      await deliverGoal(goal);
    },
    [chips, deliverGoal, images, running],
  );

  useEffect(() => {
    if (running || queue.length === 0) return;
    const [next, ...rest] = queue;
    setQueue(rest);
    void deliverGoal(next);
  }, [running, queue, deliverGoal]);

  const handleCancel = useCallback(async () => {
    if (!activeSession) return;
    try {
      await api.cancelChat(activeSession);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [activeSession]);

  const handleReplyQuestion = useCallback(async (requestId: string, answers: string[][]) => {
    try {
      await api.replyQuestion(requestId, answers);
      setPendingQuestions((prev) => prev.filter((q) => q.id !== requestId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  const handleRejectQuestion = useCallback(async (requestId: string) => {
    try {
      await api.rejectQuestion(requestId);
      setPendingQuestions((prev) => prev.filter((q) => q.id !== requestId));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    if (activeProject && activeSession) {
      void refreshContext(activeProject, activeSession);
      void refreshAppearance(activeProject, activeSession);
    }
  }, [activeProject, activeSession, refreshContext, refreshAppearance]);

  useEffect(() => {
    if (!activeSession || !sidebar) return;
    const label = sessionDisplayName(sidebar, activeProject, activeSession);
    if (label && label !== activeSession.slice(0, 8)) {
      setSessionName(label);
    }
  }, [sidebar, activeProject, activeSession]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (settingsOpen) {
          setSettingsOpen(false);
          return;
        }
        if (searchOpen) {
          setSearchOpen(false);
          return;
        }
        if (transcriptAgent) {
          setTranscriptAgent(null);
          return;
        }
        if (openImageId || menu) {
          setOpenImageId(null);
          setMenu(null);
          return;
        }
        if (overlay) {
          if (overlay === 'theme') setAppearance(applyWebAppearance(appearance));
          if (overlay === 'model') {
            setModelPickerQuery('');
            setModelPickerError(null);
          }
          setOverlay(null);
          return;
        }
        if (pendingQuestions.length > 0 && !running) {
          void handleRejectQuestion(pendingQuestions[0].id);
          return;
        }
        if (running) void handleCancel();
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault();
        setSearchOpen((cur) => !cur);
        return;
      }
      if (
        !e.ctrlKey &&
        !e.metaKey &&
        !e.altKey &&
        e.key === '/' &&
        !settingsOpen &&
        !searchOpen &&
        !overlay
      ) {
        const target = e.target as HTMLElement | null;
        const tag = target?.tagName?.toUpperCase() ?? '';
        const editable = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || !!target?.isContentEditable;
        if (!editable) {
          e.preventDefault();
          setSearchOpen(true);
          return;
        }
      }
      if ((e.key === ',' || e.key.toLowerCase() === 's') && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        if (!settingsOpen) setSettingsOpen(true);
        return;
      }
      if (e.ctrlKey && e.key.toLowerCase() === 'r' && !settingsOpen) {
        e.preventDefault();
        setOverlay((cur) => (cur === 'thinking' ? null : 'thinking'));
        return;
      }
      if (e.ctrlKey && e.key.toLowerCase() === 'g') {
        e.preventDefault();
        setGraphOpen((v) => !v);
        return;
      }
      const themeChord = themeKey.toLowerCase().replace(/\s/g, '');
      const pressed = `${e.ctrlKey ? 'ctrl+' : ''}${e.metaKey ? 'meta+' : ''}${e.key.toLowerCase()}`;
      if (themeChord === pressed || (themeChord === 'ctrl+t' && e.ctrlKey && e.key.toLowerCase() === 't')) {
        e.preventDefault();
        setOverlay((cur) => (cur === 'theme' ? null : 'theme'));
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [running, handleCancel, handleRejectQuestion, settingsOpen, searchOpen, transcriptAgent, pendingQuestions, openImageId, menu, overlay, appearance, themeKey]);

  const openAgentTranscript = useCallback(
    async (agentId: string) => {
      if (!activeProject || !activeSession) return;
      setTranscriptAgent(agentId);
      setTranscriptLoading(true);
      setTranscriptText('');
      try {
        const res = await api.getAgentTranscript(activeProject, activeSession, agentId);
        setTranscriptText(res.transcript);
      } catch (e) {
        setTranscriptText(e instanceof Error ? e.message : String(e));
      } finally {
        setTranscriptLoading(false);
      }
    },
    [activeProject, activeSession],
  );

  const isAdmin = isAdminAuth(auth);
  const chatOnly = isChatOnlyAuth(auth);
  const crumb = headerCrumbLabel(sidebar, activeProject, activeSession, sessionName);

  if (authLoading) {
    return <div className="auth-screen" aria-busy="true" />;
  }

  if (!auth?.authenticated) {
    return (
      <AppearanceProvider value={appearance}>
        <LoginScreen
          lan={!!auth?.lan}
          hasUsers={!!auth?.has_users}
          signupEnabled={auth?.signup_enabled !== false}
          initialError={error}
          onLogin={handleLogin}
          onRegister={handleRegister}
          onPair={handlePair}
        />
      </AppearanceProvider>
    );
  }

  return (
    <AppearanceProvider value={appearance}>
    <div className="app-shell" data-testid="app.shell">
      <Sidebar
        sidebar={sidebar}
        auth={auth}
        activeProject={activeProject}
        activeSession={activeSession}
        connection={connection}
        providerLabel={providerLabel}
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        onSelectSession={handleSelectSession}
        onNewSession={handleNewSession}
        onDeleteSession={handleDeleteSession}
        onOpenWorkspace={handleOpenWorkspace}
        onOpenSettings={() => setSettingsOpen(true)}
        onOpenSearch={() => setSearchOpen(true)}
        onOpenProjectSettings={
          isAdmin ? (root) => setProjectSettingsRoot(root) : undefined
        }
        onReorderSections={(sections) => {
          void api
            .reorderSidebar({ sections }, activeProject, activeSession)
            .then((sb) => setSidebar(sb))
            .catch((e) => setError(e instanceof Error ? e.message : String(e)));
        }}
        onReorderGroups={(kind, roots) => {
          const payload = kind === 'folders' ? { folders: roots } : { projects: roots };
          void api
            .reorderSidebar(payload, activeProject, activeSession)
            .then((sb) => setSidebar(sb))
            .catch((e) => setError(e instanceof Error ? e.message : String(e)));
        }}
        onMoveSession={(fromRoot, toRoot, sessionId, toIndex) => {
          void api
            .moveSession({
              from_root: fromRoot,
              to_root: toRoot,
              session_id: sessionId,
              to_index: toIndex,
              current_project: activeProject,
              current_session: activeSession,
            })
            .then((sb) => {
              setSidebar(sb);
              if (sessionId === activeSession && fromRoot !== toRoot) {
                setActiveProject(toRoot);
                ensureWsClient().connect(toRoot, sessionId);
              }
            })
            .catch((e) => setError(e instanceof Error ? e.message : String(e)));
        }}
        onOpenAdminConsole={isAdmin ? () => setAdminOpen(true) : undefined}
        onOpenAccount={() => setAccountOpen(true)}
        onLogout={() => void handleLogout()}
        onSessionMenu={(event, projectRoot, sessionId) => {
          event.preventDefault();
          setMenu({ x: event.clientX, y: event.clientY, kind: 'session', projectRoot, sessionId });
        }}
        onProjectMenu={chatOnly ? undefined : (event, projectRoot) => {
          event.preventDefault();
          setMenu({ x: event.clientX, y: event.clientY, kind: 'project', projectRoot });
        }}
      />

      <main className="main-pane">
        <ChatHeader
          chatOnly={chatOnly}
          projectLabel={crumb.project}
          sessionLabel={crumb.session}
          hasActiveSession={Boolean(activeSession)}
          drawerOpen={drawerOpen}
          contextDrawerOpen={contextDrawerOpen}
          inspectorOpen={inspectorOpen}
          contextUsedPct={contextPanel?.context_used_pct}
          providerLabel={providerLabel}
          showQrButton={isTaijiNativeApp()}
          canCreateSession={Boolean(activeProject)}
          onOpenDrawer={() => setDrawerOpen(true)}
          onToggleContextDrawer={() => setContextDrawerOpen((open) => !open)}
          onToggleInspector={() => setInspectorOpen((open) => !open)}
          onToggleModelPicker={toggleModelPicker}
          onNewSession={() => void handleNewSession(activeProject)}
          onScanQr={() => openNativeQrScanner()}
        />

        <MobileAppBanner
          status={mobileStatus}
          dismissed={installBannerDismissed}
          onDismiss={() => setInstallBannerDismissed(true)}
        />

        {error && (
          <div className="error-banner" data-testid="chat.error-banner" role="alert">
            <span>{error}</span>
            <button type="button" onClick={() => setError(null)} aria-label="Dismiss error">
              ✕
            </button>
          </div>
        )}

        <GraphPanel graph={contextPanel?.graph} forceOpen={graphOpen} />

        <ChatFeed
          turns={turns}
          inFlight={inFlight}
          running={running}
          workDir={chatOnly ? '' : activeProject || health?.work_dir || ''}
          modelLabel={contextPanel?.model_label || providerLabel}
          speakingTurnKey={speakingTurnKey}
          onSpeakTurn={(turnKey, text) => {
            if (ttsAudioRef.current) {
              ttsAudioRef.current.stop();
              ttsAudioRef.current = null;
            }
            if (speakingTurnKey === turnKey) {
              setSpeakingTurnKey(null);
              return;
            }
            if (!ttsEnabled) {
              setError('Text-to-speech is disabled in Settings → Audio.');
              return;
            }
            setError(null);
            setSpeakingTurnKey(turnKey);
            const controller = new AbortController();
            let activeUrl: string | null = null;
            let activeAudio: HTMLAudioElement | null = null;
            const cleanupAudio = () => {
              if (activeAudio) {
                activeAudio.pause();
                activeAudio.src = '';
                activeAudio = null;
              }
              if (activeUrl) {
                URL.revokeObjectURL(activeUrl);
                activeUrl = null;
              }
            };
            const stop = () => {
              controller.abort();
              cleanupAudio();
              if (typeof window !== 'undefined' && 'speechSynthesis' in window) {
                window.speechSynthesis.cancel();
              }
            };
            ttsAudioRef.current = { stop };

            const playBrowser = (script: string, signal: AbortSignal) =>
              new Promise<void>((resolve) => {
                if (signal.aborted) {
                  resolve();
                  return;
                }
                if (typeof window === 'undefined' || !('speechSynthesis' in window)) {
                  setError('Browser speech synthesis is not available.');
                  resolve();
                  return;
                }
                const utter = new SpeechSynthesisUtterance(script);
                if (ttsLanguage && ttsLanguage !== 'auto') utter.lang = ttsLanguage;
                utter.rate = Math.max(0.5, Math.min(2.5, ttsSpeed || 1.0));
                const done = () => {
                  signal.removeEventListener('abort', onAbort);
                  resolve();
                };
                const onAbort = () => {
                  window.speechSynthesis.cancel();
                  done();
                };
                signal.addEventListener('abort', onAbort, { once: true });
                utter.onend = done;
                utter.onerror = done;
                window.speechSynthesis.speak(utter);
              });

            const playBlob = (blob: Blob, signal: AbortSignal) =>
              new Promise<void>((resolve, reject) => {
                if (signal.aborted) {
                  resolve();
                  return;
                }
                cleanupAudio();
                activeUrl = URL.createObjectURL(blob);
                activeAudio = new Audio(activeUrl);
                const finish = (err?: unknown) => {
                  signal.removeEventListener('abort', onAbort);
                  cleanupAudio();
                  if (err) reject(err);
                  else resolve();
                };
                const onAbort = () => finish();
                signal.addEventListener('abort', onAbort, { once: true });
                activeAudio.onended = () => finish();
                activeAudio.onerror = () => finish(new Error('Audio playback failed.'));
                void activeAudio.play().catch((err) => {
                  if (signal.aborted) finish();
                  else finish(err);
                });
              });

            void (async () => {
              try {
                let backend = '';
                let sentences: string[] = [];
                try {
                  const prep = await api.getTTSScript(text, ttsLanguage, controller.signal);
                  backend = prep.backend;
                  sentences = prep.sentences;
                } catch {
                  sentences = splitSpokenSentences(toSpokenScript(text, ttsLanguage));
                }
                if (controller.signal.aborted) return;
                if (sentences.length === 0) {
                  setSpeakingTurnKey(null);
                  return;
                }
                if (backend === 'browser') {
                  await playBrowser(sentences.join(' '), controller.signal);
                  return;
                }
                await runTTSStreamQueue(sentences, controller.signal, {
                  synthesize: (sentence, sig) =>
                    api.speakTTS(sentence, { language: ttsLanguage, voice: ttsVoice, speed: ttsSpeed, signal: sig }),
                  playBlob,
                  playBrowser,
                });
              } catch (err) {
                if (!controller.signal.aborted) {
                  await playBrowser(toSpokenScript(text, ttsLanguage), controller.signal);
                  if (err instanceof Error && err.message && !controller.signal.aborted) {
                    setError(err.message);
                  }
                }
              } finally {
                if (!controller.signal.aborted) {
                  ttsAudioRef.current = null;
                  setSpeakingTurnKey(null);
                }
              }
            })();
          }}
          onQuickAction={(prompt) => void sendGoal(prompt)}
          onRedoTurn={(prompt) => void sendGoal(prompt)}
          onBranchTurn={() => {
            if (activeProject) void handleNewSession(activeProject);
          }}
          onEditUser={(text) => {
            setDraft(text);
            textareaRef.current?.focus();
          }}
        />

        <QueueBar
          items={queue}
          onPromote={() => {
            if (running || queue.length === 0) return;
            const [next, ...rest] = queue;
            setQueue(rest);
            void deliverGoal(next);
          }}
          onDrop={() => setQueue((prev) => prev.slice(1))}
        />

        {pendingQuestions.length > 0 ? (
          <div className="composer-wrap" data-testid="chat.input-bar">
            <div className="chat-stream-column">
              <ApprovalCard
                request={pendingQuestions[0]}
                onReply={(id, answers) => void handleReplyQuestion(id, answers)}
                onReject={(id) => void handleRejectQuestion(id)}
              />
            </div>
          </div>
        ) : (
          <Composer
            textareaRef={textareaRef}
            draft={draft}
            onDraftChange={setDraft}
            running={running}
            onSend={() => void sendGoal(draft)}
            onCancel={() => void handleCancel()}
            planMode={contextPanel?.interaction_mode === 'plan'}
            planReady={Boolean(contextPanel?.plan_ready)}
            onPlanHandoff={(command) => {
              const allowed = ['/plan on', '/plan approve', '/plan approve fresh', '/plan refine', '/plan exit'];
              if (allowed.includes(command)) void sendGoal(command);
            }}
            onOpenModelPicker={toggleModelPicker}
            modelLabel={contextPanel?.model_label || providerLabel}
            thinkingMode={contextPanel?.thinking_mode}
            providerLabel={contextPanel?.provider_label}
            corners={appearance.ui_corners}
            overlay={overlay}
            onOverlay={setOverlay}
            modelPicker={{
              provider: modelPickerProvider || contextPanel?.provider_label || providerLabel || '',
              currentModel: contextPanel?.model_label || '',
              models: modelPickerModels,
              query: modelPickerQuery,
              activeIndex: modelPickerActiveIndex,
              loading: modelPickerLoading,
              saving: modelPickerSaving,
              error: modelPickerError,
              onQueryChange: (value) => {
                setModelPickerQuery(value);
                setModelPickerActiveIndex(0);
              },
              onActiveIndexChange: setModelPickerActiveIndex,
              onSelect: (modelId) => void handleSelectModel(modelId),
              onClose: closeModelPicker,
            }}
            themes={themes}
            onPreviewTheme={(id) => applyTaijiTheme(id)}
            onPickTheme={(id) => {
              void (async () => {
                if (!activeProject || !activeSession) return;
                const settings = await api.getSettings(activeProject, activeSession);
                const draftSettings = webSettingsToDraft(settings, activeProject, activeSession, 'chat');
                await api.applySettings({ ...draftSettings, ui_theme: id });
                await refreshAppearance();
                setOverlay(null);
              })();
            }}
            thinkingChoices={thinkingChoices}
            onPickThinking={(id) => {
              void (async () => {
                if (!activeProject || !activeSession) return;
                const settings = await api.getSettings(activeProject, activeSession);
                const draftSettings = webSettingsToDraft(settings, activeProject, activeSession, 'chat');
                await api.applySettings({ ...draftSettings, chain_of_thought: id, thinking_level: id });
                await refreshAppearance();
                setOverlay(null);
              })();
            }}
            actorChoices={[
              ...(contextPanel?.agents ?? []).map((a) => a.id),
              ...(contextPanel?.available_skills ?? []).map((s) => s.name),
            ]}
            onPickActor={(label) => {
              setChips((prev) => [...prev, { id: `${label}-${prev.length}`, label }]);
              setDraft((prev) => (prev.endsWith('@') ? prev.slice(0, -1) : prev));
              setOverlay(null);
            }}
            onPalette={(action) => {
              if (action === 'model') {
                openModelPicker();
              } else if (action === 'thinking') setOverlay('thinking');
              else if (action === 'theme') setOverlay('theme');
              else if (action === 'actors' || action === 'skills') setOverlay('actor');
              else if (action === 'files') {
                setOverlay(null);
                document.getElementById('composer-image-input')?.click();
              }
              else if (action === 'git') {
                setOverlay(null);
                void sendGoal('Analyze the current git diff and summarize the changes.');
              } else if (action === 'graph') {
                setOverlay(null);
                setGraphOpen(true);
              } else if (action === 'clipboard') {
                void navigator.clipboard.readText().then((text) => {
                  if (text) setDraft((prev) => (prev ? `${prev}\n${text}` : text));
                }).catch(() => setError('Clipboard is not available.'));
                setOverlay(null);
              } else if (action === 'plan') {
                setOverlay(null);
                void sendGoal('/plan on');
              }
            }}
            images={images}
            onAddImages={(files) => {
              const next = Array.from(files)
                .filter((file) => file.type.startsWith('image/'))
                .map((file) => ({ id: `${file.name}-${file.size}-${Date.now()}`, name: file.name, url: URL.createObjectURL(file) }));
              setImages((prev) => [...prev, ...next]);
            }}
            onRemoveImage={(id) => setImages((prev) => prev.filter((img) => img.id !== id))}
            onOpenImage={setOpenImageId}
            chips={chips}
            onRemoveChip={(id) => {
              if (id === 'plan') {
                void sendGoal('/plan exit');
                return;
              }
              setChips((prev) => prev.filter((chip) => chip.id !== id));
            }}
            sttEnabled={sttEnabled}
            sttIndicatorMode={sttIndicatorMode}
            recording={recording}
            transcribing={transcribing}
            recordingSeconds={recordingSeconds}
            recordingLevels={recordingLevels}
            recordingSpeaking={recordingSpeaking}
            onToggleMic={() => {
              if (transcribing) return;
              const startBrowserSpeech = () => {
                const Ctor = (window as unknown as { SpeechRecognition?: new () => SpeechRec; webkitSpeechRecognition?: new () => SpeechRec }).SpeechRecognition
                  || (window as unknown as { webkitSpeechRecognition?: new () => SpeechRec }).webkitSpeechRecognition;
                if (!Ctor) {
                  setError('Speech recognition is not available in this browser.');
                  return;
                }
                const baseDraft = draft;
                sttBaseDraftRef.current = baseDraft;
                sttCancelRef.current = false;
                let latestTranscript = '';
                const rec = new Ctor();
                rec.lang = sttLanguage === 'auto' ? navigator.language : sttLanguage;
                rec.continuous = true;
                rec.interimResults = true;
                rec.onresult = (ev) => {
                  const results = ev.results;
                  if (!results) return;
                  const parts: string[] = [];
                  for (let i = 0; i < results.length; i += 1) {
                    const text = results[i]?.[0]?.transcript?.trim();
                    if (text) parts.push(text);
                  }
                  if (parts.length > 0) {
                    latestTranscript = parts.join(' ');
                    if (sttIndicatorMode === 'text') {
                      setDraft(mergeTranscript(baseDraft, latestTranscript));
                    }
                  }
                };
                rec.onend = () => {
                  stopAudioMeter();
                  if (!sttCancelRef.current && sttIndicatorMode === 'visual' && latestTranscript) {
                    setDraft(mergeTranscript(baseDraft, latestTranscript));
                  }
                  setRecording(false);
                };
                rec.onerror = () => {
                  stopAudioMeter();
                  setRecording(false);
                };
                recRef.current = rec;
                startRecordingTimer();
                setRecording(true);
                rec.start();
              };

              if (recording) {
                sttCancelRef.current = false;
                recRef.current?.stop();
                recRef.current = null;
                stopAudioMeter();
                setRecording(false);
                return;
              }

              const preferBrowser = sttActiveBackend === 'browser';
              if (preferBrowser) {
                startBrowserSpeech();
                return;
              }

              if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') {
                setError('Microphone capture is not available in this browser.');
                return;
              }

              const baseDraft = draft;
              sttBaseDraftRef.current = baseDraft;
              sttCancelRef.current = false;
              void navigator.mediaDevices.getUserMedia({ audio: true }).then((stream) => {
                const chunks: BlobPart[] = [];
                const recorder = new MediaRecorder(stream);
                const live = createLiveTranscriptionController({
                  baseText: baseDraft,
                  transcribe: async (audio) => {
                    const res = await api.transcribeSTT(audio, sttLanguage);
                    return res.text ?? '';
                  },
                  onText: (merged) => {
                    if (!sttCancelRef.current && (sttIndicatorMode === 'text' || !recRef.current)) {
                      setDraft(merged);
                    }
                  },
                  onError: (e) => {
                    if (!sttCancelRef.current) setError(e instanceof Error ? e.message : String(e));
                  },
                });
                recorder.ondataavailable = (ev) => {
                  if (ev.data.size === 0 || sttCancelRef.current) return;
                  chunks.push(ev.data);
                  const mime = recorder.mimeType || 'audio/webm';
                  if (sttIndicatorMode === 'text') {
                    void live.pushPartial(new Blob(chunks, { type: mime }));
                  }
                };
                recorder.onstop = () => {
                  stopAudioMeter();
                  stream.getTracks().forEach((track) => track.stop());
                  if (sttCancelRef.current) {
                    setDraft(baseDraft);
                    return;
                  }
                  const blob = new Blob(chunks, { type: recorder.mimeType || 'audio/webm' });
                  if (blob.size === 0) {
                    setError('No speech detected.');
                    return;
                  }
                  setTranscribing(true);
                  void live.finish(blob).finally(() => {
                    setTranscribing(false);
                  });
                };
                recRef.current = recorder;
                startAudioMeter(stream);
                setRecording(true);
                recorder.start(500);
              }).catch((err) => {
                stopAudioMeter();
                setError(err instanceof Error ? err.message : String(err));
              });
            }}
          />
        )}

        <StatusFooter
          workDir={chatOnly ? '' : activeProject || health?.work_dir || ''}
          hudLine={contextPanel?.hud_line ?? ''}
          connection={connection}
          questionActive={pendingQuestions.length > 0}
          running={running}
          queued={queue.length}
        />
      </main>

      <ContextPanel
        snapshot={contextPanel}
        connection={connection}
        selectedAgentId={selectedAgentId}
        liveAgents={liveAgentState}
        open={contextDrawerOpen}
        onClose={() => setContextDrawerOpen(false)}
        onSelectAgent={setSelectedAgentId}
        onAgentDoubleClick={(id) => {
          if (isAdmin) void openAgentTranscript(id);
        }}
        onCycleToolPermission={
          isAdmin && activeProject && activeSession
            ? (toolName, nextEffect) => {
                void api
                  .setToolPermission(activeProject, activeSession, toolName, nextEffect)
                  .then((snap) => setContextPanel(snap))
                  .catch((e) => setError(e instanceof Error ? e.message : String(e)));
              }
            : undefined
        }
        version={health?.version}
        uiBuild={health?.ui_build}
      />

      {accountOpen && auth?.auth_method === 'user' && (
        <AccountModal
          currentUsername={auth.username ?? ''}
          onClose={() => setAccountOpen(false)}
          onUpdated={(nextUsername) => {
            setAuth((prev) => (prev ? { ...prev, username: nextUsername } : prev));
          }}
        />
      )}

      {searchOpen && (
        <SearchModal
          activeSession={activeSession}
          onSelect={handleSelectSession}
          onClose={() => setSearchOpen(false)}
        />
      )}

      {settingsOpen && (
        <SettingsModal
          surface="personal"
          projectRoot={activeProject}
          sessionId={activeSession}
          isAdmin={isAdmin}
          effectivePolicy={auth?.effective_policy}
          onClose={() => setSettingsOpen(false)}
          onApplied={() => {
            void refreshContext();
            void refreshSidebar();
            void refreshAppearance();
          }}
        />
      )}

      {projectSettingsRoot && (
        <SettingsModal
          surface="project"
          projectRoot={projectSettingsRoot}
          sessionId={projectSettingsRoot === activeProject ? activeSession : ''}
          isAdmin={isAdmin}
          effectivePolicy={auth?.effective_policy}
          onClose={() => setProjectSettingsRoot(null)}
          onApplied={() => {
            void refreshContext();
            void refreshSidebar();
            void refreshAppearance();
          }}
        />
      )}

      <ChatInspectorDrawer
        open={inspectorOpen}
        projectRoot={activeProject}
        sessionId={activeSession}
        isAdmin={isAdmin}
        effectivePolicy={auth?.effective_policy}
        onClose={() => setInspectorOpen(false)}
        onApplied={() => {
          void refreshContext();
          void refreshSidebar();
          void refreshAppearance();
        }}
      />

      {adminOpen && isAdmin && (
        <AdminConsoleModal
          projectRoot={activeProject}
          sessionId={activeSession}
          onClose={() => setAdminOpen(false)}
          onApplied={() => {
            void refreshContext();
            void refreshSidebar();
            void refreshAppearance();
          }}
        />
      )}

      {menu ? (
        <SessionContextMenu
          menu={menu}
          onClose={() => setMenu(null)}
          onOpenSession={(projectRoot, sessionId) => handleSelectSession(projectRoot, sessionId)}
          onSessionSettings={(projectRoot, sessionId) => {
            handleSelectSession(projectRoot, sessionId);
            setInspectorOpen(true);
          }}
          onDeleteSession={(projectRoot, sessionId) => void handleDeleteSession(projectRoot, sessionId)}
          onNewSession={(projectRoot) => void handleNewSession(projectRoot)}
          onOpenFolder={(projectRoot) => {
            setActiveProject(projectRoot);
            void refreshSidebar(projectRoot);
          }}
          onProjectSettings={isAdmin ? (projectRoot) => setProjectSettingsRoot(projectRoot) : undefined}
          onRemoveProject={(projectRoot) => {
            void api.removeWorkspace(projectRoot).then((sb) => {
              setSidebar(sb);
              if (activeProject === projectRoot) {
                setActiveProject('');
                setActiveSession('');
              }
            }).catch((e) => setError(e instanceof Error ? e.message : String(e)));
          }}
        />
      ) : null}

      {openImageId ? (
        <div className="modal-backdrop" data-testid="composer.image-modal" onClick={() => setOpenImageId(null)}>
          <div className="image-modal" onClick={(e) => e.stopPropagation()}>
            <img src={images.find((img) => img.id === openImageId)?.url} alt="" />
          </div>
        </div>
      ) : null}

      {transcriptAgent && (
        <AgentTranscriptModal
          agentId={transcriptAgent}
          transcript={transcriptText}
          loading={transcriptLoading}
          onClose={() => setTranscriptAgent(null)}
        />
      )}
    </div>
    </AppearanceProvider>
  );
}
