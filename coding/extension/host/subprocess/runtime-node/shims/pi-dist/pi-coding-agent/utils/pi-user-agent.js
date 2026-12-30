import { formatUserAgent } from "../../pi-ai/sdk-bundle/index.js";
/** pi's `User-Agent` for its own requests to pi.dev, ending in its client token `pi-coding-agent`. */
export function getPiUserAgent(version) {
// pig divergence (D26, D65): PiG's product identity replaces Pi's; see automation/gen/pi-identity-patches.mjs.
    return formatUserAgent({ userAgent: "detailed", client: "pi-coding-agent" });
}
//# sourceMappingURL=pi-user-agent.js.map