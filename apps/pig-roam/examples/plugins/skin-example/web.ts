import {
  defineFacet,
  registerSkin,
  renderBrandMark,
  escapeHtml,
} from "@pig-roam/app/v1/web";

export default defineFacet(() => {
  return registerSkin({
    id: "example.skin",
    label: "Example Skin",
    description: "Demonstrates slot replacement, extra route, tokens, stylesheet, and harness binding",
    harnessId: "pig-example-skin",
    tokens: {
      dark: {
        "--bg": "#0b1220",
        "--bg-elev": "#111b2e",
        "--bg-panel": "#111b2e",
        "--border": "#243554",
        "--text": "#e6f0ff",
        "--text-muted": "#93a7c7",
        "--accent": "#38bdf8",
        "--on-accent": "#08121f",
      },
      light: {
        "--bg": "#f8fbff",
        "--bg-elev": "#edf4fc",
        "--bg-panel": "#f1f6fd",
        "--border": "#cfdced",
        "--text": "#0f1e36",
        "--text-muted": "#4b6180",
        "--accent": "#0284c7",
        "--on-accent": "#ffffff",
      },
    },
    css: `
[data-skin="example.skin"] .example-skin-chrome {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  height: 44px;
  padding: 0 14px;
  background: var(--bg-elev);
  border-bottom: 1px solid var(--border);
}
[data-skin="example.skin"] .example-skin-layout {
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  height: calc(100dvh - 44px);
  width: 100%;
  overflow: hidden;
}
`,
    slots: {
      chrome(el, ctx) {
        el.innerHTML = "";
        const bar = document.createElement("header");
        bar.className = "example-skin-chrome";
        bar.setAttribute("data-example-skin-chrome", "1");

        const left = document.createElement("div");
        left.style.cssText = "display:flex;align-items:center;gap:10px;";
        renderBrandMark(left, { compact: true });

        const nav = document.createElement("nav");
        nav.style.cssText = "display:inline-flex;align-items:center;gap:6px;";
        for (const r of [
          { id: "coding", label: "Coding" },
          { id: "skin-overview", label: "Overview" },
          { id: "admin", label: "Admin" },
        ]) {
          const btn = document.createElement("button");
          btn.type = "button";
          btn.textContent = r.label;
          btn.style.cssText =
            "border:1px solid var(--border);border-radius:6px;padding:3px 9px;font-size:12px;font-weight:600;cursor:pointer;" +
            "background:" + (ctx.state.activeRoute === r.id ? "var(--accent)" : "var(--bg)") + ";" +
            "color:" + (ctx.state.activeRoute === r.id ? "var(--on-accent)" : "var(--text)") + ";";
          btn.onclick = () => ctx.shell.setRoute(r.id);
          nav.appendChild(btn);
        }
        left.appendChild(nav);

        const right = document.createElement("div");
        right.style.cssText = "display:flex;align-items:center;gap:8px;";
        const exitBtn = document.createElement("button");
        exitBtn.type = "button";
        exitBtn.textContent = "Default UI";
        exitBtn.style.cssText =
          "border:1px solid var(--border);border-radius:6px;padding:3px 9px;font-size:12px;cursor:pointer;background:var(--bg);color:var(--text-muted);";
        exitBtn.onclick = () => ctx.shell.setActiveSkin(null);
        right.appendChild(exitBtn);

        bar.append(left, right);
        el.appendChild(bar);
        return () => {
          el.innerHTML = "";
        };
      },
      layout(el) {
        el.innerHTML = "";
        const frame = document.createElement("div");
        frame.className = "example-skin-layout";
        frame.setAttribute("data-example-skin-layout", "1");

        const sidebar = document.createElement("aside");
        sidebar.dataset.slot = "sidebar";
        sidebar.style.cssText =
          "background:var(--bg-elev);border-right:1px solid var(--border);overflow-y:auto;display:flex;flex-direction:column;";

        const main = document.createElement("main");
        main.dataset.slot = "main";
        main.style.cssText =
          "display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;background:var(--bg);";

        frame.append(sidebar, main);
        el.appendChild(frame);
        return () => {
          el.innerHTML = "";
        };
      },
    },
    routes: [
      {
        id: "skin-overview",
        label: "Skin Overview",
        render(el, ctx) {
          el.innerHTML =
            '<div style="padding:20px;display:flex;flex-direction:column;gap:8px;">' +
            '<h2 style="margin:0;color:var(--text);">Example Skin Overview</h2>' +
            '<div style="color:var(--text-muted);font-size:13px;">Active harness: ' +
            escapeHtml(ctx.state.activeHarness) +
            "</div></div>";
          return () => {
            el.innerHTML = "";
          };
        },
      },
    ],
  });
});
