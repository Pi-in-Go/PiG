import {
  __name
} from "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/utils/openrouter-finish-reason.js
function readOpenRouterNativeFinishReason(choice) {
  const native = choice.native_finish_reason;
  return typeof native === "string" && native.length > 0 ? native : void 0;
}
__name(readOpenRouterNativeFinishReason, "readOpenRouterNativeFinishReason");

export {
  readOpenRouterNativeFinishReason
};
