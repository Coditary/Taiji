import { useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../lib/api';
import type { GlobalSearchHit } from '../types/protocol';

interface SearchModalProps {
  activeSession: string;
  initialQuery?: string;
  initialHits?: GlobalSearchHit[];
  onSelect: (projectRoot: string, sessionId: string) => void;
  onClose: () => void;
}

const FILTER_CHIPS: Array<{ token: string; label: string }> = [
  { token: 'f:', label: 'f:folder' },
  { token: 'p:', label: 'p:project' },
  { token: 'is:active', label: 'is:active' },
  { token: 't:today', label: 't:today' },
  { token: 't:7d', label: 't:7d' },
  { token: 'm:', label: 'm:model' },
];

function extractFreeKeywords(query: string): string[] {
  const out: string[] = [];
  for (const tok of query.split(/\s+/)) {
    if (!tok) continue;
    const lower = tok.toLowerCase();
    if (
      lower.startsWith('p:') ||
      lower.startsWith('f:') ||
      lower.startsWith('m:') ||
      lower.startsWith('t:') ||
      lower === 'is:active' ||
      lower === 'is:chat' ||
      lower === 'is:chats' ||
      lower === 'c:'
    ) {
      continue;
    }
    out.push(lower);
  }
  return out;
}

function formatRelativeTime(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return 'now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

function domainBadge(hit: GlobalSearchHit): string {
  if (hit.domain === 'chats') return '[CHATS]';
  if (hit.domain === 'projects') return `[Project: ${hit.group_name || 'Project'}]`;
  return `[${hit.group_name || 'Folder'}]`;
}

export function HighlightText({ text, keywords }: { text: string; keywords: string[] }) {
  if (!text || keywords.length === 0) return <>{text}</>;
  const lower = text.toLowerCase();
  const mask = new Array<boolean>(text.length).fill(false);
  let matchedAny = false;
  for (const kw of keywords) {
    if (!kw) continue;
    let idx = 0;
    while ((idx = lower.indexOf(kw, idx)) !== -1) {
      matchedAny = true;
      for (let k = idx; k < Math.min(text.length, idx + kw.length); k++) {
        mask[k] = true;
      }
      idx += kw.length;
    }
  }
  if (!matchedAny && keywords.length === 1) {
    const kw = keywords[0];
    let ti = 0;
    const positions: number[] = [];
    let ok = true;
    for (const ch of kw) {
      const found = lower.indexOf(ch, ti);
      if (found < 0) {
        ok = false;
        break;
      }
      positions.push(found);
      ti = found + 1;
    }
    if (ok) {
      for (const pos of positions) mask[pos] = true;
    }
  }

  const parts: Array<{ text: string; hl: boolean }> = [];
  let i = 0;
  while (i < text.length) {
    const hl = mask[i];
    let j = i + 1;
    while (j < text.length && mask[j] === hl) j++;
    parts.push({ text: text.slice(i, j), hl });
    i = j;
  }
  return (
    <>
      {parts.map((p, idx) =>
        p.hl ? (
          <mark key={idx} className="search-hl">
            {p.text}
          </mark>
        ) : (
          <span key={idx}>{p.text}</span>
        ),
      )}
    </>
  );
}

export function SearchModal({
  activeSession,
  initialQuery = '',
  initialHits,
  onSelect,
  onClose,
}: SearchModalProps) {
  const [query, setQuery] = useState(initialQuery);
  const [hits, setHits] = useState<GlobalSearchHit[]>(initialHits ?? []);
  const [selected, setSelected] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const activeItemRef = useRef<HTMLButtonElement | null>(null);

  const keywords = useMemo(() => extractFreeKeywords(query), [query]);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  useEffect(() => {
    if (initialHits && query === initialQuery) {
      return;
    }
    let cancelled = false;
    const delay = query.trim() === '' ? 0 : 90;
    const timer = window.setTimeout(() => {
      setLoading(true);
      setError(null);
      void api
        .search(query, activeSession, 40)
        .then((res) => {
          if (cancelled) return;
          setHits(res.hits ?? []);
          setSelected(0);
        })
        .catch((err) => {
          if (cancelled) return;
          setError(err instanceof Error ? err.message : String(err));
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }, delay);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, activeSession, initialHits, initialQuery]);

  useEffect(() => {
    activeItemRef.current?.scrollIntoView({ block: 'nearest' });
  }, [selected]);

  const toggleChip = (token: string) => {
    const lowerQ = query.toLowerCase();
    const lowerTok = token.toLowerCase();
    if (!token.endsWith(':') && lowerQ.includes(lowerTok)) {
      const next = query
        .replace(new RegExp(token.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'ig'), '')
        .replace(/\s+/g, ' ')
        .trim();
      setQuery(next);
    } else {
      const sep = query.length > 0 && !query.endsWith(' ') ? ' ' : '';
      setQuery(`${query}${sep}${token}`);
    }
    inputRef.current?.focus();
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }
    if (e.key === 'ArrowDown' || (e.ctrlKey && e.key.toLowerCase() === 'n')) {
      e.preventDefault();
      if (hits.length > 0) setSelected((cur) => Math.min(hits.length - 1, cur + 1));
      return;
    }
    if (e.key === 'ArrowUp' || (e.ctrlKey && e.key.toLowerCase() === 'p')) {
      e.preventDefault();
      if (hits.length > 0) setSelected((cur) => Math.max(0, cur - 1));
      return;
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      const hit = hits[selected];
      if (hit) {
        onSelect(hit.project_root, hit.session_id);
        onClose();
      }
    }
  };

  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className="search-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Search chats and messages"
        data-testid="search.modal"
        onKeyDown={handleKeyDown}
      >
        <div className="search-modal-input-row">
          <svg
            className="search-modal-icon"
            viewBox="0 0 16 16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <circle cx="7" cy="7" r="4.5" />
            <path d="M10.5 10.5 14 14" />
          </svg>
          <input
            ref={inputRef}
            type="text"
            className="search-modal-input"
            data-testid="search.modal.input"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search chats, folders, projects & messages…"
          />
          {query && (
            <button
              type="button"
              className="sb-icon-btn"
              title="Clear search"
              aria-label="Clear search"
              onClick={() => {
                setQuery('');
                inputRef.current?.focus();
              }}
            >
              ×
            </button>
          )}
          <kbd className="search-kbd">Esc</kbd>
        </div>

        <div className="search-filter-chips">
          {FILTER_CHIPS.map((chip) => {
            const active = query.toLowerCase().includes(chip.token.toLowerCase());
            return (
              <button
                key={chip.token}
                type="button"
                className={`search-chip ${active ? 'is-active' : ''}`}
                onClick={() => toggleChip(chip.token)}
              >
                {chip.label}
              </button>
            );
          })}
        </div>

        <div className="search-results" data-testid="search.modal.results">
          {error ? (
            <div className="search-empty is-error">{error}</div>
          ) : loading && hits.length === 0 ? (
            <div className="search-empty">Searching…</div>
          ) : hits.length === 0 ? (
            <div className="search-empty">No matching chats or messages.</div>
          ) : (
            hits.map((hit, idx) => {
              const isSelected = idx === selected;
              return (
                <button
                  key={`${hit.project_root}:${hit.session_id}`}
                  ref={isSelected ? activeItemRef : null}
                  type="button"
                  className={`search-hit ${isSelected ? 'is-selected' : ''}`}
                  data-testid={`search.modal.result.${idx}`}
                  onMouseEnter={() => setSelected(idx)}
                  onClick={() => {
                    onSelect(hit.project_root, hit.session_id);
                    onClose();
                  }}
                >
                  <div className="search-hit-top">
                    <span className="search-hit-badge">{domainBadge(hit)}</span>
                    <span className="search-hit-title">
                      <HighlightText text={hit.session_name} keywords={keywords} />
                    </span>
                    {(hit.model || hit.provider) && (
                      <span className="search-hit-model">{hit.model || hit.provider}</span>
                    )}
                    <span className="search-hit-age">{formatRelativeTime(hit.updated_at)}</span>
                  </div>
                  <div className="search-hit-sub">
                    {hit.snippet ? (
                      <>
                        {hit.role ? (
                          <span className="search-hit-role">
                            {hit.role === 'assistant' ? 'AI: ' : 'You: '}
                          </span>
                        ) : null}
                        <HighlightText text={hit.snippet} keywords={keywords} />
                      </>
                    ) : (
                      <span className="search-hit-path">
                        {hit.domain === 'chats' ? 'Standalone chat' : hit.project_root}
                      </span>
                    )}
                  </div>
                </button>
              );
            })
          )}
        </div>

        <div className="search-modal-footer">
          <span>↑↓ Navigate · Enter Open · Esc Close</span>
          <span>
            {hits.length} {hits.length === 1 ? 'result' : 'results'}
          </span>
        </div>
      </div>
    </div>
  );
}
