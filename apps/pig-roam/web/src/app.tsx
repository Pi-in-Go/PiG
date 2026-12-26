import { useSyncExternalStore } from "react";
import {
  LegacySlotViews,
  RemountAtApplies,
  type LegacyPluginStore,
} from "./plugin-host/legacy-adapter";

export interface AppProps {
  store: LegacyPluginStore;
}

export function App({ store }: AppProps) {
  const snapshot = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const { activeHarness, activeRoute, applyGeneration } = snapshot.state;

  return (
    <RemountAtApplies generation={applyGeneration}>
      <div className="pig-app" data-route={activeRoute}>
        <header className="pig-topbar">
          <div className="pig-brand">
            <span className="pig-brand-mark" aria-hidden="true">
              PG
            </span>
            <span>PiG Roam</span>
          </div>
          <div className="pig-topbar-slots">
            <span className="pig-badge">{activeHarness}</span>
            <LegacySlotViews slot="chrome" store={store} />
          </div>
        </header>

        <div className="pig-workspace">
          <aside className="pig-sidebar" aria-label="Workspace navigation">
            <section className="pig-card">
              <h2 className="pig-card-title">Sessions</h2>
              <p className="pig-card-meta">Route: {activeRoute}</p>
            </section>
            <LegacySlotViews slot="sidebar" store={store} />
          </aside>

          <main className="pig-main">
            <section className="pig-card">
              <h1 className="pig-card-title">PiG Roam Workbench</h1>
              <p className="pig-card-meta">
                Embedded React 19 shell with strict CSP and triple-namespace plugin host.
              </p>
            </section>
            <LegacySlotViews slot="home" store={store} />
            <LegacySlotViews slot="main" store={store} />
            <LegacySlotViews slot="transcript" store={store} />
            <LegacySlotViews slot="composer" store={store} />
          </main>

          <aside className="pig-inspector" aria-label="Inspector">
            <LegacySlotViews slot="inspector" store={store} />
          </aside>
        </div>

        <footer className="pig-footer">
          <span>PiG Roam</span>
          <LegacySlotViews slot="layout" store={store} />
        </footer>
      </div>
    </RemountAtApplies>
  );
}
