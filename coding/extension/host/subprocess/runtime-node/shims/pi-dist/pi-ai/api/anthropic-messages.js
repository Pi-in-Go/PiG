// PiG: the anthropic-messages implementation runs in PiG's host (D74); see automation/gen/vendor-pi-dist.sh.
import { bridgeApi, bridgeAnthropicMessagesStreams } from "../../../pi-ai-bridge.mjs";
export const { stream, streamSimple } = bridgeApi("anthropic-messages");
export const { anthropicMessagesStreams } = bridgeAnthropicMessagesStreams();
