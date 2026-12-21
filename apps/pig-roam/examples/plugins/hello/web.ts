import {
  defineFacet,
  registerView,
  registerTheme,
  registerPaletteAction,
  escapeHtml,
} from "@pig-roam/app/v1/web";

export default defineFacet(({ shell }) => {
  const disposeTheme = registerTheme({
    "--pg-hello-accent": "#25c99b",
    "--pg-hello-surface": "rgba(37, 201, 155, 0.12)",
  });

  const disposeAction = registerPaletteAction({
    id: "example.hello.greet",
    label: "Hello Plugin: Open Inspector",
    category: "Example",
    keywords: "hello example greet inspector",
    run: () => {
      window.dispatchEvent(
        new CustomEvent("pig-roam:open-inspector", {
          detail: { viewId: "example.hello.panel" },
        })
      );
    },
  });

  const disposeView = registerView({
    id: "example.hello.panel",
    slot: "inspector",
    title: "Hello Example",
    order: 90,
    render(el, ctx) {
      let clicks = 0;
      const draw = () => {
        el.innerHTML =
          '<div style="padding:14px;display:flex;flex-direction:column;gap:10px;">' +
          '<div style="padding:10px 12px;border-radius:10px;border:1px solid var(--pg-hello-accent, var(--accent));background:var(--pg-hello-surface, var(--accent-soft));">' +
          '<strong style="display:block;margin-bottom:4px;">Hello from @pig-roam/example-hello</strong>' +
          '<span style="font-size:12px;color:var(--text-muted);">Harness: ' +
          escapeHtml(ctx.state.activeHarness) +
          ' · Route: ' +
          escapeHtml(ctx.state.activeRoute) +
          ' · Clicks: ' +
          String(clicks) +
          "</span></div>" +
          '<button type="button" data-hello-btn="1" style="align-self:flex-start;padding:6px 12px;border-radius:7px;border:1px solid var(--border);background:var(--bg-elev);color:var(--text);cursor:pointer;font-size:12px;font-weight:600;">Ping Hello Plugin</button>' +
          "</div>";
        const btn = el.querySelector<HTMLButtonElement>('[data-hello-btn="1"]');
        if (btn) {
          btn.onclick = () => {
            clicks += 1;
            draw();
          };
        }
      };
      draw();
      const unsub = shell.subscribe(() => draw());
      return () => {
        unsub();
        el.innerHTML = "";
      };
    },
  });

  return () => {
    disposeView();
    disposeAction();
    disposeTheme();
  };
});
