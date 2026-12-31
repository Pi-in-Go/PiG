import {
  createContext,
  Fragment,
  useContext,
  useEffect,
  useRef,
  useSyncExternalStore,
  type ReactNode,
} from "react";

export type LegacySlot =
  | "chrome"
  | "layout"
  | "home"
  | "sidebar"
  | "main"
  | "inspector"
  | "transcript"
  | "composer";

export interface LegacyShellState {
  activeHarness: string;
  activeRoute: string;
  applyGeneration: number;
  [key: string]: unknown;
}

export interface LegacyShellHost {
  getState(): Readonly<LegacyShellState>;
  subscribe(listener: () => void): () => void;
  registerView(spec: LegacyViewSpec): () => void;
  registerPaletteAction(action: LegacyPaletteAction): () => void;
  registerTheme(tokens: Record<string, string>): () => void;
}

export interface LegacyViewContext {
  readonly state: Readonly<LegacyShellState>;
  readonly host: LegacyShellHost;
}

export interface LegacyViewSpec {
  id: string;
  slot: LegacySlot;
  title?: string;
  order?: number;
  render: (el: HTMLElement, ctx: LegacyViewContext) => void | (() => void);
}

export interface LegacyPaletteAction {
  id: string;
  label: string;
  category?: string;
  keywords?: string;
  run: () => void;
}

export type LegacyFacetFactory = (env: {
  shell: LegacyShellHost;
}) => void | (() => void);

export interface LegacyStoreSnapshot {
  readonly state: Readonly<LegacyShellState>;
  readonly viewsBySlot: Readonly<Record<LegacySlot, readonly LegacyViewSpec[]>>;
  readonly paletteActions: readonly LegacyPaletteAction[];
}

const ALL_SLOTS: readonly LegacySlot[] = [
  "chrome",
  "layout",
  "home",
  "sidebar",
  "main",
  "inspector",
  "transcript",
  "composer",
];

const CSS_CUSTOM_PROP_RE = /^--[a-zA-Z0-9_-]+$/;
const UNSAFE_CSS_VALUE_RE = /url\s*\(|expression\s*\(|javascript:|<\/style/i;

function compareViews(a: LegacyViewSpec, b: LegacyViewSpec): number {
  const orderDiff = (a.order ?? 0) - (b.order ?? 0);
  if (orderDiff !== 0) {
    return orderDiff;
  }
  return a.id.localeCompare(b.id);
}

export function escapeHtml(input: unknown): string {
  return String(input ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

export class LegacyPluginStore implements LegacyShellHost {
  private state: LegacyShellState;
  private views = new Map<string, LegacyViewSpec>();
  private paletteActions = new Map<string, LegacyPaletteAction>();
  private listeners = new Set<() => void>();
  private snapshot: LegacyStoreSnapshot;

  constructor(initialState?: Partial<LegacyShellState>) {
    this.state = {
      activeHarness: "",
      activeRoute: globalThis.location?.pathname ?? "/",
      applyGeneration: 0,
      ...initialState,
    };
    this.snapshot = this.buildSnapshot();
  }

  private buildSnapshot(): LegacyStoreSnapshot {
    const grouped = {} as Record<LegacySlot, LegacyViewSpec[]>;
    for (const slot of ALL_SLOTS) {
      grouped[slot] = [];
    }
    for (const view of this.views.values()) {
      if (grouped[view.slot]) {
        grouped[view.slot].push(view);
      }
    }
    for (const slot of ALL_SLOTS) {
      grouped[slot].sort(compareViews);
    }
    const actions = Array.from(this.paletteActions.values()).sort((a, b) =>
      a.id.localeCompare(b.id),
    );
    return {
      state: Object.freeze({ ...this.state }),
      viewsBySlot: grouped,
      paletteActions: actions,
    };
  }

  private notify(): void {
    this.snapshot = this.buildSnapshot();
    for (const listener of this.listeners) {
      listener();
    }
  }

  getState = (): Readonly<LegacyShellState> => {
    return this.snapshot.state;
  };

  getSnapshot = (): LegacyStoreSnapshot => {
    return this.snapshot;
  };

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  updateState(patch: Partial<LegacyShellState>): void {
    this.state = { ...this.state, ...patch };
    this.notify();
  }

  bumpApplyGeneration(): number {
    const next = this.state.applyGeneration + 1;
    this.state = { ...this.state, applyGeneration: next };
    this.notify();
    return next;
  }

  registerView = (spec: LegacyViewSpec): (() => void) => {
    this.views.set(spec.id, spec);
    this.notify();
    return () => {
      if (this.views.get(spec.id) === spec) {
        this.views.delete(spec.id);
        this.notify();
      }
    };
  };

  registerPaletteAction = (action: LegacyPaletteAction): (() => void) => {
    this.paletteActions.set(action.id, action);
    this.notify();
    return () => {
      if (this.paletteActions.get(action.id) === action) {
        this.paletteActions.delete(action.id);
        this.notify();
      }
    };
  };

  registerTheme = (tokens: Record<string, string>): (() => void) => {
    const applied: Array<{ key: string; prev: string }> = [];
    if (typeof document !== "undefined" && document.documentElement) {
      const rootStyle = document.documentElement.style;
      for (const [key, value] of Object.entries(tokens)) {
        if (!CSS_CUSTOM_PROP_RE.test(key) || UNSAFE_CSS_VALUE_RE.test(value)) {
          continue;
        }
        applied.push({ key, prev: rootStyle.getPropertyValue(key) });
        rootStyle.setProperty(key, value);
      }
    }
    return () => {
      if (typeof document === "undefined" || !document.documentElement) {
        return;
      }
      const rootStyle = document.documentElement.style;
      for (const { key, prev } of applied) {
        if (prev) {
          rootStyle.setProperty(key, prev);
        } else {
          rootStyle.removeProperty(key);
        }
      }
    };
  };
}

export function createLegacyWebApi(store: LegacyPluginStore) {
  return {
    defineFacet(factory: LegacyFacetFactory): LegacyFacetFactory {
      return factory;
    },
    registerView: store.registerView,
    registerPaletteAction: store.registerPaletteAction,
    registerTheme: store.registerTheme,
    getShell(): LegacyShellHost {
      return store;
    },
    escapeHtml,
  };
}

const ApplyGenerationContext = createContext<number>(0);

export function useApplyGeneration(): number {
  return useContext(ApplyGenerationContext);
}

export interface RemountAtAppliesProps {
  generation: number;
  children: ReactNode;
}

export function RemountAtApplies({
  generation,
  children,
}: RemountAtAppliesProps) {
  return (
    <ApplyGenerationContext.Provider value={generation}>
      <Fragment key={generation}>{children}</Fragment>
    </ApplyGenerationContext.Provider>
  );
}

interface LegacyViewMountProps {
  spec: LegacyViewSpec;
  store: LegacyPluginStore;
}

function LegacyViewMount({ spec, store }: LegacyViewMountProps) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const generation = useApplyGeneration();

  useEffect(() => {
    const el = hostRef.current;
    if (!el) {
      return undefined;
    }
    const ctx: LegacyViewContext = {
      get state() {
        return store.getState();
      },
      host: store,
    };
    const cleanup = spec.render(el, ctx);
    return () => {
      if (typeof cleanup === "function") {
        cleanup();
      }
      el.replaceChildren();
    };
  }, [spec, store, generation]);

  return (
    <div
      ref={hostRef}
      className="pig-legacy-view"
      data-plugin-view={spec.id}
      data-plugin-slot={spec.slot}
    />
  );
}

export interface LegacySlotViewsProps {
  slot: LegacySlot;
  store: LegacyPluginStore;
}

export function LegacySlotViews({ slot, store }: LegacySlotViewsProps) {
  const snapshot = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const views = snapshot.viewsBySlot[slot];

  return (
    <div
      className="pig-slot-group"
      data-slot={slot}
      data-empty={views.length === 0 ? "true" : "false"}
    >
      {views.map((spec) => (
        <LegacyViewMount key={spec.id} spec={spec} store={store} />
      ))}
    </div>
  );
}
