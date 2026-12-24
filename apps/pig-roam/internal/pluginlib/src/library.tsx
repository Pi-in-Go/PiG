// SPDX-License-Identifier: MIT
//
// The page library for Pi Roam's own plugins. It holds upstream's `/v1*` modules with the React they need, and a page
// host that runs the plugins' web facets. PiG Roam's page loads it when such a plugin is on, and never otherwise: the
// rest of the page has no React (docs/parity/DIVERGENCES.md, section 13).
//
// The page owns every screen. It lends places (`place`): elements of its own that a plugin's parts are drawn into, all
// from one React root, so the parts share their contexts as they do upstream.
//
// Bare imports resolve in the pinned upstream checkout (build.mjs); `upstream:` names a file of its `apps/p4`.

import {
	type ConnectionState,
	createHost,
	defineFacet,
	evaluateRegistered,
	keepConnected,
	LoadedFacets,
	type PluginFacet,
	type PluginFailure,
	type RegisteredScript,
	type SetEntry,
	type SocketEvents,
	translationsFacet,
	webSocketLink,
} from "@earendil-works/chord";
import { HostProvider } from "@earendil-works/chord/react";
import { followLanguage, pageEnvironment } from "@earendil-works/chord/web";
import * as Elanor from "@earendil-works/elanor-react";
import { BACKGROUND_CONTEXT, contribute, type P4Principal, type WorkspaceId } from "@earendil-works/p4/v1";
import { Components, LinkBase, PageConnection, useMessageText, useRegistry } from "@earendil-works/p4/v1/web";
import { CommandMenu, Commands, KeyLog, KeyRules } from "@earendil-works/p4/v1/web/kit";
import {
	Component,
	type ComponentType,
	createElement,
	type ReactNode,
	useEffect,
	useMemo,
	useRef,
	useSyncExternalStore,
} from "react";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { MODULES } from "roam:modules";
import { type SessionTabs, SessionTabsProvider } from "upstream:plugins/coding/session-tabs.ts";
import { FileViewers } from "upstream:plugins/files/contract.web.ts";
import { FileTypes } from "upstream:plugins/files/contract.ts";
import { HomeParts } from "upstream:plugins/home/contract.web.ts";
import { MentionTypes } from "upstream:plugins/mentions/contract.web.ts";
import { composerParts } from "upstream:plugins/transcript/composer-parts.ts";
import {
	type ComposerPart,
	ComposerParts,
	EntryRenderers,
	SessionParts,
	ToolCards,
} from "upstream:plugins/transcript/contract.web.ts";
import { composedSessionParts } from "upstream:plugins/transcript/session-parts.ts";
import { parseKey } from "upstream:src/api/v1/shared/key-names.ts";
import { PageCommandScope } from "upstream:src/api/v1/web/command-scope.ts";
import { keyLabel } from "upstream:src/api/v1/web/key-events.ts";
import { composeCommands } from "upstream:src/api/v1/web/commands.ts";
import { dispatchKeys, runCommand } from "upstream:src/api/v1/web/key-dispatch.ts";
import { RemountAtApplies } from "upstream:src/api/v1/web/remount.ts";
import { commandsAt, scopesOf, watchScopes } from "upstream:src/api/v1/web/scope-walk.ts";
import { collectedByKey } from "upstream:src/things/collect.ts";
import { PageHolds } from "upstream:src/things/page-holds.ts";
import { servePageRegistries } from "upstream:src/things/page-registries.ts";
import { composedComponents } from "upstream:src/web/components.ts";

/** A place of the page where a composer's parts of one slot are drawn, and what the composer lets them do. */
export type ComposerPlace = {
	readonly kind: "composer";
	readonly slot: "controls" | "footer" | "below";
	readonly workspace: string;
	readonly session?: string;
	readonly conversation?: string;
	readonly insert: (text: string) => void;
	readonly focus: () => void;
	/** The session's area, with its tabs; none on a start screen. */
	readonly tabs?: SessionTabs;
};

/** What the page lends. More kinds join as more of upstream's slots are drawn. */
export type Place = ComposerPlace;

/** A command a plugin declared and can run now, for the page's own search box. */
export type ReadyCommand = { readonly id: string; readonly title: string; readonly keys: readonly string[]; readonly run: () => void };

/** What the page gives the library, and what it hears back. */
export type LibraryOptions = {
	/** Opens the page's live link to its server, signed in as the page is. */
	readonly connect: () => WebSocket;
	/** Whether the page is still signed in, asked before each reconnect. */
	readonly signedIn: () => Promise<boolean>;
	/** A plugin whose page part did not load or broke while drawing. The page goes on without it. */
	readonly failed: (plugin: string, message: string) => void;
	/** The commands that can run now, each time they change. */
	readonly commands: (ready: readonly ReadyCommand[]) => void;
};

/** The running library. */
export type Library = {
	/** Runs exactly `scripts`: new and changed ones load, the ones left out go. */
	sync(scripts: readonly RegisteredScript[]): Promise<void>;
	/** Lends `element` for `place`'s parts until the returned end. The page removes the element itself. */
	place(element: HTMLElement, place: Place): () => void;
	stop(): Promise<void>;
};

type Lent = { readonly key: number; readonly element: HTMLElement; readonly place: Place };

/** The registries upstream's own page and built-in plugins serve, with upstream's rules for composing them. */
function registries(connection: { now(): ConnectionState; follow(set: (state: ConnectionState) => void): void }) {
	return defineFacet<P4Principal>((host, self) => {
		host.serve(Components, { compose: (table, { report }) => composedComponents(table, report) });
		host.serve(PageConnection, { compose: ([first]) => first?.value ?? "connecting" });
		host.serve(LinkBase, { compose: (table) => table.find((entry) => entry.value !== null)?.value ?? null });
		host.serve(Commands, { compose: (table, { report }) => composeCommands(table, report) });
		host.serve(KeyRules, { compose: ([first]) => first?.value });
		host.serve(CommandMenu, { compose: ([first]) => first?.value });
		host.serve(KeyLog, { compose: (table) => table.find((entry) => entry.value !== undefined)?.value });
		host.serve(EntryRenderers, { compose: (table, { report }) => collectedByKey(table, (entry) => entry.kind, report) });
		host.serve(ToolCards, { compose: (table, { report }) => collectedByKey(table, (entry) => entry.tool, report) });
		host.serve(SessionParts, { compose: (table, { report }) => composedSessionParts(table, report) });
		host.serve(ComposerParts, { compose: (table, { report }) => composerParts(table, report) });
		host.serve(HomeParts, { compose: (table, { report }) => collectedByKey(table, (part) => part.part, report) });
		host.serve(MentionTypes, { compose: (table, { report }) => collectedByKey(table, (entry) => entry.type.name, report) });
		host.serve(FileViewers, { compose: (table, { report }) => collectedByKey(table, (entry) => entry.viewer, report) });
		host.serve(FileTypes, { compose: (table, { report }) => collectedByKey(table, (entry) => entry.extension, report) });
		servePageRegistries(host, self);
		contribute(host, "pi.page-connection", (own) => {
			const state = own.writable(connection.now());
			connection.follow((next) => state.set(next));
			own.contribute(PageConnection, state);
		});
		contribute(host, "pi.command-keys", (own) => {
			const [commands, rules, menu, log] = [own.registry(Commands), own.registry(KeyRules), own.registry(CommandMenu), own.registry(KeyLog)];
			own.open(
				async () => dispatchKeys(window, { commands: () => commands.value, rules: () => rules.value, menu: () => menu.value, log: () => log.value }),
				(stop) => stop(),
			);
		});
	});
}

/** Draws one plugin's part; a part that throws is reported and leaves its place empty, never the page. */
class Guard extends Component<{ readonly plugin: string; readonly failed: LibraryOptions["failed"]; readonly children?: ReactNode }, { readonly broken: boolean }> {
	override state = { broken: false };
	static getDerivedStateFromError() {
		return { broken: true };
	}
	override componentDidCatch(error: unknown) {
		this.props.failed(this.props.plugin, wordsOf(error));
	}
	override render() {
		return this.state.broken ? null : this.props.children;
	}
}

const wordsOf = (error: unknown): string => (error instanceof Error ? error.message : String(error));

/** Every plugin's page holds: they hold data or listen for the page's life, and draw what they like over it. */
function Holds({ failed }: { readonly failed: LibraryOptions["failed"] }) {
	const holds = useRegistry(PageHolds) ?? [];
	return holds.map(({ key, plugin, component: Hold }) => (
		<Guard failed={failed} key={key} plugin={String(plugin)}>
			<Hold />
		</Guard>
	));
}

/** The parts of one composer slot, in plugin order. */
function ComposerSlot({ place, failed }: { readonly place: ComposerPlace; readonly failed: LibraryOptions["failed"] }) {
	const parts = useRegistry(ComposerParts);
	const props = useMemo(
		() => ({
			where: {
				workspace: (place.session ?? place.workspace) as WorkspaceId,
				...(place.session === undefined ? {} : { session: place.session }),
				...(place.conversation === undefined ? {} : { conversation: place.conversation }),
			},
			insert: (value: string | readonly (string | { readonly label: string })[]) =>
				place.insert(typeof value === "string" ? value : value.map((each) => (typeof each === "string" ? each : each.label)).join("")),
			focus: place.focus,
		}),
		[place],
	);
	const drawn: ReactNode[] = [];
	for (const [name, { value, plugin }] of parts ?? []) {
		const part = value as ComposerPart;
		if (part.slot !== place.slot) continue;
		drawn.push(
			<Guard failed={failed} key={name} plugin={String(plugin)}>
				{createElement(part.component as ComponentType<object>, props)}
			</Guard>,
		);
	}
	const inside = <>{drawn}</>;
	return place.tabs === undefined ? inside : <SessionTabsProvider value={place.tabs}>{inside}</SessionTabsProvider>;
}

/** Keys are written the way this device's are. */
const APPLE = /Mac|iPhone|iPad/.test(navigator.platform);

/** Tells the page which of the plugins' commands can run, each time that changes. */
function CommandReport({ tell }: { readonly tell: LibraryOptions["commands"] }) {
	const declared = useRegistry(Commands);
	const menu = useRef(useRegistry(CommandMenu));
	const text = useMessageText();
	const scopes = scopesOf(window);
	const version = useSyncExternalStore(
		(changed) => watchScopes(scopes, changed),
		() => scopes.version,
	);
	// biome-ignore lint/correctness/useExhaustiveDependencies: `version` moves when a handler comes or goes.
	useEffect(() => {
		tell(
			commandsAt(null).flatMap(({ command, handler }) => {
				const known = declared?.get(command)?.value;
				if (known === undefined) return [];
				const keys = (known.keys ?? []).flatMap((key) => {
					const parsed = parseKey(typeof key === "string" ? key : key.key);
					return parsed.kind === "key" ? [keyLabel(parsed.steps, APPLE)] : [];
				});
				return [{ id: command, title: text(known.title), keys, run: () => runCommand(command, () => handler.run(undefined), menu.current) }];
			}),
		);
	}, [declared, text, tell, version]);
	return null;
}

/** Starts the library in `container`, an element the page keeps for it; its places are drawn wherever the page lends them. */
export async function start(container: HTMLElement, options: LibraryOptions): Promise<Library> {
	let state: ConnectionState = "connecting";
	let tellState: ((state: ConnectionState) => void) | undefined;
	const host = createHost<P4Principal>({ onError: (error) => console.warn("[pig-roam] plugin host:", error) });
	const core: PluginFacet<P4Principal>[] = [
		{ name: "chord.translations", facet: translationsFacet<P4Principal>() },
		{ name: "pi.page", facet: registries({ now: () => state, follow: (set) => { tellState = set; } }) },
	];
	const report = (failed: readonly PluginFailure[]) => {
		for (const { plugin, error } of failed) options.failed(plugin, wordsOf(error));
	};
	const first = await LoadedFacets.load(host, core, [], BACKGROUND_CONTEXT);
	report(first.report.failed);

	const environment = pageEnvironment();
	const loop = keepConnected({
		open: (events: SocketEvents) => {
			const socket = options.connect();
			socket.addEventListener("open", () => events.opened());
			socket.addEventListener("message", () => events.received());
			const link = webSocketLink(socket);
			const closed: (() => void)[] = [];
			let over = false;
			link.onClose(() => {
				over = true;
				for (const each of closed.splice(0)) each();
			});
			const shared = {
				send: (message: Uint8Array) => link.send(message),
				onMessage: (listener: (message: Uint8Array) => void) => link.onMessage(listener),
				close: () => link.close(),
				onClose: (listener: () => void) => void (over ? listener() : closed.push(listener)),
			};
			host.connect(shared, { principal: { kind: "server" } }, BACKGROUND_CONTEXT);
			return shared;
		},
		onState: (next) => {
			state = next;
			tellState?.(next);
		},
		canRetry: options.signedIn,
		environment,
	});
	const unfollow = await followLanguage(host, () => {}, BACKGROUND_CONTEXT);

	// Lent places as an outside store: a place joins and leaves without drawing the others again.
	let lent: readonly Lent[] = [];
	let keys = 0;
	const watchers = new Set<() => void>();
	const setLent = (next: readonly Lent[]) => {
		lent = next;
		for (const watcher of watchers) watcher();
	};
	const watch = (watcher: () => void) => {
		watchers.add(watcher);
		return () => void watchers.delete(watcher);
	};
	function Places() {
		const now = useSyncExternalStore(watch, () => lent);
		return now.map(({ key, element, place }) => createPortal(<ComposerSlot failed={options.failed} place={place} />, element, String(key)));
	}

	const root = createRoot(container, {
		onUncaughtError: (error) => options.failed("", wordsOf(error)),
		onCaughtError: (error) => console.error(error),
	});
	root.render(
		<Elanor.CSPProvider disableStyleElements>
				<HostProvider host={host}>
					<RemountAtApplies>
						<PageCommandScope>
							<Holds failed={options.failed} />
							<Places />
							<CommandReport tell={options.commands} />
						</PageCommandScope>
					</RemountAtApplies>
				</HostProvider>
		</Elanor.CSPProvider>,
	);

	return {
		sync: async (scripts) => {
			const entries = scripts.map(
				(script): SetEntry => ({
					name: script.plugin,
					digest: script.digest,
					dir: undefined,
					prepare: () => {
						try {
							return { kind: "facet", facet: evaluateRegistered(script, MODULES), digest: script.digest };
						} catch (error) {
							return { kind: "failed", error };
						}
					},
				}),
			);
			report((await first.loaded.reload(host, entries, BACKGROUND_CONTEXT)).failed);
		},
		place: (element, place) => {
			const own: Lent = { key: ++keys, element, place };
			setLent([...lent, own]);
			return () => setLent(lent.filter((each) => each !== own));
		},
		stop: async () => {
			unfollow();
			loop.stop();
			root.unmount();
			await host.close(BACKGROUND_CONTEXT);
		},
	};
}

/** The import names the library answers: how the page tells such a plugin from one of its own. */
export const imports: readonly string[] = Object.keys(MODULES);

(globalThis as { pigRoamPluginLibrary?: unknown }).pigRoamPluginLibrary = { start, imports };
