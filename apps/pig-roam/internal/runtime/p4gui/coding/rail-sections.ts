// Port of apps/p4/plugins/coding/rail-sections.tsx.
// Renders the Places tree section: sessions (with "N older" fold), child places, grouped things
// ("N inherited", "N disabled"), and the root Archive fold (with Restore and Delete).

import { createIcon, el, iconButton, matchesWords } from "./dom.ts";
import { rowKeyOf } from "./rail-model.ts";
import { renderRailRow, renderRowFold } from "./rail-row-view.ts";
import {
  type ArchivedItemRow,
  type IconName,
  type LevelThings,
  MSG,
  type RailDialog,
  type RailModel,
  type ThingGroup,
  type ThingRailRow,
  type WorkspaceId,
} from "./types.ts";

export interface PlacesSectionOptions {
  root: WorkspaceId;
  model: RailModel;
  narrow?: boolean;
  filterQuery?: string;
  onDialog: (dialog: RailDialog) => void;
}

export function renderPlacesSection(opts: PlacesSectionOptions): HTMLElement {
  const { root, model, narrow, onDialog } = opts;
  const nav = el("div", {
    className: "pgc-places",
    dataset: { codingPlaces: root },
  });

  const olderOpenSet = new Set<WorkspaceId>();
  const groupOpenSet = new Set<string>();
  const foldOpenSet = new Set<string>();

  const renderFoldLine = (cfg: {
    title: string;
    icon?: IconName;
    open: boolean;
    greyed?: boolean;
    nameAttr: Record<string, string>;
    foldAttr: Record<string, string>;
    onToggle: (next: boolean) => void;
  }): HTMLElement => {
    const line = el("div", { className: "pgc-rail-line" });
    const btn = el("button", {
      className: cfg.greyed ? "pgc-rail-link pgc-from-above pgc-group-name" : "pgc-rail-link pgc-group-name",
      attrs: {
        type: "button",
        "aria-expanded": String(cfg.open),
        ...cfg.nameAttr,
      },
      children: [
        cfg.icon ? createIcon(cfg.icon) : el("span", { className: "pgc-icon-spacer" }),
        el("span", { className: "pgc-rail-name", text: cfg.title }),
      ],
    });
    btn.addEventListener("click", () => cfg.onToggle(!cfg.open));
    line.append(
      btn,
      renderRowFold({
        name: cfg.title,
        open: cfg.open,
        narrow,
        dataAttrs: cfg.foldAttr,
        onToggle: cfg.onToggle,
      }),
      el("span", { className: "pgc-fill" })
    );
    return line;
  };

  const renderThingItem = (row: ThingRailRow, folded?: "above" | "hidden"): HTMLElement =>
    el("li", {
      className: "pgc-rail-item",
      dataset: { codingItem: row.thing, ...(folded ? { codingFolded: folded } : {}) },
      children: [renderRailRow({ row, model, narrow, onDialog })],
    });

  const renderGroup = (group: ThingGroup, levelId: string, folded?: "above"): HTMLElement => {
    if (group.rows.length === 1) {
      return renderThingItem(group.rows[0], folded);
    }
    const gKey = `${levelId}:${folded || "here"}:${group.key}`;
    const li = el("li", {
      className: "pgc-rail-item",
      dataset: { codingGroupItem: group.key, ...(folded ? { codingFolded: folded } : {}) },
    });
    const rerender = () => {
      const open = groupOpenSet.has(gKey);
      li.replaceChildren(
        renderFoldLine({
          title: group.title,
          icon: group.icon,
          open,
          greyed: Boolean(folded),
          nameAttr: { "data-coding-group-name": group.key },
          foldAttr: { "data-coding-things-group": group.key },
          onToggle: (next) => {
            if (next) groupOpenSet.add(gKey);
            else groupOpenSet.delete(gKey);
            rerender();
          },
        })
      );
      if (open) {
        const sub = el("ul", { className: "pgc-rail-list pgc-nested" });
        for (const r of group.rows) {
          sub.appendChild(renderThingItem(r, folded));
        }
        li.appendChild(sub);
      }
    };
    rerender();
    return li;
  };

  const appendThings = (list: HTMLElement, levelId: string, things: LevelThings) => {
    if (things.kind === "loading") {
      list.appendChild(el("li", { className: "pgc-quiet", text: MSG.loadingThings }));
      return;
    }
    if (things.kind === "failed") {
      list.appendChild(el("li", { className: "pgc-error-line", text: `${MSG.thingsFailed} ${things.error}` }));
      return;
    }
    for (const g of things.here) {
      list.appendChild(renderGroup(g, levelId));
    }
    if (things.aboveCount > 0) {
      const key = `${levelId}:above`;
      const holder = el("div", { dataset: { codingThingsFoldWrap: "above" } });
      const draw = () => {
        const open = foldOpenSet.has(key);
        holder.replaceChildren(
          el("li", {
            className: "pgc-rail-item",
            children: [
              renderFoldLine({
                title: MSG.fromAboveCount(things.aboveCount),
                open,
                nameAttr: { "data-coding-things-fold-name": "above" },
                foldAttr: { "data-coding-things-fold": "above" },
                onToggle: (next) => {
                  if (next) foldOpenSet.add(key);
                  else foldOpenSet.delete(key);
                  draw();
                },
              }),
            ],
          })
        );
        if (open) {
          for (const g of things.above) {
            holder.appendChild(renderGroup(g, levelId, "above"));
          }
        }
      };
      draw();
      list.appendChild(holder);
    }
    if (things.hidden.length > 0) {
      const key = `${levelId}:hidden`;
      const holder = el("div", { dataset: { codingThingsFoldWrap: "hidden" } });
      const draw = () => {
        const open = foldOpenSet.has(key);
        holder.replaceChildren(
          el("li", {
            className: "pgc-rail-item",
            children: [
              renderFoldLine({
                title: MSG.hiddenCount(things.hidden.length),
                open,
                nameAttr: { "data-coding-things-fold-name": "hidden" },
                foldAttr: { "data-coding-things-fold": "hidden" },
                onToggle: (next) => {
                  if (next) foldOpenSet.add(key);
                  else foldOpenSet.delete(key);
                  draw();
                },
              }),
            ],
          })
        );
        if (open) {
          for (const r of things.hidden) {
            holder.appendChild(renderThingItem(r, "hidden"));
          }
        }
      };
      draw();
      list.appendChild(holder);
    }
  };

  const filterQuery = (opts.filterQuery || "").trim();
  const matchesFilter = (name: string, extra?: string) =>
    !filterQuery || matchesWords(extra ? `${name} ${extra}` : name, filterQuery);

  const renderLevel = (workspace: WorkspaceId): HTMLElement | null => {
    const level = model.level(workspace);
    if (!level) return null;

    const list = el("ul", {
      className: "pgc-rail-list",
      dataset: { codingLevel: workspace },
    });

    const olderShown =
      Boolean(filterQuery) ||
      olderOpenSet.has(workspace) ||
      level.older.some((r) => rowKeyOf(r) === model.selected);
    const visibleSessions = (olderShown ? [...level.sessions, ...level.older] : level.sessions).filter((s) =>
      matchesFilter(s.name, s.cwd)
    );

    for (const sRow of visibleSessions) {
      list.appendChild(
        el("li", {
          className: "pgc-rail-item",
          dataset: { codingItem: sRow.workspace, codingItemOf: "session" },
          children: [renderRailRow({ row: sRow, model, narrow, onDialog })],
        })
      );
    }

    if (!filterQuery && level.older.length > 0 && !olderShown) {
      const olderBtn = el("button", {
        className: "pgc-btn pgc-btn-ghost pgc-fold-button",
        attrs: { type: "button" },
        dataset: { codingOlder: String(level.older.length) },
        text: MSG.older(level.older.length),
      });
      olderBtn.addEventListener("click", () => {
        olderOpenSet.add(workspace);
        const nextLevel = renderLevel(workspace);
        if (nextLevel && list.parentNode) {
          list.replaceChildren(...Array.from(nextLevel.childNodes));
        }
      });
      list.appendChild(el("li", { className: "pgc-rail-item", children: [olderBtn] }));
    }

    for (const pRow of level.places) {
      const placeMatches = matchesFilter(pRow.name, pRow.cwd);
      const isExpanded = Boolean(filterQuery) || model.expanded(pRow.workspace);
      const nested = isExpanded ? renderLevel(pRow.workspace) : null;
      if (filterQuery && !placeMatches && (!nested || nested.childElementCount === 0)) {
        continue;
      }
      const item = el("li", {
        className: "pgc-rail-item",
        dataset: { codingItem: pRow.workspace, codingItemOf: "place" },
        children: [renderRailRow({ row: pRow, model, narrow, onDialog })],
      });
      if (nested && nested.childElementCount > 0) {
        nested.classList.add("pgc-nested");
        item.appendChild(nested);
      }
      list.appendChild(item);
    }

    if (!filterQuery && level.things) {
      appendThings(list, workspace, level.things);
    }

    return list;
  };

  const tree = renderLevel(root);
  if (tree) nav.appendChild(tree);

  // Archive fold at the end of Places section.
  const archiveWrap = el("div", {
    className: "pgc-archive-wrap",
    dataset: { codingArchive: model.archiveOpen ? "open" : "folded" },
  });
  const archiveBtn = el("button", {
    className: "pgc-plain-row",
    attrs: { type: "button", "aria-expanded": String(model.archiveOpen) },
    dataset: { codingArchiveFold: "" },
    children: [
      createIcon("archive"),
      el("span", { className: "pgc-rail-name", text: MSG.archive }),
      createIcon(model.archiveOpen ? "collapse" : "expand"),
    ],
  });
  archiveBtn.addEventListener("click", () => model.setArchiveOpen(!model.archiveOpen));
  archiveWrap.appendChild(archiveBtn);

  if (model.archiveOpen) {
    if (model.archive.length === 0) {
      archiveWrap.appendChild(el("div", { className: "pgc-quiet", text: MSG.nothingArchived }));
    } else {
      const archList = el("ul", {
        className: "pgc-rail-list pgc-archived-list",
        dataset: { codingArchived: root },
      });
      for (const item of model.archive) {
        archList.appendChild(renderArchivedRow(item, root, model, narrow, onDialog));
      }
      archiveWrap.appendChild(archList);
    }
  }

  nav.appendChild(archiveWrap);
  return nav;
}

function renderArchivedRow(
  item: ArchivedItemRow,
  root: WorkspaceId,
  model: RailModel,
  narrow: boolean | undefined,
  onDialog: (dialog: RailDialog) => void
): HTMLElement {
  const row = el("li", {
    className: "pgc-rail-item pgc-archived-row",
    dataset: { codingArchivedRow: item.workspace },
  });
  const line = el("div", { className: "pgc-rail-line" });
  const textWrap = el("button", {
    className: "pgc-archived pgc-archived-trigger",
    attrs: {
      type: "button",
      "aria-label": MSG.restore(item.name),
      title: MSG.restore(item.name),
    },
    dataset: { codingArchivedClick: item.workspace },
    children: [
      el("span", { className: "pgc-archived-name", text: item.name, dataset: { codingArchivedName: "" } }),
      item.parent && item.parent !== root
        ? el("span", {
            className: "pgc-archived-place",
            text: MSG.archivedIn(item.parentName || item.parent),
            dataset: { codingArchivedIn: item.parent },
          })
        : null,
    ],
  });
  textWrap.addEventListener("click", () => {
    void model.restoreArchived(item);
  });

  const restoreBtn = iconButton({
    icon: "unarchive",
    label: MSG.restore(item.name),
    className: narrow ? "pgc-touch" : undefined,
    attrs: { "data-coding-restore": item.workspace },
    onClick: () => {
      void model.restoreArchived(item);
    },
  });
  const deleteBtn = iconButton({
    icon: "delete",
    label: MSG.deleteArchived(item.name),
    className: narrow ? "pgc-danger pgc-touch" : "pgc-danger",
    attrs: { "data-coding-delete-archived": item.workspace },
    onClick: () => {
      onDialog({
        kind: "remove",
        row: {
          kind: "workspace",
          workspace: item.workspace,
          parent: item.parent,
          workspaceKind: item.workspaceKind,
          name: item.name,
          archived: true,
          presence: { kind: "present" },
        },
        remove: () => model.deleteArchived(item),
      });
    },
  });

  line.append(textWrap, restoreBtn, deleteBtn);
  row.appendChild(line);
  return row;
}
