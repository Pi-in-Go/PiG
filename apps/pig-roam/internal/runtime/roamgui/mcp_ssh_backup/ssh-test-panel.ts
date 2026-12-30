// Ported from upstream v1.10.0 plugins/ssh/test-panel.tsx.
// Renders live SSH probe steps, facts, details collapsible + copy button, and host-key trust / changed warnings.

import { sshMessages } from "./messages.ts";
import { btn, copyTextSafe, el, makeCollapsible, replaceAll } from "./types.ts";

export type StepName = "reach" | "hostKey" | "signIn" | "pi";
export type StepStatus = "waiting" | "running" | "passed" | "failed" | "attention" | "skipped";

export interface ProbeStep {
  readonly step: StepName;
  readonly status: StepStatus;
  readonly message: string | null;
  readonly details: string;
  readonly facts: readonly { readonly label: string; readonly value: string }[];
}

export interface HostKeyFinding {
  readonly match: "trusted" | "new" | "known" | "changed";
  readonly presented: readonly { readonly key: string; readonly type: string; readonly fingerprint: string }[];
}

export interface TestRun {
  readonly run: string;
  readonly status: "running" | "passed" | "failed";
  readonly steps: readonly ProbeStep[];
  readonly hostKey: HostKeyFinding | null;
}

const STEP_LABELS: Record<StepName, string> = {
  reach: sshMessages.stepReach,
  hostKey: sshMessages.stepHostKey,
  signIn: sshMessages.stepSignIn,
  pi: sshMessages.stepPi,
};

const STEP_MARKS: Record<StepStatus, string> = {
  waiting: "·",
  running: "…",
  passed: "✓",
  failed: "✕",
  attention: "!",
  skipped: "–",
};

export function renderDetails(details: string): HTMLElement | null {
  if (!details.trim()) return null;
  const inner = el("div", "pmsb-list");
  const pre = el("pre", "pmsb-code", details);
  pre.setAttribute("data-ssh-details", "");
  const copy = btn(sshMessages.details, "pmsb-btn", () => {
    copyTextSafe(details);
    copy.textContent = sshMessages.copied;
  });
  inner.append(pre, copy);
  return makeCollapsible(sshMessages.details, inner, { "data-ssh-details-toggle": "" });
}

export function renderTestPanel(
  container: HTMLElement,
  opts: { run: TestRun; onTrust?: (keys: readonly string[]) => void },
): void {
  const { run } = opts;
  const root = el("div", "pmsb-steps");
  root.setAttribute("aria-live", "polite");
  root.setAttribute("data-ssh-test", run.status);

  for (const step of run.steps) {
    const box = el("div", `pmsb-step pmsb-step-${step.status}`);
    box.setAttribute("data-ssh-step", step.step);
    box.setAttribute("data-ssh-step-status", step.status);
    box.appendChild(el("strong", "pmsb-heading", `${STEP_MARKS[step.status]} ${STEP_LABELS[step.step]}`));

    if (step.message) {
      const msg = el("p", step.status === "failed" ? "pmsb-error" : "pmsb-note", step.message);
      msg.setAttribute("data-ssh-step-message", "");
      box.appendChild(msg);
    }

    const det = renderDetails(step.details);
    if (det) box.appendChild(det);

    for (const fact of step.facts) {
      const kv = el("div", "pmsb-kv");
      kv.append(el("span", "pmsb-kv-key", fact.label), el("span", "", fact.value));
      box.appendChild(kv);
    }

    if (step.step === "hostKey" && run.hostKey && run.hostKey.match !== "trusted") {
      const keyList = el("div", "pmsb-list");
      for (const pk of run.hostKey.presented) {
        const line = el("code", "pmsb-code", sshMessages.keyFacts(pk.type, pk.fingerprint));
        line.setAttribute("data-ssh-presented", pk.fingerprint);
        keyList.appendChild(line);
      }
      if (opts.onTrust) {
        const changed = run.hostKey.match === "changed";
        keyList.appendChild(
          btn(
            changed ? sshMessages.trustNew : sshMessages.trust,
            changed ? "pmsb-btn pmsb-btn-danger" : "pmsb-btn pmsb-btn-primary",
            () => opts.onTrust!(run.hostKey!.presented.map((p) => p.key)),
            { attrs: { "data-ssh-trust": run.hostKey.match } },
          ),
        );
      }
      box.appendChild(keyList);
    }

    root.appendChild(box);
  }

  replaceAll(container, root);
}

/** Converts PiG Roam's POST /api/ssh/test TCP probe response into a TestRun for TestPanel. */
export function testRunFromTcpProbe(
  runId: string,
  res: { reachable: boolean; host: string; port: number; latencyMs: number; error?: string },
): TestRun {
  const reachStep: ProbeStep = {
    step: "reach",
    status: res.reachable ? "passed" : "failed",
    message: res.reachable ? `TCP reachable on ${res.host}:${res.port}` : res.error || "Connection failed.",
    details: res.reachable ? "" : res.error || "",
    facts: [
      { label: sshMessages.factAddress, value: `${res.host}:${res.port}` },
      { label: sshMessages.factLatency, value: `${res.latencyMs} ms` },
    ],
  };
  const skipped = (step: StepName): ProbeStep => ({
    step,
    status: "skipped",
    message: sshMessages.tcpOnlyNote,
    details: "",
    facts: [],
  });
  return {
    run: runId,
    status: res.reachable ? "passed" : "failed",
    steps: [reachStep, skipped("hostKey"), skipped("signIn"), skipped("pi")],
    hostKey: null,
  };
}
