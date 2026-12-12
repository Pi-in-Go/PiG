import {
  CODEMODE_DOCS_PATH,
  CODEMODE_STORE_ENTRY_TYPE,
  getCodemodeCallableTools,
  toCodemodeDeclaration
} from "./chunk-ANMGSX7D.js";
import {
  combineUsage
} from "./chunk-NU2GP45W.js";
import {
  writeOutputFile
} from "./chunk-EXJOO6OE.js";
import "./chunk-LSKCOARN.js";
import {
  raceWithAbortSignal
} from "./chunk-6WZRZOCA.js";
import {
  formatSize,
  sliceHead,
  sliceTail
} from "./chunk-6NT6WWY6.js";
import {
  getCodemodeWorkerSpecifier,
  getQuickJSWasmPath
} from "./chunk-DJMRY3QF.js";
import {
  __name
} from "./chunk-FIOAHQVQ.js";

// pi-dist/pi-coding-agent/extensions/codemode/execute.js
import { CodemodeSandbox, findToolNamed, loadQuickJSWasm, parseCodemodeSource, pendingNamespaceOf, renderToolSample } from "../../pi-codemode/index.js";
import { DISCOVERY_GLOBALS, discover, namedNamespaces } from "../../pi-codemode/discovery.js";
var ARGS_PREVIEW_CHARS = 200;
var ERROR_PREVIEW_CHARS = 500;
var MAX_CONCURRENT_MODEL_CALLS = 4;
var CODEMODE_MEMORY_LIMIT_BYTES = 256 * 1024 * 1024;
var DEFAULT_MAX_CODEMODE_WORKERS = 2;
function maxCodemodeWorkers() {
  const value = Number(process.env.PI_CODEMODE_MAX_WORKERS);
  return Number.isInteger(value) && value > 0 ? value : DEFAULT_MAX_CODEMODE_WORKERS;
}
__name(maxCodemodeWorkers, "maxCodemodeWorkers");
var CODEMODE_WORKER_WAIT_MS = 6e4;
var activeCodemodeWorkers = 0;
var codemodeWorkerWaiters = [];
function reserveCodemodeWorker(signal, timeoutMs) {
  if (signal?.aborted)
    return Promise.resolve("aborted");
  return new Promise((resolve) => {
    const settle = /* @__PURE__ */ __name((outcome) => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", onAbort);
      const index = codemodeWorkerWaiters.indexOf(grant);
      if (index >= 0)
        codemodeWorkerWaiters.splice(index, 1);
      resolve(outcome);
    }, "settle");
    const grant = /* @__PURE__ */ __name(() => settle("reserved"), "grant");
    const onAbort = /* @__PURE__ */ __name(() => settle("aborted"), "onAbort");
    const timer = setTimeout(() => settle("timeout"), timeoutMs);
    codemodeWorkerWaiters.push(grant);
    signal?.addEventListener("abort", onAbort, { once: true });
    admitCodemodeWorkers();
  });
}
__name(reserveCodemodeWorker, "reserveCodemodeWorker");
function admitCodemodeWorkers() {
  while (codemodeWorkerWaiters.length > 0 && activeCodemodeWorkers < maxCodemodeWorkers()) {
    activeCodemodeWorkers++;
    codemodeWorkerWaiters.shift()?.();
  }
}
__name(admitCodemodeWorkers, "admitCodemodeWorkers");
function releaseCodemodeWorker() {
  activeCodemodeWorkers--;
  admitCodemodeWorkers();
}
__name(releaseCodemodeWorker, "releaseCodemodeWorker");
var MODEL_TYPES = /* @__PURE__ */ new Set(["chat", "image", "classifier"]);
function truncateText(text, maxChars) {
  return text.length > maxChars ? `${sliceHead(text, maxChars - 3)}...` : text;
}
__name(truncateText, "truncateText");
function previewArgs(args) {
  if (args === void 0)
    return "";
  try {
    return truncateText(JSON.stringify(args) ?? "", ARGS_PREVIEW_CHARS);
  } catch {
    return "";
  }
}
__name(previewArgs, "previewArgs");
function textOf(result) {
  return (result.content ?? []).filter((block) => block.type === "text").map((block) => block.text).join("\n");
}
__name(textOf, "textOf");
function toModelType(value) {
  if (typeof value === "string" && MODEL_TYPES.has(value))
    return value;
  throw new Error(`Unknown model type ${JSON.stringify(value)}. Use "chat", "image", or "classifier".`);
}
__name(toModelType, "toModelType");
function toProvider(value) {
  if (value === void 0 || value === null)
    return void 0;
  if (typeof value !== "string")
    throw new Error("provider must be a string");
  return value;
}
__name(toProvider, "toProvider");
function toModelInfo(model) {
  const info = { ...model };
  delete info.headers;
  return info;
}
__name(toModelInfo, "toModelInfo");
function withArticle(word) {
  return `${/^[aeiou]/.test(word) ? "an" : "a"} ${word}`;
}
__name(withArticle, "withArticle");
function describeValue(value) {
  if (value === void 0 || value === null)
    return String(value);
  if (Array.isArray(value))
    return value.length === 0 ? "an empty array" : "an array";
  if (typeof value === "object") {
    const keys = Object.keys(value);
    if (keys.length === 0)
      return "{}";
    return `{ ${keys.slice(0, 6).join(", ")}${keys.length > 6 ? ", ..." : ""} }`;
  }
  return typeof value === "string" ? "a string" : `a ${typeof value}`;
}
__name(describeValue, "describeValue");
var CLASSIFIER_CONTEXT_SHAPE = '{ state: { ... }, images?: [{ type: "image", data: <base64>, mimeType }], questions: { <id>: { type: "choice", instructions, criteria: { <label>: <meaning> } } | { type: "score", instructions, criteria: [<lowest level>, ..., <highest level>] } | { type: "bool", instructions, criteria: { true: <meaning>, false: <meaning> } } } }';
function checkClassifierContext(context) {
  const fail = /* @__PURE__ */ __name((problem) => new Error(`models.classify() ${problem}. Expected context: ${CLASSIFIER_CONTEXT_SHAPE}. See "Classify" in ${CODEMODE_DOCS_PATH}.`), "fail");
  if (typeof context !== "object" || context === null || Array.isArray(context)) {
    throw fail(`expects a context object as its second argument, got ${describeValue(context)}`);
  }
  const { state, images, questions } = context;
  if (typeof state !== "object" || state === null || Array.isArray(state)) {
    throw fail(`context.state must be an object, got ${describeValue(state)}`);
  }
  if (images !== void 0) {
    if (!Array.isArray(images))
      throw fail(`context.images must be an array, got ${describeValue(images)}`);
    images.forEach((image, index) => {
      if (image?.type !== "image" || typeof image.data !== "string" || typeof image.mimeType !== "string") {
        throw fail(`context.images[${index}] must be an image block, got ${describeValue(image)}`);
      }
    });
  }
  if (typeof questions !== "object" || questions === null || Array.isArray(questions) || Object.keys(questions).length === 0) {
    throw fail(`context.questions must map question IDs to questions, got ${describeValue(questions)}`);
  }
  const isStrings = /* @__PURE__ */ __name((values) => values.length > 0 && values.every((value) => typeof value === "string"), "isStrings");
  for (const [id, question] of Object.entries(questions)) {
    const at = `context.questions.${id}`;
    if (typeof question !== "object" || question === null || Array.isArray(question)) {
      throw fail(`${at} must be a question object, got ${describeValue(question)}`);
    }
    const { type, instructions, criteria } = question;
    if (typeof instructions !== "string")
      throw fail(`${at}.instructions must be a string`);
    if (type === "choice") {
      if (typeof criteria !== "object" || criteria === null || Array.isArray(criteria) || !isStrings(Object.values(criteria))) {
        throw fail(`${at} is a "choice" question, so criteria must map each label to its meaning`);
      }
    } else if (type === "score") {
      if (!Array.isArray(criteria) || !isStrings(criteria)) {
        throw fail(`${at} is a "score" question, so criteria must list the levels as strings, lowest first`);
      }
    } else if (type === "bool") {
      const labels = criteria;
      if (typeof labels?.true !== "string" || typeof labels.false !== "string") {
        throw fail(`${at} is a "bool" question, so criteria must be { true: string, false: string }`);
      }
    } else {
      throw fail(`${at}.type must be "choice", "score", or "bool", got ${JSON.stringify(type)}`);
    }
  }
  return context;
}
__name(checkClassifierContext, "checkClassifierContext");
function checkImagesContext(context) {
  const fail = /* @__PURE__ */ __name((problem) => new Error(`models.generateImages() ${problem}. Expected context: { input: [{ type: "text", text: <prompt> }, ...optional { type: "image", data: <base64>, mimeType } references] }. See "Generate images" in ${CODEMODE_DOCS_PATH}.`), "fail");
  if (typeof context !== "object" || context === null || Array.isArray(context)) {
    throw fail(`expects a context object as its second argument, got ${describeValue(context)}`);
  }
  const { input } = context;
  if (!Array.isArray(input) || input.length === 0) {
    throw fail(`context.input must be a non-empty array of blocks, got ${describeValue(input)}`);
  }
  input.forEach((block, index) => {
    if (block?.type === "text" && typeof block.text === "string")
      return;
    if (block?.type === "image" && typeof block.data === "string" && typeof block.mimeType === "string")
      return;
    throw fail(`context.input[${index}] must be a text or image block, got ${describeValue(block)}`);
  });
  return context;
}
__name(checkImagesContext, "checkImagesContext");
var IMAGES_OPTION_KEYS = /* @__PURE__ */ new Set(["aspectRatio", "size"]);
function checkImagesOptions(options) {
  if (options === void 0 || options === null)
    return void 0;
  const fail = /* @__PURE__ */ __name((problem) => new Error(`models.generateImages() ${problem}. Expected options: { aspectRatio?, size? }. See "Generate images" in ${CODEMODE_DOCS_PATH}.`), "fail");
  if (typeof options !== "object" || Array.isArray(options)) {
    throw fail(`expects an options object as its third argument, got ${describeValue(options)}`);
  }
  const record = options;
  const unknownKey = Object.keys(record).find((key) => !IMAGES_OPTION_KEYS.has(key));
  if (unknownKey !== void 0)
    throw fail(`does not accept options.${unknownKey}`);
  const checked = {};
  if (record.aspectRatio !== void 0) {
    if (typeof record.aspectRatio !== "string" || record.aspectRatio.trim().length === 0) {
      throw fail(`options.aspectRatio must be a non-empty string, got ${describeValue(record.aspectRatio)}`);
    }
    checked.aspectRatio = record.aspectRatio.trim();
  }
  if (record.size !== void 0) {
    if (typeof record.size !== "string" || record.size.trim().length === 0) {
      throw fail(`options.size must be a non-empty string, got ${describeValue(record.size)}`);
    }
    checked.size = record.size.trim();
  }
  return Object.keys(checked).length > 0 ? checked : void 0;
}
__name(checkImagesOptions, "checkImagesOptions");
function createLimiter(limit) {
  let active = 0;
  const waiting = [];
  return async (run) => {
    if (active >= limit)
      await new Promise((resolve) => waiting.push(resolve));
    active++;
    try {
      return await run();
    } finally {
      active--;
      waiting.shift()?.();
    }
  };
}
__name(createLimiter, "createLimiter");
function isStoreEntryData(data) {
  if (typeof data !== "object" || data === null)
    return false;
  const { set, delete: deleted } = data;
  return typeof set === "object" && set !== null && Array.isArray(deleted) && deleted.every((key) => typeof key === "string");
}
__name(isStoreEntryData, "isStoreEntryData");
function readCodemodeStore(branch) {
  const store = /* @__PURE__ */ new Map();
  for (const entry of branch) {
    if (entry.type !== "custom" || entry.customType !== CODEMODE_STORE_ENTRY_TYPE || !isStoreEntryData(entry.data)) {
      continue;
    }
    for (const key of entry.data.delete)
      store.delete(key);
    for (const [key, value] of Object.entries(entry.data.set))
      store.set(key, value);
  }
  return Object.fromEntries(store);
}
__name(readCodemodeStore, "readCodemodeStore");
var DEFAULT_MAX_OUTPUT_TOKENS = 1e4;
var CHARS_PER_TOKEN = 4;
function valueText(value) {
  if (typeof value === "string")
    return value;
  return JSON.stringify(value) ?? String(value);
}
__name(valueText, "valueText");
function formatOutput(output) {
  const total = output.filter((item) => item.type === "text" && !item.console).length;
  const items = [];
  const consoleLines = [];
  let index = 0;
  for (const item of output) {
    if (item.type === "image") {
      items.push(item);
    } else if (item.console) {
      consoleLines.push(item.text);
    } else {
      index++;
      items.push({ type: "text", text: total > 1 ? `==> text ${index}/${total} <==
${item.text}` : item.text });
    }
  }
  if (consoleLines.length > 0) {
    items.push({ type: "text", text: `<console_output>
${consoleLines.join("\n")}
</console_output>` });
  }
  return items;
}
__name(formatOutput, "formatOutput");
function joinAdjacentText(items) {
  const joined = [];
  let parts = [];
  let lastPart = "";
  const flush = /* @__PURE__ */ __name(() => {
    if (parts.length > 0)
      joined.push({ type: "text", text: parts.join("") });
    parts = [];
    lastPart = "";
  }, "flush");
  for (const item of items) {
    if (item.type !== "text") {
      flush();
      joined.push(item);
      continue;
    }
    if (lastPart !== "" && !lastPart.endsWith("\n")) {
      parts.push("\n");
      lastPart = "\n";
    }
    parts.push(item.text);
    if (item.text !== "")
      lastPart = item.text;
  }
  flush();
  return joined;
}
__name(joinAdjacentText, "joinAdjacentText");
function formatCallSummary(calls) {
  if (calls.length === 0)
    return "No tool calls were made.";
  return `Tool calls made before the failure (they are not undone): ${calls.map((call) => `${call.name} (${call.status})`).join(", ")}`;
}
__name(formatCallSummary, "formatCallSummary");
function formatError(result, calls) {
  const { error } = result;
  const head = error.kind === "script" ? error.stack ?? `${error.name ?? "Error"}: ${error.message}` : error.kind === "timeout" ? `Script timed out: ${error.message}` : error.kind === "aborted" ? `Script aborted: ${error.message}` : `Script sandbox failed: ${error.message}`;
  return `${head}

${formatCallSummary(calls)}`;
}
__name(formatError, "formatError");
async function spillOutput(text) {
  try {
    return { path: await writeOutputFile("pi-codemode", ".txt", text) };
  } catch (error) {
    return { error: error instanceof Error ? error.message : String(error) };
  }
}
__name(spillOutput, "spillOutput");
var IMAGE_EXTENSIONS = {
  "image/png": ".png",
  "image/jpeg": ".jpg",
  "image/gif": ".gif",
  "image/webp": ".webp"
};
async function saveImages(items) {
  const labels = /* @__PURE__ */ new Map();
  const label = /* @__PURE__ */ __name(async ({ data, mimeType }) => {
    const bytes = Buffer.from(data, "base64");
    const kind = `${mimeType}, ${formatSize(bytes.length)}`;
    const extension = IMAGE_EXTENSIONS[mimeType];
    if (!extension)
      throw new Error(`No file extension for image type ${mimeType}`);
    try {
      const path = await writeOutputFile("pi-codemode", extension, bytes);
      return `[Image saved to ${path} (${kind})]`;
    } catch (error) {
      return `[Image (${kind}) could not be saved: ${error instanceof Error ? error.message : String(error)}]`;
    }
  }, "label");
  const result = await Promise.all(items.map(async (item) => {
    if (item.type !== "image")
      return [item];
    let pending = labels.get(item.data);
    if (!pending) {
      pending = label(item);
      labels.set(item.data, pending);
    }
    return [{ type: "text", text: await pending }, item];
  }));
  return result.flat();
}
__name(saveImages, "saveImages");
async function truncateOutput(items, maxTokens) {
  const texts = items.filter((item) => item.type === "text").map((item) => item.text);
  const combined = texts.join("\n");
  const budget = maxTokens * CHARS_PER_TOKEN;
  if (texts.length === 0 || combined.length <= budget)
    return { items };
  const headChars = Math.floor(budget / 2);
  const tailChars = budget - headChars;
  const removed = combined.length - headChars - tailChars;
  const head = sliceHead(combined, headChars);
  const tail = sliceTail(combined, tailChars);
  let text = `Warning: truncated output (original token count: ${Math.ceil(combined.length / CHARS_PER_TOKEN)})
Total output lines: ${combined.split("\n").length}

${head}\u2026${Math.ceil(removed / CHARS_PER_TOKEN)} tokens truncated\u2026${tail}`;
  const spilled = await spillOutput(combined);
  text += "path" in spilled ? `

[Full output: ${spilled.path} (read with offset/limit)]` : `

[Could not save the full output: ${spilled.error}]`;
  return {
    items: [{ type: "text", text }, ...items.filter((item) => item.type === "image")],
    ..."path" in spilled ? { fullOutputPath: spilled.path } : {}
  };
}
__name(truncateOutput, "truncateOutput");
function toScriptValue(tool, outcome) {
  const { result } = outcome;
  if (tool.outputSchema && result.structuredContent !== void 0)
    return result.structuredContent;
  const text = textOf(result);
  if (outcome.isError)
    throw new Error(text || `Tool "${tool.name}" failed`);
  return text;
}
__name(toScriptValue, "toScriptValue");
async function executeCodemode(toolCallId, input, signal, onUpdate, ctx, options = {}) {
  const startedAt = performance.now();
  const { code, options: sourceOptions } = parseCodemodeSource(input.code);
  const calls = [];
  let modelUsage;
  let generatedImages = 0;
  const addGeneratedImages = /* @__PURE__ */ __name((count) => {
    generatedImages += count;
  }, "addGeneratedImages");
  const addModelUsage = /* @__PURE__ */ __name((usage) => {
    modelUsage = modelUsage ? combineUsage(modelUsage, usage) : usage;
  }, "addModelUsage");
  const snapshot = /* @__PURE__ */ __name(() => ({ calls: calls.map((call) => ({ ...call })) }), "snapshot");
  const publish = /* @__PURE__ */ __name(() => onUpdate?.({ content: [], details: snapshot() }), "publish");
  publish();
  const callable = ctx ? getCodemodeCallableTools(ctx.tools) : [];
  const guidelines = options.getToolGuidelines?.();
  const samples = new Map(callable.map((tool) => [tool.name, renderToolSample(toCodemodeDeclaration(tool, guidelines?.get(tool.name)))]));
  const rows = {
    start: /* @__PURE__ */ __name((name, args) => {
      const record = { id: `${toolCallId}/?`, name, args: previewArgs(args), status: "running" };
      calls.push(record);
      publish();
      return { record, startedAt: performance.now() };
    }, "start"),
    run: /* @__PURE__ */ __name(async ({ record, startedAt: rowStartedAt }, tool, args, callSignal) => {
      if (!ctx)
        throw new Error("Tool calls need a session");
      record.name = tool.name;
      const outcome = await ctx.executeTool(tool.name, args, { signal: callSignal });
      record.id = outcome.toolCall.id;
      record.durationMs = performance.now() - rowStartedAt;
      if (outcome.isError) {
        record.status = callSignal.aborted ? "cancelled" : "error";
        record.error = truncateText(textOf(outcome.result) || `Tool "${tool.name}" failed`, ERROR_PREVIEW_CHARS);
      } else {
        record.status = "ok";
      }
      publish();
      return toScriptValue(tool, outcome);
    }, "run"),
    fail: /* @__PURE__ */ __name(({ record, startedAt: rowStartedAt }, error, callSignal) => {
      record.durationMs = performance.now() - rowStartedAt;
      record.status = callSignal.aborted ? "cancelled" : "error";
      record.error = truncateText(error instanceof Error ? error.message : String(error), ERROR_PREVIEW_CHARS);
      publish();
    }, "fail")
  };
  const sandboxTools = callable.map((tool) => ({
    name: tool.name,
    description: samples.get(tool.name),
    execute: /* @__PURE__ */ __name((args, { signal: callSignal }) => rows.run(rows.start(tool.name, args), tool, args, callSignal), "execute")
  }));
  const pending = createPendingCalls(ctx, options, rows);
  const deadline = sourceOptions.timeoutMs ?? Number.POSITIVE_INFINITY;
  const waitStartedAt = performance.now();
  const admission = await reserveCodemodeWorker(signal, Math.min(deadline, CODEMODE_WORKER_WAIT_MS));
  const waitedMs = performance.now() - waitStartedAt;
  if (admission !== "reserved") {
    const waited = ((performance.now() - startedAt) / 1e3).toFixed(1);
    const reason = signal?.reason;
    const error = admission === "aborted" ? `Script aborted: ${reason instanceof Error ? reason.message : "Execution aborted"}` : deadline <= CODEMODE_WORKER_WAIT_MS ? `Script timed out: Execution timed out after ${deadline} ms while waiting for a free codemode worker` : `No codemode worker became free within ${CODEMODE_WORKER_WAIT_MS / 1e3} seconds. All ${maxCodemodeWorkers()} workers, shared by every session in this process, are held by other scripts. Retry after they finish.`;
    return {
      content: [
        { type: "text", text: `Script failed
Wall time ${waited} seconds
Output:
` },
        { type: "text", text: `Script error:
${error}

The script did not start.` }
      ],
      details: snapshot(),
      isError: true
    };
  }
  let reserved = true;
  let sandbox;
  let result;
  try {
    sandbox = new CodemodeSandbox({
      tools: sandboxTools,
      globals: [
        ...createDiscoveryGlobals(callable, pending, options),
        ...options.models && ctx ? createModelGlobals(ctx.modelRegistry, toolCallId, ctx.sessionManager.getSessionId(), calls, publish, addModelUsage, addGeneratedImages) : []
      ],
      timeoutMs: Math.max(1, Math.round(deadline - waitedMs)),
      memoryLimitBytes: CODEMODE_MEMORY_LIMIT_BYTES,
      wasm: loadQuickJSWasm(getQuickJSWasmPath()),
      workerUrl: getCodemodeWorkerSpecifier(),
      acquireWorker: /* @__PURE__ */ __name(() => {
        if (!reserved)
          throw new Error("The script already settled");
        reserved = false;
        return releaseCodemodeWorker;
      }, "acquireWorker")
    });
    const store = ctx ? readCodemodeStore(ctx.sessionManager.getBranch()) : {};
    result = await sandbox.execute(code, {
      signal,
      store,
      pendingNamespaces: pending.names,
      executePending: pending.execute
    });
  } finally {
    await sandbox?.close();
    if (reserved) {
      reserved = false;
      releaseCodemodeWorker();
    }
  }
  for (const call of calls) {
    if (call.status === "running")
      call.status = "cancelled";
  }
  const scriptOutput = [...result.output];
  if (result.ok) {
    const { set, delete: deleted } = result.storeWrites;
    if (Object.keys(set).length > 0 || deleted.length > 0) {
      options.appendEntry?.(CODEMODE_STORE_ENTRY_TYPE, { set, delete: deleted });
    }
    if (result.value !== void 0)
      scriptOutput.push({ type: "text", text: valueText(result.value) });
  }
  const items = formatOutput(scriptOutput);
  if (!result.ok)
    items.push({ type: "text", text: `Script error:
${formatError(result, calls)}` });
  if (generatedImages > 0 && !items.some((item) => item.type === "image")) {
    items.push({
      type: "text",
      text: `Note: models.generateImages() returned ${generatedImages} image${generatedImages === 1 ? "" : "s"} that the script did not show. Show each image block of result.output with image(block).`
    });
  }
  const truncated = await truncateOutput(joinAdjacentText(items), sourceOptions.maxOutputTokens ?? DEFAULT_MAX_OUTPUT_TOKENS);
  const output = joinAdjacentText(await saveImages(truncated.items));
  const wallTime = ((performance.now() - startedAt) / 1e3).toFixed(1);
  const header = `${result.ok ? "Script completed" : "Script failed"}
Wall time ${wallTime} seconds
Output:
`;
  const details = snapshot();
  if (truncated.fullOutputPath)
    details.fullOutputPath = truncated.fullOutputPath;
  return {
    content: [{ type: "text", text: header }, ...output],
    details,
    ...modelUsage ? { usage: modelUsage } : {},
    ...result.ok ? {} : { isError: true }
  };
}
__name(executeCodemode, "executeCodemode");
var PENDING_WAIT_MS = 6e4;
var MISSING_TOOL_LIST = 10;
function createPendingCalls(ctx, options, rows) {
  const pending = ctx ? options.getPendingNamespaces?.() ?? [] : [];
  const names = pending.map(({ namespace }) => namespace.name);
  const outcomes = /* @__PURE__ */ new Map();
  for (const entry of pending) {
    entry.ready.then(() => outcomes.set(entry, { ok: true }), (error) => outcomes.set(entry, { ok: false, reason: error instanceof Error ? error.message : String(error) }));
  }
  const named = /* @__PURE__ */ __name((wanted) => pending.filter(({ namespace }) => wanted.includes(namespace.name)), "named");
  const toolsUnder = /* @__PURE__ */ __name((namespace) => ctx ? getCodemodeCallableTools(ctx.tools).filter((tool) => tool.name.startsWith(`${namespace}__`)) : [], "toolsUnder");
  const unavailable = /* @__PURE__ */ __name((name, entry) => {
    const namespace = entry.namespace.name;
    const outcome = outcomes.get(entry);
    const why = outcome === void 0 ? `${namespace} is still connecting after a minute` : !outcome.ok ? `${namespace} failed to connect: ${outcome.reason}` : void 0;
    if (why !== void 0)
      return `Tool "${name}" is not available: ${why}`;
    const tools = toolsUnder(namespace).map((tool) => tool.name);
    if (tools.length === 0)
      return `Tool "${name}" is not available: ${namespace} has no tools`;
    const listed = tools.slice(0, MISSING_TOOL_LIST).join(", ") + (tools.length > MISSING_TOOL_LIST ? ", ..." : "");
    return `Tool "${name}" is not available: ${namespace} has no such tool. Its tools: ${listed}`;
  }, "unavailable");
  return {
    names,
    waitFor: /* @__PURE__ */ __name((wanted, signal) => waitForPending(named(wanted), signal), "waitFor"),
    stillPending: /* @__PURE__ */ __name(() => pending.filter((entry) => !outcomes.has(entry)).map(({ namespace }) => namespace), "stillPending"),
    arrived: /* @__PURE__ */ __name(() => names.flatMap(toolsUnder), "arrived"),
    settled: /* @__PURE__ */ __name(() => outcomes.size, "settled"),
    execute: /* @__PURE__ */ __name(async (name, args, { signal }) => {
      const entry = named([pendingNamespaceOf(name, names)])[0];
      const row = rows.start(name, args);
      let tool;
      try {
        await waitForPending([entry], signal);
        tool = findToolNamed(toolsUnder(entry.namespace.name), name);
        if (!tool)
          throw new Error(unavailable(name, entry));
      } catch (error) {
        rows.fail(row, error, signal);
        throw error;
      }
      return rows.run(row, tool, args, signal);
    }, "execute")
  };
}
__name(createPendingCalls, "createPendingCalls");
async function waitForPending(entries, signal) {
  if (entries.length === 0)
    return;
  let timer;
  const capped = Promise.race([
    Promise.allSettled(entries.map((entry) => entry.ready)),
    new Promise((resolve) => {
      timer = setTimeout(resolve, PENDING_WAIT_MS);
    })
  ]);
  try {
    await raceWithAbortSignal(capped, signal);
  } finally {
    clearTimeout(timer);
  }
}
__name(waitForPending, "waitForPending");
function createDiscoveryGlobals(tools, pending, options) {
  let catalog;
  const buildCatalog = /* @__PURE__ */ __name(() => {
    const guidelines = options.getToolGuidelines?.();
    const namespaces = /* @__PURE__ */ new Map();
    const known = new Set(tools.map((tool) => tool.name));
    const catalogTools = [...tools, ...pending.arrived().filter((tool) => !known.has(tool.name))].map((tool) => {
      const namespace = options.getToolNamespace?.(tool.name);
      if (namespace && !namespaces.has(namespace.name))
        namespaces.set(namespace.name, namespace);
      return { ...toCodemodeDeclaration(tool, guidelines?.get(tool.name)), namespace: namespace?.name };
    });
    for (const namespace of pending.stillPending()) {
      namespaces.set(namespace.name, { ...namespaces.get(namespace.name) ?? namespace, pending: true });
    }
    return { tools: catalogTools, namespaces: [...namespaces.values()] };
  }, "buildCatalog");
  const current = /* @__PURE__ */ __name(() => {
    if (catalog?.settled !== pending.settled())
      catalog = { built: buildCatalog(), settled: pending.settled() };
    return catalog.built;
  }, "current");
  return DISCOVERY_GLOBALS.map((name) => ({
    name,
    spread: true,
    execute: /* @__PURE__ */ __name(async (args, { signal }) => {
      const named = namedNamespaces(current(), name, args).flatMap((namespace) => namespace.pending === true ? [namespace.name] : []);
      await pending.waitFor(named, signal);
      return discover(current(), name, args);
    }, "execute")
  }));
}
__name(createDiscoveryGlobals, "createDiscoveryGlobals");
function createModelGlobals(models, toolCallId, sessionId, calls, publish, addUsage, addGeneratedImages) {
  const limit = createLimiter(MAX_CONCURRENT_MODEL_CALLS);
  let callCount = 0;
  const runModelCall = /* @__PURE__ */ __name(async (name, type, [model, context], checkContext, run) => {
    const listHint = `List the ${type} models you can use with models.getAvailableOfType("${type}").`;
    const given = model;
    if (typeof given?.provider !== "string" || typeof given.id !== "string") {
      const undefinedHint = model === void 0 || model === null ? " models.getModelOfType() returns undefined for an unknown provider or id." : "";
      throw new Error(`${name}() expects ${withArticle(type)} model as its first argument, got ${describeValue(model)}.${undefinedHint} ${listHint}`);
    }
    const provider = given.provider;
    const id = given.id;
    const ref = `${provider}/${id}`;
    const resolved = models.getModelOfType(type, provider, id);
    if (!resolved) {
      const actualType = [...MODEL_TYPES].find((other) => other !== type && models.getModelOfType(other, provider, id) !== void 0);
      throw new Error(actualType ? `"${ref}" is ${withArticle(actualType)} model, not ${withArticle(type)} model. ${listHint}` : `Unknown ${type} model "${ref}". ${listHint}`);
    }
    const checked = checkContext(context);
    const record = {
      id: `${toolCallId}/${name}/${++callCount}`,
      name,
      args: `${resolved.provider}/${resolved.id}`,
      status: "running"
    };
    calls.push(record);
    publish();
    const startedAt = performance.now();
    const result = await limit(() => run(resolved, checked));
    record.durationMs = performance.now() - startedAt;
    record.status = result.stopReason === "stop" ? "ok" : result.stopReason === "aborted" ? "cancelled" : "error";
    if (result.errorMessage)
      record.error = truncateText(result.errorMessage, ERROR_PREVIEW_CHARS);
    if (result.usage) {
      record.cost = result.usage.cost.total;
      addUsage(result.usage);
    }
    publish();
    return result;
  }, "runModelCall");
  const implementations = {
    "models.getModelsOfType": /* @__PURE__ */ __name((args) => {
      const [type, provider] = args;
      return models.getModelsOfType(toModelType(type), toProvider(provider)).map(toModelInfo);
    }, "models.getModelsOfType"),
    "models.getAvailableOfType": /* @__PURE__ */ __name(async (args, { signal }) => {
      const [type, provider] = args;
      const available = await models.getAvailableOfType(toModelType(type), toProvider(provider), { signal });
      return available.map(toModelInfo);
    }, "models.getAvailableOfType"),
    "models.getModelOfType": /* @__PURE__ */ __name((args) => {
      const [type, provider, id] = args;
      if (typeof provider !== "string" || typeof id !== "string") {
        throw new Error(`models.getModelOfType(type, provider, id) expects three strings, got (${args.map(describeValue).join(", ")}). The provider and the id are separate arguments, for example models.getModelOfType("classifier", "typesafe", "jev-latest").`);
      }
      const model = models.getModelOfType(toModelType(type), provider, id);
      return model === void 0 ? void 0 : toModelInfo(model);
    }, "models.getModelOfType"),
    "models.classify": /* @__PURE__ */ __name((args, { signal }) => runModelCall("models.classify", "classifier", args, checkClassifierContext, (resolved, context) => models.classify(resolved, context, { signal, ...sessionId ? { sessionId } : {} })), "models.classify"),
    "models.generateImages": /* @__PURE__ */ __name((args, { signal }) => {
      const [, , rawOptions] = args;
      return runModelCall("models.generateImages", "image", args, (context) => ({ context: checkImagesContext(context), options: checkImagesOptions(rawOptions) }), async (resolved, { context, options }) => {
        const result = await models.generateImages(resolved, context, {
          ...options,
          signal,
          ...sessionId ? { sessionId } : {}
        });
        addGeneratedImages(result.output.filter((block) => block.type === "image").length);
        return result;
      });
    }, "models.generateImages")
  };
  return Object.entries(implementations).map(([name, execute]) => ({ name, spread: true, execute }));
}
__name(createModelGlobals, "createModelGlobals");
export {
  executeCodemode,
  readCodemodeStore
};
