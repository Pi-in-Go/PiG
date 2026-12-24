### Fixed

- Prevent parallel extension tool batches from hanging when one handler calls the host through another call's Context. <!-- fix: ce99c76fd6 --> <!-- cause: The Go and Python SDK batch gates woke only the next queue head and left a waiter on the passed shared Context place parked. --> <!-- tests: TestParkedFirstCallIsReleasedWhenAnotherHandlerCallsThroughItsContext, TestCallThroughALaterContextIsReleasedWhenThatCallPassesItsPlace, TestToolBatchHostCallsThroughAnotherRequestsContextSettleAcrossNativeSDKs -->
