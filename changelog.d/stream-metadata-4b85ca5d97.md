### Fixed

- Changing a delivered message's billing flag no longer changes the original message. Streaming extensions also reuse unchanged usage and timing data when a provider sends fresh copies. <!-- fix: 4b85ca5d97 --> <!-- cause: Message copies shared a mutable billing flag, and the stream compared optional counters by address rather than value. --> <!-- tests: TestAssistantUsageTotalFromProviderOwnershipAndObservation, TestDeliveredMessageOwnsTotalFromProvider, TestToolResultMessageCloneOwnsUsage, TestMessageUpdateDeltaOptionalMetadata -->
