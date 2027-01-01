// Ports packages/chord/test/surfaces/format.test.ts and the single-pass case of translations.test.ts on the client that uses Intl and JavaScript catalog objects.
import assert from "node:assert/strict";
import { test } from "node:test";
import { setImmediate } from "node:timers/promises";
import { formatNumber, formatTime } from "../client/pi/chord/src/surfaces/format.ts";
import { createLanguage, inLanguage } from "../client/pi/chord/src/surfaces/language.ts";
import { defineMessages } from "../client/pi/chord/src/surfaces/messages.ts";
import { composeTranslations, NO_TRANSLATIONS } from "../client/pi/chord/src/surfaces/translations.ts";

const language = (locale, formats) => createLanguage(locale, NO_TRANSLATIONS, assert.fail, formats);
const at = new Date(2026, 10, 3, 14, 5);

test("format in the render, device and default locales", () => {
	const de = language("de");
	assert.equal(inLanguage(de, () => formatNumber(1234.5)), "1.234,5");
	assert.equal(inLanguage(language("en-US"), () => formatNumber(1234.5)), "1,234.5");
	assert.equal(inLanguage(de, () => formatTime(at)), "14:05");
	assert.equal(inLanguage(language("en-US"), () => formatTime(at.getTime())), "2:05 PM");
	assert.equal(inLanguage(de, () => formatTime(at.toISOString(), { hour: "numeric" })), "14 Uhr");
	const indian = language("en", "en-IN");
	assert.equal(inLanguage(indian, () => formatNumber(1234567)), "12,34,567");
	assert.equal(inLanguage(indian, () => formatTime(at, { dateStyle: "short" })), new Intl.DateTimeFormat("en-IN", { dateStyle: "short" }).format(at));
	assert.equal(formatNumber(1234.5), new Intl.NumberFormat().format(1234.5));
	assert.equal(formatTime(at), new Intl.DateTimeFormat(undefined, { timeStyle: "short" }).format(at));
});

function track(t) {
	const made = { DateTimeFormat: [], NumberFormat: [] };
	for (const name of Object.keys(made)) {
		const original = Intl[name];
		t.after(() => { Intl[name] = original; });
		Intl[name] = new Proxy(original, {
			construct(target, args, newTarget) {
				const instance = Reflect.construct(target, args, newTarget);
				made[name].push(new WeakRef(instance));
				return instance;
			},
		});
	}
	return made;
}

test("cache by language and options identity only inside a render", (t) => {
	const de = language("de");
	const date = { dateStyle: "medium" }, percent = { style: "percent" };
	const made = track(t);
	const counts = () => [made.DateTimeFormat.length, made.NumberFormat.length];
	const render = () => [formatTime(at), formatTime(at, date), formatNumber(1), formatNumber(1, percent)];
	const first = inLanguage(de, render);
	assert.deepEqual(counts(), [2, 2]);
	assert.deepEqual(first, ["14:05", "03.11.2026", "1", "100\u00a0%"]);
	assert.deepEqual(inLanguage(de, render), first);
	assert.deepEqual(counts(), [2, 2]);
	inLanguage(language("de"), () => formatTime(at, date));
	assert.deepEqual(counts(), [3, 2]);
	inLanguage(de, () => [formatTime(at, { dateStyle: "medium" }), formatTime(at, { dateStyle: "medium" })]);
	formatTime(at);
	formatTime(at);
	formatNumber(1);
	assert.deepEqual(counts(), [7, 3]);
});

test("collect a dead language and formatters whose options or language died", async (t) => {
	const dead = (() => {
		const de = language("de");
		inLanguage(de, () => [formatTime(at), formatNumber(1)]);
		return new WeakRef(de);
	})();
	const live = language("de");
	const time = { dateStyle: "short" }, number = { style: "percent" };
	const made = track(t);
	inLanguage(live, () => [formatTime(at, { dateStyle: "long" }), formatNumber(0.5, { style: "percent" })]);
	inLanguage(language("en"), () => [formatTime(at, time), formatNumber(0.5, number)]);
	const refs = [dead, ...made.DateTimeFormat, ...made.NumberFormat];
	assert.equal(refs.length, 5);
	for (let round = 0; round < 10 && refs.some(ref => ref.deref() !== undefined); round++) {
		await setImmediate();
		globalThis.gc();
	}
	assert.deepEqual(refs.map(ref => ref.deref() === undefined), refs.map(() => true));
	assert.equal(inLanguage(live, () => formatNumber(0.5, number)), "50\u00a0%");
	assert.equal(time.dateStyle, "short");
});

test("compose each namespace declaration in one pass", () => {
	const rows = Array.from({ length: 64 }, (_, i) => defineMessages(`bundle.${i}`, { en: { hi: "hi" } }).translations[0]);
	let visits = 0;
	const value = new Proxy(rows, {
		get(target, key, receiver) {
			if (typeof key === "string" && /^\d+$/.test(key)) visits++;
			return Reflect.get(target, key, receiver);
		},
	});
	const index = composeTranslations([{ plugin: "@a/bundle", version: 1, value }], { report: assert.fail });
	assert.deepEqual([index.own.size, visits], [rows.length, rows.length]);
});
