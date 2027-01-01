import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outDir = path.resolve(__dirname, "..", "internal", "webui", "dist");

const FORBIDDEN_PATTERNS = [
  { name: "inline style attribute", regex: /style=/ },
  { name: "unsafe-inline", regex: /unsafe-inline/i },
  { name: "unsafe-eval", regex: /unsafe-eval/i },
  { name: "wasm-unsafe-eval", regex: /wasm-unsafe-eval/i },
  { name: "eval() call", regex: /\beval\s*\(/ },
  { name: "new Function constructor", regex: /\bnew\s+Function\b/ },
];

function sha256Hex(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

function renderIndexHtml() {
  return [
    "<!doctype html>",
    '<html lang="en">',
    "  <head>",
    '    <meta charset="utf-8">',
    '    <meta name="viewport" content="width=device-width, initial-scale=1">',
    "    <title>PiG Roam</title>",
    '    <link rel="icon" type="image/png" href="/logo.png">',
    '    <link rel="stylesheet" href="./app.css">',
    "  </head>",
    "  <body>",
    '    <div id="root"></div>',
    '    <script type="module" nonce="{{CSP_NONCE}}" src="./app.js"></script>',
    "  </body>",
    "</html>",
    "",
  ].join("\n");
}

async function build() {
  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });

  await esbuild.build({
    entryPoints: {
      app: path.join(__dirname, "src", "main.tsx"),
    },
    outdir: outDir,
    bundle: true,
    format: "esm",
    target: "es2022",
    jsx: "automatic",
    minify: true,
    sourcemap: false,
    metafile: true,
    define: {
      "process.env.NODE_ENV": '"production"',
    },
  });

  await esbuild.build({
    entryPoints: {
      app: path.join(__dirname, "src", "styles", "page.css"),
    },
    outdir: outDir,
    bundle: true,
    minify: true,
    sourcemap: false,
  });

  const indexPath = path.join(outDir, "index.html");
  fs.writeFileSync(indexPath, renderIndexHtml(), "utf8");

  const appJsPath = path.join(outDir, "app.js");
  const appCssPath = path.join(outDir, "app.css");
  const appJsBuf = fs.readFileSync(appJsPath);
  const appCssBuf = fs.readFileSync(appCssPath);
  const indexBuf = fs.readFileSync(indexPath);

  const cssText = appCssBuf.toString("utf8");
  if (!/^@layer\s+reset\s*,\s*elanor\s*,\s*katex\s*;/.test(cssText)) {
    throw new Error(
      `CSP/CSS layer check failed: app.css must begin with @layer reset, elanor, katex;`,
    );
  }

  const manifest = {
    entryScript: "app.js",
    entryStyle: "app.css",
    indexHtml: "index.html",
    hostNamespaces: [
      "@earendil-works/pi-roam/v1",
      "@earendil-works/p4/v1",
      "@pig-roam/app/v1",
    ],
    files: {
      "app.js": { sha256: sha256Hex(appJsBuf), bytes: appJsBuf.length },
      "app.css": { sha256: sha256Hex(appCssBuf), bytes: appCssBuf.length },
      "index.html": { sha256: sha256Hex(indexBuf), bytes: indexBuf.length },
    },
  };

  const manifestPath = path.join(outDir, "manifest.json");
  fs.writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n", "utf8");

  // Strict #30 CSP static verification across all emitted files.
  for (const entry of fs.readdirSync(outDir)) {
    const fullPath = path.join(outDir, entry);
    if (!fs.statSync(fullPath).isFile()) {
      continue;
    }
    const content = fs.readFileSync(fullPath, "utf8");
    for (const check of FORBIDDEN_PATTERNS) {
      if (check.regex.test(content)) {
        throw new Error(
          `CSP #30 violation in ${entry}: matched forbidden ${check.name}`,
        );
      }
    }
  }

  console.log(
    `Built PiG Roam web UI into ${outDir} (app.js=${appJsBuf.length}B, app.css=${appCssBuf.length}B)`,
  );
}

build().catch((err) => {
  console.error(err);
  process.exit(1);
});
