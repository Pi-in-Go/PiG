import {
  __name
} from "./chunk-SHUYVCID.js";

// pi-dist/pi-ai/utils/sanitize-unicode.js
function sanitizeSurrogates(text) {
  return text.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, "");
}
__name(sanitizeSurrogates, "sanitizeSurrogates");

export {
  sanitizeSurrogates
};
