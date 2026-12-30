// Ports packages/coding-agent/src/index.ts and packages/coding-agent/src/core/sdk.ts
// Imported SDK objects own independent sessions, tools, resources and persistence.
// Built-in provider APIs use PiG's host bridge (D74); default paths use D2.
export * from "./pi-dist/pi-coding-agent/sdk-bundle/index.js";

import { ExtensionEditorComponent, renderDiff as piRenderDiff } from "./pi-dist/pi-coding-agent/sdk-bundle/index.js";
import { recordDiff } from "../view-walk.mjs";

// pig additive (D107): Pi's renderDiff, recording each result so the view
// walk draws a Text holding one as a diff node (extension-component-kit.md
// §2.1, §9). The explicit export shadows the bundle's renderDiff, so the
// namespace keeps Pi's names.
export function renderDiff(diffText, options = {}) {
  const text = piRenderDiff(diffText, options);
  recordDiff(text, diffText, options?.filePath);
  return text;
}

// pig additive (D19): a component of a ctx.ui factory runs in the extension's process, which has no terminal to give an editor, so the host hands its own to
// it (tui.editExternally). What reaches the component meanwhile was typed before the host paused its reader: it follows the edit, in order, as what is still
// on the terminal follows the editor. A TUI the extension made itself has no editExternally and keeps Pi's way.
const { handleInput, handleOpenExternalEditor } = ExtensionEditorComponent.prototype;
Object.assign(ExtensionEditorComponent.prototype, {
  handleInput(data) {
    if (this.heldInput) this.heldInput.push(data);
    else handleInput.call(this, data);
  },
  async handleOpenExternalEditor() {
    if (typeof this.tui.editExternally !== "function") return handleOpenExternalEditor.call(this);
    this.heldInput = [];
    let content, failure;
    try {
      ({ content, failure } = await this.tui.editExternally(this.externalEditorCommand, this.editor.getText()));
    } catch (error) {
      failure = `External editor failed: ${error?.message || error}; prompt unchanged`;
    }
    const held = this.heldInput;
    this.heldInput = undefined;
    // Nobody awaits this method: a throw would end the process.
    try {
      this.externalEditorStatus.setText(failure ? globalThis[Symbol.for("@earendil-works/pi-coding-agent:theme")].fg("warning", failure) : "");
      if (content !== undefined) this.editor.setText(content);
      for (const data of held) this.handleInput(data);
    } catch (error) {
      this.externalEditorStatus.setText(String(error?.message || error));
    }
    this.tui.requestRender(true);
  },
});
