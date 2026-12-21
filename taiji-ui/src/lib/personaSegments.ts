export interface PersonaSegment {
  persona: string;
  content: string;
  closed: boolean;
}

export function hasPersonaTags(text: string): boolean {
  return text.includes('[[[') && text.includes(']]]');
}

function isValidPersonaTag(tag: string): boolean {
  if (!tag || tag.length > 48) return false;
  return !/[\r\n[\]]/.test(tag);
}

/**
 * Splits an assistant reply on [[[PERSONA]]] ... [[[END]]] tags.
 * Plain text outside tags has persona === "".
 * Incomplete trailing tags while streaming are hidden instead of flashing raw "[[[".
 */
export function parsePersonaSegments(text: string): PersonaSegment[] {
  if (!hasPersonaTags(text)) {
    return text ? [{ persona: '', content: text, closed: true }] : [];
  }

  const segments: PersonaSegment[] = [];
  let currentPersona = '';
  let buf = '';

  const flush = (closed: boolean) => {
    const content = buf.trim();
    buf = '';
    if (!content && !currentPersona) return;
    if (!content && !closed) {
      segments.push({ persona: currentPersona, content: '', closed: false });
      return;
    }
    if (!content) return;
    segments.push({ persona: currentPersona, content, closed });
  };

  let i = 0;
  while (i < text.length) {
    const openIdx = text.indexOf('[[[', i);
    if (openIdx === -1) {
      buf += text.slice(i);
      break;
    }
    const closeIdx = text.indexOf(']]]', openIdx + 3);
    if (closeIdx === -1) {
      buf += text.slice(i, openIdx);
      break;
    }
    const rawTag = text.slice(openIdx + 3, closeIdx).trim();
    if (isValidPersonaTag(rawTag)) {
      buf += text.slice(i, openIdx);
      if (rawTag.toUpperCase() === 'END') {
        flush(true);
        currentPersona = '';
      } else {
        flush(true);
        currentPersona = rawTag;
      }
      i = closeIdx + 3;
      continue;
    }
    buf += text.slice(i, closeIdx + 3);
    i = closeIdx + 3;
  }

  flush(currentPersona === '');
  return segments;
}
