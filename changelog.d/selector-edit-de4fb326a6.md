### Fixed

- Backspace in searchable selectors now removes a whole visible character, including combining marks and joined emoji. The filter honors the editor’s delete binding and accepts printable keys sent with extended terminal protocols. <!-- fix: de4fb326a6 --> <!-- cause: The selector matched a fixed set of keys and removed one byte from the filter. --> <!-- tests: TestFilterableList_BackspaceDeletesWholeGraphemeAndReflectsNextKey, TestFilterableList_UserOverrideRemapsDeleteCharBackward, TestFilterableList_RepeatedBackspaceInterleavedProperty -->
