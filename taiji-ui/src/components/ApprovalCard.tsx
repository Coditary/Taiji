import { useEffect, useRef, useState } from 'react';
import { isPermissionRequest, type QuestionRequest } from '../types/protocol';

interface ApprovalCardProps {
  request: QuestionRequest;
  onReply: (requestId: string, answers: string[][]) => void;
  onReject: (requestId: string) => void;
}

export function ApprovalCard({ request, onReply, onReject }: ApprovalCardProps) {
  const [customMode, setCustomMode] = useState(false);
  const [customText, setCustomText] = useState('');
  const [selected, setSelected] = useState<string[]>([]);
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const isPerm = isPermissionRequest(request);
  const q = (request.questions ?? [])[0];

  useEffect(() => {
    if (customMode) inputRef.current?.focus();
  }, [customMode]);

  if (!q) return null;

  if (isPerm) {
    const rows = [
      { id: 'allow', label: 'Allow' },
      { id: 'allow_always', label: 'Allow always' },
      { id: 'deny', label: 'Deny' },
      { id: 'deny_always', label: 'Deny always' },
    ];
    return (
      <fieldset className="ask-frame" role="alertdialog" aria-label="Tool permission">
        <legend>Permission</legend>
        <div className="ask-q">{q.question}</div>
        <div className="ask-list">
          {rows.map((row, index) => (
            <button
              key={row.id}
              type="button"
              className={`ask-row ${active === index ? 'is-active' : ''}`}
              onMouseEnter={() => setActive(index)}
              onClick={() => onReply(request.id, [[row.id]])}
            >
              <span className="ask-row-label">{row.label}</span>
            </button>
          ))}
        </div>
      </fieldset>
    );
  }

  const options = q.options ?? [];
  const allowCustom = q.custom !== false;
  const rows = [
    ...options.map((opt) => ({ kind: 'option' as const, label: opt.label, description: opt.description })),
    ...(allowCustom ? [{ kind: 'custom' as const, label: 'Custom answer', description: '' }] : []),
  ];

  const choose = (index: number) => {
    const row = rows[index];
    if (!row) return;
    if (row.kind === 'custom') {
      setCustomMode(true);
      return;
    }
    if (q.multiple) {
      setSelected((prev) =>
        prev.includes(row.label) ? prev.filter((x) => x !== row.label) : [...prev, row.label],
      );
      return;
    }
    onReply(request.id, [[row.label]]);
  };

  const applyCustom = () => {
    const text = customText.trim();
    if (!text) return;
    onReply(request.id, [[text]]);
  };

  const applyMultiple = () => {
    if (selected.length === 0) return;
    onReply(request.id, [selected]);
  };

  if (customMode) {
    return (
      <fieldset
        className="ask-frame"
        role="dialog"
        aria-label="Custom answer"
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            e.preventDefault();
            setCustomMode(false);
            setCustomText('');
          }
        }}
      >
        <legend>{(q.header || 'Question') + ' — Custom answer'}</legend>
        <div className="ask-q is-dim">{q.question}</div>
        <label className="ask-custom-line">
          <span aria-hidden>&gt;</span>
          <input
            ref={inputRef}
            value={customText}
            onChange={(e) => setCustomText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                applyCustom();
              }
            }}
          />
        </label>
      </fieldset>
    );
  }

  return (
    <fieldset
      className="ask-frame"
      role="dialog"
      aria-label={q.header || 'Question'}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          onReject(request.id);
        }
        if (e.key === 'ArrowDown') {
          e.preventDefault();
          setActive((i) => Math.min(rows.length - 1, i + 1));
        }
        if (e.key === 'ArrowUp') {
          e.preventDefault();
          setActive((i) => Math.max(0, i - 1));
        }
        if (e.key === 'Enter') {
          e.preventDefault();
          if (q.multiple && selected.length > 0 && rows[active]?.kind !== 'custom') {
            applyMultiple();
            return;
          }
          choose(active);
        }
      }}
    >
      <legend>{q.header || 'Question'}</legend>
      <div className="ask-q">{q.question}</div>
      <div className="ask-list">
        {rows.map((row, index) => (
          <button
            key={`${row.kind}-${row.label}`}
            type="button"
            className={`ask-row ${active === index ? 'is-active' : ''} ${
              row.kind === 'option' && selected.includes(row.label) ? 'is-picked' : ''
            }`}
            onMouseEnter={() => setActive(index)}
            onClick={() => choose(index)}
          >
            <span className="ask-row-label">{row.label}</span>
            {row.description ? <span className="ask-row-desc">{row.description}</span> : null}
          </button>
        ))}
      </div>
    </fieldset>
  );
}