// Reads newline-delimited JSON batch requests ({ id, tags }) on stdin; writes one JSON response line ({ id, answers }) per batch, with each
// tag's canonical form (null when Intl refuses it) and its direction as Pi's directionOf decides it.
import { once } from "node:events";
import { createInterface } from "node:readline";

const RTL = new Set(["Adlm", "Arab", "Hebr", "Mand", "Nkoo", "Rohg", "Samr", "Syrc", "Thaa", "Yezi"]);

function evaluateTag(tag) {
	let canon = null;
	try {
		canon = Intl.getCanonicalLocales(tag)[0] ?? null;
	} catch {}
	let dir = null;
	try {
		const script = new Intl.Locale(tag).maximize().script;
		dir = script !== undefined && RTL.has(script) ? "rtl" : "ltr";
	} catch {}
	return { tag, canon, dir };
}

const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });

for await (const line of rl) {
	if (line.length === 0) {
		continue;
	}
	const req = JSON.parse(line);
	if (req === null || typeof req !== "object" || !Number.isInteger(req.id) || !Array.isArray(req.tags)) {
		throw new Error("invalid batch request");
	}
	const answers = req.tags.map(evaluateTag);
	if (!process.stdout.write(JSON.stringify({ id: req.id, answers }) + "\n")) {
		await once(process.stdout, "drain");
	}
}
