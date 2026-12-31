// SPDX-License-Identifier: MIT
import assert from "node:assert/strict";
import path from "node:path";
import test from "node:test";
import ts from "typescript";

// packages/chord/test/data/errors.test.ts: a Go error cannot narrow a TypeScript union. Compile the Node host's own declarations instead.
test("ChordError rejects mismatched codes and narrows the reason", () => {
  const root = path.resolve(import.meta.dirname, "../../../../chord/nextnode/plugins/node/pi/chord/src/data");
  const file = path.join(root, "consumer.ts");
  const options = {
    strict: true, types: [], noEmit: true, allowImportingTsExtensions: true,
    target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext, moduleResolution: ts.ModuleResolutionKind.Bundler,
  };
  const host = ts.createCompilerHost(options);
  const readFile = host.readFile.bind(host);
  host.readFile = (name) => path.resolve(name) === file ? `
    import { ChordError, type ChordErrorReason, invalid } from "./errors.ts";
    new ChordError({code:"invalid",reason:"args",message:"m"});
    new ChordError({code:"unavailable",message:"m"});
    new ChordError({code:"unavailable",reason:"locked",message:"m"});
    // @ts-expect-error invalid requires a reason
    new ChordError({code:"invalid",message:"m"});
    // @ts-expect-error gone carries no reason
    new ChordError({code:"gone",reason:"args",message:"m"});
    // @ts-expect-error part belongs to too_large
    new ChordError({code:"unavailable",reason:"part",message:"m"});
    type Equal<X, Y> = (<T>() => T extends X ? 1 : 2) extends (<T>() => T extends Y ? 1 : 2) ? true : false;
    type Check<T extends true> = T;
    const error = new ChordError({code:"too_large",reason:"part",message:"m"});
    if (error.code === "invalid") { type Reason = Check<Equal<typeof error.reason, ChordErrorReason<"invalid">>>; }
    if (error.code === "unavailable") {
      type Reason = Check<Equal<typeof error.reason, "locked" | "park_timeout" | "busy" | "storage_failed" | "undeclared" | "version" | "reload_cycle" | undefined>>;
    }
    if (error.code === "gone") { type Reason = Check<Equal<typeof error.reason, undefined>>; }
    const bad = invalid("params", "params/a: missing", {path:"/a"});
    type Code = Check<Equal<typeof bad.code, "invalid">>;
  ` : readFile(name);
  const program = ts.createProgram([file], options, host);
  assert.deepEqual(ts.getPreEmitDiagnostics(program).map((d) => ts.flattenDiagnosticMessageText(d.messageText, "\n")), []);
});
