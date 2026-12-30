import "./chunk-SYZ63WKG.js";
import "./chunk-EENKJTF4.js";
import {
  getGrammarToolInput,
  getJsonSchemaToolParameters,
  resolveGrammarConstrainedSampling,
  resolveJsonSchemaStrictSampling,
  transformMessages
} from "./chunk-MVTBPWZA.js";
import {
  sanitizeSurrogates
} from "./chunk-G6FB66M4.js";
import "./chunk-NZFV6VOI.js";
import "./chunk-UVW3US7A.js";
import "./chunk-EDPW3NGU.js";
import {
  resolveTranscript,
  resolveTranscriptTools
} from "./chunk-NWW6PXBR.js";
import "./chunk-Q7UULJQ6.js";
import {
  getSystemMessageText,
  renderSystemMessageUpdate
} from "./chunk-GU5DBE3U.js";
import {
  __name
} from "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/api/openai-completions.js
import { bridgeApi } from "../../../pi-ai-bridge.mjs";

// pi-dist/pi-ai/api/openai-completions.impl.js
import OpenAI from "../../../openai-sdk-absent.mjs";
import { AssistantMessageEventStream } from "../utils/event-stream.js";

// pi-dist/pi-ai/utils/hash.js
function shortHash(str) {
  let h1 = 3735928559;
  let h2 = 1103547991;
  for (let i = 0; i < str.length; i++) {
    const ch = str.charCodeAt(i);
    h1 = Math.imul(h1 ^ ch, 2654435761);
    h2 = Math.imul(h2 ^ ch, 1597334677);
  }
  h1 = Math.imul(h1 ^ h1 >>> 16, 2246822507) ^ Math.imul(h2 ^ h2 >>> 13, 3266489909);
  h2 = Math.imul(h2 ^ h2 >>> 16, 2246822507) ^ Math.imul(h1 ^ h1 >>> 13, 3266489909);
  return (h2 >>> 0).toString(36) + (h1 >>> 0).toString(36);
}
__name(shortHash, "shortHash");

// pi-dist/pi-ai/api/openai-completions.impl.js
import { getProviderEnvValue } from "../utils/provider-env.js";

// pi-dist/pi-ai/api/openai-completions-reasoning.js
var OPENAI_COMPLETIONS_REASONING_FIELDS = ["reasoning_content", "reasoning", "reasoning_text"];
function decodeThinkingSignature(signature) {
  if (!signature)
    return void 0;
  if (isOpenAICompletionsReasoningField(signature))
    return { kind: "field", field: signature };
  switch (signature[0]) {
    case "[":
      return decodeDetailsSignature(signature);
    case "{":
      return decodeOpaqueSignature(signature);
    default:
      return void 0;
  }
}
__name(decodeThinkingSignature, "decodeThinkingSignature");
function isOpenAICompletionsReasoningField(field) {
  return OPENAI_COMPLETIONS_REASONING_FIELDS.includes(field);
}
__name(isOpenAICompletionsReasoningField, "isOpenAICompletionsReasoningField");
function decodeDetailsSignature(signature) {
  const parsed = parseJson(signature);
  return Array.isArray(parsed) && parsed.length > 0 && parsed.every(isOpenAIReasoningDetail) ? { kind: "details", details: parsed } : void 0;
}
__name(decodeDetailsSignature, "decodeDetailsSignature");
function decodeOpaqueSignature(signature) {
  const parsed = parseJson(signature);
  if (!isJsonObject(parsed))
    return void 0;
  const { field, reasoning_opaque: opaque } = parsed;
  if (typeof opaque !== "string" || opaque.length === 0)
    return void 0;
  if (field === void 0)
    return { kind: "opaque", opaque };
  return typeof field === "string" && isOpenAICompletionsReasoningField(field) ? { kind: "opaque", field, opaque } : void 0;
}
__name(decodeOpaqueSignature, "decodeOpaqueSignature");
function parseJson(text) {
  try {
    return JSON.parse(text);
  } catch {
    return void 0;
  }
}
__name(parseJson, "parseJson");
function isJsonObject(value) {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
__name(isJsonObject, "isJsonObject");
function isOpenAIReasoningDetail(detail) {
  if (!isJsonObject(detail) || !hasValidCommonReasoningDetailFields(detail)) {
    return false;
  }
  switch (detail.type) {
    case "reasoning.summary":
      return typeof detail.summary === "string";
    case "reasoning.encrypted":
      return typeof detail.data === "string";
    case "reasoning.text":
      return typeof detail.text === "string" && (detail.signature === void 0 || detail.signature === null || typeof detail.signature === "string");
    default:
      return false;
  }
}
__name(isOpenAIReasoningDetail, "isOpenAIReasoningDetail");
function hasValidCommonReasoningDetailFields(candidate) {
  return (candidate.id === void 0 || candidate.id === null || typeof candidate.id === "string") && (candidate.format === void 0 || typeof candidate.format === "string") && (candidate.index === void 0 || typeof candidate.index === "number");
}
__name(hasValidCommonReasoningDetailFields, "hasValidCommonReasoningDetailFields");
function decodeLegacyToolCallReasoningDetail(thoughtSignature) {
  if (!thoughtSignature?.startsWith("{"))
    return void 0;
  const parsed = parseJson(thoughtSignature);
  return isOpenAIReasoningDetail(parsed) && parsed.type === "reasoning.encrypted" && typeof parsed.id === "string" && parsed.id.length > 0 && parsed.data.length > 0 ? parsed : void 0;
}
__name(decodeLegacyToolCallReasoningDetail, "decodeLegacyToolCallReasoningDetail");

// pi-dist/pi-ai/api/openai-completions.impl.js
function isTextContentBlock(block) {
  return block.type === "text";
}
__name(isTextContentBlock, "isTextContentBlock");
function isThinkingContentBlock(block) {
  return block.type === "thinking";
}
__name(isThinkingContentBlock, "isThinkingContentBlock");
function isToolCallBlock(block) {
  return block.type === "toolCall";
}
__name(isToolCallBlock, "isToolCallBlock");
function isImageContentBlock(block) {
  return block.type === "image";
}
__name(isImageContentBlock, "isImageContentBlock");
function convertMessages(model, context, compat, options) {
  const normalizedContext = resolveTranscript(context, compat.supportsMidConvoSystemMessages);
  const params = [];
  const normalizeToolCallId = /* @__PURE__ */ __name((id) => {
    if (id.includes("|")) {
      const separatorIndex = id.indexOf("|");
      const callId = id.slice(0, separatorIndex).replace(/[^a-zA-Z0-9_-]/g, "_");
      const itemId = id.slice(separatorIndex + 1).replace(/[^a-zA-Z0-9_-]/g, "_");
      const combinedId = itemId.length > 0 ? `${callId}_${itemId}` : callId;
      if (combinedId.length <= 40) {
        return combinedId;
      }
      const hash = shortHash(id).slice(0, 8);
      const prefix = callId.slice(0, Math.max(1, 40 - hash.length - 1));
      return `${prefix}_${hash}`;
    }
    if (model.provider === "openai")
      return id.length > 40 ? id.slice(0, 40) : id;
    return id;
  }, "normalizeToolCallId");
  const transformedMessages = transformMessages(normalizedContext.messages, model, (id) => normalizeToolCallId(id));
  const transcriptTools = resolveTranscriptTools(normalizedContext.messages, compat.supportsMidConvoSystemMessages === true && compat.supportsMidConvoToolAdditions === true ? "additions" : "none");
  const instructionRole = model.reasoning && compat.supportsDeveloperRole ? "developer" : "system";
  let lastRole = null;
  let systemIndex = 0;
  for (let i = 0; i < transformedMessages.length; i++) {
    const msg = transformedMessages[i];
    if (compat.requiresAssistantAfterToolResult && lastRole === "toolResult" && msg.role === "user") {
      params.push({
        role: "assistant",
        content: "I have processed the tool results."
      });
    }
    if (msg.role === "system") {
      const addedTools = systemIndex++ >= transcriptTools.foldedSystemMessages ? msg.toolsAdded ?? [] : [];
      if (addedTools.length > 0) {
        const kimiToolMessage = {
          role: "system",
          tools: convertTools(addedTools, compat)
        };
        params.push(kimiToolMessage);
      }
      const text = i === 0 ? getSystemMessageText(msg) : renderSystemMessageUpdate(msg);
      if (text.length > 0) {
        params.push({ role: instructionRole, content: sanitizeSurrogates(text) });
      }
    } else if (msg.role === "user") {
      if (typeof msg.content === "string") {
        params.push({
          role: "user",
          content: sanitizeSurrogates(msg.content)
        });
      } else {
        const content = msg.content.filter((item) => item.type !== "text" || item.text.length > 0).map((item) => {
          if (item.type === "text") {
            return {
              type: "text",
              text: sanitizeSurrogates(item.text)
            };
          } else {
            return {
              type: "image_url",
              image_url: {
                url: `data:${item.mimeType};base64,${item.data}`
              }
            };
          }
        });
        if (content.length === 0)
          continue;
        params.push({
          role: "user",
          content
        });
      }
    } else if (msg.role === "assistant") {
      const assistantMsg = {
        role: "assistant",
        content: compat.requiresAssistantAfterToolResult || compat.requiresNonNullAssistantContent ? "" : null
      };
      const assistantTextParts = msg.content.filter(isTextContentBlock).filter((block) => block.text.trim().length > 0).map((block) => ({
        type: "text",
        text: sanitizeSurrogates(block.text)
      }));
      const assistantText = assistantTextParts.map((part) => part.text).join("");
      const thinkingBlocks = msg.content.filter(isThinkingContentBlock);
      const toolCalls = msg.content.filter(isToolCallBlock);
      const reasoningReplay = resolveReasoningReplay(thinkingBlocks, toolCalls);
      const nonEmptyThinkingBlocks = thinkingBlocks.filter((block) => block.thinking.trim().length > 0);
      if (nonEmptyThinkingBlocks.length > 0) {
        if (compat.requiresThinkingAsText) {
          const thinkingText = nonEmptyThinkingBlocks.map((block) => sanitizeSurrogates(block.thinking)).join("\n\n");
          assistantMsg.content = [{ type: "text", text: thinkingText }, ...assistantTextParts];
        } else {
          if (assistantText.length > 0) {
            assistantMsg.content = assistantText;
          }
          if (reasoningReplay?.kind !== "details") {
            let field = reasoningReplay?.field;
            if (model.provider === "opencode-go" && field === "reasoning") {
              field = "reasoning_content";
            }
            if (field) {
              assistantMsg[field] = nonEmptyThinkingBlocks.map((block) => block.thinking).join("\n");
            }
          }
        }
      } else if (assistantText.length > 0) {
        assistantMsg.content = assistantText;
      }
      if (toolCalls.length > 0) {
        assistantMsg.tool_calls = toolCalls.map((tc) => {
          const customInputProperty = options?.grammarToolInputProperties?.get(tc.name);
          if (customInputProperty !== void 0) {
            return {
              id: tc.id,
              type: "custom",
              custom: {
                name: tc.name,
                input: sanitizeSurrogates(getGrammarToolInput(tc.name, tc.arguments, customInputProperty))
              }
            };
          }
          return {
            id: tc.id,
            type: "function",
            function: {
              name: tc.name,
              arguments: JSON.stringify(tc.arguments)
            }
          };
        });
      }
      if (reasoningReplay?.kind === "details") {
        assistantMsg.reasoning_details = reasoningReplay.details;
      } else if (reasoningReplay?.kind === "opaque") {
        assistantMsg.reasoning_opaque = reasoningReplay.opaque;
      }
      if (compat.requiresReasoningContentOnAssistantMessages && model.reasoning && assistantMsg.reasoning_content === void 0) {
        assistantMsg.reasoning_content = "";
      }
      const content = assistantMsg.content;
      const hasContent = content !== null && content !== void 0 && (typeof content === "string" ? content.length > 0 : content.length > 0);
      if (!hasContent && !assistantMsg.tool_calls) {
        continue;
      }
      params.push(assistantMsg);
    } else if (msg.role === "toolResult") {
      const imageBlocks = [];
      let j = i;
      for (; j < transformedMessages.length && transformedMessages[j].role === "toolResult"; j++) {
        const toolMsg = transformedMessages[j];
        const textResult = toolMsg.content.filter(isTextContentBlock).map((block) => block.text).join("\n");
        const hasImages = toolMsg.content.some((c) => c.type === "image");
        const hasText = textResult.trim().length > 0;
        const toolResultText = hasText ? textResult : hasImages ? "(see attached image)" : "(no tool output)";
        const toolResultMsg = {
          role: "tool",
          content: sanitizeSurrogates(toolResultText),
          tool_call_id: toolMsg.toolCallId
        };
        if (compat.requiresToolResultName && toolMsg.toolName) {
          toolResultMsg.name = toolMsg.toolName;
        }
        params.push(toolResultMsg);
        if (hasImages && model.input.includes("image")) {
          for (const block of toolMsg.content) {
            if (isImageContentBlock(block)) {
              imageBlocks.push({
                type: "image_url",
                image_url: {
                  url: `data:${block.mimeType};base64,${block.data}`
                }
              });
            }
          }
        }
      }
      i = j - 1;
      if (imageBlocks.length > 0) {
        if (compat.requiresAssistantAfterToolResult) {
          params.push({
            role: "assistant",
            content: "I have processed the tool results."
          });
        }
        params.push({
          role: "user",
          content: [
            {
              type: "text",
              text: "Attached image(s) from tool result:"
            },
            ...imageBlocks
          ]
        });
        lastRole = "user";
      } else {
        lastRole = "toolResult";
      }
      continue;
    }
    lastRole = msg.role;
  }
  return params;
}
__name(convertMessages, "convertMessages");
function resolveReasoningReplay(thinkingBlocks, toolCalls) {
  const signatures = thinkingBlocks.map((block) => decodeThinkingSignature(block.thinkingSignature));
  const details = signatures.find((signature) => signature?.kind === "details");
  if (details)
    return details;
  const legacyDetails = toolCalls.map((toolCall) => decodeLegacyToolCallReasoningDetail(toolCall.thoughtSignature)).filter((detail) => detail !== void 0);
  if (legacyDetails.length > 0)
    return { kind: "details", details: legacyDetails };
  const opaque = signatures.findLast((signature) => signature?.kind === "opaque");
  if (opaque)
    return opaque;
  const firstWithText = signatures[thinkingBlocks.findIndex((block) => block.thinking.trim().length > 0)];
  return firstWithText?.kind === "field" ? firstWithText : void 0;
}
__name(resolveReasoningReplay, "resolveReasoningReplay");
function convertTools(tools, compat) {
  return tools.map((tool) => {
    const grammar = resolveGrammarConstrainedSampling(tool, compat.supportsOpenAIGrammarTools);
    if (grammar) {
      return {
        type: "custom",
        custom: {
          name: tool.name,
          description: tool.description,
          format: {
            type: "grammar",
            grammar: {
              syntax: grammar.format,
              definition: grammar.definition
            }
          }
        }
      };
    }
    const strict = resolveJsonSchemaStrictSampling(tool, compat.supportsStrictMode !== false);
    return {
      type: "function",
      function: {
        name: tool.name,
        description: tool.description,
        parameters: getJsonSchemaToolParameters(tool, strict),
        // Only include strict if provider supports it. Some reject unknown fields.
        ...compat.supportsStrictMode !== false && { strict: strict ?? false }
      }
    };
  });
}
__name(convertTools, "convertTools");

// pi-dist/pi-ai/api/openai-completions.js
var { stream, streamSimple } = bridgeApi("openai-completions");
export {
  convertMessages,
  stream,
  streamSimple
};
