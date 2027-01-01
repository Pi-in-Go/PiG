### Fixed

- A custom HTTP response body whose `Read` panics no longer ends the process for Mistral, Google Interactions, provider error responses, classifiers and retried requests. The request fails with an ordinary error (#759). <!-- fix: 90d7f7e921 --> <!-- cause: these paths called Body.Read directly on a background goroutine instead of through the guard the other streams use --> <!-- tests: TestMistralBodyReadPanicContained, TestStreamSimpleErrorBodyReadPanicContained, TestClassifierBodyReadPanicContained, TestAnthropicRetryDrainBodyReadPanicContained -->
