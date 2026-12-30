// SPDX-License-Identifier: MIT
// Formulas: where one stands is as elanor-markdown's core/math.ts reads it, what it looks like is as KaTeX sets it.
import { beforeEach, describe, expect, test } from "bun:test";
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { drawMarkdown } from "../docs_canvas/markdown_nodes.ts";
import { parseMarkdownBlocks } from "../docs_canvas/markdown_blocks.ts";
import { formula, textWithTex } from "./markdown_math.ts";
import { installDOM, serialize } from "./test_support.mjs";

beforeEach(() => {
	installDOM();
});

const every = (el) => [...el.children].flatMap((child) => [child, ...every(child)]);
const draw = (text, writing = false) => createAnswerMarkdown({ text, writing }).el;
const formulas = (el) => every(el).filter((each) => each.hasAttribute("data-tex")).map((each) => each.getAttribute("data-tex"));

/** Short markup of a formula: spaces as eighteenths of an em, attributes that change what is read. */
function markup(node) {
	const name = node.tagName.toLowerCase();
	if (name === "mspace") return node.hasAttribute("data-back") ? "[-]" : `[${Math.round(parseFloat(node.getAttribute("width")) * 18)}]`;
	const inside = node.children.length > 0 ? [...node.children].map(markup).join("") : node.textContent;
	if (["mi", "mn", "mo", "mtext"].includes(name)) return node.getAttribute("mathvariant") === "normal" ? `'${inside}'` : inside;
	return name === "mrow" ? `{${inside}}` : `${name}(${[...node.children].map(markup).join(" ")})`;
}
const set = (tex, layout = "display") => {
	const el = formula(tex, layout);
	return el.getAttribute("data-state") === "drawn" ? [...el.children].filter((each) => each.tagName !== "WBR").map((math) => markup(math.children[0])).join(" / ") : `TeX ${el.textContent}`;
};

describe("a formula stands", () => {
	test.each([
		["a $x$ b \\(y\\) c $$z$$ d \\[w\\]", ["$x$", "$y$", "$$z$$", "$$w$$"]],
		["$$\nx\n$$", ["$$x$$"]],
		["text\n$$x\n+ y$$\nmore", ["$$x\n+ y$$"]],
		["\\[\nx\n\\]", ["$$x$$"]],
		["```math\nx^2\n```", ["$$x^2$$"]],
		["- a\n  $$x$$\n> $y$", ["$$x$$", "$y$"]],
		["| a |\n|---|\n| $x$ |", ["$x$"]],
		["# h $x$", ["$x$"]],
		["**a $x$ b**", ["$x$"]],
		["$a\\$b$", ["$a\\$b$"]],
		["$$x$$ and more", ["$$x$$"]],
	])("in %j", (text, tex) => {
		expect(formulas(draw(text))).toEqual(tex);
	});

	test.each([
		"costs $5 and $10", "$5-$10", "$HOME/$USER", "$ x$", "$x $", "$x$1", "`$x$`", "```\n$x$\n```", "\\$x$", "$x", "$$x", "$x\ny$", "\\(\\)", "\\[\\\\\\]", "$$\n\nx$$", "$a `b` c$", "$$", "$$$$",
		"$$a\n| b | c |\n|---|---|\n$$", `$${"x".repeat(2001)}$`, `$$\n${"x".repeat(4000)}\n$$`, "```Math\nx\n```", "<code>$x$</code>", "https://x.io/$a$",
	])("not in %j", (text) => {
		expect(formulas(draw(text))).toEqual([]);
	});

	test("in a document and a file too", () => {
		const page = document.createElement("div");
		page.append(...drawMarkdown(parseMarkdownBlocks("a $x$\n\n$$y$$"), { link: () => document.createTextNode(""), copy: { label: "", done: "" } }));
		expect(formulas(page)).toEqual(["$x$", "$$y$$"]);
	});
});

describe("a formula is set", () => {
	test.each([
		["x^2+y^2=z^2", "{msup(x 2)[4]+[4]msup(y 2)[5]=[5]msup(z 2)}"],
		["-b \\pm c", "{−b[4]±[4]c}"],
		["a=-1", "{a[5]=[5]−1}"],
		["f(-x, y)", "{f(−x,[3]y)}"],
		["\\sin x \\cdot \\sin(x)", "{sin[3]x[4]⋅[4]sin(x)}"],
		["\\frac12 \\dfrac{a}{b}", "{mfrac(1 2)[3]mstyle(mfrac(a b))}"],
		["\\sum_{i=1}^n x_i", "{munderover(∑ {i=1} n)[3]msub(x i)}"],
		["\\textstyle\\sum_i x", "{mstyle(msub(∑ i) [3] x)}"],
		["\\sum\\nolimits_i x", "{msub(∑ i)[3]x}"],
		["\\int_0^1 x\\,dx", "{msubsup(∫ 0 1)[3]x[3]dx}"],
		["\\int\\limits_D", "{munder(∫ D)}"],
		["\\lim_{x\\to0}", "{munder(lim {x→0})}"],
		["\\sqrt[3]{x+1}", "{mroot({x[4]+[4]1} 3)}"],
		["f'(x) + g''_i + x'^2 + x^\\prime", "{{f′}(x)[4]+[4]{msub(g i)′′}[4]+[4]msup({x′} 2)[4]+[4]{x′}}"],
		["\\left( \\frac{a}{b} \\right)^2", "{msup({(mfrac(a b))} 2)}"],
		["\\left. x \\right|_{0}", "{msub({x|} 0)}"],
		["\\left\\{ x \\middle| y \\right\\}", "{{{x[1]|[1]y}}}"],
		["\\mathbb{R}^n \\mathbf{E} \\mathcal{L} \\mathfrak g", "{msup('ℝ' n)'𝐄''ℒ''𝔤'}"],
		["\\mathrm{kg}\\,\\text{if $x$ ok}", "{'kg'[3]{if\u00a0x\u00a0ok}}"],
		["\\alpha\\Gamma\\boldsymbol\\beta", "{α'Γ''𝜷'}"],
		["\\hat{x}\\vec v\\overline{AB}", "{mover(x ˆ)mover(v →){{AB}}}"],
		["\\underbrace{a+b}_{n}", "{munder(munder({a[4]+[4]b} ⏟) n)}"],
		["a \\not= b \\not\\in C", "{a[5]≠[5]b[5]∉[5]C}"],
		["\\{1, \\dots, n\\}", "{{1,[3]…[3],[3]n}}"],
		["a + \\dots + b", "{a[4]+[4]⋯[4]+[4]b}"],
		["\\operatorname{softmax}(x)", "{softmax(x)}"],
		["\\operatorname*{arg\\,max}_x", "{munder(arg\u2009max x)}"],
		["\\binom{n}{k}", "{{(mfrac(n k))}}"],
		["a \\equiv b \\pmod n", "{a[5]≡[5]b{[18](mod[6]n)}}"],
		["A \\xrightarrow[g]{f} B", "{A[5]munderover(⟶ g f)[5]B}"],
		["\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}", "{{(mtable(mtr(mtd(a) mtd(b)) mtr(mtd(c) mtd(d))))}}"],
		["\\begin{aligned} a &= b \\\\ &= c \\\\ \\end{aligned}", "{mtable(mtr(mtd(a) mtd({{}[5]=[5]b})) mtr(mtd({}) mtd({{}[5]=[5]c})))}"],
		["\\begin{cases} x & \\text{if } y \\\\ 0 \\end{cases}", "{{{mtable(mtr(mtd(x) mtd({if\u00a0y})) mtr(mtd(0) mtd()))}}"],
		["a \\\\ b", "{mtable(mtr(mtd(a)) mtr(mtd(b)))}"],
		["x \\tag{1}", "{x[0]} / (1)"],
		["\\alpha % a note\n+ 1", "{α[4]+[4]1}"],
		["α × β ≤ ∞", "{α[4]×[4]β[5]≤[5]'∞'}"],
		["1.5x", "{1.5x}"],
		["x\\!y", "{x[-]y}"],
		["", "{}"],
	])("%j", (tex, want) => {
		expect(set(tex)).toBe(want);
	});

	test("in a line it may wrap after a sign, its limits stand beside", () => {
		expect(set("\\sum_{i}^n a_i = b + c", "inline")).toBe("{msubsup(∑ i n)[3]msub(a i)[5]=[5]} / {b[4]+[4]} / {c}");
	});

	test("lines, colors and alignment are attributes, never a style", () => {
		const cells = every(formula("\\begin{array}{r|c} a & b \\\\ \\hline c & d \\end{array}", "display")).filter((each) => each.tagName.toLowerCase() === "mtd");
		expect(cells.map((cell) => [cell.getAttribute("data-align"), cell.getAttribute("data-edge")])).toEqual([["end", null], [null, "start"], ["end", "top"], [null, "start top"]]);
		expect(every(formula("\\color{red} x \\textcolor{#0af}{y}", "inline")).map((each) => each.getAttribute("mathcolor")).filter(Boolean)).toEqual(["red", "#0af"]);
	});

	test.each([
		"\\href{javascript:alert(1)}{x}", "\\url{https://x.io}", "\\includegraphics{x}", "\\htmlStyle{color:red}{x}", "\\htmlData{a=b}{x}", "\\def\\x{\\x\\x}\\x", "\\newcommand{\\x}{y}\\x", "\\foo", "x^2^3", "x_1_2", "\\frac{a}", "{a", "a}", "\\left( a", "a \\right)", "a & b",
		"\\begin{matrix} a", "\\begin{foo} a \\end{foo}", "\\begin{pmatrix} a \\end{bmatrix}", "\\begin{array}{c} a & b \\end{array}", "\\color{red;x:y}{x}", "\\color{url(//evil.test)}{x}", "\\", "x^", "\\sqrt", "\\text{\\b}", "\\hspace{1furlong}", "{".repeat(50) + "}".repeat(50), "a \\limits_b", "\\text{$a}",
	])("%j shows its TeX", (tex) => {
		const el = formula(tex, "display");
		expect(el.getAttribute("data-state")).toBe("source");
		expect([...el.children].map((each) => each.tagName)).toEqual(["CODE"]);
		expect(el.textContent).toBe(tex);
	});
});

describe("whatever is asked", () => {
	const TAGS = new Set("span wbr code math mrow mi mn mo mtext mspace mstyle mfrac msqrt mroot msub msup msubsup munder mover munderover mtable mtr mtd mphantom".split(" "));
	const ATTRIBUTES = new Set("data-tex data-state data-display display data-tag form stretchy lspace rspace fence symmetric minsize maxsize largeop movablelimits width data-back mathvariant displaystyle scriptlevel linethickness accent accentunder data-small data-line data-grid data-align data-edge data-dress mathcolor".split(" "));
	const pieces = "x|1|+|=|(|)|{|}|^|_|'|&|\\\\|\\|$|%|~| |[|]|\\frac|\\sqrt|\\left|\\right|\\middle|\\begin{matrix}|\\end{matrix}|\\begin{cases}|\\end{cases}|\\begin{aligned}|\\end{aligned}|\\begin{array}{c|c}|\\end{array}|\\hline|\\text{a}|\\text{$x$}|\\sum|\\int|\\limits|\\mathbb|\\bf|\\hat|\\overbrace|\\color{red}|\\not|\\big|\\tag{1}|\\operatorname{a b}|\\displaystyle|\\substack{a\\\\b}|\\href{javascript:x}{y}|<img src=x onerror=alert(1)>|\\xrightarrow|\\overset|\\hspace{9em}|\u0000|\ud835|é|中".split("|");

	test("only MathML's own elements and attributes come of it, or the TeX", () => {
		let seed = 11;
		const next = (n) => (seed = (seed * 48271) % 2147483647) % n;
		let drawn = 0;
		for (let round = 0; round < 20000; round++) {
			let tex = "";
			for (let i = next(8) + 1; i > 0; i--) tex += pieces[next(pieces.length)];
			const el = formula(tex, round % 2 ? "display" : "inline");
			if (el.getAttribute("data-state") === "drawn") drawn++;
			for (const node of [el, ...every(el)]) {
				if (!TAGS.has(node.tagName.toLowerCase())) throw new Error(`<${node.tagName}> from ${tex}`);
				for (const name of node.getAttributeNames()) if (!ATTRIBUTES.has(name)) throw new Error(`${name} from ${tex}`);
			}
		}
		expect(drawn).toBeGreaterThan(2000);
	});

	test("long and deep ones end soon", () => {
		for (const unit of ["$", "$$", "$$\n", "\\(", "\\[", "\\[\n", "$x", "$x$", "$$x$$\n", "$\\\\", "$$a\n", "\\[a|b\n---\n", "$a\\", "$\\frac", "$\\left($", "$$x$$ $"]) {
			const began = performance.now();
			draw(unit.repeat(5000));
			if (performance.now() - began > 2000) throw new Error(`${JSON.stringify(unit)} took ${performance.now() - began} ms`);
		}
		for (const unit of ["{", "\\sqrt", "x^", "\\frac{", "\\left(", "\\text{$", "\\begin{matrix}", "a&", "a\\\\", "'", "\\not", "\\hat", "\\overset{a}"]) {
			const began = performance.now();
			formula(unit.repeat(Math.floor(4000 / unit.length)), "display");
			if (performance.now() - began > 500) throw new Error(`${unit} took ${performance.now() - began} ms`);
		}
	});
});

test("a copy says a formula in TeX, its blocks on lines of their own (upstream's copy-tex)", () => {
	expect(textWithTex(draw("So $x^2$ is\n\n$$y$$\n\n- a\n- \\(b\\)\n\n| h | $k$ |\n|---|---|\n| 1 | 2 |\n\nend"))).toBe("So $x^2$ is\n\n$$y$$\n\na\n$b$\n\nh\t$k$\n1\t2\n\nend");
});

test("a formula written bit by bit ends as one read at once, and keeps its element from then on", () => {
	const text = "Take $x^2$ and\n\n$$\n\\frac{a}{b}\n$$\n\n- so \\(y\\)\n- end";
	const live = createAnswerMarkdown({ text: "", writing: true });
	let kept;
	for (let end = 1; end <= text.length; end++) {
		live.update(text.slice(0, end), true);
		expect(serialize(live.el)).toBe(serialize(draw(text.slice(0, end), true)));
		const now = every(live.el).find((each) => each.hasAttribute("data-display"));
		if (kept) expect(now === kept).toBe(true);
		kept ??= now;
	}
	expect(formulas(live.el)).toEqual(["$x^2$", "$$\\frac{a}{b}$$", "$y$"]);
});
