// SPDX-License-Identifier: MIT

package plugins

import (
	"fmt"
	"testing"
)

// Ports packages/chord/test/data/principal.test.ts: JavaScript values a Go map or slice cannot represent.
func TestNodeHostCanonicalQueryArguments(t *testing.T) {
	t.Parallel()
	runVendored(t, func(pi func(string) string) string {
		return fmt.Sprintf(`
const { BACKGROUND_CONTEXT: ctx } = await import(%s);
const { canonicalJson, canonicalJsonOnly } = await import(%s);
const { isJsonValue } = await import(%s);
const odd = { list: [1, undefined, null, [undefined]], gone: undefined, nan: Number.NaN };
assert.equal(canonicalJson(odd, ctx), '{"gone":undefined,"list":[1,,null,[]],"nan":null}');
const fields = Object.assign(Object.create(null), {board: 'a'});
assert.equal(isJsonValue(fields), true);
assert.equal(canonicalJsonOnly(fields, ctx), '{"board":"a"}');
assert.equal(canonicalJsonOnly(['a'], ctx), '["a"]');
const match = /a/.exec('ba');
assert.equal(isJsonValue(match), false);
const sparse = new Array(3);
sparse[0] = 1;
const getter = Object.defineProperty({}, 'board', {get: () => 'a', enumerable: true});
for (const [value, reason] of [
  [[1, undefined], 'undefined'], [match, 'an array with other properties than its items'],
  [sparse, 'an array with other properties than its items'], [getter, 'a property "board" that is no enumerable data'],
  [{[Symbol('s')]: 1}, 'a symbol key'],
]) {
  assert.throws(() => canonicalJsonOnly(value, ctx), {
    code: 'invalid', reason: 'args', message: "a query's arguments are JSON only, not " + reason,
  });
}`, pi("context/index.ts"), pi("data/principal.ts"), pi("json.ts"))
	})
}

// Ports packages/chord/test/data/failure.test.ts and packages/chord/test/data/errors.test.ts: V8 stacks and thrown values.
func TestNodeHostStacklessFailuresAndThrownValues(t *testing.T) {
	t.Parallel()
	runVendored(t, func(pi func(string) string) string {
		return fmt.Sprintf(`
const { ChordError, stackless, isChordError, chordErrorFromJson, thrownMessage, asChordError } = await import(%s);
const { waitingFor, sameCause } = await import(%s);
const typed = new ChordError({code:'too_large',reason:'part',message:'m'});
assert.ok(typed instanceof Error);
assert.equal(typed.name, 'ChordError');
assert.equal(isChordError({code:'invalid',reason:'member',message:'m'}),false);
const limit = Error.stackTraceLimit;
const ended = stackless({code:'released', reason:'ended', message:'a thing: ended'});
assert.equal(isChordError(ended, 'released'), true);
assert.deepEqual([ended.code, ended.reason, ended.message], ['released','ended','a thing: ended']);
assert.equal(ended.stack, 'ChordError: a thing: ended');
assert.equal(Error.stackTraceLimit, limit);
assert.match(new ChordError({code:'gone',message:'m'}).stack, /\n\s+at /);
assert.equal(chordErrorFromJson({code:'invalid',reason:'args',message:'args/text: bad'}).stack, 'ChordError: args/text: bad');
const root = new ChordError({code:'unavailable',message:'app.catalog is not served here'});
const waiting = waitingFor('app.chat(S1)', root);
assert.equal(waiting.error.stack, 'ChordError: waiting for app.chat(S1): app.catalog is not served here');
assert.equal(waiting.error.cause, root);
const cause = (details) => ({kind:'denied',error:new ChordError({code:'forbidden',message:'not allowed',details})});
assert.equal(sameCause(cause(),cause(null)), false);
assert.equal(sameCause(cause({a:1,b:2}),cause({b:2,a:1})), false);
assert.equal(asChordError('text','open').message, 'open: text');
assert.equal(thrownMessage(new TypeError('boom')), 'boom');
assert.equal(thrownMessage('text'), 'text');
assert.equal(thrownMessage(7), '7');
const getter = Object.defineProperty(new Error('hidden'), 'message', {get(){throw new Error('no message')}});
const tag = Object.create(Object.prototype, {[Symbol.toStringTag]:{get(){throw new Error('no tag')}}});
for (const thrown of [Object.create(null), getter, tag]) assert.equal(thrownMessage(thrown), '[an unprintable object]');
`, pi("data/errors.ts"), pi("data/failure.ts"))
	})
}
