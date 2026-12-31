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
  const { activeRoute, applyGeneration } = snapshot.state;
  const { home, main, transcript, composer } = snapshot.viewsBySlot;
  const hasContent = home.length || main.length || transcript.length || composer.length;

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
            <a href="/">Open workspace</a>
            <LegacySlotViews slot="chrome" store={store} />
          </div>
        </header>

        <div className="pig-workspace">
          <aside className="pig-sidebar" aria-label="Workspace navigation">
            <LegacySlotViews slot="sidebar" store={store} />
          </aside>

          <main className="pig-main">
            {!hasContent && (
              <section className="pig-empty">
                <h1>Plugin views</h1>
                <p>No views are open. Go to the workspace to manage plugins.</p>
              </section>
            )}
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
          <LegacySlotViews slot="layout" store={store} />
        </footer>
      </div>
    </RemountAtApplies>
  );
}
