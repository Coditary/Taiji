import { useEffect, useMemo, useRef } from 'react';
import type { ProviderModelOption } from '../types/protocol';
import { buildModelPickerItems, isCurrentModelOption } from '../lib/modelPicker';

export interface ModelPickerPopoverProps {
  provider: string;
  currentModel: string;
  models: ProviderModelOption[];
  query: string;
  activeIndex: number;
  loading: boolean;
  saving: boolean;
  error: string | null;
  onActiveIndexChange: (index: number) => void;
  onSelect: (modelId: string) => void;
  onClose: () => void;
}

export function ModelPickerPopover({
  provider,
  currentModel,
  models,
  query,
  activeIndex,
  loading,
  saving,
  error,
  onActiveIndexChange,
  onSelect,
  onClose,
}: ModelPickerPopoverProps) {
  const listRef = useRef<HTMLDivElement | null>(null);
  const items = useMemo(() => buildModelPickerItems(models, query), [models, query]);
  const clampedActive = items.length > 0 ? Math.min(Math.max(0, activeIndex), items.length - 1) : 0;

  // Detect duplicate display labels so we only show raw IDs when needed for disambiguation
  const labelCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const item of items) {
      if (!item.isCustom) {
        counts.set(item.label, (counts.get(item.label) ?? 0) + 1);
      }
    }
    return counts;
  }, [items]);

  useEffect(() => {
    const listEl = listRef.current;
    if (!listEl) return;
    const row = listEl.querySelector<HTMLElement>(`[data-model-idx="${clampedActive}"]`);
    row?.scrollIntoView({ block: 'nearest' });
  }, [clampedActive, items.length]);

  const countLabel = items.length > 0 ? `${clampedActive + 1}/${items.length}` : '0';

  return (
    <div
      className="composer-overlay composer-model-picker"
      data-testid="composer.model-picker"
      role="region"
      aria-label="Models"
    >
      <div className="composer-model-picker-header">
        <div className="composer-model-picker-title-group">
          <span className="composer-model-picker-title">Models</span>
          {provider ? (
            <span className="composer-model-picker-provider">· {provider}</span>
          ) : null}
        </div>
        <div className="composer-model-picker-meta">
          {!loading && items.length > 0 ? (
            <span className="composer-model-picker-count">{countLabel}</span>
          ) : null}
          <button
            type="button"
            className="composer-model-picker-close"
            onClick={onClose}
            aria-label="Close model picker"
          >
            ✕
          </button>
        </div>
      </div>

      {error ? <div className="composer-model-picker-error">{error}</div> : null}

      <div
        ref={listRef}
        className="composer-model-picker-list"
        role="listbox"
        aria-label="Models"
      >
        {loading && items.length === 0 ? (
          <div className="composer-model-picker-empty">Loading models…</div>
        ) : items.length === 0 ? (
          <div className="composer-model-picker-empty">
            No models listed — type a model name below
          </div>
        ) : (
          items.map((item, idx) => {
            const isCurrent = isCurrentModelOption(item, currentModel);
            const isHighlighted = idx === clampedActive;
            const showRawId =
              !item.isCustom &&
              (labelCounts.get(item.label) ?? 0) > 1 &&
              item.rawId !== item.label;
            return (
              <button
                key={item.isCustom ? `__custom__:${item.id}` : item.id}
                type="button"
                role="option"
                data-model-idx={idx}
                aria-selected={isCurrent}
                disabled={saving}
                title={item.rawId}
                className={`composer-model-picker-item${isCurrent ? ' is-current' : ''}${
                  isHighlighted ? ' is-highlighted' : ''
                }${item.isCustom ? ' is-custom' : ''}`}
                onMouseDown={(e) => e.preventDefault()}
                onMouseEnter={() => onActiveIndexChange(idx)}
                onClick={() => onSelect(item.id)}
              >
                <span className="composer-model-picker-item-name">
                  {item.isCustom ? `Use "${item.label}"` : item.label}
                </span>
                {showRawId ? (
                  <span className="composer-model-picker-item-id">{item.rawId}</span>
                ) : null}
                {item.isCustom ? (
                  <span className="composer-model-picker-badge">custom</span>
                ) : null}
                {isCurrent ? <span className="composer-model-picker-check">✓</span> : null}
              </button>
            );
          })
        )}
      </div>
    </div>
  );
}
