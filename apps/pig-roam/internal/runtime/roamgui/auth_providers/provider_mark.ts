// SPDX-License-Identifier: MIT
// A model provider's mark (upstream providers/provider-marks.tsx): its logo in the text colour, else the first letter of its name.
// The logos are one file of the auth-providers plugin's assets, which Home reads too.

const LOGOS = "/plugins/@pig-roam/gui-auth-providers/assets/provider-logos.svg";
const WITH_LOGO = new Set(
  "amazon-bedrock ant-ling anthropic azure baseten cerebras cloudflare-ai-gateway cloudflare-workers-ai deepseek fireworks github-copilot google google-vertex groq huggingface kimi-coding meta minimax minimax-cn mistral moonshotai moonshotai-cn nvidia openai openai-codex opencode opencode-go openrouter qwen-token-plan qwen-token-plan-cn qwen-token-plan-individual qwen-token-plan-individual-cn together typesafe vercel-ai-gateway xai xiaomi xiaomi-token-plan-ams xiaomi-token-plan-cn xiaomi-token-plan-sgp zai zai-coding-cn".split(" "),
);

export function providerMark(provider: string): HTMLElement {
  const mark = document.createElement("span");
  mark.className = "provider-mark";
  mark.dataset.providerMark = provider;
  mark.setAttribute("aria-hidden", "true");
  if (!WITH_LOGO.has(provider)) {
    mark.classList.add("provider-mark-letter");
    mark.textContent = provider.slice(0, 1).toUpperCase();
    return mark;
  }
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  const use = document.createElementNS(ns, "use");
  use.setAttribute("href", `${LOGOS}#${provider}`);
  svg.append(use);
  mark.append(svg);
  return mark;
}

/** A compatible endpoint has no brand: the kind's own icon, as upstream. */
export function endpointMark(): HTMLElement {
  const mark = document.createElement("span");
  mark.className = "provider-mark provider-mark-endpoint";
  mark.setAttribute("aria-hidden", "true");
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", "M12 5a3 3 0 0 0-6 0 4 4 0 0 0-2 7 4 4 0 0 0 2 6 3 3 0 0 0 6 1zM12 5a3 3 0 0 1 6 0 4 4 0 0 1 2 7 4 4 0 0 1-2 6 3 3 0 0 1-6 1z");
  svg.append(path);
  mark.append(svg);
  return mark;
}
