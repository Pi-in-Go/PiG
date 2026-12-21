// Lazy-loaded emojibase-data@16.0.3 completion engine matching upstream
// `apps/desktop/src/app/chat/composer/hooks/use-emoji-completions.ts:20-82`
// and trigger regex `apps/desktop/src/app/chat/composer/text-utils.ts:71`.

export interface EmojiEntry {
  emoji: string;
  code: string;
  haystack: string[];
}

export const EMOJI_TRIGGER_RE = /(?:^|[\s\uFFFC])(:)([a-zA-Z0-9_+-]{2,})$/;

let indexPromise: Promise<EmojiEntry[]> | null = null;
let cachedIndex: EmojiEntry[] | null = null;

export function buildEmojiIndex(
  data: Array<{ emoji: string; hexcode: string; label: string; tags?: string[] }>,
  codes: Record<string, string | string[]>
): EmojiEntry[] {
  const entries: EmojiEntry[] = [];
  for (const item of data) {
    const raw = codes[item.hexcode];
    if (!raw) continue;
    const shortcodes = Array.isArray(raw) ? raw : [raw];
    entries.push({
      emoji: item.emoji,
      code: shortcodes[0],
      haystack: [...shortcodes, ...(item.tags ?? []), item.label.toLowerCase()],
    });
  }
  return entries;
}

/** Prefix matches on shortcodes/haystack rank first, then substring hits. */
export function searchEmojiIndex(index: EmojiEntry[], query: string, limit = 8): EmojiEntry[] {
  const q = query.toLowerCase();
  const prefix: EmojiEntry[] = [];
  const loose: EmojiEntry[] = [];
  for (const entry of index) {
    if (entry.code.startsWith(q) || entry.haystack.some((h) => h.startsWith(q))) {
      prefix.push(entry);
    } else if (entry.haystack.some((h) => h.includes(q))) {
      loose.push(entry);
    }
    if (prefix.length >= limit) break;
  }
  return [...prefix, ...loose].slice(0, limit);
}

export function getCachedEmojiIndex(): EmojiEntry[] | null {
  return cachedIndex;
}

export async function loadEmojiIndex(
  dataUrl: string,
  codesUrl: string,
  apiFetch: <T = any>(path: string, opts?: RequestInit) => Promise<T>
): Promise<EmojiEntry[]> {
  if (cachedIndex) return cachedIndex;
  if (!indexPromise) {
    indexPromise = Promise.all([
      apiFetch<Array<{ emoji: string; hexcode: string; label: string; tags?: string[] }>>(dataUrl),
      apiFetch<Record<string, string | string[]>>(codesUrl),
    ])
      .then(([data, codes]) => {
        cachedIndex = buildEmojiIndex(data, codes);
        return cachedIndex;
      })
      .catch((err) => {
        indexPromise = null;
        throw err;
      });
  }
  return indexPromise;
}
