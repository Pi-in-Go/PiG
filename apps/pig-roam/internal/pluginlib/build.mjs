// SPDX-License-Identifier: MIT
// node build.mjs <upstream checkout> <out dir>: builds the page library from the pinned upstream source.
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const here = dirname(fileURLToPath(import.meta.url));
const [upstream, out] = [resolve(process.argv[2]), resolve(process.argv[3])];
const app = join(upstream, "apps/p4");
const { build } = createRequire(join(upstream, "package.json"))("esbuild");

/** Every module a plugin's page part may import, by the name after `/v1`, with its source file. */
function apiModules() {
	const found = { "": "src/api/v1/index.ts", "/web": "src/api/v1/web.ts", "/web/kit": "src/api/v1/web-kit.ts" };
	for (const plugin of readdirSync(join(app, "plugins")).sort()) {
		for (const [name, file] of [[`/${plugin}`, "contract.ts"], [`/web/${plugin}`, "contract.web.ts"]]) {
			if (existsSync(join(app, "plugins", plugin, file))) found[name] = `plugins/${plugin}/${file}`;
		}
	}
	return found;
}

/** The module that maps each import name to its code: both package names answer with one copy. */
function modulesSource() {
	const lines = ['import { WEB_MODULES } from "upstream:src/web/web-modules.ts";'];
	const entries = [];
	Object.entries(apiModules()).forEach(([name, file], at) => {
		lines.push(`import * as m${at} from "upstream:${file}";`);
		for (const pack of ["@earendil-works/pi-roam", "@earendil-works/p4"]) entries.push(`"${pack}/v1${name}": m${at}`);
	});
	return `${lines.join("\n")}\nexport const MODULES = { ...WEB_MODULES, ${entries.join(", ")} };\n`;
}

const result = await build({
	entryPoints: [{ in: join(here, "src/library.tsx"), out: "library" }, { in: join(here, "src/library.css"), out: "style" }],
	bundle: true, minify: true, format: "iife", platform: "browser", target: "es2022", conditions: ["source"], jsx: "automatic",
	define: { "process.env.NODE_ENV": '"production"' }, legalComments: "none", outdir: out, write: true, metafile: true, tsconfigRaw: "{}",
	loader: { ".wasm": "file", ".woff2": "empty", ".svg": "text", ".png": "empty" }, logLevel: "error",
	plugins: [{
		name: "upstream",
		setup(b) {
			b.onResolve({ filter: /^upstream:/ }, (args) => ({ path: join(app, args.path.slice("upstream:".length)) }));
			b.onResolve({ filter: /^roam:modules$/ }, () => ({ path: "modules", namespace: "roam" }));
			b.onLoad({ filter: /.*/, namespace: "roam" }, () => ({ contents: modulesSource(), loader: "ts", resolveDir: join(app, "src/web") }));
			b.onResolve({ filter: /^[^./]/ }, (args) => {
				if (!args.importer.startsWith(here) || args.pluginData === "asked") return undefined;
				return b.resolve(args.path, { kind: args.kind, resolveDir: join(app, "src/web"), pluginData: "asked" });
			});
		},
	}],
});
mkdirSync(out, { recursive: true });
for (const name of ["library.js", "style.css"]) {
	writeFileSync(join(out, `${name}.gz`), gzipSync(readFileSync(join(out, name)), { level: 9 }));
	rmSync(join(out, name));
}
/** The license text of every package whose code is in the library, one after another by name. */
function licenses() {
	const texts = new Map();
	for (const file of Object.keys(result.metafile.inputs)) {
		const at = file.lastIndexOf("node_modules/");
		if (at < 0) continue;
		const parts = file.slice(at + "node_modules/".length).split("/");
		const name = parts.slice(0, parts[0].startsWith("@") ? 2 : 1).join("/");
		if (texts.has(name)) continue;
		const dir = resolve(file.slice(0, at), "node_modules", name);
		const { version, license } = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
		const text = readdirSync(dir).filter((each) => /^(licen[cs]e|notice|copying)/i.test(each)).sort();
		if (text.length === 0 && !license) throw new Error(`${name}: no license`);
		texts.set(name, `${name} ${version} (${license})\n\n${text.map((each) => readFileSync(join(dir, each), "utf8").trim()).join("\n\n") || "The package carries no license file; its package.json names the license above."}\n`);
	}
	texts.set("earendil-works/pi", `earendil-works/pi: apps/p4 and the packages it uses\n\n${readFileSync(join(upstream, "LICENSE"), "utf8").trim()}\n`);
	return [...texts].sort(([a], [b]) => (a < b ? -1 : 1)).map(([, text]) => text).join(`\n${"-".repeat(72)}\n\n`);
}
writeFileSync(join(out, "licenses.txt"), licenses());

const shared = readFileSync(join(app, "src/app.ts"), "utf8").match(/web: \{\s*platform: "browser",\s*hostPackages: \[([^\]]*)\]/)[1].match(/"[^"]+"/g).map((name) => JSON.parse(name));
const api = Object.keys(apiModules()).flatMap((name) => [`@earendil-works/pi-roam/v1${name}`, `@earendil-works/p4/v1${name}`]);
writeFileSync(join(out, "imports.json"), `${JSON.stringify([...new Set([...shared, ...api])].sort(), null, "\t")}\n`);
if (process.env.SIZES) {
	const by = {};
	for (const [file, { bytesInOutput }] of Object.entries(Object.values(result.metafile.outputs).find((o) => o.entryPoint?.endsWith(".tsx")).inputs)) {
		const part = file.replace(/^.*node_modules\//, "").split("/").slice(0, 3).join("/");
		by[part] = (by[part] ?? 0) + bytesInOutput;
	}
	for (const [part, bytes] of Object.entries(by).sort((a, b) => b[1] - a[1]).slice(0, 25)) console.log(`${(bytes / 1024) | 0} KB ${part}`);
}
