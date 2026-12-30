### Fixed

- Python SDK packed cells: idle members now wake waiters when entering the serve loop and flush finalizer frames queued during load before reading, preventing missed early heartbeats and dropped startup finalizers. <!-- fix: de9f86cc608443a82e1fdc24774b892d948abbf8 --> <!-- cause: Extension.run set self._sock.serving = True without holding the member condition lock or notifying waiters, and entered _read() without flushing finalizer frames queued during load --> <!-- tests: extensions/sdk-py/tests/test_packed_cell.py -->
