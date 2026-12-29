import {
  buildBaseOptions,
  getJsonSchemaToolParameters,
  transformMessages
} from "./chunk-MVTBPWZA.js";
import {
  sanitizeSurrogates
} from "./chunk-G6FB66M4.js";
import {
  SseDecoder
} from "./chunk-SLFWUGHS.js";
import {
  formatProviderError,
  normalizeProviderError,
  retryProviderRequest
} from "./chunk-NZFV6VOI.js";
import {
  headersToRecord,
  providerHeadersToRecord
} from "./chunk-UVW3US7A.js";
import {
  ToolCallArgumentsStream,
  parseToolCallArguments
} from "./chunk-EDPW3NGU.js";
import {
  calculateCost,
  clampThinkingLevel,
  collapseSystemMessages,
  getCurrentTools,
  getInitialSystemMessage,
  withoutInitialSystemMessage
} from "./chunk-NWW6PXBR.js";
import "./chunk-Q7UULJQ6.js";
import {
  getIdentityHeaders,
  getSystemMessageText
} from "./chunk-GU5DBE3U.js";
import {
  __name
} from "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/api/google-interactions.js
import { AssistantMessageEventStream } from "../utils/event-stream.js";

// pi-dist/pi-ai/api/google-interactions-errors.js
var UPGRADE_URL = "https://ai.dev/ultra";
var GUIDE_URL = "https://ai.dev/connect";
var SIGN_IN_AGAIN = "Please sign in again.";
var MIN_RESET_SECONDS = 300;
function classifyGoogleInteractionsError(input) {
  const { status, headers, modelId } = input;
  const error = parseErrorBody(input.body);
  const message = /* @__PURE__ */ __name((hint) => [String(status), error.message, hint].filter(Boolean).join(" "), "message");
  if (status === 429) {
    const limit = classifyRateLimit(error, headers);
    switch (limit.kind) {
      case "per-minute":
        return { message: message(void 0), final: false };
      case "not-on-plan":
        return { message: message(notOnPlan(modelId)), final: true };
      case "allowance": {
        const resetsIn = limit.resetSeconds === void 0 ? void 0 : formatDuration(limit.resetSeconds);
        const learnMore = `Learn more: ${GUIDE_URL}`;
        const hint = limit.explained ? [resetsIn && `Resets in ${resetsIn}.`, learnMore].filter(Boolean).join(" ") : `Monthly Google AI Ultra allowance reached${resetsIn ? ` (resets in ${resetsIn})` : ""}. Use a Gemini API key until then. ${learnMore}`;
        return { message: message(hint), final: true };
      }
    }
  }
  return { message: message(hintFor(status, error, modelId)), final: false };
}
__name(classifyGoogleInteractionsError, "classifyGoogleInteractionsError");
var ALLOWANCE_MESSAGE = /reached (?:your monthly|today's) .*?(?:allowance|limit)/i;
function classifyRateLimit(error, headers) {
  const retryAfter = Number(headers.get("retry-after") ?? NaN);
  const wait = Number.isFinite(retryAfter) && retryAfter >= 0 ? retryAfter : void 0;
  const allowanceMessage = ALLOWANCE_MESSAGE.test(error.message);
  const sanitized = /rate limit exceeded(?: for model \S+)? \((?:limit: (\d+) )?(?:tokens|requests|usage|allowance) per (?:month|day)\)/i.exec(error.message);
  const upgradeOnly = error.message.includes("Please upgrade your tier") && !error.message.includes("Please retry in") && wait === void 0;
  if (sanitized?.[1] === "0" || !allowanceMessage && (error.quota?.limit === 0 || upgradeOnly)) {
    return { kind: "not-on-plan" };
  }
  if (allowanceMessage || sanitized || error.quota?.allowance || wait !== void 0 && wait >= MIN_RESET_SECONDS) {
    return {
      kind: "allowance",
      explained: allowanceMessage,
      resetSeconds: wait !== void 0 && wait >= MIN_RESET_SECONDS ? wait : void 0
    };
  }
  return { kind: "per-minute" };
}
__name(classifyRateLimit, "classifyRateLimit");
function hintFor(status, error, modelId) {
  if (status === 400 && /not supported for per-user quota|(?:isn't|aren't) supported for this request/i.test(error.message)) {
    return notOnPlan(modelId);
  }
  if (status === 401)
    return SIGN_IN_AGAIN;
  if (status === 403 && (error.reason === "ACCESS_TOKEN_SCOPE_INSUFFICIENT" || /insufficient authentication scopes/i.test(error.message))) {
    return SIGN_IN_AGAIN;
  }
  if (status === 403 && (error.reason === "SERVICE_DISABLED" || /oauth client is not authorized/i.test(error.message))) {
    return "The Google AI Ultra plan is currently unavailable in Pi.";
  }
  if (status === 402 || status === 403) {
    return `Your Google account does not have an eligible Google AI Ultra plan. Upgrade at ${UPGRADE_URL}, or use a Gemini API key.`;
  }
  return void 0;
}
__name(hintFor, "hintFor");
function notOnPlan(modelId) {
  return `${modelId} is not available on the Google AI Ultra plan. Choose another model.`;
}
__name(notOnPlan, "notOnPlan");
function formatDuration(seconds) {
  const totalMinutes = Math.ceil(seconds / 60);
  const days = Math.floor(totalMinutes / 1440);
  const hours = Math.floor(totalMinutes % 1440 / 60);
  const minutes = totalMinutes % 60;
  if (days > 0)
    return `${days}d ${hours}h`;
  return hours > 0 ? `${hours}h ${minutes}m` : `${minutes}m`;
}
__name(formatDuration, "formatDuration");
function parseErrorBody(body) {
  const trimmed = body.trim();
  const json = /^[[{]/.test(trimmed) ? trimmed : trimmed.split("\n").find((line) => line.startsWith("data:"))?.slice(5).trim();
  let parsed;
  try {
    parsed = JSON.parse(json ?? "");
  } catch {
    return { message: trimmed };
  }
  const first = Array.isArray(parsed) ? parsed[0] : parsed;
  const error = first?.error;
  if (typeof error?.message !== "string")
    return { message: trimmed };
  const details = Array.isArray(error.details) ? error.details : [];
  const reason = details.find((d) => String(d["@type"]).endsWith("google.rpc.ErrorInfo"))?.reason;
  const violations = details.find((d) => String(d["@type"]).endsWith("google.rpc.QuotaFailure"))?.violations;
  const list = Array.isArray(violations) ? violations : [];
  const isAllowance = /* @__PURE__ */ __name((v) => typeof v.quotaId === "string" && /Month|Per30Days|Week|PerDay/.test(v.quotaId), "isAllowance");
  const violation = list.find(isAllowance) ?? list[0];
  const value = violation?.quotaValue;
  const limit = typeof value === "number" || typeof value === "string" && value.trim() ? Number(value) : NaN;
  return {
    message: error.message,
    ...typeof reason === "string" && { reason },
    ...violation && {
      quota: { allowance: isAllowance(violation), ...Number.isFinite(limit) && { limit } }
    }
  };
}
__name(parseErrorBody, "parseErrorBody");

// pi-dist/pi-ai/api/google-shared.js
import { FinishReason, FunctionCallingConfigMode, ThinkingLevel as GoogleSdkThinkingLevel } from "../../../google-genai-enums.mjs";
var GOOGLE_SDK_THINKING_LEVEL_MAP = {
  THINKING_LEVEL_UNSPECIFIED: GoogleSdkThinkingLevel.THINKING_LEVEL_UNSPECIFIED,
  MINIMAL: GoogleSdkThinkingLevel.MINIMAL,
  LOW: GoogleSdkThinkingLevel.LOW,
  MEDIUM: GoogleSdkThinkingLevel.MEDIUM,
  HIGH: GoogleSdkThinkingLevel.HIGH,
  XHIGH: GoogleSdkThinkingLevel.XHIGH
};
function resolveGoogleThinkingLevel(model, level) {
  const mapped = model.thinkingLevelMap?.[level];
  const resolvedLevel = typeof mapped === "string" ? mapped.toLowerCase() : level;
  switch (resolvedLevel) {
    case "minimal":
    case "low":
    case "medium":
    case "high":
    case "xhigh":
      return resolvedLevel;
    default:
      throw new Error(`Unsupported Google thinking level mapping for ${model.provider}/${model.id}: ${level} -> ${String(mapped)}`);
  }
}
__name(resolveGoogleThinkingLevel, "resolveGoogleThinkingLevel");

// pi-dist/pi-ai/api/google-interactions.js
var GoogleInteractionsResponseError = class extends Error {
  static {
    __name(this, "GoogleInteractionsResponseError");
  }
  status;
  headers;
  constructor(status, headers, message) {
    super(message);
    this.name = "GoogleInteractionsResponseError";
    this.status = status;
    this.headers = headers;
  }
};
var stream = /* @__PURE__ */ __name((model, context, options) => {
  const eventStream = new AssistantMessageEventStream();
  void (async () => {
    const output = {
      role: "assistant",
      content: [],
      api: model.api,
      provider: model.provider,
      model: model.id,
      usage: {
        input: 0,
        output: 0,
        cacheRead: 0,
        cacheWrite: 0,
        totalTokens: 0,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 }
      },
      stopReason: "pending",
      timestamp: Date.now()
    };
    try {
      const hasAuthorization = Object.keys(options?.headers ?? {}).some((name) => name.toLowerCase() === "authorization");
      if (!hasAuthorization)
        throw new Error(`No credentials for provider: ${model.provider}`);
      const url = `${model.baseUrl.replace(/\/+$/u, "")}/interactions:createPerUserQuota`;
      let payload = buildRequest(model, context, options);
      const nextPayload = await options?.onPayload?.(payload, model);
      if (nextPayload !== void 0)
        payload = nextPayload;
      const response = await retryProviderRequest(async () => {
        const timeoutMs = options?.timeoutMs;
        const headerTimeout = new AbortController();
        const timer = timeoutMs !== void 0 && timeoutMs > 0 ? setTimeout(() => headerTimeout.abort(new Error(`Google response headers timed out after ${timeoutMs}ms`)), timeoutMs) : void 0;
        const signal = options?.signal ? AbortSignal.any([options.signal, headerTimeout.signal]) : headerTimeout.signal;
        let res;
        try {
          res = await (options?.fetch ?? globalThis.fetch)(url, {
            method: "POST",
            headers: providerHeadersToRecord(getIdentityHeaders(model, options?.identity), { accept: "text/event-stream", "content-type": "application/json" }, options?.headers),
            body: JSON.stringify(payload),
            signal
          });
        } finally {
          clearTimeout(timer);
        }
        await options?.onResponse?.({ status: res.status, headers: headersToRecord(res.headers) }, model);
        if (!res.ok) {
          const { status, headers } = res;
          const error = classifyGoogleInteractionsError({
            status,
            headers,
            body: await res.text(),
            modelId: model.id
          });
          throw error.final ? new Error(error.message) : new GoogleInteractionsResponseError(status, headers, error.message);
        }
        return res;
      }, { maxRetries: options?.maxRetries, maxRetryDelayMs: options?.maxRetryDelayMs, signal: options?.signal });
      if (!response.body)
        throw new Error(`${model.provider} response has no body`);
      eventStream.push({ type: "start", partial: output });
      const converter = new StepConverter(model, output, (event) => eventStream.push(event));
      for await (const event of readSseEvents(response.body)) {
        await options?.onProviderStreamEvent?.(event, model);
        converter.handle(event);
        if (converter.status !== void 0)
          break;
      }
      if (options?.signal?.aborted)
        throw new Error("Request was aborted");
      if (converter.status === void 0)
        throw new Error("Google stream ended before interaction.completed");
      output.rawStopReason = converter.status;
      const reason = mapStatus(converter.status);
      if (reason === "error")
        throw new Error(`Interaction ended with status ${converter.status}`);
      output.stopReason = reason;
      eventStream.push({ type: "done", reason, message: output });
      eventStream.end();
    } catch (error) {
      output.stopReason = options?.signal?.aborted ? "aborted" : "error";
      output.errorMessage = formatProviderError(normalizeProviderError(error));
      eventStream.push({ type: "error", reason: output.stopReason, error: output });
      eventStream.end();
    }
  })();
  return eventStream;
}, "stream");
var streamSimple = /* @__PURE__ */ __name((model, context, options) => {
  const base = { ...buildBaseOptions(model, context, options), toolChoice: options?.toolChoice };
  const level = clampThinkingLevel(model, options?.reasoning ?? "off");
  if (level === "off")
    return stream(model, context, base);
  return stream(model, context, { ...base, thinkingLevel: resolveGoogleThinkingLevel(model, level) });
}, "streamSimple");
function buildRequest(model, context, options) {
  const normalized = collapseSystemMessages(context);
  const systemMessage = getInitialSystemMessage(normalized.messages);
  const systemInstruction = systemMessage ? getSystemMessageText(systemMessage) : "";
  const tools = getCurrentTools(normalized.messages);
  const generationConfig = {};
  if (options?.thinkingLevel) {
    generationConfig.thinking_level = options.thinkingLevel;
    generationConfig.thinking_summaries = "auto";
  }
  if (options?.maxTokens !== void 0)
    generationConfig.max_output_tokens = options.maxTokens;
  if (tools.length > 0 && options?.toolChoice)
    generationConfig.tool_choice = options.toolChoice;
  return {
    model: model.id,
    store: false,
    stream: true,
    ...systemInstruction && { system_instruction: sanitizeSurrogates(systemInstruction) },
    ...tools.length > 0 && {
      tools: tools.map((tool) => ({
        type: "function",
        name: tool.name,
        description: tool.description,
        parameters: getJsonSchemaToolParameters(tool, false)
      }))
    },
    ...Object.keys(generationConfig).length > 0 && { generation_config: generationConfig },
    input: convertMessages(model, normalized)
  };
}
__name(buildRequest, "buildRequest");
var SKIP_THOUGHT_SIGNATURE = "skip_thought_signature_validator";
function convertMessages(model, context) {
  const messages = transformMessages(withoutInitialSystemMessage(context.messages), model);
  const steps = [];
  for (const message of messages) {
    if (message.role === "user") {
      const content = typeof message.content === "string" ? [{ type: "text", text: sanitizeSurrogates(message.content) }] : message.content.map(convertContent);
      if (content.length > 0)
        steps.push({ type: "user_input", content });
    } else if (message.role === "assistant") {
      let signed = false;
      for (const block of message.content) {
        if (block.type === "thinking") {
          signed ||= Boolean(block.thinkingSignature);
          steps.push({
            type: "thought",
            ...block.thinkingSignature && { signature: block.thinkingSignature },
            ...block.thinking.trim() && {
              summary: [{ type: "text", text: sanitizeSurrogates(block.thinking) }]
            }
          });
        } else if (block.type === "text") {
          if (!block.text)
            continue;
          const previous = steps.at(-1);
          const text = { type: "text", text: sanitizeSurrogates(block.text) };
          if (previous?.type === "model_output")
            previous.content = [...previous.content ?? [], text];
          else
            steps.push({ type: "model_output", content: [text] });
        } else if (block.type === "toolCall") {
          if (!signed) {
            steps.push({ type: "thought", signature: SKIP_THOUGHT_SIGNATURE });
            signed = true;
          }
          steps.push({ type: "function_call", id: block.id, name: block.name, arguments: block.arguments });
        }
      }
    } else if (message.role === "toolResult") {
      const images = message.content.filter((c) => c.type === "image");
      const text = message.content.filter((c) => c.type === "text").map((c) => c.text).join("\n");
      steps.push({
        type: "function_result",
        call_id: message.toolCallId,
        name: message.toolName,
        result: images.length > 0 ? [
          ...text ? [{ type: "text", text: sanitizeSurrogates(text) }] : [],
          ...images.map(convertContent)
        ] : sanitizeSurrogates(text),
        ...message.isError && { is_error: true }
      });
    }
  }
  return steps;
}
__name(convertMessages, "convertMessages");
function convertContent(content) {
  return content.type === "text" ? { type: "text", text: sanitizeSurrogates(content.text) } : { type: "image", mime_type: content.mimeType, data: content.data };
}
__name(convertContent, "convertContent");
var StepConverter = class {
  static {
    __name(this, "StepConverter");
  }
  /** Final interaction status, set by `interaction.completed`. */
  status;
  model;
  output;
  emit;
  /** Content index of each open step, keyed by the step index on the wire. */
  blocks = /* @__PURE__ */ new Map();
  toolArguments = /* @__PURE__ */ new Map();
  constructor(model, output, emit) {
    this.model = model;
    this.output = output;
    this.emit = emit;
  }
  handle(event) {
    switch (event.event_type) {
      case "step.start":
        this.start(event.index, event.step);
        break;
      case "step.delta":
        this.delta(event.index, event.delta);
        break;
      case "step.stop":
        this.stop(event.index);
        break;
      case "interaction.completed": {
        const { status, usage, id } = event.interaction;
        this.output.responseId ||= id;
        if (usage)
          this.setUsage(usage);
        this.status = status;
        break;
      }
      case "error":
        throw new Error(event.error?.message ?? "Google stream error");
    }
  }
  start(index, step) {
    const content = this.output.content;
    if (step.type === "thought") {
      content.push({ type: "thinking", thinking: "", ...step.signature && { thinkingSignature: step.signature } });
      this.blocks.set(index, content.length - 1);
      this.emit({ type: "thinking_start", contentIndex: content.length - 1, partial: this.output });
    } else if (step.type === "model_output") {
      content.push({ type: "text", text: "" });
      this.blocks.set(index, content.length - 1);
      this.emit({ type: "text_start", contentIndex: content.length - 1, partial: this.output });
    } else if (step.type === "function_call") {
      content.push({ type: "toolCall", id: step.id, name: step.name, arguments: {} });
      this.blocks.set(index, content.length - 1);
      this.toolArguments.set(index, new ToolCallArgumentsStream());
      this.emit({ type: "toolcall_start", contentIndex: content.length - 1, partial: this.output });
    }
  }
  delta(index, delta) {
    const contentIndex = this.blocks.get(index);
    if (contentIndex === void 0)
      return;
    const block = this.output.content[contentIndex];
    if (delta.type === "text" && block.type === "text") {
      block.text += delta.text;
      this.emit({ type: "text_delta", contentIndex, delta: delta.text, partial: this.output });
    } else if (delta.type === "thought_summary" && block.type === "thinking") {
      const text = delta.content?.type === "text" ? delta.content.text : "";
      if (!text)
        return;
      block.thinking += text;
      this.emit({ type: "thinking_delta", contentIndex, delta: text, partial: this.output });
    } else if (delta.type === "thought_signature" && block.type === "thinking") {
      block.thinkingSignature = (block.thinkingSignature ?? "") + (delta.signature ?? "");
    } else if (delta.type === "arguments_delta" && block.type === "toolCall") {
      const args = this.toolArguments.get(index);
      if (!args || !delta.arguments)
        return;
      block.arguments = args.append(delta.arguments);
      this.emit({ type: "toolcall_delta", contentIndex, delta: delta.arguments, partial: this.output });
    }
  }
  stop(index) {
    const contentIndex = this.blocks.get(index);
    if (contentIndex === void 0)
      return;
    this.blocks.delete(index);
    const block = this.output.content[contentIndex];
    if (block.type === "text") {
      this.emit({ type: "text_end", contentIndex, content: block.text, partial: this.output });
    } else if (block.type === "thinking") {
      this.emit({ type: "thinking_end", contentIndex, content: block.thinking, partial: this.output });
    } else if (block.type === "toolCall") {
      const args = this.toolArguments.get(index);
      this.toolArguments.delete(index);
      Object.assign(block, parseToolCallArguments(args?.text));
      this.emit({ type: "toolcall_end", contentIndex, toolCall: block, partial: this.output });
    }
  }
  setUsage(usage) {
    const cached = usage.total_cached_tokens ?? 0;
    const thought = usage.total_thought_tokens ?? 0;
    this.output.usage = {
      input: (usage.total_input_tokens ?? 0) - cached,
      output: (usage.total_output_tokens ?? 0) + thought,
      cacheRead: cached,
      cacheWrite: 0,
      reasoning: thought,
      totalTokens: usage.total_tokens ?? 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 }
    };
    calculateCost(this.model, this.output.usage);
  }
};
function mapStatus(status) {
  switch (status) {
    case "completed":
      return "stop";
    case "requires_action":
      return "toolUse";
    case "incomplete":
      return "length";
    default:
      return "error";
  }
}
__name(mapStatus, "mapStatus");
async function* readSseEvents(body) {
  const reader = body.getReader();
  const sse = new SseDecoder();
  try {
    while (true) {
      const { done, value } = await reader.read();
      for (const { data } of done ? sse.end() : sse.push(value)) {
        if (data && data !== "[DONE]")
          yield JSON.parse(data);
      }
      if (done)
        break;
    }
  } finally {
    reader.releaseLock();
  }
}
__name(readSseEvents, "readSseEvents");
export {
  stream,
  streamSimple
};
