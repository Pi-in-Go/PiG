import { cloudflareWorkersAISystemOneApi } from "../../api/cloudflare-workers-ai-system-one.lazy.js";
import { llamaCppClassifyApi } from "../../api/llama-cpp-classify.lazy.js";
import { openAIDecisionsApi } from "../../api/openai-decisions.lazy.js";
import { piDecisionApi } from "../../api/pi-decision.lazy.js";
import { typesafeSystemOneApi } from "../../api/typesafe-system-one.lazy.js";
import { registerClassifierApiProvider } from "../../classifier-api-registry.js";
/** Every built-in classifier API. The implementations load their code on first use. */
const BUILTIN_CLASSIFIER_APIS = {
    "typesafe-system-one": typesafeSystemOneApi(),
    "cloudflare-workers-ai-system-one": cloudflareWorkersAISystemOneApi(),
    "llama-cpp-classify": llamaCppClassifyApi(),
    "openai-decisions": openAIDecisionsApi(),
    "pi-decision": piDecisionApi(),
};
export function registerBuiltInClassifierApiProviders() {
    for (const [api, implementation] of Object.entries(BUILTIN_CLASSIFIER_APIS)) {
        registerClassifierApiProvider({ api, classify: implementation.classify });
    }
}
registerBuiltInClassifierApiProviders();
//# sourceMappingURL=register-builtins.js.map