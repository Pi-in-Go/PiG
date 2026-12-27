import {
  classifySystemOne
} from "./chunk-Q7JOJGW6.js";
import "./chunk-BIQZ75ML.js";
import {
  isOpenRouterModel
} from "./chunk-EENKJTF4.js";
import {
  isRecord
} from "./chunk-2OHJL7HF.js";
import "./chunk-NZFV6VOI.js";
import "./chunk-UVW3US7A.js";
import "./chunk-NWW6PXBR.js";
import "./chunk-Q7UULJQ6.js";
import "./chunk-GU5DBE3U.js";
import {
  __name
} from "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/api/typesafe-system-one.js
var transport = {
  api: "typesafe-system-one",
  label: "System One API",
  detectCompat: /* @__PURE__ */ __name((model) => isOpenRouterModel(model) ? { imageInput: "state-image-urls", sendImageOptInHeader: false } : { imageInput: "assets", sendImageOptInHeader: true }, "detectCompat"),
  url: /* @__PURE__ */ __name((model) => new URL("systemone", `${model.baseUrl.replace(/\/+$/u, "")}/`), "url"),
  payload: /* @__PURE__ */ __name((model, request) => ({ model: model.id, ...request }), "payload"),
  output: /* @__PURE__ */ __name((body) => {
    if (!isRecord(body))
      throw new Error("System One API returned an unexpected response");
    return body;
  }, "output")
};
var classify = /* @__PURE__ */ __name((model, context, options) => classifySystemOne(transport, model, context, options), "classify");
export {
  classify
};
