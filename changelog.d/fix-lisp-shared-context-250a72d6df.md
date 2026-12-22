### Fixed

- Prevent parallel Lisp extension tool batches from hanging when one handler calls the host through another call's Context. <!-- fix: 250a72d6df --> <!-- cause: the Lisp SDK's tool-start-pass-dialog woke only the next queue head and left a caller parked on the passed place -->
