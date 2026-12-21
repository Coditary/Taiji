// XSS-safe lightweight Markdown renderer & unified diff parser.
// Designed with the same interface as the planned Rust/WASM renderer so WASM can drop in seamlessly.

export interface DiffLine {
  kind: 'ctx' | 'add' | 'del' | 'meta';
  text: string;
}

export interface ParsedDiff {
  additions: number;
  deletions: number;
  lines: DiffLine[];
}

export function parseUnifiedDiff(diff: string): ParsedDiff {
  const rawLines = diff.split('\n');
  let additions = 0;
  let deletions = 0;
  const lines: DiffLine[] = [];

  for (const line of rawLines) {
    if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('@@') || line.startsWith('diff ')) {
      lines.push({ kind: 'meta', text: line });
    } else if (line.startsWith('+')) {
      additions++;
      lines.push({ kind: 'add', text: line });
    } else if (line.startsWith('-')) {
      deletions++;
      lines.push({ kind: 'del', text: line });
    } else {
      lines.push({ kind: 'ctx', text: line });
    }
  }

  return { additions, deletions, lines };
}

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function sanitizeUrl(url: string): string {
  const trimmed = url.trim();
  if (/^(https?:|mailto:|\/|#)/i.test(trimmed)) {
    return escapeHtml(trimmed);
  }
  return '#';
}

function renderInline(text: string): string {
  // Split out inline code spans first so markdown inside backticks is untouched.
  const parts = text.split(/(`[^`]+`)/g);
  return parts
    .map((part, idx) => {
      if (idx % 2 === 1) {
        return `<code class="md-inline-code">${escapeHtml(part.slice(1, -1))}</code>`;
      }
      let s = escapeHtml(part);
      // Links [label](url)
      s = s.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_m, label: string, url: string) => {
        return `<a href="${sanitizeUrl(url)}" target="_blank" rel="noopener noreferrer">${label}</a>`;
      });
      // Bold **text**
      s = s.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
      // Italic *text*
      s = s.replace(/(^|[^*])\*([^*]+)\*/g, '$1<em>$2</em>');
      // Strikethrough ~~text~~
      s = s.replace(/~~([^~]+)~~/g, '<del>$1</del>');
      return s;
    })
    .join('');
}

export function renderMarkdown(input: string): string {
  if (!input) return '';
  const lines = input.replace(/\r\n/g, '\n').split('\n');
  const out: string[] = [];
  let inCode = false;
  let codeLang = '';
  let codeLines: string[] = [];
  let inList: 'ul' | 'ol' | null = null;

  const closeList = () => {
    if (inList) {
      out.push(`</${inList}>`);
      inList = null;
    }
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];

    if (line.trimStart().startsWith('```')) {
      if (!inCode) {
        closeList();
        inCode = true;
        codeLang = line.trimStart().slice(3).trim();
        codeLines = [];
      } else {
        const langLabel = codeLang ? `<div class="md-code-lang">${escapeHtml(codeLang)}</div>` : '';
        out.push(
          `<div class="md-code-block">${langLabel}<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre></div>`,
        );
        inCode = false;
        codeLang = '';
        codeLines = [];
      }
      continue;
    }

    if (inCode) {
      codeLines.push(line);
      continue;
    }

    const heading = line.match(/^(#{1,4})\s+(.*)$/);
    if (heading) {
      closeList();
      const lvl = heading[1].length;
      out.push(`<h${lvl} class="md-h${lvl}">${renderInline(heading[2])}</h${lvl}>`);
      continue;
    }

    if (/^---+$/.test(line.trim())) {
      closeList();
      out.push('<hr class="md-hr" />');
      continue;
    }

    const bq = line.match(/^>\s?(.*)$/);
    if (bq) {
      closeList();
      const quoteLines: string[] = [bq[1]];
      while (i + 1 < lines.length) {
        const next = lines[i + 1].match(/^>\s?(.*)$/);
        if (!next) break;
        i += 1;
        quoteLines.push(next[1]);
      }
      const body = quoteLines.map((l) => renderInline(l)).join('<br />');
      const joined = quoteLines.join(' ');
      const quoteClass =
        /subagent|sub-agent|hat geschrieben/i.test(joined)
          ? 'md-quote md-quote-subagent'
          : 'md-quote';
      out.push(`<blockquote class="${quoteClass}">${body}</blockquote>`);
      continue;
    }

    const ul = line.match(/^\s*[-*+]\s+(.*)$/);
    if (ul) {
      if (inList !== 'ul') {
        closeList();
        inList = 'ul';
        out.push('<ul class="md-list">');
      }
      out.push(`<li>${renderInline(ul[1])}</li>`);
      continue;
    }

    const ol = line.match(/^\s*\d+\.\s+(.*)$/);
    if (ol) {
      if (inList !== 'ol') {
        closeList();
        inList = 'ol';
        out.push('<ol class="md-list md-ol">');
      }
      out.push(`<li>${renderInline(ol[1])}</li>`);
      continue;
    }

    if (line.trim() === '') {
      closeList();
      continue;
    }

    closeList();
    out.push(`<p class="md-p">${renderInline(line)}</p>`);
  }

  closeList();
  if (inCode) {
    const langLabel = codeLang ? `<div class="md-code-lang">${escapeHtml(codeLang)}</div>` : '';
    out.push(
      `<div class="md-code-block">${langLabel}<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre></div>`,
    );
  }

  return out.join('\n');
}
