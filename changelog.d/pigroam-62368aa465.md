### Fixed

- PiG Roam no longer puts a sent message back into the message box when its answer fails, where the next message was typed into it, and no longer shows the error a third time under the chat. <!-- fix: 62368aa465 --> <!-- cause: the page treated a failed answer as a message the server had refused --> <!-- tests: apps/pig-roam/internal/runtime/testdata/webhost/host.test.mjs -->
