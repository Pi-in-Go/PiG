// SPDX-License-Identifier: MIT
// The raw HTML of an answer: GitHub's kind drawn as upstream draws it, and nothing else on the page whatever is asked.
import { beforeEach, describe, expect, test } from "bun:test";
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { drawMarkdown } from "../docs_canvas/markdown_nodes.ts";
import { extractOutline } from "../docs_canvas/markdown.ts";
import { parseMarkdownBlocks } from "../docs_canvas/markdown_blocks.ts";
import { parseInline, plainText } from "./markdown_blocks.ts";
import { installDOM, serialize } from "./test_support.mjs";

beforeEach(() => {
	installDOM();
});

const answer = (text, writing = false) => createAnswerMarkdown({ text, writing });
const draw = (text) => answer(text).el;
const every = (el) => [...el.children].flatMap((child) => [child, ...every(child)]);
const all = (el, tag) => [...el.querySelectorAll(tag)];
const texts = (el, tag) => all(el, tag).map((each) => each.textContent);
const links = (el) => all(el, "a").map((a) => `${a.textContent} ${a.getAttribute("href")}`);

/** Short markup of what is on the page, to compare with. */
function markup(node) {
	if (node.nodeType === 3) return node.textContent;
	const name = node.tagName.toLowerCase();
	return `<${name}>${node.childNodes.length > 0 ? [...node.childNodes].map(markup).join("") : node.textContent}</${name}>`;
}
const inner = (el) => [...el.childNodes].map(markup).join("");

describe("GitHub's HTML", () => {
	test("details hold their blocks of Markdown, keys and tables draw, a script is words (upstream's case)", () => {
		const el = draw("<details>\n<summary>Steps</summary>\n\nPress <kbd>Ctrl</kbd>+<kbd>C</kbd> at x<sup>2</sup>.\n\n</details>\n\n<table><tr><th>Key</th></tr><tr><td>Esc</td></tr></table>\n\n<script>alert(1)</script>");
		const [details] = all(el, "details");
		expect(texts(details, "summary")).toEqual(["Steps"]);
		expect(texts(details, "kbd")).toEqual(["Ctrl", "C"]);
		expect(texts(details, "sup")).toEqual(["2"]);
		expect(details.hasAttribute("open")).toBe(false);
		expect(all(el, "table")[0].parentNode.hasAttribute("data-table")).toBe(true);
		expect([...texts(el, "th"), ...texts(el, "td")]).toEqual(["Key", "Esc"]);
		expect(all(el, "script")).toHaveLength(0);
		expect(el.textContent).toContain("<script>alert(1)</script>");
		expect(el.textContent).not.toContain("details");
	});

	test("no picture loads: each is a link to it, in a link its description (upstream's case)", () => {
		const el = draw('![A](https://pictures.test/a.png) and [![B](https://pictures.test/b.png)](https://example.com/b)\n\n<img src="https://pictures.test/c.png" alt="C"> and <a href="https://example.com/d"><img src="https://pictures.test/d.png" alt="D"></a>\n\n<picture><source srcset="https://pictures.test/e-dark.png" media="(prefers-color-scheme: dark)"><img src="https://pictures.test/e.png" alt="E"></picture>');
		expect([...all(el, "img"), ...all(el, "picture"), ...all(el, "source")]).toHaveLength(0);
		expect(links(el)).toEqual(["A https://pictures.test/a.png", "B https://example.com/b", "C https://pictures.test/c.png", "D https://example.com/d", "E https://pictures.test/e.png"]);
	});

	test("a link to no web address is its words (upstream's case)", () => {
		const el = draw('See [the notes](file:///known/notes.md), <a href="file:///known/plan.md">the plan</a> and [that](file:///other/x.md).');
		expect(el.textContent).toBe("See the notes, the plan and that.");
		expect(all(el, "a")).toHaveLength(0);
	});

	test.each([
		["a<br>b<br/>c", "<p>a<br></br>b<br></br>c</p>"],
		["<b>x</b> <i>y</i> <strike>z</strike>", "<p><strong>x</strong> <em>y</em> <del>z</del></p>"],
		["**a <sub>1</sub>** *<u>b*</u>", "<p><strong>a <sub>1</sub></strong> *<u>b*</u></p>"],
		["AT&amp;T &lt;b&gt; &#65;&#x42; &nope; &", "<p>AT&T <b> AB &nope; &</p>"],
		["`<b>&amp;</b>`", "<p><code><b>&amp;</b></code></p>"],
		["<code>a &lt; **b**</code>", "<p><code>a < **b**</code></p>"],
		["Hello <custom-tag>there</custom-tag> <!-- not --> you", "<p>Hello there  you</p>"],
		["<div>one</div>\ntwo\n\nthree", "<div><span>one</span></div><p><span>two</span></p><p>three</p>"],
		["<ul><li>a<li>b <b>c</b></ul>", "<ul><li><span>a</span></li><li><span>b <strong>c</strong></span></li></ul>"],
		["<h2>T</h2>\n\n<hr>\n\n<blockquote>q</blockquote>", "<h3><span>T</span></h3><hr></hr><blockquote><span>q</span></blockquote>"],
		["<details>\n\nwords</details>\n\nafter", "<details><p>words</p></details><p>after</p>"],
		["<details>\n<summary>[x](https://x.io)</summary><a href='https://x.io'>y</a></details>", "<details><summary><span>[x](https://x.io)</span></summary><span><a>y</a></span></details>"],
		["- one\n\n  <details><summary>s</summary>\n\n  in\n\n  </details>\n- two", "<ul><li><p>one</p><details><summary><span>s</span></summary><p>in</p></details></li><li><p>two</p></li></ul>"],
		["<!-- hidden\n\nstill -->\n\nshown", "<p>shown</p>"],
		["shown\n\n<!-- hidden\n\nto the end", "<p>shown</p><span></span>"],
		["<table>stray<tr><td>a", "<p><span>stray</span></p><div><table><tbody><tr><td><span>a</span></td></tr></tbody></table></div>"],
		["</div></td></b>x", "<p><span>x</span></p>"],
		["x</div></td></b>y", "<p>xy</p>"],
	])("%j", (text, want) => {
		expect(inner(draw(text))).toBe(want);
	});

	test("a raw <pre> is a code block, its tags and references read", () => {
		const el = draw('<pre><code class="language-js">\nif (a &lt; b) {\n  c();\n}\n</code></pre>');
		expect(all(el, "pre")[0].textContent).toBe("if (a < b) {\n  c();\n}");
		expect(all(el, "[data-code]")).toHaveLength(1);
	});

	test("a document draws the tags that dress words, and shows every other as written", () => {
		const page = document.createElement("div");
		page.append(...drawMarkdown(parseMarkdownBlocks('H<sub>2</sub>O <kbd>Esc</kbd><br>\n<a href="https://x.io">x</a> <b>open\n\n<div onclick="x()">d</div>'), { link: () => document.createTextNode(""), copy: { label: "", done: "" } }));
		expect(inner(page)).toBe('<p>H<sub>2</sub>O <kbd>Esc</kbd><br></br>\n<a href="https://x.io">x</a> <b>open</p><p><div onclick="x()">d</div></p>');
		expect(new Set(every(page).map((each) => each.tagName.toLowerCase()))).toEqual(new Set(["p", "sub", "kbd", "br"]));
	});
});

test("a document's outline reads a heading as it is drawn, a quote's words stay as written", () => {
	expect(extractOutline("# H<sub>2</sub>O &amp; <kbd>K</kbd>").map(({ title }) => title)).toEqual(["H2O & K"]);
	expect(plainText(parseInline("**a** &lt;b&gt; <b>c</b>"))).toBe("a &lt;b&gt; <b>c</b>");
});

const TAGS = new Set("p a b strong em del kbd sub sup u mark small code br abbr bdo cite dfn ins q rp rt ruby samp span time tt var wbr blockquote caption dd details div dl dt figcaption figure h2 h3 h4 h5 h6 hr li ol ul pre summary table tbody td tfoot th thead tr button svg path input".split(" "));
const ATTRIBUTES = new Set("title lang dir colspan rowspan scope datetime open start value href target rel class".split(" "));

/** What the page's own chip of a path in code says of itself. */
const CHIP = ["data-mention-path"];

describe("hostile HTML", () => {
	const js = "javascript:alert(1)";
	// Written apart: the page's source may hold no inline style, which a check looks for.
	const STYLE = "style";
	const attacks = [
		`<img src=x onerror=alert(1)>`, `<img src="https://x.io/a.png" onload="alert(1)" ${STYLE}="position:fixed">`, `<img src="${js}" alt="i">`, `<img src="data:text/html,<script>alert(1)</script>">`,
		`<a href="${js}">a</a>`, `<a href=" JaVaScRiPt:alert(1)">a</a>`, `<a href="java&#115;cript:alert(1)">a</a>`, `<a href="java\tscript:alert(1)">a</a>`, `<a href="&#1;${js}">a</a>`, `<a href="data:text/html;base64,PHNjcmlwdD4=">a</a>`, `<a href="vbscript:x">a</a>`, `<a href="//evil.test">a</a>`, `<a href="blob:https://x.io/1">a</a>`, `<a href="/\\evil.test">a</a>`,
		`<a href="https://x.io" onclick="alert(1)" ping="https://evil.test" target="_top" download ${STYLE}="x">ok</a>`,
		`<style>*{display:none}</style>`, `<link rel=stylesheet href=//evil.test>`, `<meta http-equiv=refresh content="0;url=//evil.test">`, `<base href="//evil.test">`,
		`<svg onload=alert(1)><a xlink:href="${js}"><text>x</text></a></svg>`, `<svg><script>alert(1)</script></svg>`, `<svg><foreignObject><iframe src=x></iframe></foreignObject></svg>`, `<math><mtext><img src=x onerror=alert(1)></mtext></math>`,
		`<iframe src="//evil.test"></iframe>`, `<iframe srcdoc="<script>alert(1)</script>">`, `<object data=x><embed src=x></object>`, `<video src=x autoplay onplay=alert(1)></video><audio src=x>`,
		`<form action="//evil.test"><input name=p type=password autofocus onfocus=alert(1)><button formaction="${js}">go</button><textarea>t</textarea><select><option>o</select></form>`,
		`<template><img src=x onerror=alert(1)></template>`, `<noscript><p title="</noscript><img src=x onerror=alert(1)>">`, `<xmp><script>alert(1)</script></xmp>`, `<title><img src=x onerror=alert(1)></title>`,
		`<p title="<div><script>alert(1)</script>">t</p>`, `<span title="a" title="b" ${STYLE}=x is=evil-button id=root name=x class=x role=button tabindex=0 data-x=1 aria-label=y slot=z contenteditable>s</span>`,
		`<details open ontoggle=alert(1)><summary onclick=alert(1)>s</summary>d</details>`, `<div ${STYLE}="position:fixed;inset:0" onmouseover=alert(1) hidden inert popover id=x>d</div>`, `<td background="${js}">`, `<table background="${js}"><td colspan=99999999 rowspan=-5 align="x">c`, `<body onload=alert(1)>`, `<div/onclick=alert(1)>x`, `<<script>script>alert(1)<</script>/script>`, `<scr<script>ipt>alert(1)</scr</script>ipt>`, `<IMG """><SCRIPT>alert("XSS")</SCRIPT>">`, `<b <script>alert(1)</script>>x</b>`,
		`<!--><script>alert(1)</script>-->`, `<!--><img src=x onerror=alert(1)>-->`, `<![CDATA[><script>alert(1)</script>]]>`, `<?php echo "<script>"; ?>`, `&lt;script&gt;alert(1)&lt;/script&gt;`, `<a href="https://x.io/&quot;onmouseover=&quot;alert(1)">q</a>`, `[x](javascript&colon;alert(1))`, `[x](java&#115;cript:alert(1))`, `<constructor>x</constructor><__proto__>y</__proto__>`, `<p constructor=1 __proto__=2 toString=3>p</p>`,
	];
	const around = [(x) => x, (x) => `words ${x} words`, (x) => `<div>${x}</div>`, (x) => `- ${x}\n> ${x}`, (x) => `| a |\n|---|\n| ${x.replaceAll("|", "\\|")} |`, (x) => `[${x}](https://x.io)`, (x) => `<details>\n\n${x}\n\n</details>`, (x) => `<table><tr><td>${x}`, (x) => `<a href="https://x.io">${x}</a>`, (x) => `<summary><b>${x}`, (x) => `# ${x}`];

	function check(el, text) {
		for (const node of every(el)) {
			const name = node.tagName.toLowerCase();
			if (!TAGS.has(name)) throw new Error(`<${name}> from ${text}`);
			// The page's own parts: a code block's copy button with its icon, a task's box.
			if (["button", "svg", "path", "input"].includes(name)) {
				if (!node.closest("[data-code]") && !node.closest("[data-task]")) throw new Error(`a stray <${name}> from ${text}`);
				continue;
			}
			for (const attr of node.getAttributeNames()) {
				if (!ATTRIBUTES.has(attr) && !attr.startsWith("data-")) throw new Error(`${attr} on <${name}> from ${text}`);
				if (attr.startsWith("data-") && !["data-table", "data-align", "data-measure", "data-code", "data-copy-code", "data-task", "data-plain-lang", "data-streaming-block", ...CHIP].includes(attr)) throw new Error(`${attr} from ${text}`);
				if (attr === "class" && !/^pg-tr-[\w -]*$/.test(node.className)) throw new Error(`a class from ${text}`);
			}
			if (name === "a") {
				if (!/^(?:https?:\/\/|\/(?![\/\\])|\.\.?\/|#)/.test(node.getAttribute("href"))) throw new Error(`${node.getAttribute("href")} from ${text}`);
				expect([node.getAttribute("target"), node.getAttribute("rel")]).toEqual(["_blank", "noreferrer noopener"]);
				if (node.parentNode.closest("a")) throw new Error(`a link in a link from ${text}`);
			}
		}
	}

	test("puts only listed elements, attributes and addresses on the page, wherever it stands", () => {
		for (const attack of attacks) for (const wrap of around) check(draw(wrap(attack)), wrap(attack));
	});

	test("stays so for tags cut anywhere and put together at random", () => {
		let seed = 7;
		const next = (n) => (seed = (seed * 48271) % 2147483647) % n;
		const pieces = [...attacks, "<table>", "<tr>", "</table>", "<td>", "<p>", "</p>", "<li>", "<pre>", "</pre>", "\n\n", "\n", "**", "`", "```\n", "> ", "- ", "<code>", "</code>", "<a href='https://x.io'>", "</a>", "[", "](https://x.io)", "<!--", "-->", "<details>", "</details>"];
		for (let round = 0; round < 5000; round++) {
			let text = "";
			for (let i = next(9) + 1; i > 0; i--) {
				const piece = pieces[next(pieces.length)];
				text += next(4) === 0 ? piece.slice(next(piece.length)) : piece;
			}
			check(draw(text), text);
		}
	});

	test("deep and long runs of tags end soon, and no element is deeper than the limit", () => {
		const depthOf = (el) => Math.max(0, ...[...el.children].map((child) => 1 + depthOf(child)));
		for (const unit of ["<div>", "<b>", "</b>", "<b>x</i>", "<table>", "<table><tr><td>", "<table>x", "<ul><li>", "<details>\n\n", "<a b=\"", "<!--", "<!x", "<code>", "<script>", "</", "<", "<a href='https://x.io'>", "[<b>", "<b>[", "&amp;", "&", "<p>", "<li>", "x</div>", "<div>x</div></div>", "<div>\n\nx", "<pre>", "<td>", "<div a=b ", "> <div>\n"]) {
			const began = performance.now();
			const el = draw(unit.repeat(5000));
			expect(depthOf(el)).toBeLessThan(150);
			if (performance.now() - began > 2000) throw new Error(`${JSON.stringify(unit)} took ${performance.now() - began} ms`);
		}
	});
});

describe("HTML while it is written", () => {
	const text = "Intro\n\n<details>\n<summary>The <b>code</b></summary>\n\nWords <kbd>K</kbd> and\n\n```ts\nconst a = 1;\n```\n\n- one\n- two</details>\n\n</details>\n\n<div>a</div> tail <table><tr><td>x</td></tr></table>\n\n<!-- a\n\nnote -->\n\nDone <sub>x</sub>.\n";

	test("each step shows what the text says from scratch", () => {
		const live = answer("", true);
		for (let end = 1; end <= text.length; end++) {
			live.update(text.slice(0, end), true);
			expect(serialize(live.el)).toBe(serialize(answer(text.slice(0, end), true).el));
		}
		live.update(text, false);
		expect(live.el.textContent).toContain("Done x.");
	});

	test("what the reader opened stays open, the same element with the same code block (upstream's case)", () => {
		const at = text.indexOf("```\n\n- one");
		const live = answer(text.slice(0, at), true);
		const [details] = all(live.el, "details");
		const [pre] = all(live.el, "pre");
		details.setAttribute("open", "");
		for (let end = at; end <= text.length; end += 3) live.update(text.slice(0, end), true);
		live.update(text, false);
		expect(all(live.el, "details")[0] === details).toBe(true);
		expect(all(live.el, "pre")[0] === pre).toBe(true);
		expect(details.hasAttribute("open")).toBe(true);
	});
});
