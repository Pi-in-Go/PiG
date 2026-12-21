// Port of apps/p4/plugins/tools/switches.tsx.
// Renders one switch per coding tool (read, write, edit, bash), on unless in `off`.
// Includes both `CodingToolsMake` (override start + state emitter) and `CodingToolsSettings` (live switches).

import {
  clearNode,
  CODING_TOOLS,
  type CodingTool,
  el,
  makeErrorLine,
  MSG,
  setErrorLine,
  TOOL_LABELS,
} from "./types.ts";

/** `off` with `tool` switched on or off. */
export function switched(off: readonly CodingTool[], tool: CodingTool, on: boolean): CodingTool[] {
  return on ? off.filter((name) => name !== tool) : off.includes(tool) ? [...off] : [...off, tool];
}

export interface ToolSwitchesOptions {
  readonly off: readonly CodingTool[];
  readonly onSwitch?: (tool: CodingTool, on: boolean) => void;
}

export function ToolSwitches(opts: ToolSwitchesOptions): HTMLElement {
  const list = el("div", "snt-switch-list", undefined, { "data-tools-switches": "" });
  for (const tool of CODING_TOOLS) {
    const checked = !opts.off.includes(tool);
    const row = el("label", "snt-switch-row", undefined, { "data-tools-switch": tool });
    const copy = el("div", "snt-switch-copy");
    copy.appendChild(el("span", "snt-switch-label", TOOL_LABELS[tool]));
    if (tool === "bash") {
      copy.appendChild(el("span", "snt-switch-desc", MSG.toolBashLine));
    }
    const input = el("input", "snt-switch-input", undefined, {
      type: "checkbox",
      role: "switch",
      "data-tools-switch-input": tool,
      "aria-checked": checked ? "true" : "false",
    }) as HTMLInputElement;
    input.checked = checked;
    if (!opts.onSwitch) {
      input.disabled = true;
      input.setAttribute("disabled", "");
    } else {
      input.addEventListener("change", () => {
        const nextOn = !opts.off.includes(tool) ? false : true;
        input.setAttribute("aria-checked", nextOn ? "true" : "false");
        opts.onSwitch?.(tool, nextOn);
      });
    }
    row.append(copy, input);
    list.appendChild(row);
  }
  return list;
}

export interface CodingToolsMakeOptions {
  readonly start?: readonly CodingTool[];
  readonly source?: "ready" | "denied";
  readonly onState: (state: { readonly kind: "ready"; readonly input: { readonly disabled: CodingTool[] } }) => void;
}

export function CodingToolsMake(opts: CodingToolsMakeOptions): HTMLElement {
  let off: readonly CodingTool[] = opts.start ? [...opts.start] : [];
  const wrap = el("div", "snt-tools-make", undefined, {
    "data-tools-override-source": opts.source,
  });
  wrap.appendChild(el("p", "snt-row-note", MSG.toolsNote));
  const holder = el("div", "snt-tools-switches-holder");
  wrap.appendChild(holder);

  const emit = (): void => {
    opts.onState({ kind: "ready", input: { disabled: [...off] } });
  };

  const render = (): void => {
    clearNode(holder);
    holder.appendChild(
      ToolSwitches({
        off,
        onSwitch: (tool, on) => {
          off = switched(off, tool, on);
          emit();
          render();
        },
      }),
    );
  };

  emit();
  render();
  return wrap;
}

export interface CodingToolsSettingsOptions {
  readonly off: readonly CodingTool[];
  readonly readOnly?: boolean;
  readonly pending?: boolean;
  readonly error?: string;
  readonly onSwitch?: (tool: CodingTool, on: boolean) => Promise<void> | void;
}

export function CodingToolsSettings(opts: CodingToolsSettingsOptions): HTMLElement {
  const stack = el("div", "snt-tools-settings", undefined, {
    "data-tools-settings": "",
    "aria-busy": opts.pending ? "true" : "false",
  });
  const errorLine = makeErrorLine(opts.error ?? "");
  stack.appendChild(el("p", "snt-row-note", MSG.toolsNote));

  const interactive = !opts.readOnly && !opts.pending && opts.onSwitch !== undefined;
  stack.appendChild(
    ToolSwitches({
      off: opts.off,
      onSwitch: interactive
        ? (tool, on) => {
            setErrorLine(errorLine, "");
            try {
              const res = opts.onSwitch?.(tool, on);
              if (res && typeof (res as Promise<void>).catch === "function") {
                (res as Promise<void>).catch((err) => setErrorLine(errorLine, err));
              }
            } catch (err) {
              setErrorLine(errorLine, err);
            }
          }
        : undefined,
    }),
  );
  stack.appendChild(errorLine);
  return stack;
}
