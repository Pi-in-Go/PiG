// Port of apps/p4/plugins/files/crumbs.tsx
// A path as crumbs, each a press going there: a wrapping line in a picker, one line in the Files pane.

import { icon } from "./icons.ts";
import { filesMessages } from "./messages.ts";
import { popupMenu } from "./popup_menu.ts";
import { btn, el, type FilesTop, isFullPath, pathWithin, replaceAll } from "./types.ts";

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

export function stepsOf(folder: string, home?: string, root = HOME): readonly CrumbStep[] {
  if (!isFullPath(folder)) {
    const steps = [{ name: root, path: "." }];
    let at = "";
    for (const name of folder.split("/")) {
      if (!name || name === ".") continue;
      at = at ? `${at}/${name}` : name;
      steps.push({ name, path: at });
    }
    return steps;
  }
  const below = Boolean(home && (folder === home || folder.startsWith(`${home}/`)));
  const drive = folder.slice(0, folder.indexOf("/") + 1);
  const first: CrumbStep = below ? { name: HOME, path: home! } : { name: drive, path: drive };
  const tail = folder.slice(first.path.length);
  const names = tail.split("/").filter((name) => name !== "");
  const steps: CrumbStep[] = [first];
  let at = first.path;
  for (const name of names) {
    at = at.endsWith("/") ? `${at}${name}` : `${at}/${name}`;
    steps.push({ name, path: at });
  }
  return steps;
}

/**
 * The steps down to `folder`, which is below the workspace's folder (`src`, `.`) or a full path: from the outermost
 * folder that opens, those above `~` too, else (`top` isn't known) from the workspace's folder, called `name`.
 */
function openSteps(folder: string, top: FilesTop | undefined, name: string): readonly CrumbStep[] {
  if (!top) return stepsOf(folder, undefined, name);
  const at = isFullPath(folder) ? folder : folder === "." ? top.folder : `${top.folder.replace(/\/$/, "")}/${folder}`;
  const steps = [...stepsOf(at, top.home)];
  if (steps[0]!.name === HOME) steps.unshift(...stepsOf(top.home).slice(0, -1));
  return steps.filter((step, i) => i === steps.length - 1 || pathWithin(top.top, step.path) !== step.path);
}

/**
 * The pane's one-line path: a menu of the full path and every folder above, nearest first, then the parent and the
 * folder itself. The parent stays in the menu even where there's room for its shortcut.
 */
export function renderPaneCrumbs(
  folder: string,
  top: FilesTop | undefined,
  name: string,
  onGo: (folder: string) => void,
): HTMLElement {
  const steps = openSteps(folder, top, name);
  const here = steps.at(-1)!;
  const parents = steps.slice(0, -1).reverse();
  const nav = el("nav", "pfp-path");
  nav.setAttribute("aria-label", here.path === "." ? name : here.path);
  nav.setAttribute("data-files-crumbs", "");
  const trail = el("ol", "pfp-path-trail");

  const trigger = btn("", "pfp-btn pfp-btn-ghost pfp-parents-btn", () => {});
  trigger.append(icon("folder-open"));
  trigger.setAttribute("aria-label", filesMessages.parentFolders);
  trigger.setAttribute("data-files-parents", "");
  const popup = popupMenu(trigger, "start");
  popup.menu.classList.add("pfp-parents");
  const full = el("p", "pfp-full-path", here.path === "." ? name : here.path);
  full.setAttribute("data-files-full-path", "");
  popup.menu.append(full);
  for (const step of parents) {
    const item = btn(step.name, "pfp-menu-item", popup.picked(() => onGo(step.path)));
    item.setAttribute("role", "menuitem");
    item.setAttribute("aria-label", step.path);
    item.setAttribute("data-files-ancestor", step.path);
    item.title = step.path;
    popup.menu.append(item);
  }
  const lead = el("li", "pfp-path-lead");
  lead.append(popup.root);
  trail.append(lead);

  const parent = parents[0];
  if (parent) {
    const li = el("li", "pfp-path-parent");
    const up = btn("", "pfp-btn pfp-btn-ghost pfp-crumb-btn pfp-path-up", () => onGo(parent.path));
    up.append(el("span", "pfp-path-name", parent.name));
    up.setAttribute("data-files-crumb", parent.path);
    up.title = parent.path;
    li.append(up, icon("chevron"));
    trail.append(li);
  }
  const last = el("li", "pfp-path-name", here.name);
  last.setAttribute("aria-current", "location");
  last.title = here.path;
  last.tabIndex = -1;
  trail.append(last);
  nav.append(trail);
  return nav;
}

export function renderCrumbs(
  folder: string | undefined,
  home: string | undefined,
  onGo: (folder: string) => void,
  root?: string,
): HTMLElement | null {
  if (!folder) return null;
  const nav = el("nav", "pfp-crumbs");
  const steps = stepsOf(folder, home, root);
  nav.setAttribute("aria-label", root && !folder.startsWith("/") ? steps.map((step) => step.name).join("/") : folder);
  nav.setAttribute("data-files-crumbs", "");

  const children: Node[] = [];
  steps.forEach((step, idx) => {
    if (idx === steps.length - 1) {
      const here = el("span", "pfp-crumb-here", step.name);
      here.setAttribute("aria-current", "location");
      here.tabIndex = -1;
      children.push(here);
    } else {
      const wrap = el("span", "pfp-crumb-step");
      const b = btn(step.name, "pfp-btn pfp-btn-ghost pfp-crumb-btn", () => onGo(step.path));
      b.setAttribute("data-files-crumb", step.path);
      const sep = el("span", "pfp-crumb-gap");
      sep.append(icon("chevron"));
      sep.setAttribute("aria-hidden", "true");
      wrap.append(b, sep);
      children.push(wrap);
    }
  });
  replaceAll(nav, ...children);
  return nav;
}
