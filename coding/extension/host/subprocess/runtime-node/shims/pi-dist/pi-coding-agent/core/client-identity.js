import { PI_ATTRIBUTION } from "../../pi-ai/sdk-bundle/index.js";
import { VERSION } from "../config.js";
/**
 * pi's Google `Desktop app` OAuth client for the Google AI Ultra plan. Pi Roam signs in with the same client and keeps
 * its own copy (`apps/roam/src/api/v1/shared/providers.ts`): change both together. Google approved it for pi only: forks
 * and other apps must register their own client. The secret is public by design: an installed app's secret cannot be kept
 * secret (RFC 8252 8.5), and Google treats it as non-confidential. Loopback redirect, PKCE and DPoP protect the
 * user's sign-in.
 */
// pig divergence (D26, D65): PiG's product identity replaces Pi's; see automation/gen/pi-identity-patches.mjs.
export const PI_GOOGLE_AI_ULTRA_CLIENT = {
    clientId: process.env.PIG_GOOGLE_AI_ULTRA_CLIENT_ID ?? "",
    clientSecret: process.env.PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET ?? "",
};
/**
 * How pi's requests identify it to providers: a detailed `User-Agent` with pi's version, and attribution to pi as a
 * CLI agent.
 */
export function getClientIdentity() {
    return {
        userAgent: "detailed",
// pig divergence (D26, D65): PiG's product identity replaces Pi's; see automation/gen/pi-identity-patches.mjs.
        version: process.env.PIG_PRODUCT_VERSION ?? VERSION,
        client: "pi-coding-agent",
        attribution: PI_ATTRIBUTION,
    };
}
//# sourceMappingURL=client-identity.js.map