import { useMemo, type RefObject } from 'react';
import type { ProviderModelOption } from '../types/protocol';
import { formatRecordingTime } from '../lib/audioLevel';
import { buildModelPickerItems } from '../lib/modelPicker';
import { ModelPickerPopover } from './ModelPickerPopover';

export type ComposerOverlay = 'model' | 'palette' | 'thinking' | 'theme' | 'actor' | null;

export interface ComposerImage {
  id: string;
  name: string;
  url: string;
}

export interface ComposerChip {
  id: string;
  label: string;
}

export interface ComposerModelPickerState {
  provider: string;
  currentModel: string;
  models: ProviderModelOption[];
  query: string;
  activeIndex: number;
  loading: boolean;
  saving: boolean;
  error: string | null;
  onQueryChange: (value: string) => void;
  onActiveIndexChange: (index: number) => void;
  onSelect: (modelId: string) => void;
  onClose: () => void;
}

interface ComposerProps {
  textareaRef: RefObject<HTMLTextAreaElement | null>;
  draft: string;
  onDraftChange: (value: string) => void;
  running: boolean;
  onSend: () => void;
  onCancel: () => void;
  onOpenModelPicker: () => void;
  modelLabel?: string;
  thinkingMode?: string;
  providerLabel?: string;
  corners?: string;
  overlay: ComposerOverlay;
  onOverlay: (next: ComposerOverlay) => void;
  modelPicker?: ComposerModelPickerState;
  themes: string[];
  onPreviewTheme: (id: string) => void;
  onPickTheme: (id: string) => void;
  thinkingChoices: string[];
  onPickThinking: (id: string) => void;
  actorChoices: string[];
  onPickActor: (label: string) => void;
  onPalette: (action: string) => void;
  images: ComposerImage[];
  onAddImages: (files: FileList) => void;
  onRemoveImage: (id: string) => void;
  onOpenImage: (id: string) => void;
  chips: ComposerChip[];
  onRemoveChip: (id: string) => void;
  sttEnabled: boolean;
  sttIndicatorMode?: 'visual' | 'text';
  recording: boolean;
  transcribing?: boolean;
  recordingSeconds?: number;
  recordingLevels?: number[];
  recordingSpeaking?: boolean;
  onToggleMic: () => void;
}

const PALETTE = [
  ['model', 'Model'],
  ['thinking', 'Thinking'],
  ['theme', 'Color themes'],
  ['actors', 'Actors'],
  ['skills', 'Skills'],
  ['git', 'Git diff'],
  ['graph', 'Guided graph'],
  ['clipboard', 'Clipboard'],
  ['files', 'Files'],
] as const;

export function Composer({
  textareaRef,
  draft,
  onDraftChange,
  running,
  onSend,
  onCancel,
  onOpenModelPicker,
  modelLabel,
  thinkingMode,
  providerLabel,
  overlay,
  onOverlay,
  modelPicker,
  themes,
  onPreviewTheme,
  onPickTheme,
  thinkingChoices,
  onPickThinking,
  actorChoices,
  onPickActor,
  onPalette,
  images,
  onAddImages,
  onRemoveImage,
  onOpenImage,
  chips,
  onRemoveChip,
  sttEnabled,
  sttIndicatorMode = 'visual',
  recording,
  transcribing = false,
  recordingSeconds = 0,
  recordingLevels = [0, 0, 0, 0, 0],
  recordingSpeaking = false,
  onToggleMic,
}: ComposerProps) {
  const isModelPicker = overlay === 'model' && modelPicker != null;
  const modelItems = useMemo(
    () => (isModelPicker ? buildModelPickerItems(modelPicker.models, modelPicker.query) : []),
    [isModelPicker, modelPicker?.models, modelPicker?.query],
  );
  const clampedModelIndex =
    modelItems.length > 0
      ? Math.min(Math.max(0, modelPicker?.activeIndex ?? 0), modelItems.length - 1)
      : 0;
  const activeModelChoice = isModelPicker
    ? modelItems[clampedModelIndex]?.id || modelPicker.query.trim()
    : '';

  const list =
    overlay === 'theme'
      ? themes
      : overlay === 'thinking'
        ? thinkingChoices
        : overlay === 'actor'
          ? actorChoices
          : [];

  const isMultiline = !isModelPicker && draft.includes('\n');
  const lineCount = isModelPicker ? 1 : Math.min(5, Math.max(1, draft.split('\n').length));
  const isVisualRecording = recording && sttIndicatorMode === 'visual' && !isModelPicker;
  const compactLevels = recordingLevels.slice(-5);

  return (
    <div className="composer-wrap" data-testid="chat.input-bar">
      <div className="chat-stream-column composer-slot" data-testid="composer">
      {isModelPicker ? (
        <ModelPickerPopover
          provider={modelPicker.provider}
          currentModel={modelPicker.currentModel}
          models={modelPicker.models}
          query={modelPicker.query}
          activeIndex={clampedModelIndex}
          loading={modelPicker.loading}
          saving={modelPicker.saving}
          error={modelPicker.error}
          onActiveIndexChange={modelPicker.onActiveIndexChange}
          onSelect={modelPicker.onSelect}
          onClose={modelPicker.onClose}
        />
      ) : null}
      {overlay === 'palette' ? (
        <div className="composer-overlay" data-testid="composer.palette">
          <div className="composer-overlay-title">Composer</div>
          {PALETTE.map(([id, label]) => (
            <button key={id} type="button" className="composer-overlay-row" onClick={() => onPalette(id)}>
              {label}
            </button>
          ))}
        </div>
      ) : null}
      {overlay && overlay !== 'palette' && overlay !== 'model' ? (
        <div
          className="composer-overlay"
          data-testid={overlay === 'theme' ? 'composer.theme-picker' : overlay === 'actor' ? 'composer.actor-picker' : undefined}
        >
          <div className="composer-overlay-title">
            {overlay === 'theme' ? 'Color themes' : overlay === 'thinking' ? 'Thinking' : 'Context'}
          </div>
          {list.map((item) => (
            <button
              key={item}
              type="button"
              className="composer-overlay-row"
              onMouseEnter={() => overlay === 'theme' && onPreviewTheme(item)}
              onClick={() => {
                if (overlay === 'theme') onPickTheme(item);
                else if (overlay === 'thinking') onPickThinking(item);
                else onPickActor(item);
              }}
            >
              {item || '(default)'}
            </button>
          ))}
        </div>
      ) : null}
      {images.length > 0 ? (
        <div className="composer-images">
          {images.map((img) => (
            <div key={img.id} className="composer-image">
              <button type="button" onClick={() => onOpenImage(img.id)}>
                <img src={img.url} alt={img.name} />
              </button>
              <span>{img.name}</span>
              <button type="button" aria-label="Remove image" onClick={() => onRemoveImage(img.id)}>×</button>
            </div>
          ))}
        </div>
      ) : null}
      {chips.length > 0 ? (
        <div className="composer-chips">
          {chips.map((chip) => (
            <span key={chip.id} className="composer-chip">
              {chip.label}
              <button type="button" aria-label="Remove" onClick={() => onRemoveChip(chip.id)}>×</button>
            </span>
          ))}
        </div>
      ) : null}
      <div
        className={`composer-frame${isModelPicker ? ' is-picking-model' : ''}${isMultiline ? ' is-multiline' : ''}${recording ? ' is-recording' : ''}${recording && recordingSpeaking ? ' is-speaking' : ''}${isVisualRecording ? ' is-visual-recording' : ''}`}
      >
        {recording && !isModelPicker ? (
          <div className={`composer-rec-badge${recordingSpeaking ? ' is-speaking' : ''}`} aria-live="polite">
            <span className="composer-rec-dot" aria-hidden>●</span>
            <span className="composer-rec-label">REC</span>
            <span className="composer-rec-time" data-testid="composer.speech-timer">
              {formatRecordingTime(recordingSeconds)}
            </span>
          </div>
        ) : null}
        {isVisualRecording ? (
          <div className="composer-waveform-view" data-testid="composer.speech-meter" aria-label="Voice recording active">
            {recordingLevels.map((lvl, idx) => {
              const pct = Math.round(14 + Math.min(1, Math.max(0, lvl)) * 86);
              const tone = lvl >= 0.45 ? 'is-high' : lvl >= 0.16 ? 'is-mid' : '';
              return (
                <span
                  key={idx}
                  className={`composer-waveform-bar${tone ? ` ${tone}` : ''}`}
                  style={{ height: `${pct}%` }}
                />
              );
            })}
          </div>
        ) : (
        <div className="composer-box">
          <textarea
            ref={textareaRef}
            className="composer-textarea"
            data-testid="composer.prompt.input"
            rows={lineCount}
            placeholder={isModelPicker ? 'Filter or enter model name...' : 'Write a message…'}
            value={isModelPicker ? modelPicker.query : draft}
            onChange={(e) => {
              if (isModelPicker) {
                modelPicker.onQueryChange(e.target.value.replace(/[\r\n]+/g, ' '));
                return;
              }
              onDraftChange(e.target.value);
              if (e.target.value.endsWith('@')) onOverlay('actor');
            }}
            onPaste={(e) => {
              if (isModelPicker) return;
              const files = e.clipboardData?.files;
              if (files && files.length > 0 && Array.from(files).some((f) => f.type.startsWith('image/'))) {
                e.preventDefault();
                onAddImages(files);
              }
            }}
            onKeyDown={(e) => {
              if (isModelPicker) {
                if (e.key === 'Escape') {
                  e.preventDefault();
                  modelPicker.onClose();
                  return;
                }
                if (e.key === 'ArrowDown') {
                  e.preventDefault();
                  modelPicker.onActiveIndexChange(
                    Math.min(clampedModelIndex + 1, Math.max(0, modelItems.length - 1)),
                  );
                  return;
                }
                if (e.key === 'ArrowUp') {
                  e.preventDefault();
                  modelPicker.onActiveIndexChange(Math.max(0, clampedModelIndex - 1));
                  return;
                }
                if (e.key === 'PageDown') {
                  e.preventDefault();
                  modelPicker.onActiveIndexChange(
                    Math.min(clampedModelIndex + 5, Math.max(0, modelItems.length - 1)),
                  );
                  return;
                }
                if (e.key === 'PageUp') {
                  e.preventDefault();
                  modelPicker.onActiveIndexChange(Math.max(0, clampedModelIndex - 5));
                  return;
                }
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  if (activeModelChoice && !modelPicker.saving) {
                    modelPicker.onSelect(activeModelChoice);
                  }
                  return;
                }
                return;
              }
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                onSend();
              }
            }}
          />
          <input
            type="file"
            accept="image/*"
            multiple
            hidden
            id="composer-image-input"
            onChange={(e) => {
              if (e.target.files) onAddImages(e.target.files);
              e.target.value = '';
            }}
          />
        </div>
        )}
        <div className="composer-toolbar">
          <div className="composer-toolbar-left">
            <button
              type="button"
              className={`composer-plus-btn${overlay === 'palette' ? ' is-open' : ''}`}
              data-testid="composer.prompt.plus"
              aria-label="Composer menu"
              onClick={() => onOverlay(overlay === 'palette' ? null : 'palette')}
            >
              {overlay === 'palette' ? '×' : '+'}
            </button>
            <button
              type="button"
              className="composer-model-trigger"
              data-testid="composer.model-trigger"
              aria-expanded={isModelPicker}
              onClick={onOpenModelPicker}
            >
              <span className="composer-model-icon" aria-hidden>◈</span>
              <span className="composer-model-name">{modelLabel || 'model'}</span>
              {thinkingMode ? <span className="composer-model-thinking"> · {thinkingMode}</span> : null}
              {providerLabel ? <span className="composer-model-provider"> · {providerLabel}</span> : null}
              <span className="composer-model-caret" aria-hidden>▾</span>
            </button>
          </div>
          <div className="composer-toolbar-right">
            {sttEnabled && recording && !isVisualRecording && !isModelPicker ? (
              <div
                className={`composer-mic-meter${recordingSpeaking ? ' is-speaking' : ''}`}
                aria-label="Voice recording active"
              >
                <span className="composer-mic-bars" data-testid="composer.speech-meter" aria-hidden>
                  {compactLevels.map((lvl, idx) => (
                    <span
                      key={idx}
                      className="composer-mic-bar"
                      style={{ height: `${Math.round(22 + Math.min(1, Math.max(0, lvl)) * 78)}%` }}
                    />
                  ))}
                </span>
              </div>
            ) : null}
            {sttEnabled && !isModelPicker ? (
              <button
                type="button"
                className={`composer-mic-btn${recording ? ' is-recording' : ''}${transcribing ? ' is-transcribing' : ''}`}
                data-testid="composer.speech-mic"
                title={transcribing ? 'Transcribing' : recording ? 'Stop recording' : 'Voice input'}
                disabled={transcribing}
                onClick={onToggleMic}
              >
                {transcribing ? '…' : '🎤'}
              </button>
            ) : null}
            {isModelPicker ? (
              <button
                type="button"
                className="composer-submit-btn"
                data-testid="composer.submit"
                title="Select model (Enter)"
                disabled={!activeModelChoice || modelPicker.saving}
                onClick={() => {
                  if (activeModelChoice && !modelPicker.saving) {
                    modelPicker.onSelect(activeModelChoice);
                  }
                }}
              >
                Select ⏎
              </button>
            ) : running ? (
              <button type="button" className="composer-submit-btn is-stop" data-testid="composer.submit" title="Stop (Esc)" onClick={onCancel}>
                ■ Stop
              </button>
            ) : (
              <button
                type="button"
                className="composer-submit-btn"
                data-testid="composer.submit"
                title="Send (Enter)"
                disabled={!draft.trim()}
                onClick={onSend}
              >
                Send ⏎
              </button>
            )}
          </div>
        </div>
      </div>
      </div>
    </div>
  );
}
