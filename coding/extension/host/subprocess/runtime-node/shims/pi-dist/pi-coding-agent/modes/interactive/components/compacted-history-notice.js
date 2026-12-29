import { Box, Spacer } from "../../../../../pi-tui.mjs";
import { theme } from "../theme/theme.js";
import { ThemedText } from "./themed-text.js";
/**
 * Box at the top of a chat redrawn after a live compaction, saying the earlier messages
 * are gone. Styled like the compaction summary it points to, so the two read as a pair.
 */
export class CompactedHistoryNoticeComponent extends Box {
    constructor(tokensBefore, outputPad = 1) {
        super(outputPad, 1, (t) => theme.bg("customMessageBg", t));
        const tokens = tokensBefore.toLocaleString();
        this.addChild(new ThemedText(() => theme.fg("customMessageLabel", "\x1b[1m[earlier messages compacted]\x1b[22m"), 0, 0));
        this.addChild(new Spacer(1));
        this.addChild(new ThemedText(() => theme.fg("customMessageText", `Messages before this point (${tokens} tokens) were compacted into the summary below. `) + theme.fg("dim", "/tree shows the full history."), 0, 0));
    }
    setOutputPad(outputPad) {
        this.setPaddingX(outputPad);
    }
}
//# sourceMappingURL=compacted-history-notice.js.map