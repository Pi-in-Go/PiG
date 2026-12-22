// Port of apps/p4/plugins/files/crumbs.tsx
// Renders a breadcrumb trail for a folder path (`~` when under home, `/` otherwise).

import { btn, el, replaceAll } from "./types.ts";

export const HOME = "~";

export function shortened(folder: string, home?: string): string {
  if (home === undefined || home === "") return folder;
  if (folder === home) return HOME;
  return folder.startsWith(`${home}/`) ? `${HOME}${folder.slice(home.length)}` : folder;
}

export interface CrumbStep {
  readonly name: string;
  readonly path: string;
}

export function stepsOf(folder: string, home?: string): readonly CrumbStep[] {
  if (!folder.startsWith("/")) {
    const steps = [{ name: HOME, path: "." }];
    let at = "";
    for (const name of folder.split("/")) {
      if (!name || name === ".") continue;
      at = at ? `${at}/${name}` : name;
      steps.push({ name, path: at });
    }
    return steps;
  }
  const below = Boolean(home && (folder === home || folder.startsWith(`${home}/`)));
  const first: CrumbStep = below ? { name: HOME, path: home! } : { name: "/", path: "/" };
  const tail = below ? folder.slice(home!.length) : folder;
  const names = tail.split("/").filter((name) => name !== "");
  const steps: CrumbStep[] = [first];
  let at = first.path;
  for (const name of names) {
    at = at === "/" ? `/${name}` : `${at}/${name}`;
    steps.push({ name, path: at });
  }
  return steps;
}

export function renderCrumbs(
  folder: string | undefined,
  home: string | undefined,
  onGo: (folder: string) => void,
): HTMLElement | null {
  if (!folder) return null;
  const nav = el("nav", "pfp-crumbs");
  nav.setAttribute("aria-label", folder);
  nav.setAttribute("data-files-crumbs", "");

  const steps = stepsOf(folder, home);
  const children: Node[] = [];
  steps.forEach((step, idx) => {
    if (idx === steps.length - 1) {
      const here = el("span", "pfp-crumb-here", step.name);
      here.setAttribute("aria-current", "location");
      children.push(here);
    } else {
      const wrap = el("span", "pfp-crumb-step");
      const b = btn(step.name, "pfp-btn pfp-btn-ghost pfp-crumb-btn", () => onGo(step.path));
      b.setAttribute("data-files-crumb", step.path);
      const sep = el("span", "pfp-crumb-gap", "›");
      sep.setAttribute("aria-hidden", "true");
      wrap.append(b, sep);
      children.push(wrap);
    }
  });
  replaceAll(nav, ...children);
  return nav;
}
