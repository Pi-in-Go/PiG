// Pure DOM port of apps/p4/plugins/things/thing-row-sheet.tsx, link-rows.tsx, and offers-hold.tsx.
import {
  type LinkRow,
  type ManagedRow,
  type Offer,
  el,
  formatExpiry,
  formatShortTime,
  makeErrorLine,
  renderLines,
  rungLabel,
  setErrorLine,
} from "./types.ts";
import { openConfirmSheet, openRowSheet, type SheetHandle } from "./row-sheet.ts";
import { ActionRow, CheckRow, InputRow, PickRow, RowHeading, RowList, RowNote, ValueRow } from "./rows.ts";
import { setterText } from "./privacy-share.ts";
import { FilePolicyLines, type FilePolicyInfo } from "./file-policy-lines.ts";
import { QrImage, validateQrLinkUrl } from "./qr-code.ts";

export interface ThingRowSheetProps {
  readonly row: ManagedRow;
  readonly from: string;
  readonly canRename?: boolean;
  readonly canMove?: boolean;
  readonly canHide?: boolean;
  readonly policy?: FilePolicyInfo | "loading" | null;
  readonly fixedLine?: string;
  readonly hiddenLine?: string;
  readonly onOpen?: (row: ManagedRow) => void;
  readonly onRename?: (row: ManagedRow, nextName: string) => Promise<unknown> | void;
  readonly onMove?: (row: ManagedRow) => void;
  readonly onOverride?: (row: ManagedRow) => void;
  readonly onDelete?: (row: ManagedRow) => Promise<unknown> | void;
  readonly onHide?: (row: ManagedRow, shown: boolean) => Promise<unknown> | void;
  readonly onClose: () => void;
  readonly mount?: HTMLElement;
}

export function openThingRowSheet({
  row,
  from,
  canRename = false,
  canMove = false,
  canHide = false,
  policy,
  fixedLine = "Part of this workspace: it can't be removed or moved.",
  hiddenLine = "Disabled here: none of these apply here and below.",
  onOpen,
  onRename,
  onMove,
  onOverride,
  onDelete,
  onHide,
  onClose,
  mount,
}: ThingRowSheetProps): SheetHandle {
  const here = row.from === null;
  const override = !here && Boolean(row.override);
  const note = here
    ? row.fixed
      ? fixedLine
      : canMove
        ? "Delete removes it for everyone, everywhere."
        : undefined
    : canHide
      ? override
        ? hiddenLine
        : `Disable here turns it off at this place and below; it stays in ${from}.`
      : undefined;

  const line = here
    ? row.name === row.kind
      ? `lives in ${from}`
      : `${row.kind} · lives in ${from}`
    : row.name === row.kind
      ? `from ${from}`
      : `${row.kind} · from ${from}`;

  return openRowSheet({
    icon: here ? "◆" : "◇",
    title: row.name,
    line,
    note,
    data: { "data-things-thing-sheet": row.thing },
    onClose,
    mount,
    onRename:
      here && row.letIn && canRename && onRename
        ? (nextName) => onRename(row, nextName)
        : undefined,
    body: ({ close, rename }) => {
      const errLine = makeErrorLine();
      const actions: HTMLLIElement[] = [];

      if (row.letIn && onOpen) {
        actions.push(
          ActionRow({
            label: "Open",
            icon: "›",
            plain: true,
            data: { "data-things-row-open": row.thing },
            onChoose: () => {
              onOpen(row);
              close();
            },
          })
        );
      }
      if (here && row.letIn && canRename && onRename) {
        actions.push(
          ActionRow({
            label: "Rename",
            icon: "✎",
            plain: true,
            data: { "data-things-row-rename": row.thing },
            onChoose: rename,
          })
        );
      }
      if (here && !row.fixed && row.letIn && canMove && onMove) {
        actions.push(
          ActionRow({
            label: "Move…",
            icon: "↗",
            plain: true,
            data: { "data-things-row-move": row.thing },
            onChoose: () => onMove(row),
          })
        );
      }
      if (override && !row.hidden && onOverride) {
        actions.push(
          ActionRow({
            label: "Override here",
            icon: "+",
            plain: true,
            data: { "data-things-row-override": row.thing },
            onChoose: () => {
              onOverride(row);
              close();
            },
          })
        );
      }
      if (here && !row.fixed && canMove && onDelete) {
        actions.push(
          ActionRow({
            label: "Delete",
            icon: "⌫",
            danger: true,
            data: { "data-things-row-delete": row.thing },
            onChoose: () => {
              openConfirmSheet({
                title: `Delete “${row.name}”?`,
                text: "Delete removes it for everyone, everywhere.",
                act: "Delete",
                danger: true,
                mount,
                data: { "data-things-confirm-delete": row.thing },
                onClose: () => {},
                onConfirm: async () => {
                  await onDelete(row);
                  close();
                },
              });
            },
          })
        );
      }
      if (!here && canHide && onHide) {
        actions.push(
          ActionRow({
            label: row.hidden ? "Enable" : "Disable here",
            icon: row.hidden ? "◉" : "⊘",
            danger: !row.hidden,
            data: { "data-things-row-hide": row.thing },
            onChoose: async () => {
              setErrorLine(errLine);
              try {
                await onHide(row, Boolean(row.hidden));
                close();
              } catch (err) {
                setErrorLine(errLine, err instanceof Error ? err.message : String(err));
              }
            },
          })
        );
      }

      const nodes: Node[] = [];
      const policyNode = FilePolicyLines({ row, policy });
      if (policyNode) nodes.push(policyNode);
      nodes.push(RowList({ children: actions }), errLine);
      return nodes;
    },
  });
}

export function linkDisplayName(link: LinkRow): string {
  return link.note?.trim() || (link.target ? link.target.name : "Invite link");
}

export function LinkRowView({
  link,
  onOpen,
}: {
  readonly link: LinkRow;
  readonly onOpen: () => void;
}): HTMLLIElement {
  const usesText = link.uses === "unlimited" ? `${link.used} of unlimited` : `${link.used} of ${link.uses}`;
  const sub = [rungLabel(link.role), usesText, formatExpiry(link.expiresAt)].join(" · ");
  return ValueRow({
    icon: "🔗",
    label: renderLines(linkDisplayName(link), sub),
    onChoose: onOpen,
    data: { "data-things-link": link.invite },
  });
}

export interface LinkSheetProps {
  readonly link: LinkRow;
  readonly shareUrl?: string;
  readonly canRevoke?: boolean;
  readonly onRevoke?: (opts: { invite: string; removePeople: boolean }) => Promise<unknown> | void;
  readonly onOpenPerson?: (personId: string) => void;
  readonly onClose: () => void;
  readonly mount?: HTMLElement;
}

export function openLinkSheet({
  link,
  shareUrl,
  canRevoke = false,
  onRevoke,
  onOpenPerson,
  onClose,
  mount,
}: LinkSheetProps): SheetHandle {
  const name = linkDisplayName(link);
  const targetLabel = link.target ? link.target.name : "this place";
  const safeShareUrl = shareUrl ? validateQrLinkUrl(shareUrl) : null;
  return openRowSheet({
    icon: "🔗",
    title: name,
    line: `Invite link · ${targetLabel}`,
    note: safeShareUrl
      ? "Share this link or scan the QR code. It is shown only once."
      : "The link itself was shown once, when it was made.",
    data: { "data-things-link-sheet": link.invite },
    onClose,
    mount,
    body: ({ close }) => {
      const nodes: Node[] = [];
      if (safeShareUrl) {
        const qr = QrImage({ url: safeShareUrl, label: `Invite link QR code for ${name}` });
        if (qr) nodes.push(qr);
        nodes.push(el("p", { className: "pt-invite-url", text: safeShareUrl, data: { "data-things-invite-url": "" } }));
      }
      const metaRows: HTMLLIElement[] = [
        ValueRow({ label: "Points to", value: targetLabel }),
        ValueRow({ label: "Their role", value: rungLabel(link.role) }),
        ValueRow({
          label: "Uses",
          value: link.uses === "unlimited" ? `${link.used} of unlimited` : `${link.used} of ${link.uses}`,
        }),
        ValueRow({ label: "Expires", value: formatShortTime(link.expiresAt) }),
        ValueRow({ label: "Made by", value: setterText(link.by) }),
      ];
      if (link.group) {
        metaRows.push(ValueRow({ icon: "👥", label: "Joins group", value: link.group.name }));
      }
      nodes.push(RowList({ children: metaRows }));

      if (link.people.length > 0) {
        nodes.push(RowHeading("Came through it"));
        nodes.push(
          RowList({
            data: { "data-things-link-people": String(link.people.length) },
            children: link.people.map((p) =>
              ValueRow({
                label: p.name,
                data: { "data-things-link-person": p.person },
                onChoose: p.opens && onOpenPerson ? () => onOpenPerson(p.person) : undefined,
              })
            ),
          })
        );
      }

      if (canRevoke && onRevoke) {
        nodes.push(
          RowList({
            children: [
              ActionRow({
                label: "Revoke…",
                danger: true,
                data: { "data-things-link-revoke": link.invite },
                onChoose: () => {
                  let removePeople = true;
                  const extra: Node[] = [];
                  if (link.people.length > 0) {
                    const count = link.people.length;
                    extra.push(
                      RowList({
                        children: [
                          CheckRow({
                            label:
                              count === 1
                                ? "Also remove the person who came through it?"
                                : `Also remove the ${count} people who came through it?`,
                            checked: removePeople,
                            data: { "data-things-revoke-people": String(count) },
                            onChange: (next) => {
                              removePeople = next;
                            },
                          }),
                        ],
                      })
                    );
                    const listFmt =
                      typeof Intl !== "undefined" && typeof Intl.ListFormat === "function"
                        ? new Intl.ListFormat("en", { type: "conjunction" })
                        : null;
                    const joinNames = (names: readonly string[]) =>
                      listFmt ? listFmt.format(names) : names.join(" and ");
                    const stay = link.people.filter((p) => !p.goes).map((p) => p.name);
                    const go = link.people.filter((p) => p.goes).map((p) => p.name);
                    if (stay.length > 0) {
                      extra.push(
                        RowNote({
                          text: link.group
                            ? `${joinNames(stay)} lose the role and the ${link.group.name} membership the link gave.`
                            : `${joinNames(stay)} lose the role the link gave.`,
                        })
                      );
                    }
                    if (go.length > 0) {
                      extra.push(
                        RowNote({
                          text: `${joinNames(go)} came in only through this link and ${go.length === 1 ? "is" : "are"} removed from this PiG Roam.`,
                          data: { "data-things-revoke-goes": String(go.length) },
                        })
                      );
                    }
                  }
                  openConfirmSheet({
                    title: `Revoke “${name}”?`,
                    text: "Nobody can use it any more.",
                    act: "Revoke",
                    danger: true,
                    mount,
                    data: { "data-things-revoke": link.invite },
                    children: extra,
                    onClose: () => {},
                    onConfirm: async () => {
                      await onRevoke({ invite: link.invite, removePeople: link.people.length > 0 && removePeople });
                      close();
                    },
                  });
                },
              }),
            ],
          })
        );
      }
      return nodes;
    },
  });
}

export interface CreateInviteSheetProps {
  readonly placeName: string;
  readonly onCreate: (args: { role: "member" | "guest"; uses: "one" | "several"; note: string }) => Promise<{ url?: string; note?: string }>;
  readonly onClose: () => void;
  readonly mount?: HTMLElement;
}

export function openCreateInviteSheet({ placeName, onCreate, onClose, mount }: CreateInviteSheetProps): SheetHandle {
  let role: "member" | "guest" = "member";
  let uses: "one" | "several" = "one";
  let note = "";
  let createdUrl = "";
  let pending = false;

  return openRowSheet({
    icon: "🔗",
    title: `New invite link`,
    line: placeName,
    note: "The link is shown once when created.",
    data: { "data-things-invite-create": "" },
    onClose,
    mount,
    body: ({ close }) => {
      const wrap = el("div", { className: "pt-sheet-rows" });
      const errLine = makeErrorLine();

      const paint = () => {
        if (createdUrl) {
          const validUrl = validateQrLinkUrl(createdUrl);
          const nodes: Node[] = [];
          if (validUrl) {
            const qr = QrImage({ url: validUrl, label: `Invite link QR code for ${placeName}` });
            if (qr) nodes.push(qr);
            nodes.push(el("p", { className: "pt-invite-url", text: validUrl, data: { "data-things-invite-url": "" } }));
          } else {
            nodes.push(RowNote({ text: "Invite link created, but URL failed validation." }));
          }
          const copyBtn = el("button", {
            className: "pt-btn",
            type: "button",
            text: "Copy link",
            data: { "data-things-invite-copy": "" },
          });
          copyBtn.addEventListener("click", () => {
            if (!validUrl) return;
            if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
              void navigator.clipboard.writeText(validUrl).then(
                () => {
                  copyBtn.textContent = "Copied";
                },
                () => {
                  copyBtn.textContent = "Select link above";
                }
              );
              return;
            }
            copyBtn.textContent = "Select link above";
          });
          const doneBtn = el("button", {
            className: "pt-btn pt-btn-primary",
            type: "button",
            text: "Done",
            data: { "data-things-invite-done": "" },
          });
          doneBtn.addEventListener("click", close);
          nodes.push(el("div", { className: "pt-sheet-buttons" }, copyBtn, doneBtn));
          wrap.replaceChildren(...nodes);
          return;
        }

        const form = RowList({
          children: [
            PickRow({
              label: "Role",
              value: role,
              options: [
                { value: "member", label: "Member" },
                { value: "guest", label: "Guest" },
              ],
              data: { "data-things-invite-role": "" },
              onPick: (next) => {
                role = next;
                paint();
              },
            }),
            PickRow({
              label: "Uses",
              value: uses,
              options: [
                { value: "one", label: "One use" },
                { value: "several", label: "Several uses" },
              ],
              data: { "data-things-invite-uses": "" },
              onPick: (next) => {
                uses = next;
                paint();
              },
            }),
            InputRow({
              label: "Note",
              placeholder: "Optional label",
              value: note,
              data: { "data-things-invite-note": "" },
              onChange: (next) => {
                note = next;
              },
            }),
          ],
        });

        const createBtn = el("button", {
          className: "pt-btn pt-btn-primary",
          type: "button",
          text: pending ? "Creating…" : "Create link",
          disabled: pending,
          data: { "data-things-invite-submit": "" },
        });
        createBtn.addEventListener("click", async () => {
          pending = true;
          setErrorLine(errLine);
          paint();
          try {
            const res = await onCreate({ role, uses, note: note.trim() });
            createdUrl = String(res?.url ?? "");
          } catch (err) {
            setErrorLine(errLine, err instanceof Error ? err.message : String(err));
          } finally {
            pending = false;
            paint();
          }
        });
        wrap.replaceChildren(form, errLine, el("div", { className: "pt-sheet-buttons" }, createBtn));
      };

      paint();
      return wrap;
    },
  });
}

export function offerLabel(offer: Offer): string {
  return offer.overriding ? `${offer.title} · Override here` : offer.title;
}

export interface OffersHoldProps {
  readonly offers: readonly Offer[] | undefined;
  readonly onPick: (offer: Offer) => void;
}

export function OffersHold({ offers, onPick }: OffersHoldProps): HTMLElement {
  if (offers === undefined) {
    return RowNote({ text: "Loading available kinds…" });
  }
  if (offers.length === 0) {
    return RowNote({ text: "Nothing to add here." });
  }
  return RowList({
    data: { "data-things-offers": String(offers.length) },
    children: offers.map((offer) =>
      ValueRow({
        label: offerLabel(offer),
        icon: offer.overriding ? "↻" : "+",
        data: { "data-things-offer": offer.kind },
        onChoose: () => onPick(offer),
      })
    ),
  });
}
