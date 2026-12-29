// SPDX-License-Identifier: MIT
// Formulas in Markdown. Where one stands is read as elanor-markdown's core/math.ts reads it: `$…$` and `\(…\)` in a
// line, `$$…$$` and `\[…\]` in a line or on lines of their own. Upstream draws them with KaTeX; here TeX's common part
// becomes MathML elements, which the browser sets. A formula with anything else in it shows its TeX, as upstream's does
// when KaTeX can't draw it. The chat, Files and the docs viewer each bundle this file; a test keeps the copies equal.

export type MathLayout = "inline" | "display";

/** The longest formula in a line, between its delimiters, and the longest on lines of its own, with them. */
const INLINE_LIMIT = 2_000;
const DISPLAY_LIMIT = 4_000;
/** Groups inside one another are read this deep; a deeper formula shows its TeX. */
const DEEPEST_GROUP = 40;

const DELIMITERS = [
  { opening: "$$", closing: "$$", layout: "display" },
  { opening: "\\(", closing: "\\)", layout: "inline" },
  { opening: "\\[", closing: "\\]", layout: "display" },
  { opening: "$", closing: "$", layout: "inline" },
] as const;
const TEX_LIKE = /[\p{L}\p{N}]|\\[A-Za-z]/u;
const TABLE_ROWS = /^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/;

function closingIndex(source: string, closing: string, from: number): number {
  for (let at = source.indexOf(closing, from); at >= 0; at = source.indexOf(closing, at + 1)) {
    let slashes = 0;
    while (source[at - 1 - slashes] === "\\") slashes++;
    if (slashes % 2 === 0) return at;
  }
  return -1;
}

/** Whether `$tex$` before `after` is a price, a shell variable or code: Pandoc's rule and pi's. */
const isMoney = (tex: string, after: string): boolean =>
  /^\s|\s$/.test(tex) || /^\d/.test(after) || (/^[A-Z_][A-Z0-9_]*[^A-Za-z0-9_\s]?$/.test(tex) && /^[A-Za-z_]/.test(after)) || tex.includes("`");

/** The formula in a line that starts at `at`, and where it ends. */
export function inlineFormula(text: string, at: number): { tex: string; layout: MathLayout; end: number } | undefined {
  const found = DELIMITERS.find(({ opening }) => text.startsWith(opening, at));
  if (!found) return undefined;
  const { opening, closing, layout } = found;
  const near = text.slice(at, at + opening.length + INLINE_LIMIT + closing.length);
  const close = closingIndex(near, closing, opening.length);
  if (close < 0) return undefined;
  const tex = near.slice(opening.length, close);
  const end = at + close + closing.length;
  if (!tex.trim() || tex.includes("\n")) return undefined;
  if (opening === "$" && isMoney(tex, text.slice(end, end + 1))) return undefined;
  if (opening[0] === "\\" && !TEX_LIKE.test(tex)) return undefined;
  return { tex, layout, end };
}

/** The formula on lines of its own that starts at line `at`, and the line after it. */
export function displayFormula(lines: readonly string[], at: number): { tex: string; end: number } | undefined {
  const opening = /^ {0,3}(\$\$|\\\[)/.exec(lines[at]!);
  if (!opening) return undefined;
  const closing = opening[1] === "$$" ? "$$" : "\\]";
  let length = 0;
  for (let end = at; end < lines.length; end++) {
    const line = lines[end]!;
    if (end > at && !/\S/.test(line)) return undefined;
    length += line.length + 1;
    if (length > DISPLAY_LIMIT) return undefined;
    if (!line.includes(closing, end > at ? 0 : opening[0].length) || !line.trimEnd().endsWith(closing)) continue;
    const tex = [lines[at]!.slice(opening[0].length), ...lines.slice(at + 1, end + 1)].join("\n").trimEnd().slice(0, -closing.length).trim();
    const rows = tex.split("\n");
    const isTable = rows.some((row, i) => i > 0 && (row.includes("|") || rows[i - 1]!.includes("|")) && TABLE_ROWS.test(row));
    return !tex || isTable || (closing === "\\]" && !TEX_LIKE.test(tex)) ? undefined : { tex, end: end + 1 };
  }
  return undefined;
}

/** An element of MathML: its text, or what is in it. */
interface MathNode {
  readonly tag: string;
  readonly attrs: Readonly<Record<string, string>>;
  readonly inside: string | readonly MathNode[];
}
type Kind = "ord" | "op" | "bin" | "rel" | "open" | "close" | "punct" | "inner";
interface Atom {
  kind: Kind | "space";
  node: MathNode;
  /** An operator whose limits stand above and below it. */
  limits?: boolean;
  /** Where a line may end after this in a formula in a line. */
  readonly breaks?: boolean;
}
/** The style things are set in: on lines of their own, in a line, or as an index. */
type Style = "display" | "text" | "script";
type Font = "bf" | "bi" | "cal" | "frak" | "bb" | "sf" | "tt" | "rm" | "it";

/** The formula has something that can't be drawn: its TeX shows. */
class Undrawable extends Error {}
const cannot = (): never => {
  throw new Undrawable();
};

const node = (tag: string, inside: string | readonly MathNode[] = [], attrs: Record<string, string> = {}): MathNode => ({ tag, attrs, inside });
const row = (nodes: readonly MathNode[], attrs?: Record<string, string>): MathNode => (nodes.length === 1 && !attrs ? nodes[0]! : node("mrow", nodes, attrs));
const space = (em: number): MathNode => (em < 0 ? node("mspace", [], { "data-back": em < -0.2 ? "2" : "1" }) : node("mspace", [], { width: `${Number(em.toFixed(4))}em` }));
/** An operator: the spaces around it are TeX's, set apart from it. */
const sign = (text: string, attrs: Record<string, string> = {}): MathNode => node("mo", text, { form: "infix", stretchy: "false", lspace: "0", rspace: "0", ...attrs });

const table = (source: string): Map<string, string> => {
  const words = source.trim().split(/\s+/);
  const map = new Map<string, string>();
  for (let i = 0; i < words.length; i += 2) map.set(words[i]!, words[i + 1]!);
  return map;
};

const LETTERS = table(`
  alpha α beta β gamma γ delta δ epsilon ϵ varepsilon ε zeta ζ eta η theta θ vartheta ϑ iota ι kappa κ varkappa ϰ lambda λ mu μ nu ν
  xi ξ omicron ο pi π varpi ϖ rho ρ varrho ϱ sigma σ varsigma ς tau τ upsilon υ phi ϕ varphi φ chi χ psi ψ omega ω
  imath ı jmath ȷ ell ℓ partial ∂`);
const UPRIGHT = table(`
  Gamma Γ Delta Δ Theta Θ Lambda Λ Xi Ξ Pi Π Sigma Σ Upsilon Υ Phi Φ Psi Ψ Omega Ω
  infty ∞ nabla ∇ hbar ℏ hslash ℏ Re ℜ Im ℑ aleph ℵ beth ℶ gimel ℷ wp ℘ mho ℧ forall ∀ exists ∃ nexists ∄ emptyset ∅ varnothing ∅ complement ∁
  neg ¬ lnot ¬ top ⊤ bot ⊥ angle ∠ measuredangle ∡ sphericalangle ∢ triangle △ square □ Box □ Diamond ◊ lozenge ◊ blacksquare ■ bigstar ★ prime ′ backprime ‵
  clubsuit ♣ diamondsuit ♢ heartsuit ♡ spadesuit ♠ flat ♭ natural ♮ sharp ♯ checkmark ✓ surd √ degree ° S § P ¶ pounds £ yen ¥
  $ $ % % & & # # _ _ backslash \\ vert | | ‖ Vert ‖ eth ð`);
const BINARY = table(`
  pm ± mp ∓ times × div ÷ cdot ⋅ cdotp ⋅ centerdot ⋅ ast ∗ star ⋆ circ ∘ bullet ∙ cap ∩ cup ∪ uplus ⊎ sqcap ⊓ sqcup ⊔ vee ∨ lor ∨ wedge ∧ land ∧
  setminus ∖ smallsetminus ∖ wr ≀ oplus ⊕ ominus ⊖ otimes ⊗ oslash ⊘ odot ⊙ dagger † ddagger ‡ amalg ⨿ diamond ⋄ bigcirc ◯ triangleleft ◃ triangleright ▹
  bigtriangleup △ bigtriangledown ▽ ltimes ⋉ rtimes ⋊ Cap ⋒ Cup ⋓ barwedge ⊼ veebar ⊻ boxplus ⊞ boxminus ⊟ boxtimes ⊠ boxdot ⊡ lhd ⊲ rhd ⊳ unlhd ⊴ unrhd ⊵`);
const RELATION = table(`
  le ≤ leq ≤ ge ≥ geq ≥ ne ≠ neq ≠ lt < gt > equiv ≡ approx ≈ approxeq ≊ sim ∼ simeq ≃ cong ≅ propto ∝ varpropto ∝ asymp ≍ doteq ≐ triangleq ≜ coloneqq ≔ eqqcolon ≕ colon :
  ll ≪ gg ≫ lll ⋘ ggg ⋙ leqslant ⩽ geqslant ⩾ leqq ≦ geqq ≧ lesssim ≲ gtrsim ≳ nless ≮ ngtr ≯ nleq ≰ ngeq ≱ prec ≺ succ ≻ preceq ⪯ succeq ⪰ precsim ≾ succsim ≿
  in ∈ ni ∋ owns ∋ notin ∉ subset ⊂ supset ⊃ subseteq ⊆ supseteq ⊇ subsetneq ⊊ supsetneq ⊋ nsubseteq ⊈ nsupseteq ⊉ sqsubset ⊏ sqsupset ⊐ sqsubseteq ⊑ sqsupseteq ⊒
  mid ∣ nmid ∤ parallel ∥ nparallel ∦ perp ⊥ vdash ⊢ dashv ⊣ models ⊨ vDash ⊨ Vdash ⊩ nvdash ⊬ nvDash ⊭ smile ⌣ frown ⌢ bowtie ⋈ therefore ∴ because ∵ between ≬
  to → rightarrow → gets ← leftarrow ← leftrightarrow ↔ Rightarrow ⇒ Leftarrow ⇐ Leftrightarrow ⇔ implies ⟹ impliedby ⟸ iff ⟺ longrightarrow ⟶ longleftarrow ⟵
  longleftrightarrow ⟷ Longrightarrow ⟹ Longleftarrow ⟸ Longleftrightarrow ⟺ mapsto ↦ longmapsto ⟼ hookrightarrow ↪ hookleftarrow ↩ uparrow ↑ downarrow ↓ updownarrow ↕
  Uparrow ⇑ Downarrow ⇓ Updownarrow ⇕ nearrow ↗ searrow ↘ swarrow ↙ nwarrow ↖ rightharpoonup ⇀ rightharpoondown ⇁ leftharpoonup ↼ leftharpoondown ↽ rightleftharpoons ⇌ leftrightharpoons ⇋
  rightleftarrows ⇄ leftrightarrows ⇆ rightrightarrows ⇉ twoheadrightarrow ↠ rightarrowtail ↣ rightsquigarrow ⇝ leadsto ⇝ nrightarrow ↛ nleftarrow ↚ nRightarrow ⇏ nLeftarrow ⇍ nLeftrightarrow ⇎ multimap ⊸`);
const OPENING = table("langle ⟨ lfloor ⌊ lceil ⌈ lbrace { { { lbrack [ lvert | lVert ‖ lgroup ⟮ ulcorner ⌜ llcorner ⌞ llbracket ⟦");
const CLOSING = table("rangle ⟩ rfloor ⌋ rceil ⌉ rbrace } } } rbrack ] rvert | rVert ‖ rgroup ⟯ urcorner ⌝ lrcorner ⌟ rrbracket ⟧");
const DOTS = table("ldots … cdots ⋯ vdots ⋮ ddots ⋱ dotsc … dotsb ⋯ dotsm ⋯ dotsi ⋯ dotso …");
/** Operators that grow in a formula of its own, with their limits above and below there, and the integrals, without. */
const LARGE = table("sum ∑ prod ∏ coprod ∐ bigcup ⋃ bigcap ⋂ bigvee ⋁ bigwedge ⋀ bigoplus ⨁ bigotimes ⨂ bigodot ⨀ biguplus ⨄ bigsqcup ⨆");
const INTEGRALS = table("int ∫ iint ∬ iiint ∭ oint ∮ oiint ∯ oiiint ∰");
const NAMES = new Set("sin cos tan cot sec csc arcsin arccos arctan arctg arcctg sinh cosh tanh coth sech csch ln log lg exp arg deg dim hom ker sgn tg ctg cosec th sh ch cth".split(" "));
const LIMIT_NAMES = new Map([...("lim max min sup inf det gcd Pr".split(" ").map((name) => [name, name] as const)), ["limsup", "lim sup"], ["liminf", "lim inf"], ["argmax", "arg max"], ["argmin", "arg min"], ["injlim", "inj lim"], ["projlim", "proj lim"]]);
const SPACES = new Map([[",", 3], ["thinspace", 3], [":", 4], [">", 4], ["medspace", 4], [";", 5], ["thickspace", 5], ["!", -3], ["negthinspace", -3], ["negmedspace", -4], ["negthickspace", -5], [" ", 6], ["space", 6], ["nobreakspace", 6], ["enspace", 9], ["enskip", 9], ["quad", 18], ["qquad", 36]]);
const ACCENTS = table("hat ˆ check ˇ tilde ˜ acute ´ grave ` dot ˙ ddot ¨ dddot ⃛ breve ˘ bar ¯ vec → mathring ˚");
const WIDE = table("widehat ̂ widetilde ̃ widecheck ̌ overrightarrow → overleftarrow ← overleftrightarrow ↔ overbrace ⏞ overparen ⏜");
const WIDE_BELOW = table("underbrace ⏟ underparen ⏝ underrightarrow → underleftarrow ← underleftrightarrow ↔");
const LONG_ARROWS = table("xrightarrow ⟶ xleftarrow ⟵ xleftrightarrow ⟷ xRightarrow ⟹ xLeftarrow ⟸ xLeftrightarrow ⟺ xmapsto ⟼ xrightleftharpoons ⇌ xhookrightarrow ↪ xhookleftarrow ↩ xlongequal =");
const FONTS = new Map<string, Font>([
  ["mathbf", "bf"], ["textbf", "bf"], ["bf", "bf"], ["boldsymbol", "bi"], ["bm", "bi"], ["mathcal", "cal"], ["mathscr", "cal"], ["cal", "cal"], ["mathfrak", "frak"], ["frak", "frak"],
  ["mathbb", "bb"], ["Bbb", "bb"], ["mathsf", "sf"], ["sf", "sf"], ["mathtt", "tt"], ["tt", "tt"], ["mathrm", "rm"], ["mathup", "rm"], ["rm", "rm"], ["mathnormal", "it"], ["mathit", "it"], ["it", "it"],
]);
/** The commands that set the font of all that follows in their group. */
const SWITCHES = new Set(["bf", "cal", "sf", "tt", "rm", "it"]);
const TEXTS = new Map([["text", ""], ["textrm", ""], ["textnormal", ""], ["textup", ""], ["mbox", ""], ["hbox", ""], ["textbf", "bold"], ["textit", "italic"], ["emph", "italic"], ["textsf", "sans"], ["texttt", "mono"]]);
const STYLES = new Map<string, readonly [Style, string]>([["displaystyle", ["display", "0"]], ["textstyle", ["text", "0"]], ["scriptstyle", ["script", "1"]], ["scriptscriptstyle", ["script", "2"]]]);
const SIZES = new Map(["big", "Big", "bigg", "Bigg"].flatMap((name, i) => ["", "l", "r", "m"].map((side) => [name + side, [`${1.2 + 0.6 * i}em`, ({ l: "open", r: "close", m: "rel" } as Record<string, Kind>)[side] ?? "ord"] as const] as const)));
const CLASSES = new Map<string, Kind>([["mathord", "ord"], ["mathbin", "bin"], ["mathrel", "rel"], ["mathopen", "open"], ["mathclose", "close"], ["mathpunct", "punct"], ["mathinner", "inner"]]);
/** The first capital, small letter and digit of each font among Unicode's letters for mathematics, and those that stand elsewhere. */
const ALPHABETS: Partial<Record<Font, readonly [capital: number, small: number, digit: number, elsewhere?: string]>> = {
  bf: [0x1d400, 0x1d41a, 0x1d7ce],
  bi: [0x1d468, 0x1d482, 0x1d7ce],
  cal: [0x1d49c, 0x1d4b6, 0, "BℬEℰFℱHℋIℐLℒMℳRℛeℯgℊoℴ"],
  frak: [0x1d504, 0x1d51e, 0, "CℭHℌIℑRℜZℨ"],
  bb: [0x1d538, 0x1d552, 0x1d7d8, "CℂHℍNℕPℙQℚRℝZℤ"],
  sf: [0x1d5a0, 0x1d5ba, 0x1d7e2],
  tt: [0x1d670, 0x1d68a, 0x1d7f6],
};
const MATRICES = new Map([["matrix", ["", ""]], ["smallmatrix", ["", ""]], ["pmatrix", ["(", ")"]], ["bmatrix", ["[", "]"]], ["Bmatrix", ["{", "}"]], ["vmatrix", ["|", "|"]], ["Vmatrix", ["‖", "‖"]], ["cases", ["{", ""]], ["dcases", ["{", ""]], ["rcases", ["", "}"]]]);
const ALIGNED = new Set(["aligned", "align", "split", "alignedat", "alignat", "eqnarray"]);
const CENTRED = new Set(["gathered", "gather", "equation"]);

const inFont = (char: string, font: Font | undefined): string => {
  const [capital, small, digit, elsewhere = ""] = (font && ALPHABETS[font]) ?? [0, 0, 0];
  const at = elsewhere.indexOf(char);
  if (/[A-Za-z]/.test(char) && at >= 0) return elsewhere[at + 1]!;
  const from = /[A-Z]/.test(char) ? [capital, 65] : /[a-z]/.test(char) ? [small, 97] : /[0-9]/.test(char) ? [digit, 48] : [0, 0];
  if (from[0]) return String.fromCodePoint(from[0]! + char.charCodeAt(0) - from[1]!);
  if (font === "bi" && /[α-ω]/.test(char)) return String.fromCodePoint(0x1d736 + char.charCodeAt(0) - 0x3b1);
  if ((font === "bi" || font === "bf") && /[Α-Ω]/.test(char)) return String.fromCodePoint(0x1d6a8 + char.charCodeAt(0) - 0x391);
  return char;
};

/** The characters written as themselves, each what its command would be. */
const WRITTEN = new Map<string, readonly [Kind, string]>();
for (const [kind, map] of [["ord", UPRIGHT], ["bin", BINARY], ["rel", RELATION], ["op", INTEGRALS], ["op", LARGE]] as const) for (const char of map.values()) if (char.length === 1 && char > "~" && !WRITTEN.has(char)) WRITTEN.set(char, [kind, char]);
for (const [char, kind, text] of [["+", "bin", "+"], ["-", "bin", "−"], ["*", "bin", "∗"], ["=", "rel", "="], ["<", "rel", "<"], [">", "rel", ">"], [":", "rel", ":"], ["(", "open", "("], ["[", "open", "["], [")", "close", ")"], ["]", "close", "]"], ["!", "close", "!"], ["?", "close", "?"], [",", "punct", ","], [";", "punct", ";"], ["/", "ord", "/"], ["|", "ord", "|"], [".", "ord", "."], ["@", "ord", "@"], ['"', "ord", "”"], ["…", "inner", "…"], ["⋯", "inner", "⋯"], ["⟨", "open", "⟨"], ["⟩", "close", "⟩"], ["·", "bin", "⋅"], ["−", "bin", "−"]] as const) WRITTEN.set(char, [kind, text]);

/** The space between two kinds in a line, in eighteenths of an em; as an index only that around an operator's name stays. */
const GAPS: Record<Kind, Partial<Record<Kind, number>>> = {
  ord: { op: 3, bin: 4, rel: 5, inner: 3 },
  op: { ord: 3, op: 3, rel: 5, inner: 3 },
  bin: { ord: 4, op: 4, open: 4, inner: 4 },
  rel: { ord: 5, op: 5, open: 5, inner: 5 },
  open: {},
  close: { op: 3, bin: 4, rel: 5, inner: 3 },
  punct: { ord: 3, op: 3, rel: 5, open: 3, close: 3, punct: 3, inner: 3 },
  inner: { ord: 3, op: 3, bin: 4, rel: 5, open: 3, punct: 3, inner: 3 },
};
const INDEX_GAPS = new Set(["ord op", "op ord", "op op", "close op", "inner op"]);

/** `atoms` with TeX's spaces between them, a binary sign with nothing on one side being none. */
function spaced(atoms: readonly Atom[], style: Style): Atom[] {
  const real = atoms.filter((atom) => atom.kind !== "space");
  real.forEach((atom, i) => {
    if (atom.kind !== "bin") return;
    const before = real[i - 1]?.kind, after = real[i + 1]?.kind;
    if (!before || !after || ["bin", "op", "rel", "open", "punct"].includes(before) || ["rel", "close", "punct"].includes(after)) atom.kind = "ord";
  });
  const out: Atom[] = [];
  let last: Atom | undefined;
  for (const atom of atoms) {
    if (atom.kind !== "space") {
      const gap = last && (GAPS[last.kind as Kind][atom.kind] ?? 0);
      if (gap && (style !== "script" || INDEX_GAPS.has(`${last!.kind} ${atom.kind}`))) out.push({ kind: "space", node: space(gap / 18), breaks: last!.kind === "bin" || last!.kind === "rel" });
      last = atom;
    }
    out.push(atom);
  }
  return out;
}

class Tex {
  private at = 0;
  private depth = 0;
  /** What stands at the formula's right, its number. */
  tag: MathNode | undefined;
  constructor(private readonly source: string) {}

  /** Past white space and comments. */
  private skip(): void {
    while (true) {
      if (/\s/.test(this.source[this.at] ?? "")) this.at++;
      else if (this.source[this.at] === "%") while (this.at < this.source.length && this.source[this.at] !== "\n") this.at++;
      else return;
    }
  }
  /** The next character, or command with its backslash; "" at the end. */
  private peek(): string {
    this.skip();
    const command = /\\(?:[A-Za-z]+|[^])/y;
    command.lastIndex = this.at;
    return command.exec(this.source)?.[0] ?? (this.source[this.at] === "\\" ? cannot() : String.fromCodePoint(this.source.codePointAt(this.at) ?? 0).replace("\0", ""));
  }
  private next(): string {
    const token = this.peek();
    this.at += token.length;
    return token;
  }
  private take(token: string): boolean {
    if (this.peek() !== token) return false;
    this.at += token.length;
    return true;
  }
  private expect(token: string): void {
    if (!this.take(token)) cannot();
  }
  /** The words between braces as written. */
  private words(): string {
    this.expect("{");
    let depth = 1;
    const from = this.at;
    for (; this.at < this.source.length; this.at++) {
      const char = this.source[this.at];
      if (char === "\\") this.at++;
      else if (char === "{") depth++;
      else if (char === "}" && --depth === 0) return this.source.slice(from, this.at++);
    }
    return cannot();
  }

  whole(style: Style): Atom[] {
    const rows = this.rows(style, undefined, "");
    if (this.peek()) cannot();
    if (rows.length === 1 && rows[0]!.length === 1) return rows[0]![0]!;
    if (style !== "display" || rows.some((cells) => cells.length > 1)) cannot();
    return [{ kind: "ord", node: grid(rows.map((cells) => cells.map((cell) => row(nodesOf(cell)))), "gather", style) }];
  }

  /** Atoms up to `end`, a `}`, a `&`, a `\\`, or what else closes what they are in, with their spaces. */
  private list(style: Style, font: Font | undefined, end = "", before: Atom[] = []): Atom[] {
    if (++this.depth > DEEPEST_GROUP) cannot();
    const atoms = before;
    while (true) {
      const token = this.peek();
      if (token === end || ["", "}", "&", "\\\\", "\\cr", "\\end", "\\right", "\\middle"].includes(token)) break;
      const name = token.slice(1);
      const set = token[0] === "\\" ? STYLES.get(name) : undefined;
      if (set) {
        this.next();
        const rest = nodesOf(this.list(set[0], font, end));
        atoms.push({ kind: "ord", node: node("mstyle", rest, { displaystyle: String(set[0] === "display"), scriptlevel: set[1] }) });
        break;
      }
      if (token === "\\color") {
        this.next();
        const color = this.color();
        atoms.push({ kind: "ord", node: node("mrow", nodesOf(this.list(style, font, end)), { mathcolor: color }) });
        break;
      }
      if (token[0] === "\\" && SWITCHES.has(name)) {
        this.next();
        font = FONTS.get(name);
        continue;
      }
      if (token === "\\limits" || token === "\\nolimits") {
        this.next();
        const last = atoms.at(-1);
        if (last?.kind !== "op") cannot();
        last!.limits = token === "\\limits";
        // The indexes before it are read already.
        if (/^m(?:sub|sup|under|over)/.test(last!.node.tag)) cannot();
        const atom = this.scripts(atoms.pop()!, style, font);
        atoms.push(atom);
        continue;
      }
      atoms.push(this.atom(style, font));
    }
    this.depth--;
    return spaced(atoms, style);
  }

  private atom(style: Style, font: Font | undefined): Atom {
    const token = this.peek();
    const empty: Atom = { kind: "ord", node: node("mrow") };
    return this.scripts(token === "^" || token === "_" || token === "'" ? empty : this.nucleus(style, font), style, font);
  }

  private scripts(atom: Atom, style: Style, font: Font | undefined): Atom {
    if (atom.kind === "space") return atom;
    let below: MathNode | undefined, above: MathNode | undefined;
    let primes = "";
    while (true) {
      const token = this.peek();
      if (token === "'") {
        if (above || primes) cannot();
        while (this.take("'")) primes += "′";
      } else if (token === "_") {
        this.next();
        if (below) cannot();
        below = this.argument("script", font);
      } else if (token === "^") {
        this.next();
        if (above) cannot();
        above = this.argument("script", font);
        // `^\prime` is `'`.
        const signs = above.tag === "mrow" ? (above.inside as readonly MathNode[]) : [above];
        if (!primes && signs.length > 0 && signs.every((each) => each.inside === "′")) {
          primes = "′".repeat(signs.length);
          above = undefined;
        }
      } else if ((token === "\\limits" || token === "\\nolimits") && atom.kind === "op" && !below && !above) {
        this.next();
        atom.limits = token === "\\limits";
      } else break;
    }
    // Math fonts have a prime where it belongs, small and high: as an index it would be so twice.
    const primed = (base: MathNode) => (primes ? node("mrow", [base, sign(primes)]) : base);
    if (primes && !above) return { kind: atom.kind, node: primed(below ? node("msub", [atom.node, below]) : atom.node) };
    if (!below && !above) return atom;
    const parts = [primed(atom.node), ...(below ? [below] : []), ...(above ? [above] : [])];
    const tag = atom.limits ? (below && above ? "munderover" : below ? "munder" : "mover") : below && above ? "msubsup" : below ? "msub" : "msup";
    return { kind: atom.kind, node: node(tag, parts) };
  }

  /** What a command or an index is given: a group, or one thing. */
  private argument(style: Style, font: Font | undefined): MathNode {
    const token = this.peek();
    if (token === "{") return row(nodesOf(this.group(style, font)));
    if (["", "}", "&", "^", "_", "'", "\\\\"].includes(token)) cannot();
    if (/^[0-9]$/.test(token)) {
      this.next();
      return node("mn", inFont(token, font));
    }
    return this.nucleus(style, font).node;
  }
  private group(style: Style, font: Font | undefined): Atom[] {
    this.expect("{");
    const inner = this.list(style, font);
    this.expect("}");
    return inner;
  }

  private color(): string {
    const color = this.words().trim();
    return /^(?:#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})|[a-z]+)$/.test(color) ? color : cannot();
  }

  private delimiter(): string {
    const token = this.next();
    const name = token.slice(1);
    if (token === ".") return "";
    if ("()[]|/".includes(token) && token) return token;
    if (token === "<") return "⟨";
    if (token === ">") return "⟩";
    if (token[0] !== "\\") return cannot();
    if (["|", "vert", "Vert", "backslash"].includes(name)) return UPRIGHT.get(name)!;
    if (/^(?:[Uu]p|[Dd]own|[Uu]pdown)arrow$/.test(name)) return RELATION.get(name)!;
    return OPENING.get(name) ?? CLOSING.get(name) ?? cannot();
  }

  private nucleus(style: Style, font: Font | undefined): Atom {
    const token = this.next();
    if (token === "{") {
      this.at--;
      return { kind: "ord", node: row(nodesOf(this.group(style, font))) };
    }
    if (token === "~") return { kind: "space", node: space(6 / 18) };
    if (/^[0-9]$/.test(token)) {
      const more = /[0-9]*(?:\.[0-9]+)?/y;
      more.lastIndex = this.at;
      const rest = more.exec(this.source)![0];
      this.at += rest.length;
      return { kind: "ord", node: node("mn", [...token + rest].map((char) => inFont(char, font)).join("")) };
    }
    if (/^[A-Za-z]$/.test(token)) return { kind: "ord", node: letter(inFont(token, font), font === "rm" || (font !== undefined && font !== "it")) };
    if (token[0] !== "\\") {
      const written = WRITTEN.get(token);
      if (written) return large(written[1], style) ?? { kind: written[0], node: written[0] === "ord" && !"/|".includes(token) ? letter(written[1], true) : sign(written[1]), breaks: false };
      if (/^\p{L}$/u.test(token)) return { kind: "ord", node: /[α-ωϑϕϖϰϱϵ]/.test(token) ? letter(inFont(token, font), false) : /[Α-Ω]/.test(token) ? letter(inFont(token, font), true) : node("mtext", token) };
      return cannot();
    }

    const name = token.slice(1);
    if (LETTERS.has(name)) return { kind: "ord", node: letter(inFont(LETTERS.get(name)!, font), font === "bi") };
    if (UPRIGHT.has(name)) return { kind: "ord", node: ["|", "‖"].includes(UPRIGHT.get(name)!) ? sign(UPRIGHT.get(name)!) : letter(inFont(UPRIGHT.get(name)!, font), true) };
    if (BINARY.has(name)) return { kind: "bin", node: sign(BINARY.get(name)!) };
    if (name === "colon") return { kind: "punct", node: sign(":") };
    if (RELATION.has(name)) return { kind: "rel", node: sign(RELATION.get(name)!) };
    if (OPENING.has(name)) return { kind: "open", node: sign(OPENING.get(name)!) };
    if (CLOSING.has(name)) return { kind: "close", node: sign(CLOSING.get(name)!) };
    if (DOTS.has(name)) return { kind: "inner", node: sign(DOTS.get(name)!) };
    if (name === "dots") {
      const after = this.peek();
      const kind = WRITTEN.get(after)?.[0];
      return { kind: "inner", node: sign(kind === "bin" || kind === "rel" || BINARY.has(after.slice(1)) || RELATION.has(after.slice(1)) ? "⋯" : "…") };
    }
    if (SPACES.has(name) || name === "\n") return { kind: "space", node: space((SPACES.get(name) ?? 6) / 18) };
    const operator = large(LARGE.get(name) ?? INTEGRALS.get(name), style);
    if (operator) return operator;
    if (NAMES.has(name)) return { kind: "op", node: node("mi", name) };
    if (LIMIT_NAMES.has(name)) return { kind: "op", node: node("mi", LIMIT_NAMES.get(name)!.replace(" ", "\u2009")), limits: style === "display" };
    if (name === "bmod") return { kind: "bin", node: node("mi", "mod") };
    if (name === "pmod") return { kind: "ord", node: row([space(style === "display" ? 1 : 8 / 18), sign("("), node("mi", "mod"), space(6 / 18), this.argument(style, font), sign(")")]) };
    if (name === "mod") return { kind: "ord", node: row([space(style === "display" ? 1 : 12 / 18), node("mi", "mod"), space(6 / 18)]) };

    if (TEXTS.has(name)) return { kind: "ord", node: row(this.text(TEXTS.get(name)!, style)) };
    if (FONTS.has(name)) {
      const to = FONTS.get(name)!;
      if (this.peek() !== "{") return { kind: "ord", node: this.argument(style, to) };
      const atoms = this.group(style, to);
      return { kind: "ord", node: row(to === "rm" ? wordsOf(nodesOf(atoms)) : nodesOf(atoms)) };
    }
    if (name === "operatorname") {
      const limits = this.take("*");
      const words = this.words().replace(/\\[,;: ]/g, "\u2009").trim();
      if (!/^[\p{L}\p{N}\u2009 '*-]+$/u.test(words)) cannot();
      return { kind: "op", node: node("mi", words, words.length === 1 ? { mathvariant: "normal" } : {}), limits: limits && style === "display" };
    }

    const fraction = /^([dt]?)(frac|binom)$/.exec(name);
    if (fraction) {
      const own: Style = fraction[1] === "d" ? "display" : fraction[1] === "t" ? "text" : style;
      const parts = own === "display" ? "text" : "script";
      const over = this.argument(parts, font);
      const under = this.argument(parts, font);
      let drawn = node("mfrac", [row([over]), row([under])], fraction[2] === "binom" ? { linethickness: "0" } : {});
      if (fraction[2] === "binom") drawn = node("mrow", [fence("(", "prefix"), drawn, fence(")", "postfix")]);
      if (fraction[1]) drawn = node("mstyle", [drawn], { displaystyle: String(own === "display"), scriptlevel: "0" });
      return { kind: fraction[2] === "frac" ? "inner" : "ord", node: drawn };
    }
    if (name === "sqrt") {
      let index: MathNode | undefined;
      if (this.take("[")) {
        index = row(nodesOf(this.list("script", font, "]")));
        this.expect("]");
      }
      const under = this.argument(style, font);
      return { kind: "ord", node: index ? node("mroot", [under, index]) : node("msqrt", [under]) };
    }
    if (ACCENTS.has(name) || WIDE.has(name)) {
      const base = this.argument(style, font);
      const wide = WIDE.get(name);
      const mark = wide ? sign(wide, { stretchy: "true" }) : sign(ACCENTS.get(name)!, name === "vec" ? { "data-small": "" } : {});
      return { kind: name === "overbrace" ? "op" : "ord", node: node("mover", [base, mark], { accent: "true" }), limits: name === "overbrace" };
    }
    if (WIDE_BELOW.has(name)) {
      const base = this.argument(style, font);
      return { kind: name === "underbrace" ? "op" : "ord", node: node("munder", [base, sign(WIDE_BELOW.get(name)!, { stretchy: "true" })], { accentunder: "true" }), limits: name === "underbrace" };
    }
    if (name === "overline" || name === "underline" || name === "boxed" || name === "fbox") {
      const line = name === "overline" ? "over" : name === "underline" ? "under" : "box";
      return { kind: "ord", node: node("mrow", name === "fbox" ? this.text("", style) : [this.argument(name === "boxed" ? "display" : style, font)], { "data-line": line }) };
    }
    if (name === "overset" || name === "stackrel" || name === "underset") {
      const small = this.argument("script", font);
      const base = this.group(style, font);
      const only = base.filter((atom) => atom.kind !== "space");
      return { kind: name === "stackrel" ? "rel" : only.length === 1 ? only[0]!.kind : "ord", node: node(name === "underset" ? "munder" : "mover", [row(nodesOf(base)), small]) };
    }
    if (LONG_ARROWS.has(name)) {
      let below: MathNode | undefined;
      if (this.take("[")) {
        below = row(nodesOf(this.list("script", font, "]")));
        this.expect("]");
      }
      const parts = [sign(LONG_ARROWS.get(name)!, { movablelimits: "false" }), ...(below ? [below] : []), this.argument("script", font)];
      return { kind: "rel", node: node(below ? "munderover" : "mover", parts) };
    }
    if (name === "not") {
      const to = this.nucleus(style, font);
      if (to.kind !== "rel" || typeof to.node.inside !== "string") cannot();
      return { kind: "rel", node: sign(`${to.node.inside as string}\u0338`.normalize("NFC")) };
    }
    if (name === "textcolor") {
      const color = this.color();
      return { kind: "ord", node: node("mrow", [this.argument(style, font)], { mathcolor: color }) };
    }
    if (name === "phantom") return { kind: "ord", node: node("mphantom", [this.argument(style, font)]) };
    if (CLASSES.has(name)) return { kind: CLASSES.get(name)!, node: this.argument(style, font) };
    if (name === "mathop") return { kind: "op", node: this.argument(style, font), limits: style === "display" };
    if (name === "substack") {
      this.expect("{");
      const rows = this.rows("script", font, "");
      this.expect("}");
      return { kind: "ord", node: grid(rows.map((cells) => cells.map((cell) => row(nodesOf(cell)))), "gather", "script") };
    }
    if (name === "hspace" || name === "mspace") {
      this.take("*");
      const size = /^\s*(\d*\.?\d+)\s*(em|ex|pt|mu)\s*$/.exec(this.words()) ?? cannot();
      return { kind: "space", node: space(Math.min(20, Number(size[1]) * { em: 1, ex: 0.43, pt: 0.1, mu: 1 / 18 }[size[2] as "em"])) };
    }
    if (name === "tag") {
      if (this.tag || style !== "display") cannot();
      const starred = this.take("*");
      const words = this.words();
      if (/[\\${}]/.test(words)) cannot();
      this.tag = node("mtext", starred ? words : `(${words})`);
      return { kind: "space", node: space(0) };
    }
    if (SIZES.has(name)) {
      const [size, kind] = SIZES.get(name)!;
      const mark = this.delimiter();
      return { kind, node: mark ? sign(mark, { stretchy: "true", symmetric: "true", minsize: size, maxsize: size, form: kind === "close" ? "postfix" : "prefix" }) : node("mrow") };
    }
    if (name === "left") {
      const nodes: MathNode[] = [];
      const left = this.delimiter();
      if (left) nodes.push(fence(left, "prefix"));
      while (true) {
        nodes.push(...nodesOf(this.list(style, font)));
        if (this.take("\\middle")) nodes.push(space(1 / 18), fence(this.delimiter(), "infix"), space(1 / 18));
        else break;
      }
      this.expect("\\right");
      const right = this.delimiter();
      if (right) nodes.push(fence(right, "postfix"));
      return { kind: "inner", node: node("mrow", nodes) };
    }
    if (name === "begin") return this.environment(style, font);
    return cannot();
  }

  /** Words set as text, `$…$` in them as a formula. */
  private text(dress: string, style: Style): MathNode[] {
    const words = this.peek() === "{" ? this.words() : this.next();
    const out: MathNode[] = [];
    const say = (text: string) => {
      if (/[\\{}^_&#%$]/.test(text.replace(/\\([$%&#_{}])/g, "").replace(/\\ /g, " "))) cannot();
      const said = text.replace(/\\([$%&#_{} ])/g, "$1").replace(/~|\s+/g, "\u00a0").replace(/``|''/g, (quotes) => (quotes === "''" ? "”" : "“"));
      if (said) out.push(node("mtext", said, dress ? { "data-dress": dress } : {}));
    };
    let from = 0;
    while (true) {
      const open = closingIndex(words, "$", from);
      if (open < 0) break;
      const close = closingIndex(words, "$", open + 1);
      if (close < 0) cannot();
      say(words.slice(from, open));
      const inner = new Tex(words.slice(open + 1, close));
      inner.depth = this.depth + 1;
      out.push(...nodesOf(inner.whole(style === "display" ? "text" : style)));
      from = close + 1;
    }
    say(words.slice(from));
    return out;
  }

  /** The cells of rows, up to what closes them. */
  private rows(style: Style, font: Font | undefined, end: string, onRow?: () => void, aligned = false): Atom[][][] {
    const rows: Atom[][][] = [[]];
    onRow?.();
    while (true) {
      const cells = rows.at(-1)!;
      // An equation's right side goes on from its left.
      cells.push(this.list(style, font, end, aligned && cells.length % 2 === 1 ? [{ kind: "ord", node: node("mrow") }] : []));
      if (this.take("&")) continue;
      if (this.peek() !== "\\\\" && this.peek() !== "\\cr") return rows;
      this.next();
      const gap = /\*?[ \t]*(?:\[\s*-?\d*\.?\d+\s*(?:em|ex|pt|mu|cm|mm|in|px)\s*\])?/y;
      gap.lastIndex = this.at;
      this.at += gap.exec(this.source)![0].length;
      rows.push([]);
      onRow?.();
    }
  }

  private environment(style: Style, font: Font | undefined): Atom {
    const name = this.words();
    const plain = name.replace(/\*$/, "");
    const brackets = MATRICES.get(name);
    let look: "matrix" | "cases" | "align" | "gather" | "array";
    let columns: string[] = [];
    /** The columns with a line at their start; the last one ends the array. */
    const lines = new Set<number>();
    if (brackets) look = name.endsWith("cases") ? "cases" : "matrix";
    else if (name === "array") {
      look = "array";
      const spec = this.words().replace(/\s/g, "");
      if (!/^[lcr|]+$/.test(spec)) cannot();
      for (const char of spec) if (char === "|") lines.add(columns.length); else columns.push(char === "l" ? "start" : char === "r" ? "end" : "");
    } else if (ALIGNED.has(plain) || CENTRED.has(plain)) {
      // Those of LaTeX's text are a whole formula.
      if (!/ed(?:at)?$|^split$/.test(plain) && (style !== "display" || this.depth > 1)) cannot();
      if (plain.endsWith("at")) this.words();
      look = ALIGNED.has(plain) ? "align" : "gather";
    } else return cannot();

    const cell: Style = look === "align" || look === "gather" || name === "dcases" ? "display" : name === "smallmatrix" ? "script" : "text";
    const rules = new Set<number>();
    let count = 0;
    const read = this.rows(cell, font, "", () => {
      while (this.take("\\hline")) rules.add(count);
      count++;
    }, look === "align");
    this.expect("\\end");
    if (this.words() !== name) cannot();
    // Nothing after the last `\\` is no row.
    if (read.length > 1 && read.at(-1)!.length === 1 && read.at(-1)![0]!.length === 0) read.pop();
    if (look === "array" && read.some((cells) => cells.length > columns.length)) cannot();
    if (plain === "equation" && read.some((cells) => cells.length > 1)) cannot();
    const cells = read.map((each) => each.map((atoms) => row(nodesOf(atoms))));
    const drawn = grid(cells, look, cell, { columns, lines, rules });
    if (!brackets || !(brackets[0] || brackets[1])) return { kind: "ord", node: drawn };
    return { kind: "inner", node: node("mrow", [...(brackets[0] ? [fence(brackets[0], "prefix")] : []), drawn, ...(brackets[1] ? [fence(brackets[1], "postfix")] : [])]) };
  }
}

const letter = (text: string, upright: boolean): MathNode => node("mi", text, upright ? { mathvariant: "normal" } : {});
const fence = (text: string, form: string): MathNode => sign(text, { form, fence: "true", stretchy: "true", symmetric: "true" });
const nodesOf = (atoms: readonly Atom[]): MathNode[] => atoms.map((atom) => atom.node);

/** An operator that is larger on lines of its own; undefined for another sign. */
function large(text: string | undefined, style: Style): Atom | undefined {
  const integral = text !== undefined && /[∫-∰]/.test(text);
  if (text === undefined || (!integral && ![...LARGE.values()].includes(text))) return undefined;
  return { kind: "op", node: sign(text, { form: "prefix", largeop: "true", symmetric: "true", movablelimits: "false" }), limits: !integral && style === "display" };
}

/** Upright letters side by side as one name. */
function wordsOf(nodes: readonly MathNode[]): MathNode[] {
  const out: MathNode[] = [];
  for (const each of nodes) {
    const last = out.at(-1);
    if (last?.tag === "mi" && each.tag === "mi" && last.attrs.mathvariant && each.attrs.mathvariant) out[out.length - 1] = node("mi", `${last.inside as string}${each.inside as string}`, { mathvariant: "normal" });
    else out.push(each);
  }
  return out;
}

interface Rules {
  readonly columns: readonly string[];
  readonly lines: ReadonlySet<number>;
  readonly rules: ReadonlySet<number>;
}

function grid(rows: readonly (readonly MathNode[])[], look: string, style: Style, { columns, lines, rules }: Rules = { columns: [], lines: new Set(), rules: new Set() }): MathNode {
  const width = Math.max(...rows.map((cells) => cells.length));
  const drawn = rows.map((cells, y) => node("mtr", Array.from({ length: lines.size > 0 ? Math.max(width, columns.length) : width }, (_, x) => {
    const align = look === "align" ? (x % 2 === 0 ? "end" : "start") : look === "cases" ? "start" : columns[x];
    const edges = [lines.has(x) && "start", lines.has(x + 1) && x + 1 === columns.length && "end", rules.has(y) && "top", rules.has(y + 1) && y + 1 === rows.length && "bottom"].filter(Boolean).join(" ");
    return node("mtd", cells[x] ? [cells[x]] : [], { ...(align && { "data-align": align }), ...(edges && { "data-edge": edges }) });
  })));
  return node("mtable", drawn, { "data-grid": look, ...(style === "display" && { displaystyle: "true" }) });
}

const MATHML = "http://www.w3.org/1998/Math/MathML";
function element({ tag, attrs, inside }: MathNode): Element {
  const el = document.createElementNS(MATHML, tag);
  for (const [name, value] of Object.entries(attrs)) el.setAttribute(name, value);
  if (typeof inside === "string") el.textContent = inside;
  else for (const each of inside) el.appendChild(element(each));
  return el;
}

/** A formula's `<math>` elements: in a line it may wrap after each, as KaTeX's may. */
function mathOf(tex: string, layout: MathLayout): Element[] | undefined {
  try {
    const source = new Tex(tex);
    const atoms = source.whole(layout === "display" ? "display" : "text");
    const parts: MathNode[][] = [[]];
    for (const { node: each, breaks } of atoms) {
      parts.at(-1)!.push(each);
      if (breaks && layout === "inline") parts.push([]);
    }
    const drawn = parts.map((nodes) => element(node("math", [row(nodes, {})], layout === "display" ? { display: "block" } : {})));
    if (source.tag) drawn.push(element(node("math", [source.tag], { "data-tag": "" })));
    return drawn;
  } catch (error) {
    if (error instanceof Undrawable) return undefined;
    throw error;
  }
}

/** A formula as upstream's `Formula` shows it: drawn, or its TeX as code. `data-tex` is it with its delimiters. */
export function formula(tex: string, layout: MathLayout): HTMLElement {
  const el = document.createElement("span");
  const drawn = mathOf(tex, layout);
  const delimiter = layout === "display" ? "$$" : "$";
  el.setAttribute("data-tex", `${delimiter}${tex}${delimiter}`);
  el.setAttribute("data-state", drawn ? "drawn" : "source");
  if (layout === "display") el.setAttribute("data-display", "");
  if (drawn) {
    drawn.forEach((each, at) => {
      if (at > 0 && layout === "inline") el.appendChild(document.createElement("wbr"));
      el.appendChild(each);
    });
  } else {
    const code = document.createElement("code");
    code.textContent = tex;
    el.appendChild(code);
  }
  return el;
}

/** The line breaks around an element as text: a blank line around these, one break around an item, a row or a box. */
const APART = /^(?:p|h[1-6]|blockquote|pre|ul|ol|table|figure)$/;
const ON_LINES = /^(?:li|tr|div|hr)$/;

/** `node` as text, each formula in it its TeX, as elanor-markdown's copy-tex writes it. */
export function textWithTex(node: Node): string {
  let text = "";
  let pending = 0;
  const write = (words: string) => {
    if (!words) return;
    if (text && pending > 0) text += "\n".repeat(Math.max(0, pending - /\n*$/.exec(text)![0].length));
    pending = 0;
    text += words;
  };
  const visit = (each: Node) => {
    if (each.nodeType === 3) return write(each.textContent ?? "");
    const el = each.nodeType === 1 ? (each as Element) : undefined;
    const tag = el?.tagName.toLowerCase() ?? "";
    const tex = el?.getAttribute("data-tex");
    if (tag === "br" || tex) return write(tex || "\n");
    if (/^t[dh]$/.test(tag) && el!.parentNode && el!.parentNode.children[0] !== el) write("\t");
    // An item's words are a paragraph here also in a list whose items stand close.
    const inItem = tag === "p" && (el!.parentNode as Element | null)?.tagName === "LI";
    const around = (APART.test(tag) && !inItem) || el?.hasAttribute("data-display") ? 2 : inItem || ON_LINES.test(tag) ? 1 : 0;
    pending = Math.max(pending, around);
    for (const child of each.childNodes) visit(child);
    pending = Math.max(pending, around);
  };
  visit(node);
  return text;
}

/** Copies a selection with formulas in it, each as its TeX and whole; without one the browser copies as it does. */
export function copyFormulasAsTex(event: ClipboardEvent): void {
  const selection = getSelection();
  if (!event.clipboardData || !selection || selection.isCollapsed || selection.rangeCount === 0) return;
  const range = selection.getRangeAt(0).cloneRange();
  const around = (node: Node) => (node.nodeType === 1 ? (node as Element) : node.parentElement)?.closest("[data-tex]");
  const first = around(range.startContainer);
  const last = around(range.endContainer);
  if (first) range.setStartBefore(first);
  if (last) range.setEndAfter(last);
  const part = range.cloneContents();
  if (!part.querySelector("[data-tex]")) return;
  event.clipboardData.setData("text/plain", textWithTex(part));
  event.clipboardData.setData("text/html", new XMLSerializer().serializeToString(part));
  event.preventDefault();
}
