// SPDX-License-Identifier: MIT
// One model provider's settings (upstream providers/model-provider-settings.tsx, config-sheets.tsx, key-sheet.tsx and
// model-sheet.tsx): its models, its sign-in, its connection and what an owner does with it. What a file of the agent's
// sets is shown and not changed here. The server never sends a key, nor a value a file sets.

import type { AuthProvidersApi } from "./api_client.ts";
import { providerMessages as t } from "./messages.ts";
import { endpointMark, providerMark } from "./provider_mark.ts";
import { filteredModels } from "./search.ts";
import {
  actionRow,
  confirmSheet,
  errorLine,
  ICONS,
  inputRow,
  lineIcon,
  openSheet,
  pickRow,
  rowForm,
  rowHeading,
  rowList,
  rowNote,
  toggleRow,
  valueRow,
  type Sheet,
} from "./setup_rows.ts";
import {
  btn,
  el,
  errorTextOf,
  focusIsFree,
  focusWithin,
  refocus,
  replaceAll,
  type ProviderChange,
  type ProviderHeader,
  type ProviderSetup,
} from "./types.ts";

/** From how many models on the list offers a search field, as upstream. */
const SEARCH_FROM = 12;
const isHttpAddress = (text: string) => /^https?:\/\/[^\s/]/i.test(text);
const dollars = (names: readonly string[] = []) => t.fromVariables(names.map((name) => `$${name}`));

const FOCUS_ATTRS = [
  "data-providers-models-open",
  "data-providers-models-hide",
  "data-providers-add-model",
  "data-providers-model",
  "data-providers-model-query",
  "data-providers-sign-in-again",
  "data-providers-key",
  "data-providers-advanced-toggle",
  "data-providers-address-field",
  "data-providers-api-pick",
  "data-providers-address-save",
  "data-providers-headers-open",
  "data-providers-bearer",
  "data-providers-json-open",
  "data-providers-rename",
  "data-providers-title",
  "data-providers-delete",
];

export interface ProviderPageOptions {
  readonly api: AuthProvidersApi;
  readonly setup: ProviderSetup;
  readonly apis: readonly string[];
  /** A built-in provider's ways to sign in, shown under "Sign in again". */
  readonly ways?: HTMLElement;
  /** The way back to the list, where there is one. */
  readonly back?: HTMLElement;
  /** After each change; `null` once the provider is gone. */
  readonly onChanged?: (next: ProviderSetup | null) => void;
}

export interface ProviderPage {
  /** Puts the focus in its name, or asks whether to delete it. */
  start(act: "rename" | "delete"): void;
  dispose(): void;
}

export function renderProviderPage(host: HTMLElement, opts: ProviderPageOptions): ProviderPage {
  const { api, apis } = opts;
  let setup = opts.setup;
  let modelsOpen = false;
  let modelQuery = "";
  let signingIn = false;
  let advancedOpen: boolean | undefined;
  let address: string | undefined;
  let route: string | undefined;
  let problem = "";
  let busy = false;
  let disposed = false;
  let sheet: Sheet | null = null;

  const change = async (what: ProviderChange, body: Record<string, unknown> = {}): Promise<ProviderSetup | null> => {
    const next = await api.changeProvider(what, { provider: setup.id, revision: setup.revision, ...body });
    if (disposed) return next;
    if (next) setup = next;
    opts.onChanged?.(next);
    if (next) paint();
    return next;
  };
  /** A change a row makes at once, which says on the page why it failed. */
  const apply = async (what: ProviderChange, body: Record<string, unknown>) => {
    if (busy) return;
    busy = true;
    problem = "";
    try {
      await change(what, body);
    } catch (err) {
      problem = errorTextOf(err, "That didn't work. Try again.");
    } finally {
      busy = false;
      if (!disposed) paint();
    }
  };
  const show = (next: Sheet, first?: HTMLElement | null): Sheet => {
    sheet = next;
    first?.focus();
    return next;
  };
  /** The page is painted again while a dialog is open, so its row is looked up again when it closes. */
  const returnTo = (selector: string) => () => {
    sheet = null;
    if (!disposed) (host.querySelector(selector) as HTMLElement | null)?.focus();
  };

  const rename = async (input: HTMLInputElement) => {
    const name = input.value.trim();
    if (!name || name === setup.name) {
      input.value = setup.name;
      return;
    }
    await apply("rename", { name });
  };

  const head = (): HTMLElement => {
    const box = el("div", "gap-step-head");
    const names = el("div", "gap-step-words");
    const title = el("input", "gap-page-title");
    title.type = "text";
    title.maxLength = 200;
    title.value = setup.name;
    title.setAttribute("aria-label", t.name);
    title.setAttribute("data-providers-title", setup.id);
    title.addEventListener("change", () => void rename(title));
    title.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Enter") {
        ev.preventDefault();
        title.blur();
      } else if ((ev as KeyboardEvent).key === "Escape" && title.value !== setup.name) {
        ev.preventDefault();
        ev.stopPropagation();
        title.value = setup.name;
      }
    });
    const status = el("p", "gap-status-line");
    status.setAttribute("data-providers-status", setup.status);
    const ok = setup.status === "signedIn";
    status.append(
      el("span", ok ? "gap-dot gap-dot-ok" : "gap-dot"),
      el("span", "", ok ? t.signedInHow(setup.method === "oauth" ? t.methodSubscription : t.methodApiKey) : t.signInNeeded),
    );
    names.append(title, el("p", "gap-muted", t.kindInGlobal(setup.kind)), status);
    const badge = el("span", "gap-page-mark");
    badge.append(brand());
    if (opts.back) box.append(opts.back);
    box.append(badge, names);
    return box;
  };

  const headerText = (header: ProviderHeader): string =>
    header.kind === "plain"
      ? (header.value ?? "")
      : header.kind === "set"
        ? t.headerSet
        : header.command
          ? t.fromCommand
          : dollars(header.variables);

  const keyText = (): string => {
    const { key } = setup;
    if (key.kind === "stored") return t.keyStored;
    if (key.kind === "none") return t.keyNone;
    const how = key.command ? t.fromCommand : dollars(key.variables);
    return key.where === "file" ? t.keyFromFile(how) : how;
  };

  // Its models: a list on the page, and a dialog for one of them.

  const modelRows = (): HTMLElement[] => {
    if (!modelsOpen) {
      return [
        valueRow({
          label: t.models,
          value: String(setup.offered.length),
          attrs: { "data-providers-models-open": "" },
          onChoose: () => {
            modelsOpen = true;
            paint();
            (host.querySelector("[data-providers-models-hide]") as HTMLElement | null)?.focus();
          },
        }),
      ];
    }
    const hide = actionRow({
      label: t.hideModels,
      icon: ICONS.collapse,
      attrs: { "data-providers-models-hide": "" },
      onChoose: () => {
        modelsOpen = false;
        modelQuery = "";
        paint();
        (host.querySelector("[data-providers-models-open]") as HTMLElement | null)?.focus();
      },
    });
    const list = el("div", "gap-line-group");
    list.setAttribute("data-providers-models-list", "");
    const fill = () => {
      const models = setup.offered.map((m) => ({ model: m.id, name: m.name, reasoning: m.thinking }));
      const shown = modelQuery.trim() ? filteredModels(models, setup.kind, modelQuery) : models;
      replaceAll(
        list,
        ...(shown.length
          ? shown.map(({ model, name }) =>
              valueRow({ label: name, attrs: { "data-providers-model": model }, onChoose: () => openModel(model) }),
            )
          : [rowNote(models.length ? t.noneFound : t.noModels)]),
      );
    };
    fill();
    const rows = [hide];
    if (modelQuery || setup.offered.length >= SEARCH_FROM) {
      const search = el("input", "gap-input gap-provider-search");
      search.type = "search";
      search.placeholder = t.search;
      search.setAttribute("aria-label", t.search);
      search.setAttribute("data-providers-model-query", "");
      search.value = modelQuery;
      search.addEventListener("input", () => {
        modelQuery = search.value;
        fill();
      });
      rows.push(search);
    }
    rows.push(list);
    if (!setup.kept) {
      rows.push(actionRow({ label: t.addModel, attrs: { "data-providers-add-model": "" }, onChoose: openAddModel }));
    }
    return rows;
  };

  const modelsBack = (): HTMLElement => {
    const back = btn("", "gap-btn gap-btn-quiet gap-dialog-back", () => sheet?.close());
    back.setAttribute("data-providers-models-back", "");
    back.append(lineIcon(ICONS.back), el("span", "", t.models));
    return back;
  };
  const brand = () => (setup.compatible ? endpointMark() : providerMark(setup.id));

  const openModel = (id: string) => {
    const offered = () => setup.offered.find((m) => m.id === id);
    const custom = () => setup.models.find((m) => m.id === id);
    const drafts: Record<string, string> = {};
    const next = show(
      openSheet({
        title: offered()?.name ?? custom()?.name ?? id,
        line: setup.kind,
        icon: brand(),
        attrs: { "data-providers-models-sheet": "" },
        onClose: returnTo(`[data-providers-model="${id.replace(/["\\]/g, "\\$&")}"]`),
      }),
    );
    let failed = "";
    const fill = () => {
      const own = custom();
      const model = offered();
      const override = setup.overrides?.[id] ?? {};
      const reasoning = own ? own.reasoning : typeof override.reasoning === "boolean" ? override.reasoning : Boolean(model?.thinking);
      const values = {
        name: own?.name ?? (typeof override.name === "string" ? override.name : (model?.name ?? id)),
        contextWindow: String(own?.contextWindow ?? override.contextWindow ?? model?.contextWindow ?? ""),
        maxTokens: String(own?.maxTokens ?? override.maxTokens ?? model?.maxOut ?? ""),
      };
      const editable = !own && !setup.kept;
      const save = async (patch: Record<string, unknown>) => {
        if (busy) return;
        busy = true;
        failed = "";
        try {
          await change("override", { model: id, patch });
          for (const field of Object.keys(patch)) delete drafts[field];
        } catch (err) {
          failed = errorTextOf(err, "That didn't work. Try again.");
        } finally {
          busy = false;
        }
        const field = Object.keys(patch)[0];
        fill();
        (next.body.querySelector(`[data-providers-model-field="${field}"]`) as HTMLElement | null)?.focus();
      };
      const fieldRow = (field: keyof typeof values, label: string): HTMLElement[] => {
        if (!editable) return [valueRow({ label, value: values[field], attrs: { "data-providers-model-field": field } })];
        const error = errorLine("");
        const end = el("span", "gap-line-end");
        const typed = () => (field === "name" ? (drafts[field] ?? "").trim() : Number(drafts[field]));
        const wrong = () =>
          field === "name"
            ? typed() === ""
              ? t.requiredName
              : ""
            : !Number.isSafeInteger(typed()) || Number(typed()) <= 0
              ? t.positiveInteger
              : "";
        const { row, input } = inputRow({
          label,
          value: drafts[field] ?? values[field],
          end,
          attrs: { "data-providers-model-field": field },
          onInput: (value) => {
            drafts[field] = value;
            sync();
          },
        });
        const commit = btn(t.save, "gap-btn gap-btn-primary", () => void save({ [field]: typed() }));
        commit.setAttribute("data-providers-model-save", field);
        const reset = btn(t.reset, "gap-btn", () => void save({ [field]: null }));
        reset.setAttribute("data-providers-model-reset", field);
        const sync = () => {
          const dirty = drafts[field] !== undefined && drafts[field] !== values[field];
          error.textContent = dirty ? wrong() : "";
          error.hidden = !error.textContent;
          commit.disabled = Boolean(error.textContent);
          replaceAll(end, dirty ? commit : override[field] !== undefined ? reset : null);
        };
        input.addEventListener("keydown", (ev) => {
          if ((ev as KeyboardEvent).key !== "Enter") return;
          ev.preventDefault();
          if (end.contains(commit) && !commit.disabled) commit.click();
        });
        sync();
        return [row, error];
      };
      const input = own?.input?.length ? own.input : model?.images ? ["text", "image"] : ["text"];
      const rows = rowList(
        ...fieldRow("name", t.fieldName),
        ...fieldRow("contextWindow", t.fieldContextWindow),
        ...fieldRow("maxTokens", t.fieldMaxTokens),
        toggleRow({
          label: t.fieldReasoning,
          look: "switch",
          checked: reasoning,
          attrs: { "data-providers-model-reasoning": reasoning ? "on" : "off", "data-providers-model-field": "reasoning" },
          onChange: editable ? (on) => void save({ reasoning: on }) : undefined,
        }),
        editable && override.reasoning !== undefined
          ? actionRow({
              label: `${t.reset} ${t.fieldReasoning.toLowerCase()}`,
              attrs: { "data-providers-model-reset": "reasoning" },
              onChoose: () => void save({ reasoning: null }),
            })
          : null,
        own?.api || setup.api ? valueRow({ label: t.api, value: own?.api || setup.api }) : null,
        valueRow({ label: t.fieldInput, value: input.join(", ") }),
      );
      const remove =
        own && !setup.kept
          ? btn(t.removeModel, "gap-btn gap-btn-negative", () => {
              confirmSheet({
                title: t.removeModel,
                text: t.removeModelHint(values.name),
                act: t.removeModel,
                attrs: { "data-providers-model-remove-confirm": "" },
                run: async () => {
                  await change("model", { model: id });
                  next.close();
                },
              });
            })
          : null;
      remove?.setAttribute("data-providers-model-remove", "");
      const actions = el("div", "gap-line-actions");
      if (remove) actions.append(remove);
      replaceAll(next.body, modelsBack(), own && !setup.kept ? rowNote(t.addedHere) : null, rows, errorLine(failed), remove ? actions : null);
    };
    fill();
  };

  const openAddModel = () => {
    const next = show(
      openSheet({
        title: t.addModel,
        line: setup.kind,
        icon: brand(),
        attrs: { "data-providers-models-sheet": "" },
        onClose: returnTo("[data-providers-add-model]"),
      }),
    );
    const typed: Record<string, string> = {};
    const on: Record<string, boolean> = {};
    let modelApi = "";
    const wrong = rowNote(t.checkNumbers);
    wrong.hidden = true;
    const numbers = (): Record<string, number> | undefined => {
      const found: Record<string, number> = {};
      for (const field of ["contextWindow", "maxTokens", "input", "output", "cacheRead", "cacheWrite"]) {
        const text = (typed[field] ?? "").trim();
        if (!text) continue;
        const value = Number(text);
        const limit = field === "contextWindow" || field === "maxTokens";
        if (!Number.isFinite(value) || value < 0 || (limit && (value === 0 || !Number.isSafeInteger(value)))) return undefined;
        found[field] = value;
      }
      return found;
    };
    const sync = () => {
      const parsed = numbers();
      wrong.hidden = parsed !== undefined;
      button.disabled = !(typed.id ?? "").trim() || parsed === undefined;
    };
    const field = (name: string, label: string, attrs: Record<string, string>) =>
      inputRow({
        label,
        attrs,
        onInput: (value) => {
          typed[name] = value;
          sync();
        },
      });
    const number = (name: string, label: string) => field(name, label, { "data-providers-new-model-number": name }).row;
    const id = field("id", t.fieldId, { "data-providers-new-model-id": "" });
    const { form, button } = rowForm({
      label: t.addModel,
      submitLabel: t.addModel,
      attrs: { "data-providers-new-model-add": "" },
      rows: [
        rowList(
          id.row,
          field("name", t.fieldName, { "data-providers-new-model-name": "" }).row,
          setup.compatible
            ? pickRow({
                label: t.api,
                value: "",
                options: [{ value: "", label: t.apiInherited }, ...apis.map((value) => ({ value, label: value }))],
                attrs: { "data-providers-new-model-api": "" },
                onPick: (value) => {
                  modelApi = value;
                },
              })
            : null,
          number("contextWindow", t.fieldContextWindow),
          number("maxTokens", t.fieldMaxTokens),
          toggleRow({ label: t.fieldReasoning, look: "check", checked: false, onChange: (v) => (on.reasoning = v), attrs: { "data-providers-new-model-reasoning": "" } }),
          toggleRow({ label: t.fieldImages, look: "check", checked: false, onChange: (v) => (on.images = v), attrs: { "data-providers-new-model-images": "" } }),
        ),
        rowNote(t.pricesHint),
        rowList(
          number("input", t.priceInput),
          number("output", t.priceOutput),
          number("cacheRead", t.priceCacheRead),
          number("cacheWrite", t.priceCacheWrite),
        ),
        wrong,
      ],
      submit: async () => {
        const model = typed.id!.trim();
        const { contextWindow, maxTokens, ...prices } = numbers()!;
        await change("model", {
          model,
          definition: {
            id: model,
            ...(typed.name?.trim() ? { name: typed.name.trim() } : {}),
            ...(modelApi ? { api: modelApi } : {}),
            ...(contextWindow === undefined ? {} : { contextWindow }),
            ...(maxTokens === undefined ? {} : { maxTokens }),
            reasoning: Boolean(on.reasoning),
            ...(on.images ? { input: ["text", "image"] } : {}),
            ...(Object.keys(prices).length
              ? { cost: { input: prices.input ?? 0, output: prices.output ?? 0, cacheRead: prices.cacheRead ?? 0, cacheWrite: prices.cacheWrite ?? 0 } }
              : {}),
          },
        });
        next.close();
      },
    });
    sync();
    replaceAll(next.body, modelsBack(), form);
    id.input.focus();
  };

  // Its key: a new one typed, or for an owner where it is read from.

  const signInRow = (): HTMLElement | null => {
    if (!setup.signIn || (!setup.compatible && !opts.ways)) return null;
    return actionRow({
      label: t.signInAgain,
      icon: ICONS.again,
      attrs: { "data-providers-sign-in-again": "", "aria-expanded": setup.compatible ? undefined : String(signingIn) },
      onChoose: () => {
        if (setup.compatible) {
          openKeyForm();
          return;
        }
        signingIn = !signingIn;
        paint();
      },
    });
  };

  const openKeyForm = () => {
    const next = show(openSheet({ title: t.signInAgain, line: setup.name, icon: brand(), onClose: returnTo("[data-providers-sign-in-again]") }));
    const key = inputRow({
      label: t.compatibleKey,
      secret: true,
      attrs: { "data-providers-new-key": "" },
      onInput: (value) => {
        button.disabled = !value.trim();
      },
    });
    const { form, button } = rowForm({
      label: t.signInAgain,
      submitLabel: t.save,
      rows: [rowList(key.row), rowNote(t.anyKeyHint)],
      attrs: { "data-providers-new-key-save": "" },
      submit: async () => {
        await change("sign-in", { key: key.input.value });
        key.input.value = "";
        next.close();
      },
    });
    button.disabled = true;
    replaceAll(next.body, form);
    key.input.focus();
  };

  const openKey = () => {
    const next = show(openSheet({ title: t.key, line: setup.name, icon: brand(), attrs: { "data-providers-key-sheet": "" }, onClose: returnTo("[data-providers-key]") }));
    const fill = async () => {
      replaceAll(next.body, rowNote("Loading…"));
      let read: Awaited<ReturnType<AuthProvidersApi["fetchProviderValues"]>>;
      try {
        read = await api.fetchProviderValues(setup.id);
      } catch (err) {
        replaceAll(next.body, errorLine(errorTextOf(err, "That didn't work. Try again.")));
        return;
      }
      const value = inputRow({
        label: t.keyValue,
        value: read.key,
        placeholder: "$ANTHROPIC_API_KEY",
        attrs: { "data-providers-key-value": "" },
        onInput: (text) => {
          button.disabled = !text.trim() || text.trim() === read.key;
        },
      });
      const { form, button } = rowForm({
        label: t.keyValue,
        submitLabel: t.save,
        rows: [rowList(value.row)],
        attrs: { "data-providers-key-save": "" },
        submit: async () => {
          await change("key", { value: value.input.value.trim() });
          await fill();
        },
      });
      button.disabled = true;
      const headers = Object.entries(read.headers).map(([name, text]): ProviderHeader => ({ name, kind: "plain", value: text }));
      replaceAll(next.body, rowNote(t.keyValueHint), form, rowHeading(t.headerValues), headersForm(headers, true, fill));
      value.input.focus();
    };
    void fill();
  };

  const headersForm = (headers: readonly ProviderHeader[], reference: boolean, after: () => unknown): HTMLElement => {
    const box = el("div", "gap-line-form");
    const kind = reference ? "header-value" : "header";
    const readOnly = setup.kept;
    if (!headers.length) box.append(rowNote(t.noHeaders));
    const rows = rowList(
      ...headers.map((header) =>
        valueRow({
          label: header.name,
          value: headerText(header),
          attrs: { [`data-providers-${kind}`]: header.name },
          onChoose:
            readOnly || header.kind !== "plain"
              ? undefined
              : () => {
                  name.input.value = header.name;
                  value.input.value = header.value ?? "";
                  sync();
                  value.input.focus();
                },
        }),
      ),
    );
    if (headers.length) box.append(rows);
    if (readOnly) return box;
    const chosen = () => headers.find((header) => header.name.toLowerCase() === name.input.value.trim().toLowerCase());
    const remove = btn(t.removeHeader, "gap-btn gap-btn-negative", () => {
      const header = chosen()?.name ?? "";
      confirmSheet({
        title: t.removeHeader,
        text: t.removeHeaderHint(header),
        act: t.removeHeader,
        attrs: { "data-providers-header-remove-confirm": "" },
        run: async () => {
          await change("header", { name: header, value: null, reference });
          after();
        },
      });
    });
    remove.setAttribute(`data-providers-${kind}-remove`, "");
    const sync = () => {
      const header = chosen();
      const text = reference ? value.input.value.trim() : value.input.value;
      const typed = name.input.value.trim();
      remove.hidden = header?.kind !== "plain";
      button.disabled =
        !typed || (reference && !text) || (header?.kind === "plain" && header.name === typed && header.value === text);
    };
    const name = inputRow({ label: t.headerName, attrs: { [`data-providers-${kind}-name`]: "" }, onInput: () => sync() });
    const value = inputRow({
      label: t.headerValue,
      placeholder: reference ? "!cat /run/secrets/token" : undefined,
      attrs: { [`data-providers-${kind}-text`]: "" },
      onInput: () => sync(),
    });
    const { form, button } = rowForm({
      label: reference ? t.headerValues : t.headers,
      submitLabel: t.save,
      rows: [rowList(name.row, value.row)],
      before: remove,
      attrs: { [`data-providers-${kind}-save`]: "" },
      submit: async () => {
        await change("header", {
          name: name.input.value.trim(),
          value: reference ? value.input.value.trim() : value.input.value,
          reference,
        });
        after();
      },
    });
    sync();
    box.append(form);
    return box;
  };

  const openHeaders = () => {
    const next = show(openSheet({ title: t.headers, line: setup.name, icon: brand(), attrs: { "data-providers-headers-sheet": "" }, onClose: returnTo("[data-providers-headers-open]") }));
    const fill = () => replaceAll(next.body, headersForm(setup.headers, false, fill));
    fill();
  };

  const openJson = () => {
    const next = show(openSheet({ title: t.editAsJson, line: setup.name, icon: brand(), attrs: { "data-providers-json-sheet": "" }, onClose: returnTo("[data-providers-json-open]") }));
    const opened = setup.revision;
    const initial = JSON.stringify(setup.entry ?? {}, null, 2);
    const label = el("label", "gap-line-json");
    const text = el("textarea", "gap-input gap-json");
    text.setAttribute("rows", "14");
    text.setAttribute("spellcheck", "false");
    text.setAttribute("data-providers-json", "");
    text.value = initial;
    label.append(el("span", "gap-muted", t.editAsJsonHint), text);
    const wrong = errorLine("");
    wrong.setAttribute("data-providers-json-problem", "");
    let parsed: unknown;
    const { form, button } = rowForm({
      label: t.editAsJson,
      submitLabel: t.save,
      rows: [label, wrong],
      attrs: { "data-providers-json-save": "" },
      submit: async () => {
        await change("replace", { config: parsed, revision: opened });
        next.close();
      },
    });
    const sync = () => {
      let why = "";
      try {
        parsed = JSON.parse(text.value);
        if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) why = t.jsonNotObject;
      } catch (err) {
        why = t.notJson((err as SyntaxError).message);
      }
      wrong.textContent = why;
      wrong.hidden = !why;
      button.disabled = Boolean(why) || JSON.stringify(parsed) === JSON.stringify(JSON.parse(initial));
    };
    text.addEventListener("input", sync);
    sync();
    replaceAll(next.body, form);
    text.focus();
  };

  const addressForm = (): HTMLElement => {
    const savedApi = setup.api || apis[0] || "";
    const { form, button, error } = rowForm({
      label: t.address,
      submitLabel: t.save,
      attrs: { "data-providers-address-save": "" },
      rows: [
        rowList(
          inputRow({
            label: t.address,
            value: address ?? setup.baseUrl,
            placeholder: setup.compatible ? "http://localhost:11434/v1" : t.providerDefault,
            attrs: { "data-providers-address-field": "" },
            onInput: (value) => {
              address = value;
              sync();
            },
          }).row,
          setup.compatible
            ? pickRow({
                label: t.api,
                value: route ?? savedApi,
                options: apis.map((value) => ({ value, label: value })),
                attrs: { "data-providers-api-pick": "" },
                onPick: (value) => {
                  route = value;
                  sync();
                },
              })
            : null,
        ),
        rowNote(setup.compatible ? t.addressHintCompatible : t.addressHint),
      ],
      submit: async () => {
        const typed = (address ?? setup.baseUrl).trim();
        const patch = { baseUrl: typed || null, ...(setup.compatible ? { api: route ?? savedApi } : {}) };
        // The page the answer paints shows what is saved, not the draft.
        const draft = [address, route] as const;
        address = route = undefined;
        try {
          await change("connection", { patch });
        } catch (err) {
          [address, route] = draft;
          throw err;
        }
      },
    });
    const sync = () => {
      const typed = (address ?? setup.baseUrl).trim();
      const invalid = typed !== "" ? !isHttpAddress(typed) : setup.compatible;
      const dirty = typed !== setup.baseUrl || (setup.compatible && (route ?? savedApi) !== savedApi);
      button.disabled = !dirty || invalid;
      error.textContent = dirty && invalid ? t.checkAddress : "";
      error.hidden = !error.textContent;
    };
    sync();
    return form;
  };

  const advanced = (): HTMLElement[] => {
    const open = advancedOpen ?? setup.compatible;
    const toggle = btn("", "gap-line-disclosure", () => {
      advancedOpen = !open;
      paint();
    });
    toggle.setAttribute("aria-expanded", String(open));
    toggle.setAttribute("data-providers-advanced-toggle", "");
    toggle.append(el("span", "", t.advanced), lineIcon(open ? ICONS.collapse : ICONS.expand));
    if (!open) return [toggle];
    return [
      toggle,
      setup.kept
        ? rowList(
            valueRow({ label: t.address, value: setup.baseUrl || t.providerDefault, attrs: { "data-providers-address": setup.baseUrl } }),
            setup.compatible ? valueRow({ label: t.api, value: setup.api || t.providerDefault, attrs: { "data-providers-api": setup.api } }) : null,
          )
        : addressForm(),
      rowList(
        valueRow({ label: t.headers, value: String(setup.headers.length), attrs: { "data-providers-headers-open": "" }, onChoose: openHeaders }),
        toggleRow({
          label: t.bearerHeader,
          description: t.bearerHeaderHint,
          look: "switch",
          checked: setup.authHeader,
          attrs: { "data-providers-bearer": "" },
          onChange: setup.kept ? undefined : (on) => void apply("connection", { patch: { authHeader: on ? true : null } }),
        }),
        setup.kept ? null : valueRow({ label: t.editAsJson, attrs: { "data-providers-json-open": "" }, onChoose: openJson }),
      ),
    ];
  };

  const editName = () => {
    const title = host.querySelector("[data-providers-title]") as HTMLInputElement | null;
    title?.focus();
    title?.select?.();
  };

  const askDelete = () => {
    show(
      confirmSheet({
        title: t.deleteTitle(setup.name),
        text: t.deleteText(setup.name),
        act: t.delete,
        attrs: { "data-providers-delete-confirm": "" },
        onClose: returnTo("[data-providers-delete]"),
        run: async () => {
          await change("disconnect");
        },
      }),
    );
  };

  const paint = () => {
    const was = focusWithin(host);
    const signIn = signInRow();
    if (opts.ways) opts.ways.hidden = !signingIn;
    const root = el("div", "gap-page");
    root.setAttribute("data-providers-settings", setup.id);
    root.append(head());
    const top = rowList(...modelRows(), signIn);
    root.append(top);
    if (signIn && opts.ways) root.append(opts.ways);
    root.append(
      rowHeading(t.connection),
      rowList(
        valueRow({
          label: t.key,
          value: keyText(),
          attrs: { "data-providers-key": setup.key.kind },
          onChoose: setup.kept ? undefined : openKey,
        }),
      ),
      ...advanced(),
      errorLine(problem),
      rowHeading(t.manage),
      rowList(
        actionRow({
          label: t.rename,
          plain: true,
          attrs: { "data-providers-rename": "" },
          onChoose: editName,
        }),
        setup.disconnect ? actionRow({ label: t.delete, danger: true, attrs: { "data-providers-delete": "" }, onChoose: askDelete }) : null,
      ),
    );
    if (setup.kept) {
      const note = rowNote("");
      note.className = "gap-line-note gap-line-lock";
      note.append(lineIcon(ICONS.lock), el("span", "", t.keptNote));
      root.append(note);
    } else if (setup.disconnect) root.append(rowNote(t.deleteNote));
    replaceAll(host, root);
    if (was && focusIsFree()) refocus(host, was, FOCUS_ATTRS);
  };

  paint();
  return {
    start(act) {
      if (disposed) return;
      if (act === "rename") editName();
      else if (setup.disconnect) askDelete();
    },
    dispose() {
      disposed = true;
      sheet?.close();
    },
  };
}
