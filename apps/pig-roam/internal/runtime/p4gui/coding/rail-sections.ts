// Port of apps/p4/plugins/coding/rail-sections.tsx.
// Renders the Places tree section: sessions (with "N older" fold), child places, grouped things
// ("N inherited", "N disabled"), and the root Archive fold (with Restore and Delete).

import { createIcon, el, iconButton, matchesWords } from "./dom.ts";
import { createParts, type Parts, syncChildren } from "./keep.ts";
import { rowKeyOf } from "./rail-model.ts";
import { railRowValues, renderRailRow, renderRowFold } from "./rail-row-view.ts";
import {
  type ArchivedItemRow,
  type IconName,
  type LevelThings,
  MSG,
  type RailDialog,
  type RailModel,
  type RailRow,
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
  /** The rows kept from the last draw and which lists are unfolded; none: a section of its own. */
  parts?: Parts;
  /** Draws again after a fold or a closed menu; none: this section alone. */
  onRedraw?: () => void;
}

/** Whether a row's actions menu is open: the row waits with its changes until it closes. */
const menuOpen = (node: HTMLElement): boolean => node.querySelector("[role=menu]") !== null;

/**
 * The Places tree. Drawn again with the same `parts`, it answers the same nodes with only the changed rows built anew,
 * the result being the one a first draw of the same model gives.
 */
export function renderPlacesSection(opts: PlacesSectionOptions): HTMLElement {
  const parts = opts.parts ?? createParts();
  const { root, model, narrow, onDialog } = opts;
  const redraw =
    opts.onRedraw ??
    (() => {
      renderPlacesSection({ ...opts, parts });
      parts.settle();
    });
  const nav = parts.keep("places", [root], () =>
    el("div", { className: "pgc-places", dataset: { codingPlaces: root } })
  );

  const olderOpenSet = parts.state("places:older", () => new Set<WorkspaceId>());
  const groupOpenSet = parts.state("places:groups", () => new Set<string>());
  const foldOpenSet = parts.state("places:folds", () => new Set<string>());
  const flip = (set: Set<string>, key: string) => (open: boolean) => {
    if (open) set.add(key);
    else set.delete(key);
    redraw();
  };

  const renderFoldLine = (
    key: string,
    cfg: {
      title: string;
      icon?: IconName;
      open: boolean;
      greyed?: boolean;
      nameAttr: Record<string, string>;
      foldAttr: Record<string, string>;
      onToggle: (next: boolean) => void;
    }
  ): HTMLElement =>
    parts.keep(`line:${key}`, [cfg.title, cfg.icon, cfg.open, Boolean(cfg.greyed), Boolean(narrow)], () => {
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
    });

  const rowLine = (key: string, row: RailRow): HTMLElement =>
    parts.keep(`row:${key}`, railRowValues(row, model, narrow), () =>
      renderRailRow({ row, model, narrow, onDialog, onMenuClosed: redraw }), { hold: menuOpen });

  /** One list item: its `li` stays while its key does, its line and nested list are brought up to date inside. */
  const item = (key: string, dataset: Record<string, string>, children: HTMLElement[]): HTMLElement => {
    const li = parts.keep(`item:${key}`, [], () => el("li", { className: "pgc-rail-item", dataset }));
    syncChildren(li, children);
    return li;
  };

  const thingItem = (row: ThingRailRow, levelId: string, folded?: "above" | "hidden"): HTMLElement => {
    const key = `${levelId}:${folded || "here"}:${row.thing}`;
    return item(key, { codingItem: row.thing, ...(folded ? { codingFolded: folded } : {}) }, [rowLine(key, row)]);
  };

  const renderGroup = (group: ThingGroup, levelId: string, folded?: "above"): HTMLElement => {
    if (group.rows.length === 1) return thingItem(group.rows[0], levelId, folded);
    const key = `${levelId}:${folded || "here"}:group:${group.key}`;
    const open = groupOpenSet.has(key);
    const children = [
      renderFoldLine(key, {
        title: group.title,
        icon: group.icon,
        open,
        greyed: Boolean(folded),
        nameAttr: { "data-coding-group-name": group.key },
        foldAttr: { "data-coding-things-group": group.key },
        onToggle: flip(groupOpenSet, key),
      }),
    ];
    if (open) {
      const sub = parts.keep(`list:${key}`, [], () => el("ul", { className: "pgc-rail-list pgc-nested" }));
      syncChildren(sub, group.rows.map((r) => thingItem(r, levelId, folded)));
      children.push(sub);
    }
    return item(key, { codingGroupItem: group.key, ...(folded ? { codingFolded: folded } : {}) }, children);
  };

  const quiet = (key: string, className: string, text: string): HTMLElement =>
    parts.keep(`quiet:${key}`, [className, text], () => el("li", { className, text }));

  const renderFold = (
    which: "above" | "hidden",
    levelId: string,
    title: string,
    rows: () => HTMLElement[]
  ): HTMLElement => {
    const key = `${levelId}:${which}`;
    const open = foldOpenSet.has(key);
    const holder = parts.keep(`fold:${key}`, [], () => el("div", { dataset: { codingThingsFoldWrap: which } }));
    const head = item(`${key}:fold`, {}, [
      renderFoldLine(`${key}:fold`, {
        title,
        open,
        nameAttr: { "data-coding-things-fold-name": which },
        foldAttr: { "data-coding-things-fold": which },
        onToggle: flip(foldOpenSet, key),
      }),
    ]);
    syncChildren(holder, open ? [head, ...rows()] : [head]);
    return holder;
  };

  const renderThings = (levelId: string, things: LevelThings): HTMLElement[] => {
    if (things.kind === "loading") return [quiet(levelId, "pgc-quiet", MSG.loadingThings)];
    if (things.kind === "failed") {
      return [quiet(levelId, "pgc-error-line", `${MSG.thingsFailed} ${things.error}`)];
    }
    const out = things.here.map((g) => renderGroup(g, levelId));
    if (things.aboveCount > 0) {
      out.push(
        renderFold("above", levelId, MSG.fromAboveCount(things.aboveCount), () =>
          things.above.map((g) => renderGroup(g, levelId, "above"))
        )
      );
    }
    if (things.hidden.length > 0) {
      out.push(
        renderFold("hidden", levelId, MSG.hiddenCount(things.hidden.length), () =>
          things.hidden.map((r) => thingItem(r, levelId, "hidden"))
        )
      );
    }
    return out;
  };

  const filterQuery = (opts.filterQuery || "").trim();
  const matchesFilter = (name: string, extra?: string) =>
    !filterQuery || matchesWords(extra ? `${name} ${extra}` : name, filterQuery);

  const renderLevel = (workspace: WorkspaceId): HTMLElement | null => {
    const level = model.level(workspace);
    if (!level) return null;

    const children: HTMLElement[] = [];
    // Two sessions of one id (two harnesses) are two rows.
    const times = new Map<string, number>();
    const keyOf = (id: string): string => {
      const n = times.get(id) ?? 0;
      times.set(id, n + 1);
      return n === 0 ? `${workspace}:${id}` : `${workspace}:${id}#${n}`;
    };

    const olderShown =
      Boolean(filterQuery) ||
      olderOpenSet.has(workspace) ||
      level.older.some((r) => rowKeyOf(r) === model.selected);
    const visibleSessions = (olderShown ? [...level.sessions, ...level.older] : level.sessions).filter((s) =>
      matchesFilter(s.name, s.cwd)
    );

    for (const sRow of visibleSessions) {
      const key = keyOf(sRow.workspace);
      children.push(item(key, { codingItem: sRow.workspace, codingItemOf: "session" }, [rowLine(key, sRow)]));
    }

    if (!filterQuery && level.older.length > 0 && !olderShown) {
      const older = parts.keep(`older:${workspace}`, [level.older.length], () => {
        const olderBtn = el("button", {
          className: "pgc-btn pgc-btn-ghost pgc-fold-button",
          attrs: { type: "button" },
          dataset: { codingOlder: String(level.older.length) },
          text: MSG.older(level.older.length),
        });
        olderBtn.addEventListener("click", () => flip(olderOpenSet, workspace)(true));
        return olderBtn;
      });
      children.push(item(`${workspace}:older`, {}, [older]));
    }

    for (const pRow of level.places) {
      const placeMatches = matchesFilter(pRow.name, pRow.cwd);
      const isExpanded = Boolean(filterQuery) || model.expanded(pRow.workspace);
      const nested = isExpanded ? renderLevel(pRow.workspace) : null;
      const shown = nested && nested.childElementCount > 0 ? nested : null;
      if (filterQuery && !placeMatches && !shown) continue;
      shown?.classList.add("pgc-nested");
      const key = keyOf(pRow.workspace);
      const line = rowLine(key, pRow);
      children.push(
        item(key, { codingItem: pRow.workspace, codingItemOf: "place" }, shown ? [line, shown] : [line])
      );
    }

    if (!filterQuery && level.things) children.push(...renderThings(workspace, level.things));

    const list = parts.keep(`level:${workspace}`, [], () =>
      el("ul", { className: "pgc-rail-list", dataset: { codingLevel: workspace } })
    );
    syncChildren(list, children);
    return list;
  };

  const tree = renderLevel(root);

  // Archive fold at the end of Places section.
  const archiveWrap = parts.keep("archive", [model.archiveOpen], () =>
    el("div", {
      className: "pgc-archive-wrap",
      dataset: { codingArchive: model.archiveOpen ? "open" : "folded" },
    })
  );
  const archiveBtn = parts.keep("archive:fold", [model.archiveOpen], () => {
    const btn = el("button", {
      className: "pgc-plain-row",
      attrs: { type: "button", "aria-expanded": String(model.archiveOpen) },
      dataset: { codingArchiveFold: "" },
      children: [
        createIcon("archive"),
        el("span", { className: "pgc-rail-name", text: MSG.archive }),
        createIcon(model.archiveOpen ? "collapse" : "expand"),
      ],
    });
    btn.addEventListener("click", () => model.setArchiveOpen(!model.archiveOpen));
    return btn;
  });
  const archiveChildren: HTMLElement[] = [archiveBtn];
  if (model.archiveOpen) {
    const archived = model.archive;
    if (archived.length === 0) {
      archiveChildren.push(
        parts.keep("archive:none", [], () => el("div", { className: "pgc-quiet", text: MSG.nothingArchived }))
      );
    } else {
      const archList = parts.keep("archive:list", [root], () =>
        el("ul", { className: "pgc-rail-list pgc-archived-list", dataset: { codingArchived: root } })
      );
      const ids = new Set<string>();
      const rows: HTMLElement[] = [];
      for (const each of archived) {
        if (ids.has(each.workspace)) continue;
        ids.add(each.workspace);
        rows.push(
          parts.keep(
            `archive:${each.workspace}`,
            [each.name, each.parent, each.parentName, each.workspaceKind, Boolean(narrow)],
            () => renderArchivedRow(each, root, model, narrow, onDialog)
          )
        );
      }
      syncChildren(archList, rows);
      archiveChildren.push(archList);
    }
  }
  syncChildren(archiveWrap, archiveChildren);
  syncChildren(nav, [tree, archiveWrap]);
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
  // One restore at a time, however often the name or its button is pressed.
  let restoring = false;
  const restore = async () => {
    if (restoring) return;
    restoring = true;
    try {
      await model.restoreArchived(item);
    } catch (err: any) {
      const failed = el("div", {
        className: "pgc-error-line",
        attrs: { role: "alert" },
        text: String(err?.message || err || "Restore failed."),
      });
      syncChildren(row, [line, failed]);
    } finally {
      restoring = false;
    }
  };
  textWrap.addEventListener("click", () => void restore());

  const restoreBtn = iconButton({
    icon: "unarchive",
    label: MSG.restore(item.name),
    className: narrow ? "pgc-touch" : undefined,
    attrs: { "data-coding-restore": item.workspace },
    onClick: () => void restore(),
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
