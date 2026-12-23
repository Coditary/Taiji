export function toSpokenScript(markdown: string, language = 'auto'): string {
  const normalized = markdown.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
  const withoutComments = normalized
    .replace(/<!--[\s\S]*?-->/g, ' ')
    .replace(/\[\[\[PERSONA[^\]]*\]\]\]/g, '\n')
    .replace(/\[\[\[END\]\]\]/g, '\n');

  const isGerman = detectGerman(language, withoutComments);
  const lines = withoutComments.split('\n');
  const out: string[] = [];

  let inFence = false;
  let fenceChar = '';
  let fenceLang = '';

  for (const raw of lines) {
    const trimmed = raw.trim();
    if (!inFence) {
      const fenceMatch = /^(`{3,}|~{3,})([^\s`~{]*)/.exec(trimmed);
      if (fenceMatch) {
        inFence = true;
        fenceChar = fenceMatch[1][0];
        fenceLang = fenceMatch[2].slice(0, 24);
        continue;
      }
    } else {
      const endRe = new RegExp(`^${fenceChar}{3,}\\s*$`);
      if (endRe.test(trimmed)) {
        out.push(codeBlockCue(fenceLang, isGerman));
        inFence = false;
        fenceChar = '';
        fenceLang = '';
      }
      continue;
    }

    if (
      !trimmed ||
      /^\s*([-*_])(?:\s*[-*_]){2,}\s*$/.test(trimmed) ||
      /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(trimmed)
    ) {
      continue;
    }

    if (trimmed.startsWith('|') && trimmed.endsWith('|') && trimmed.split('|').length >= 3) {
      const cells = trimmed
        .slice(1, -1)
        .split('|')
        .map((c) => cleanInlineMarkdown(c))
        .filter(Boolean);
      if (cells.length > 0) {
        out.push(ensureTerminalPunct(cells.join(', ')));
      }
      continue;
    }

    const isHeading = /^\s{0,3}#{1,6}\s+/.test(raw);
    const isList = /^\s*(?:[-*+]\s+\[[ xX]\]\s+|[-*+]\s+|\d+[.)]\s+)/.test(raw);
    const stripped = raw
      .replace(/^\s{0,3}#{1,6}\s+/, '')
      .replace(/^\s{0,3}>\s?/, '')
      .replace(/^\s*[-*+]\s+\[[ xX]\]\s+/, '')
      .replace(/^\s*[-*+]\s+/, '')
      .replace(/^\s*\d+[.)]\s+/, '');
    const cleaned = cleanInlineMarkdown(stripped);
    if (!cleaned) continue;
    out.push(isHeading || isList ? ensureTerminalPunct(cleaned) : cleaned);
  }

  if (inFence) {
    out.push(codeBlockCue(fenceLang, isGerman));
  }

  return out
    .join(' ')
    .replace(/[ \t]+/g, ' ')
    .replace(/\s+([,.;:!?])/g, '$1')
    .replace(/([.!?])\s*[.!?]+/g, '$1')
    .trim();
}

function cleanInlineMarkdown(input: string): string {
  return input
    .replace(/<[^>]+>/g, ' ')
    .replace(/!\[([^\]]*)\]\([^)]+\)/g, (_, alt: string) => alt.trim())
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/\[([^\]]+)\]\[[^\]]*\]/g, '$1')
    .replace(/https?:\/\/[^\s<>()]+/g, (raw) => {
      try {
        return new URL(raw.replace(/[.,;:!?)]+$/, '')).hostname.replace(/^www\./, '');
      } catch {
        return '';
      }
    })
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\*\*\*([^*]+)\*\*\*|___([^_]+)___/g, (_, a: string, b: string) => a || b)
    .replace(/\*\*([^*]+)\*\*|__([^_]+)__/g, (_, a: string, b: string) => a || b)
    .replace(/\*([^*\n]+)\*/g, '$1')
    .replace(/(^|[\s(])_([^_\n]+)_($|[\s).,!?:;])/g, '$1$2$3')
    .replace(/~~([^~]+)~~/g, '$1')
    .replace(/[─│├╰┌┐└┘┬┴┼═║╔╗╚╝✓✗×▸▾‹›•·▪▶■□●○★☆]+/g, ' ')
    .replace(/[`]|(\*\*)|(~~)/g, '')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&nbsp;/g, ' ')
    .replace(/[ \t]+/g, ' ')
    .replace(/\s+([,.;:!?])/g, '$1')
    .trim();
}

function detectGerman(lang: string, text: string): boolean {
  const l = lang.toLowerCase().trim();
  if (l.startsWith('de')) return true;
  if (l && l !== 'auto') return false;
  const lower = text.toLowerCase();
  return [' und ', ' ist ', ' nicht ', ' bitte ', ' das ', ' für ', 'ä', 'ö', 'ü', 'ß'].some((m) =>
    lower.includes(m),
  );
}

function spokenLangName(lang: string): string {
  switch (lang.toLowerCase()) {
    case 'js':
    case 'javascript':
      return 'JavaScript';
    case 'ts':
    case 'typescript':
      return 'TypeScript';
    case 'py':
    case 'python':
      return 'Python';
    case 'sh':
    case 'bash':
    case 'zsh':
    case 'shell':
      return 'Shell';
    case 'cpp':
    case 'c++':
      return 'C++';
    case 'yml':
    case 'yaml':
      return 'YAML';
    case 'json':
      return 'JSON';
    case 'go':
    case 'golang':
      return 'Go';
    default:
      return lang;
  }
}

function codeBlockCue(lang: string, isGerman: boolean): string {
  const name = spokenLangName(lang.trim());
  if (isGerman) return name ? `Codeblock in ${name}.` : 'Codeblock.';
  return name ? `${name} code block.` : 'Code block.';
}

function ensureTerminalPunct(s: string): string {
  const t = s.trim();
  if (!t) return '';
  return /[.!?:;]$/.test(t) ? t : `${t}.`;
}
