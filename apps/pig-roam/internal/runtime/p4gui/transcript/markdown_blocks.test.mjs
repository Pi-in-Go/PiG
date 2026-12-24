// SPDX-License-Identifier: MIT
// What upstream's parser (marked 18.0.11, GitHub's flavour) makes of each text, recorded from it in the short markup below.
import { expect, test } from "bun:test";
import { parseInline, parseMarkdownBlocks } from "./markdown_blocks.ts";

const recorded = [
	["- a\n  - b\n    - c\n- d", "<ul><li>a<ul><li>b<ul><li>c</li></list></li></list></li><li>d</li></list>"],
	["1. a\n   - b\n2. c", "<ol 1><li>a<ul><li>b</li></list></li><li>c</li></list>"],
	["- [x] done\n- [ ] not", "<ul><li>[x]done</li><li>[ ]not</li></list>"],
	["| a | b |\n|---|:-:|\n| 1 \\| 2 | `x` |\n| only |", "<table><tr><c>a</c><c>b</c></tr><tr><c>1 | 2</c><c><code>x</code></c></tr><tr><c>only</c><c></c></tr></table>"],
	["~~~js\na\n~~~\nb", "<pre>a</pre><p>b</p>"],
	["Title\n===\nSub\n---\ntext", "<h1>Title</h1><h2>Sub</h2><p>text</p>"],
	["> a\n> - b\n> - c\nlazy", "<bq><p>a</p><ul><li>b</li><li>c lazy</li></list></bq>"],
	["- a\n\n  para\n\n- b", "<ul><li><p>a</p><p>para</p></li><li><p>b</p></li></list>"],
	["- a\n\n- b", "<ul><li><p>a</p></li><li><p>b</p></li></list>"],
	["**bold *in* it** _u_ __s__ snake_case_x", "<p><strong>bold <em>in</em> it</strong> <em>u</em> <strong>s</strong> snake_case_x</p>"],
	["a  \nb\\\nc", "<p>a<br>b<br>c</p>"],
	["see https://x.io/a_b?c=1. ok (https://x.io/a(b))", "<p>see <a href=\"https://x.io/a_b?c=1\">https://x.io/a_b?c=1</a>. ok (<a href=\"https://x.io/a(b)\">https://x.io/a(b)</a>)</p>"],
	["[a **b**](https://x.io \"t\") ![i](p.png)", "<p><a href=\"https://x.io\">a <strong>b</strong></a> <img p.png i></p>"],
	["1. a\n1. b\n\ntext", "<ol 1><li>a</li><li>b</li></list><p>text</p>"],
	["- a\n```\ncode\n```", "<ul><li>a</li></list><pre>code</pre>"],
	["- a\n  ```js\n  code\n  ```\n- b", "<ul><li>a<pre>code</pre></li><li>b</li></list>"],
	["    code\n    more\n\ntext", "<pre>code more</pre><p>text</p>"],
	["***x***", "<p><em><strong>x</strong></em></p>"],
	["*a **b** c*", "<p><em>a <strong>b</strong> c</em></p>"],
	["3. three\n4. four", "<ol 3><li>three</li><li>four</li></list>"],
	["* a\n+ b", "<ul><li>a</li></list><ul><li>b</li></list>"],
	["a\n- b", "<p>a</p><ul><li>b</li></list>"],
	["a\n2. b", "<p>a 2. b</p>"],
	["`` a`b ``", "<p><code>a`b</code></p>"],
	["# h #", "<h1>h</h1>"],
	["#nope", "<p>#nope</p>"],
	["- a\n    - b", "<ul><li>a<ul><li>b</li></list></li></list>"],
	["x | y\n--- | ---\n1 | 2\n\nz", "<table><tr><c>x</c><c>y</c></tr><tr><c>1</c><c>2</c></tr></table><p>z</p>"],
	["- - a", "<ul><li><ul><li>a</li></list></li></list>"],
	["> > a", "<bq><bq><p>a</p></bq></bq>"],
	["~~x~~ ~y~", "<p><del>x</del> <del>y</del></p>"],
	["\\*no\\*", "<p>*no*</p>"],
	["- a\n\n\n- b\n\nend", "<ul><li><p>a</p></li><li><p>b</p></li></list><p>end</p>"],
	["1) a\n2) b", "<ol 1><li>a</li><li>b</li></list>"],
	["- a\nb", "<ul><li>a b</li></list>"],
	["* * *", "<hr>"],
	["a\n***\nb", "<p>a</p><hr><p>b</p>"],
	["- \n- b", "<ul><li></li><li>b</li></list>"],
	["1. one\n\n   ```sh\n   ls\n   ```\n\n2. two\n   - deep\n     1. deeper", "<ol 1><li><p>one</p><pre>ls</pre></li><li><p>two</p><ul><li>deep<ol 1><li>deeper</li></list></li></list></li></list>"],
	["> **Note**\n> text\n>\n> | a | b |\n> |---|---|\n> | 1 | 2 |", "<bq><p><strong>Note</strong> text</p><table><tr><c>a</c><c>b</c></tr><tr><c>1</c><c>2</c></tr></table></bq>"],
	["| `a|b` | c |\n|---|---|\n| x | y |", "<p>| <code>a|b</code> | c | |---|---| | x | y |</p>"],
	["<b>raw</b> & <script>x</script>", "<p>&lt;b&gt;raw&lt;/b&gt; &amp; &lt;script&gt;x&lt;/script&gt;</p>"],
	["- [ ] a\n  - [x] b", "<ul><li>[ ]a<ul><li>[x]b</li></list></li></list>"],
	["***\n\n# A `b` *c*\n\n![pic](a.png)", "<hr><h1>A <code>b</code> <em>c</em></h1><p><img a.png pic></p>"]
];

const escape = (text) => text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#39;");
const inline = (nodes) => nodes.map((n) => {
	if (n.kind === "text") return escape(n.text);
	if (n.kind === "code") return `<code>${escape(n.text)}</code>`;
	if (n.kind === "break") return "<br>";
	if (n.kind === "link") return `<a href="${n.href}">${inline(n.children)}</a>`;
	if (n.kind === "image") return `<img ${n.href} ${escape(n.alt)}>`;
	return `<${n.kind}>${inline(n.children)}</${n.kind}>`;
}).join("");
const words = (text) => inline(parseInline(text));
const item = (i, loose) => `<li>${i.checked === undefined ? "" : i.checked ? "[x]" : "[ ]"}${markup(i.blocks, !loose)}</li>`;
const markup = (blocks, tight) => blocks.map((b) => {
	switch (b.kind) {
		case "code": return `<pre>${escape(b.code)}</pre>`;
		case "heading": return `<h${b.level}>${words(b.text)}</h${b.level}>`;
		case "hr": return "<hr>";
		case "paragraph": return tight ? words(b.text) : `<p>${words(b.text)}</p>`;
		case "blockquote": return `<bq>${markup(b.blocks)}</bq>`;
		case "list": return `<${b.ordered ? `ol ${b.start}` : "ul"}>${b.items.map((i) => item(i, b.loose)).join("")}</list>`;
		default: return `<table>${[b.headers, ...b.rows].map((row) => `<tr>${row.map((cell) => `<c>${words(cell)}</c>`).join("")}</tr>`).join("")}</table>`;
	}
}).join("");
const normal = (text) => text.replace(/\s+/g, " ").replace(/ (?=<\/?(p|li|list|ul|ol|bq|pre|h\d|tr|c|table|hr)\b)/g, "").replace(/(<(?:p|li|list|ul|ol[^>]*|bq|pre|h\d|tr|c|table)>) /g, "$1").trim();

test.each(recorded)("reads %j as upstream does", (text, want) => {
	expect(normal(markup(parseMarkdownBlocks(text)))).toBe(want);
});

test("deep nesting, long runs of marks and paragraphs that go on without them end", () => {
	for (const text of [">".repeat(5000), "- ".repeat(5000), "*a ".repeat(5000), "a* ".repeat(5000), "[".repeat(5000), "`".repeat(5001), "_*".repeat(5000), "[a](".repeat(5000), "(".repeat(5000),
		`${"> ".repeat(16)}a\n${"b\n".repeat(2000)}`, `${"> ".repeat(16)}a\n${"\t# h\n".repeat(10)}`, `${"> - ".repeat(16)}a\n${"\ta | b\n".repeat(10)}`]) {
		const began = performance.now();
		markup(parseMarkdownBlocks(text));
		expect(performance.now() - began).toBeLessThan(2000);
	}
});
