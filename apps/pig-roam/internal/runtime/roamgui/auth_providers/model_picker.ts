// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/providers/model-picker.tsx.
// Supports "field", "ghost", and "rows" variants, grouped/ranked search, "No model" option,
// unavailable model warning, reasoning-only thinking level picker, and keyboard Escape handling.

import { providerMessages } from "./messages.ts";
import {
  groupedModels,
  modelOffer,
  offeredModel,
  rankedModels,
  recentProviders,
  searchWords,
  usedProvider,
  listedProviders,
  type OfferedModel,
} from "./search.ts";
import {
  btn,
  el,
  replaceAll,
  THINKING_LEVELS,
  type ModelChoice,
  type ProviderRows,
  type ThinkingLevel,
} from "./types.ts";

export type ModelPickerVariant = "field" | "ghost" | "rows";

export interface ModelPickerOptions {
  readonly models?: readonly ProviderRows[];
  readonly value: ModelChoice | null;
  readonly onChange?: (choice: ModelChoice) => void;
  readonly onNone?: () => void;
  readonly onAddProvider?: () => void;
  readonly variant?: ModelPickerVariant;
}

export interface ModelPickerController {
  open(): void;
  update(patch: Partial<Pick<ModelPickerOptions, "models" | "value">>): void;
  dispose(): void;
}

const DEFAULT_LEVEL: ThinkingLevel = "medium";

function levelsShown(chosen: OfferedModel | undefined): boolean {
  return chosen === undefined || chosen.model.reasoning;
}

function createModelLabel(
  value: ModelChoice | null,
  chosen: OfferedModel | undefined,
  noneText: string,
  variant: ModelPickerVariant,
): HTMLSpanElement {
  const wrap = el("span", "gap-model-label");
  if (value === null) {
    const name = el("span", "gap-model-name", noneText);
    name.setAttribute("data-providers-name", "");
    wrap.appendChild(name);
    return wrap;
  }
  if (!chosen && variant === "ghost") {
    const name = el("span", "gap-model-name", value.model);
    name.setAttribute("data-providers-name", "");
    wrap.appendChild(name);
    return wrap;
  }
  if (!chosen) {
    wrap.setAttribute("data-providers-gone", "");
    const warn = el("span", "gap-warn-icon", "⚠");
    warn.setAttribute("aria-label", providerMessages.notAvailable);
    const name = el("span", "gap-model-name", value.model);
    name.setAttribute("data-providers-name", "");
    const note = el("span", "gap-not-available", providerMessages.notAvailable);
    wrap.append(warn, name, note);
    return wrap;
  }
  const name = el("span", "gap-model-name", chosen.model.name);
  name.setAttribute("data-providers-name", "");
  const prov = el("span", "gap-model-provider", `(${chosen.providerLabel})`);
  wrap.append(name, prov);
  return wrap;
}

export function renderModelPicker(container: HTMLElement, opts: ModelPickerOptions): ModelPickerController {
  let models = opts.models;
  let value = opts.value;
  const variant: ModelPickerVariant = opts.variant ?? "field";
  let open = false;
  let query = "";
  let disposed = false;

  const focusOn = (attr: string) => (container.querySelector(`[${attr}]`) as HTMLElement | null)?.focus();

  // Every way out of the list gives the focus back to the button that opened it.
  const close = () => {
    open = false;
    paint();
    focusOn("data-providers-model-trigger");
  };

  const paintList = (popup: HTMLElement) => {
    const currentModels = models ?? [];
    const offered = modelOffer(currentModels, null) !== "none";
    if (!offered) {
      const empty = el("div", "gap-picker-none");
      empty.setAttribute("data-providers-no-models", "");
      empty.appendChild(el("p", "gap-muted", providerMessages.noModelsHere));
      if (opts.onAddProvider) {
        const addBtn = btn(providerMessages.addProvider, "gap-btn gap-btn-secondary", () => {
          open = false;
          opts.onAddProvider?.();
          paint();
        });
        addBtn.setAttribute("data-providers-add-provider", "");
        empty.appendChild(addBtn);
      }
      replaceAll(popup, empty);
      return;
    }

    const listed = listedProviders(currentModels);
    const groups = groupedModels(listed, recentProviders(), value?.provider);
    const typed = searchWords(query);
    const searching = typed.length > 0;
    const found = searching ? rankedModels(groups, typed) : groups.flatMap((g) => g.models);

    const listWrap = el("div", "gap-picker-list");
    listWrap.setAttribute("data-providers-models", "");

    if (opts.onNone) {
      const noneBtn = btn(
        value === null ? `✓ ${providerMessages.noModelRow}` : providerMessages.noModelRow,
        "gap-picker-item gap-no-model-btn",
        () => {
          if (value !== null) opts.onNone?.();
          close();
        },
      );
      noneBtn.setAttribute("data-providers-no-model", "");
      listWrap.appendChild(noneBtn);
    }

    if (found.length === 0) {
      listWrap.appendChild(el("p", "gap-muted", providerMessages.noneFound));
      replaceAll(popup, listWrap);
      return;
    }

    const makeItem = (item: (typeof found)[number], showProvider: boolean) => {
      const selected = value !== null && value.provider === item.provider && value.model === item.info.model;
      const b = btn("", selected ? "gap-picker-item gap-picker-item-active" : "gap-picker-item", () => {
        if (!selected) {
          opts.onChange?.({
            provider: item.provider,
            model: item.info.model,
            thinking: value?.thinking ?? DEFAULT_LEVEL,
          });
        }
        usedProvider(item.provider);
        close();
      });
      b.setAttribute("data-providers-model", item.info.model);
      b.setAttribute("aria-selected", String(selected));
      b.appendChild(el("span", "gap-picker-item-name", item.info.name));
      if (showProvider) {
        b.appendChild(el("span", "gap-model-provider", item.providerLabel));
      }
      if (selected) {
        const chk = el("span", "gap-check", "✓");
        chk.setAttribute("data-providers-check", "");
        b.appendChild(chk);
      }
      return b;
    };

    if (searching) {
      for (const item of found) {
        listWrap.appendChild(makeItem(item, true));
      }
    } else {
      for (const group of groups) {
        const grp = el("div", "gap-picker-group");
        grp.setAttribute("data-providers-group", group.provider);
        grp.appendChild(el("div", "gap-picker-group-label", group.providerLabel));
        for (const item of group.models) {
          grp.appendChild(makeItem(item, false));
        }
        listWrap.appendChild(grp);
      }
    }

    replaceAll(popup, listWrap);
  };

  const paintLevel = (parent: HTMLElement) => {
    if (value === null || !opts.onChange) return;
    const select = el("select", variant === "ghost" ? "gap-select gap-select-ghost" : "gap-select");
    select.setAttribute("aria-label", providerMessages.thinkingLevel);
    select.setAttribute("data-providers-thinking", "");
    select.setAttribute("data-providers-picker", "pick");
    for (const level of THINKING_LEVELS) {
      const option = document.createElement("option");
      option.value = level;
      option.textContent = level;
      option.selected = value.thinking === level;
      option.setAttribute("data-providers-level", level);
      select.appendChild(option);
    }
    select.addEventListener("change", () => {
      const next = select.value as ThinkingLevel;
      if (value && next !== value.thinking) {
        opts.onChange?.({ ...value, thinking: next });
        focusOn("data-providers-thinking");
      }
    });
    parent.appendChild(select);
  };

  const paint = () => {
    if (disposed) return;

    if (models === undefined) {
      const loading = el("div", "gap-picker gap-picker-loading");
      loading.setAttribute("data-providers-picker", "loading");
      loading.setAttribute("aria-busy", "true");
      loading.appendChild(el("span", "gap-skeleton", providerMessages.modelSkeleton));
      replaceAll(container, loading);
      return;
    }

    if (modelOffer(models, value) === "none" && !opts.onChange) {
      if (variant === "ghost") {
        replaceAll(container);
      } else {
        const empty = el("p", "gap-muted", providerMessages.noProviders);
        empty.setAttribute("data-providers-picker", "none");
        replaceAll(container, empty);
      }
      return;
    }

    const chosen = value === null ? undefined : offeredModel(models, value);

    if (!opts.onChange) {
      const read = el("div", "gap-picker gap-picker-read");
      read.setAttribute("data-providers-picker", "read");
      read.appendChild(createModelLabel(value, chosen, providerMessages.noModel, variant));
      if (value !== null && levelsShown(chosen)) {
        read.appendChild(el("span", "gap-muted", value.thinking));
      }
      replaceAll(container, read);
      return;
    }

    const root = el("fieldset", variant === "rows" ? "gap-picker gap-picker-rows" : "gap-picker");
    root.setAttribute("aria-label", providerMessages.model);
    root.setAttribute("data-providers-picker", "pick");

    const trigger = btn("", variant === "ghost" ? "gap-trigger gap-trigger-ghost" : "gap-trigger", () => {
      if (open) {
        close();
        return;
      }
      open = true;
      query = "";
      paint();
      focusOn("data-providers-search");
    });
    trigger.setAttribute("aria-label", providerMessages.model);
    trigger.setAttribute("aria-expanded", String(open));
    trigger.setAttribute("data-providers-model-trigger", "");
    trigger.appendChild(createModelLabel(value, chosen, providerMessages.chooseModel, variant));
    trigger.appendChild(el("span", "gap-caret", variant === "rows" ? "›" : "▾"));
    root.appendChild(trigger);

    if (value !== null && levelsShown(chosen)) {
      paintLevel(root);
    }

    if (open) {
      const popup = el("div", "gap-picker-popup");
      const searchInput = el("input", "gap-input gap-picker-search");
      searchInput.type = "search";
      searchInput.placeholder = providerMessages.search;
      searchInput.value = query;
      searchInput.setAttribute("aria-label", providerMessages.search);
      searchInput.setAttribute("data-providers-search", "");

      const resultsBox = el("div", "gap-picker-results");
      searchInput.addEventListener("input", () => {
        query = searchInput.value;
        paintList(resultsBox);
      });
      searchInput.addEventListener("keydown", (ev) => {
        if ((ev as KeyboardEvent).key === "Escape") close();
      });

      paintList(resultsBox);
      popup.append(searchInput, resultsBox);
      root.appendChild(popup);
    }

    replaceAll(container, root);
  };

  paint();

  return {
    open() {
      open = true;
      query = "";
      paint();
    },
    update(patch) {
      if ("models" in patch) models = patch.models;
      if ("value" in patch) value = patch.value;
      paint();
    },
    dispose() {
      disposed = true;
    },
  };
}
