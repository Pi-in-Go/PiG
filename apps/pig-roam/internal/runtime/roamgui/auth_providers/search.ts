// Faithful port of upstream v1.10.0 providers/search.ts and providers/model-list.ts.
// Pure functions for NFKD word folding, model filtering, provider grouping, ranking,
// and safe device-local recency tracking.

import { PLUGIN_ID, type ModelChoice, type ModelInfo, type ProviderRows } from "./types.ts";

export interface ListedModel {
  readonly key: number;
  readonly provider: string;
  readonly providerLabel: string;
  readonly info: ModelInfo;
  readonly nameWords: readonly string[];
  readonly idWords: readonly string[];
}

export interface ModelGroup {
  readonly provider: string;
  readonly providerLabel: string;
  readonly providerWords: readonly string[];
  readonly models: readonly ListedModel[];
}

export interface OfferedModel {
  readonly provider: string;
  readonly providerLabel: string;
  readonly model: ModelInfo;
}

/** Decomposes, strips combining marks, lowercases, and splits into runs of letters and digits. */
export function searchWords(text: string): string[] {
  return (
    String(text ?? "")
      .normalize("NFKD")
      .replace(/\p{M}/gu, "")
      .toLowerCase()
      .match(/[\p{L}\p{N}]+/gu) ?? []
  );
}

/** Whether `word` prefixes one of `words`. */
export function startsOne(word: string, words: readonly string[]): boolean {
  return words.some((each) => each.startsWith(word));
}

/** Whether every typed word prefixes a word of provider, model name, or model id. */
export function matches(
  typed: readonly string[],
  provider: readonly string[],
  name: readonly string[],
  id: readonly string[],
): boolean {
  return typed.every((word) => startsOne(word, provider) || startsOne(word, name) || startsOne(word, id));
}

/** Words of a provider's own name and its upstream providerName (deduplicated). */
export function providerWords(row: Pick<ProviderRows, "name" | "providerName">): string[] {
  if (row.name === row.providerName) return searchWords(row.name);
  return [...new Set([...searchWords(row.name), ...searchWords(row.providerName)])];
}

/** Filter provider rows by query; drops providers with zero remaining models. */
export function filtered(rows: readonly ProviderRows[], query: string | undefined): ProviderRows[] {
  const words = searchWords(query ?? "");
  if (words.length === 0) return [...rows];
  const result: ProviderRows[] = [];
  for (const row of rows) {
    const provider = providerWords(row);
    const models = row.models.filter((model) =>
      matches(words, provider, searchWords(model.name), searchWords(model.model)),
    );
    if (models.length > 0) result.push({ ...row, models });
  }
  return result;
}

/** Filter a single provider's models by query. */
export function filteredModels(
  models: readonly ModelInfo[],
  providerName: string,
  query: string,
): readonly ModelInfo[] {
  const words = searchWords(query);
  if (words.length === 0) return models;
  const provider = searchWords(providerName);
  return models.filter((model) => matches(words, provider, searchWords(model.name), searchWords(model.model)));
}

function byName(a: ModelInfo, b: ModelInfo): number {
  return a.name.localeCompare(b.name) || a.model.localeCompare(b.model);
}

/** Groups providers and folds searchable words once per data change. */
export function listedProviders(rows: readonly ProviderRows[]): readonly ModelGroup[] {
  const groups: ModelGroup[] = [];
  let key = 0;
  for (const row of rows) {
    if (row.models.length === 0) continue;
    const { provider, name: providerLabel } = row;
    const models = row.models
      .slice()
      .sort(byName)
      .map((info) => ({
        key: key++,
        provider,
        providerLabel,
        info,
        nameWords: searchWords(info.name),
        idWords: searchWords(info.model),
      }));
    groups.push({ provider, providerLabel, providerWords: providerWords(row), models });
  }
  return groups;
}

/** Orders groups: current provider first, then most recently used, then nearest first. */
export function groupedModels(
  listed: readonly ModelGroup[],
  recent: ReadonlyMap<string, number>,
  current: string | undefined,
): readonly ModelGroup[] {
  const used = (group: ModelGroup): number =>
    group.provider === current ? Number.POSITIVE_INFINITY : (recent.get(group.provider) ?? Number.NEGATIVE_INFINITY);
  return listed
    .slice()
    .reverse()
    .sort((a, b) => {
      const [x, y] = [used(a), used(b)];
      return x === y ? 0 : y > x ? 1 : -1;
    });
}

/** Ranks models matching `typed`: name-prefix -> all-name-words -> provider-word -> id-match. */
export function rankedModels(groups: readonly ModelGroup[], typed: readonly string[]): readonly ListedModel[] {
  const lastTyped = typed.length - 1;
  const nameStarts = (name: readonly string[]): boolean =>
    typed.every((word, at) => (at === lastTyped ? name[at]?.startsWith(word) : name[at] === word));
  const ranks: [ListedModel[], ListedModel[], ListedModel[], ListedModel[]] = [[], [], [], []];
  for (const group of groups) {
    for (const model of group.models) {
      if (!matches(typed, group.providerWords, model.nameWords, model.idWords)) continue;
      const rank = nameStarts(model.nameWords)
        ? 0
        : typed.every((word) => startsOne(word, model.nameWords))
          ? 1
          : typed.some((word) => startsOne(word, group.providerWords))
            ? 2
            : 3;
      ranks[rank].push(model);
    }
  }
  return ranks.flat();
}

export function offeredModel(rows: readonly ProviderRows[], choice: ModelChoice): OfferedModel | undefined {
  for (const row of rows) {
    if (row.provider !== choice.provider) continue;
    const found = row.models.find((m) => m.model === choice.model);
    if (found) return { provider: row.provider, providerLabel: row.name, model: found };
  }
  return undefined;
}

export function modelOffer(rows: readonly ProviderRows[], value: ModelChoice | null): "none" | "gone" | "offered" {
  const hasAny = rows.some((r) => r.models.length > 0);
  if (!hasAny) return "none";
  if (value === null) return "offered";
  return offeredModel(rows, value) ? "offered" : "gone";
}

const RECENT_KEY = `${PLUGIN_ID}:recent-providers`;

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage !== "undefined" ? localStorage : undefined;
  } catch {
    return undefined;
  }
}

export function recentProviders(): ReadonlyMap<string, number> {
  const recent = new Map<string, number>();
  const raw = safeStorage()?.getItem(RECENT_KEY);
  if (!raw) return recent;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return recent;
    for (const [provider, at] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof at === "number" && Number.isFinite(at)) recent.set(provider, at);
    }
  } catch {
    // Broken entry is treated as empty.
  }
  return recent;
}

export function usedProvider(provider: string): void {
  const recent = new Map(recentProviders());
  recent.set(provider, Date.now());
  try {
    safeStorage()?.setItem(RECENT_KEY, JSON.stringify(Object.fromEntries(recent)));
  } catch {
    // Sandboxed or full storage: order remains unchanged.
  }
}
