import "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/api/anthropic-messages.js
import { bridgeApi, bridgeAnthropicMessagesStreams } from "../../../pi-ai-bridge.mjs";
var { stream, streamSimple } = bridgeApi("anthropic-messages");
var { anthropicMessagesStreams } = bridgeAnthropicMessagesStreams();
export {
  anthropicMessagesStreams,
  stream,
  streamSimple
};
