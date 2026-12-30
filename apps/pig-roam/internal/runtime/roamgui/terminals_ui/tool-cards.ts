// Port of upstream apps/p4/plugins/terminals/tool-cards.tsx.
// Renders transcript tool cards for all six terminal tools:
// terminal__open, terminal__send, terminal__read, terminal__capture, terminal__list, terminal__close.

import {
  ALL_TERMINAL_TOOLS,
  callLine,
  CAPTURE_TOOL,
  OPEN_TOOL,
  READ_TOOL,
  SEND_TOOL,
  usedTerminal,
} from "./call-line.ts";
import { clearEl, el } from "./dom-utils.ts";
import { MESSAGES } from "./messages.ts";
import type { ToolCallInput } from "./types.ts";

const LINKED_TOOLS = new Set<string>([OPEN_TOOL, SEND_TOOL, READ_TOOL, CAPTURE_TOOL]);

export type ToolCardRegistryHost = {
  registerToolCard: (spec: {
    id: string;
    match: (toolName: string) => boolean;
    order?: number;
    render: (container: HTMLElement, tool: ToolCallInput) => void | (() => void);
  }) => () => void;
};

export function renderTerminalToolCard(
  container: HTMLElement,
  tool: ToolCallInput,
  onOpenTerminal?: (terminalId: string) => void,
): void {
  clearEl(container);
  const card = el("div", "pgt-tool-card", {
    "data-terminals-tool-card": tool.name,
    "data-tool-id": tool.id,
    "data-tool-status": tool.status,
  });

  const head = el("div", "pgt-tool-head");
  const verb = el("span", "pgt-tool-verb");
  const lineText = callLine(tool.name, tool.args);
  verb.textContent = MESSAGES.cardTerminal;
  const line = el("span", "pgt-tool-line", {
    "data-terminals-call-line": "",
    "aria-label": MESSAGES.cardTerminalLine(lineText),
  });
  line.textContent = lineText;
  const status = el("span", "pgt-tool-status");
  if (tool.status === "err") status.classList.add("pgt-tool-status-err");
  if (tool.status === "ok") status.classList.add("pgt-tool-status-ok");
  status.textContent = tool.status === "running" ? MESSAGES.running : tool.status;
  head.append(verb, line, status);
  card.append(head);

  if (tool.result) {
    const out = el("pre", "pgt-tool-output", { "data-terminals-tool-output": "" });
    out.textContent = tool.result;
    card.append(out);
  }

  if (LINKED_TOOLS.has(tool.name)) {
    const used = usedTerminal(tool.result);
    if (used && onOpenTerminal) {
      const actions = el("div", "pgt-tool-actions");
      const openBtn = el("button", "pgt-btn pgt-btn-ghost", {
        type: "button",
        "data-terminals-open": used.terminal,
      });
      openBtn.textContent = MESSAGES.cardOpenTerminal(used.window);
      openBtn.addEventListener("click", () => onOpenTerminal(used.terminal));
      actions.append(openBtn);
      card.append(actions);
    }
  }

  container.append(card);
}

export function registerTerminalToolCards(
  host: ToolCardRegistryHost,
  onOpenTerminal?: (terminalId: string) => void,
): () => void {
  const disposers: (() => void)[] = [];
  for (const toolName of ALL_TERMINAL_TOOLS) {
    disposers.push(
      host.registerToolCard({
        id: `pi.terminals.card.${toolName}`,
        match: (name) => name === toolName,
        order: 40,
        render: (container, tool) => renderTerminalToolCard(container, tool, onOpenTerminal),
      }),
    );
  }
  return () => {
    for (const d of disposers) d();
  };
}
