# Compaction

A model has a fixed context window. A long session eventually fills it. Compaction replaces the older part of the conversation with a summary, so the session continues instead of failing.

Compaction works as in Pi 1.12.0 ([Pi's compaction reference](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/compaction.md)), apart from the differences named on this page. For the user workflow, see [Sessions](/docs/latest/sessions#manage-conversation-context).

## Overview

PiG has two summarization mechanisms:

| Mechanism | Trigger | Purpose |
|---|---|---|
| Compaction | Context exceeds threshold, or `/compact` | Summarize old messages to free up context |
| Branch summarization | `/tree` navigation | Preserve context when switching branches |

Both use closely related structured formats and track file operations cumulatively. Summarization requests disable prompt-cache writes because these one-off prompts are unlikely to be reused.

## Compaction

### When PiG compacts

PiG compacts when the context in use passes the window minus a reserve:

```text
contextTokens > contextWindow - reserveTokens
```

The reserve leaves room for the next prompt and its answer. Without it, PiG would compact only after a request was already too large to send. `reserveTokens` only decides when compaction starts; summary requests use the model's output limit, reduced when needed so input and output fit the context window.

During a multi-turn run, PiG checks the projected context after tools finish and their results are appended, before starting the next assistant response, skipping the check when the completed tool batch terminates the run and no queued message requires another response. PiG also checks before a new user prompt and performs final-attempt recovery after the low-level run ends.

A provider context-overflow error or an early final `stopReason: "length"` can select one compact-and-retry recovery attempt. Length responses with tool calls retain their synthetic failed tool results and follow ordinary tool and queue scheduling rather than forcing the run to end.

PiG does not compact when compaction is off, or when it does not know the model's context window.

PiG measures `contextTokens` from the usage of the last assistant response plus an estimate of the entries after it. A `context_edit` entry that changes only entries after that response keeps the response's usage as the anchor. Pi 1.12.0 drops the anchor after any `context_edit`, so omitting a failed retry attempt makes the context figure jump to an estimate of the whole history (D136, [Pi #10287](https://github.com/earendil-works/pi/issues/10287)).

### How it works

1. **Find cut point**: Walk backwards through the finalized session projection, accumulating token estimates until `keepRecentTokens` (default `20000`) is reached.
2. **Extract messages**: Collect projected messages from the previous kept boundary (or session start) up to the cut point.
3. **Generate summary**: Call the model with the structured format, passing the previous summary as iterative context when present.
4. **Append entry**: Save a `compaction` entry with `summary` and `firstKeptEntryId`.
5. **Rebuild context**: Next request uses the summary plus messages from `firstKeptEntryId` onwards.

```text
Before compaction:
  [hdr] [usr] [ass] [tool] | [usr] [ass] [tool] [tool] [ass] [tool]
        └─── summarized ───┘ └─────────────── kept ───────────────┘
                             ↑ firstKeptEntryId

After compaction (what the model sees):
  [system] [summary] [usr] [ass] [tool] [tool] [ass] [tool]
```

On repeated compactions, the summarized span starts at the previous compaction's `firstKeptEntryId` (falling back to the entry after the previous compaction if not found), so messages that survived an earlier compaction are folded into the next summary. A retain-none compaction records its own ID as `firstKeptEntryId`, and repeated compaction starts after it. PiG recalculates `tokensBefore` from the rebuilt, context-edited projection before writing the new entry. Omitted raw entries remain stored on disk but do not affect cut selection, summaries, checkpoints, or token estimates.

### Overflow and length recovery ordering

Recovery preserves lifecycle and queue order. The completed attempt remains visible to `turn_end` and `agent_end`; post-run recovery then repairs persisted model context before a fresh retry:

```text
persist final assistant response
→ extension/public turn_end
→ extension/public agent_end
→ append context_edit omissions for the selected attempt
→ for overflow/length: run session_before_compact and append compaction on success
→ start the retry as a fresh run
```

If recovery compaction fails or is cancelled, PiG keeps the omission edits, appends no compaction, and schedules no internal retry. `agent_before_settle` sees the repaired projection after recovery processing. Raw transcript history, exports, and billing totals still retain the omitted attempt.

### What is kept

PiG keeps the most recent `keepRecentTokens` of conversation in full and summarizes what comes before it.

PiG cuts only where a cut is valid. A tool result must follow its tool call, so PiG never cuts between them. Valid cut points are user messages, assistant messages, shell executions (`bashExecution`), branch summaries, and custom messages.

When a single user-message span exceeds `keepRecentTokens`, the cut point lands inside that span at an assistant message (a split turn). PiG generates a history summary for earlier spans (if any) and a turn-prefix summary for the early part of the split span, then merges them.

Preparation advances the kept boundary into a context-invisible suffix only when that suffix contains an omitted assistant attempt and no unomitted context-producing entries. Metadata entries alone and newly appended custom messages do not move the cut. A replacement edit affecting the candidate input or summarized prefix also blocks advancement because the omitted assistant answered the pre-edit input.

### Compacting by hand

Use `/compact [instructions]` to compact now, before the window fills, optionally focusing the summary on a specific topic or decision. This is useful when you finish one task and start another in the same session: the summary keeps the outcome and drops the intermediate steps.

An empty or small session reports `Error: Compaction failed: Nothing to compact (session too small)`. Compaction errors remain in the transcript, with the same one-column padding as other error notices.

Press Escape during a compaction to abort it. When the autocomplete list is open, Escape closes the list and the compaction continues, as in Pi.

While a compaction runs, the line above the editor reads `Compacting context... (escape to cancel)` for the first second, then adds how long it has run and, once the summary streams, its size so far, for example `Compacting context... 1m 12s · ~14k tokens (escape to cancel)`. Pi shows the first form for the whole compaction (D652); the size is an estimate of the streamed text, and in a narrow terminal the elapsed time and the size give way before the cancel hint does. Automatic compaction and overflow recovery show the same suffix.

In RPC mode, `compact` commands of one input batch run one after another. Pi 1.12.0 starts them at the same time, so a Session with enough history gets two overlapping compactions (D147). A Session replacement in the same batch aborts a running compaction, which answers one error and writes no entry (D148).

### What you lose

A summary is smaller than what it replaces. Exact wording, full file contents and individual tool output do not survive it. The session file keeps every entry, so nothing is lost on disk. Only what the model sees is reduced. See [sessions](/docs/latest/sessions).

Start a new session rather than compacting when the next task shares nothing with the last one. A summary of unrelated work costs context and adds no value.

### CompactionEntry structure

A `compaction` entry stores `type`, `id`, `parentId`, `timestamp`, `summary`, `firstKeptEntryId`, and `tokensBefore`, plus optional `usage` (LLM usage for generating the summary, included in session totals), `fromHook` (`true` when provided by an extension), `systemMessage` (prompt and tool checkpoint), and `details` (`{ "readFiles": [...], "modifiedFiles": [...] }` for default compaction, or extension-defined JSON data). See [session file format](/docs/latest/session-format#compaction).

## Summary format

PiG asks the model for a summary with fixed Markdown sections, so that the next model reads the same structure every time:

| Section | Content |
|---|---|
| `## Goal` | What the user wants to achieve. |
| `## Constraints & Preferences` | Requirements and preferences the user stated, or `(none)`. |
| `## Progress` | Three subsections: `### Done`, `### In Progress` and `### Blocked`. |
| `## Key Decisions` | Each decision with a short reason. |
| `## Next Steps` | An ordered list of what comes next. |
| `## Critical Context` | Data and references needed to continue, or `(none)`. |

The instructions tell the model to keep exact file paths, function names and error messages.

When the session already has a compaction, PiG passes the earlier summary to the model in `<previous-summary>` tags. The model updates that summary instead of starting again, so earlier goals and decisions carry forward.

When the cut falls inside one long turn, PiG summarizes the start of that turn separately, with the sections `## Original Request`, `## Progress So Far` and `## Context Needed to Continue`.

PiG leaves thinking blocks out of the conversation it sends for summarization, as Pi 1.12.0 does, so a message with only thinking adds nothing. Pi 1.1.0 sent every thinking block whole, so a long thinking-only response could make the summary request overflow the model ([Pi #9602](https://github.com/earendil-works/pi/issues/9602)).

When the messages to summarize, the summary the request carries, the instructions and the output the request asks for do not together fit the model's context window, PiG splits the messages into chunks that each fit one summary request and summarizes them in order. Each chunk's request carries the previous chunk's summary in `<previous-summary>`. A request is sized by the four-characters-per-token estimate, scaled by the ratio of the provider's real token count to that estimate on the session's latest assistant usage when the session has one; if the provider still rejects a request as too large, PiG splits the rest of the history by the plain estimate. A history that fits is one request, as in Pi. Pi 1.12.0 sends one request that the provider rejects (D167).

PiG then appends the files the summarized part touched, as `<read-files>` and `<modified-files>` lists. A file that was both read and changed appears only under `<modified-files>`. The same two lists are stored as `readFiles` and `modifiedFiles` in the entry's `details`.

The result is a `compaction` entry in the session file with `summary`, `firstKeptEntryId` and `tokensBefore`. See [session file format](/docs/latest/session-format#compaction). When PiG rebuilds the context, the summary becomes a `compactionSummary` message. See [message types](/docs/latest/message-types#compaction-summary).

### Message serialization

Before summarization, messages are serialized to plain text so the model summarizes rather than continuing the conversation:

```text
[User]: What they said
[Assistant]: Response text
[Assistant tool calls]: read(path="foo.ts"); edit(path="bar.ts", ...)
[Tool result]: Output from tool
```

Thinking blocks are omitted. Tool results are truncated to 2000 characters with a truncation marker indicating how many characters were omitted.

## Branch summarization

When you move to another point with `/tree`, PiG asks whether to summarize the branch you leave. Choose `No summary`, `Summarize`, or `Summarize with custom prompt`. Set `branchSummary.skipPrompt` to `true` to skip the question and move without a summary.

### How branch summarization works

1. **Find common ancestor**: Locate the deepest entry shared by the old leaf and the target.
2. **Collect entries**: Walk from the old leaf back to the common ancestor.
3. **Prepare with budget**: Collect file operations across all collected entries, then include messages newest-first up to the token budget.
4. **Generate summary**: Call the model with the structured format (the same sections as a compaction summary, without `## Critical Context`).
5. **Append entry**: Save a `branch_summary` entry at the target position with `fromId` pointing to the abandoned leaf.

```text
         ┌─ B ─ C ─ D (old leaf, summarized)
    A ───┤
         └─ E ─ F ─ [branch_summary of B, C, D] (new leaf)
```

When the provider rejects a branch summary request as too large, PiG retries with the newest half of the entries until the provider accepts it or one message is left. Pi 1.12.0 reports the overflow error (D167).

### Cumulative file tracking

Default compaction and branch summarization track read and modified files cumulatively across tool calls in the summarized messages. Compaction carries file lists from the previous default compaction, and branch summarization carries file lists from default branch summaries within the summarized span. File lists are not carried automatically from extension-generated summaries (`fromHook: true`); extensions manage their own `details` structure.

A `branch_summary` entry stores `type`, `id`, `parentId`, `timestamp`, `summary`, and `fromId`, plus optional `usage`, `fromHook`, and `details` (`readFiles` and `modifiedFiles` for default summaries).

## Custom summarization via extensions

Extensions can observe or replace compaction and branch summaries. The events use the same names as in Pi:

| Event | When | What a handler can return |
|---|---|---|
| `session_before_compact` | Before PiG summarizes. The event has `preparation`, `branchEntries`, `customInstructions`, `reason` and `willRetry`. | `{"cancel": true}` to stop the compaction, or `{"compaction": {...}}` with `summary`, `firstKeptEntryId`, `tokensBefore` and optional `usage` and `details` to use that result without a model call. |
| `session_compact` | After PiG saves the compaction entry. The event has `compactionEntry`, `fromExtension`, `reason` and `willRetry`. | Nothing. |
| `session_compact_failed` | After a compaction fails or is aborted, once the `compaction_end` listeners have returned. The event has `reason`, `errorMessage` (absent when the compaction was aborted), `aborted`, `willRetry` and `fromExtension`. | Nothing. |
| `session_before_tree` | Before `/tree` moves and summarizes (always fires, even if the user chose no summary). The event has `preparation`. | `{"cancel": true}`, a `summary` object with `summary` and optional `usage` and `details`, `customInstructions`, `replaceInstructions`, or a `label`. |
| `session_tree` | After the move. The event has `newLeafId`, `oldLeafId`, `summaryEntry` and `fromExtension`. | Nothing. |

`session_before_compact` receives `preparation` with `messagesToSummarize`, `turnPrefixMessages` (for split turns), `previousSummary`, `fileOps`, `tokensBefore`, `firstKeptEntryId`, and effective `settings` (after applying model overrides). `session_before_tree` receives `preparation` with `targetId`, `oldLeafId`, `commonAncestorId`, `entriesToSummarize`, and `userWantsSummary`.

`reason` is `manual` for `/compact`, `threshold` when the context passed its limit, and `overflow` when the provider rejected a request as too large.

A `session_compact` handler that adds context with `sendMessage({ triggerTurn: false })` during an overflow compaction has its message in the Session before the interrupted turn retries. Pi 1.12.0 defers the message to the end of the run, so the retry runs without it (D138, [Pi #9051](https://github.com/earendil-works/pi/issues/9051)).

See [extensions](/docs/latest/extensions#session-compaction-events) for the extension API.

## Settings

| Key | Default | Meaning |
|---|---|---|
| `compaction.enabled` | `true` | Compact automatically |
| `compaction.reserveTokens` | `16384` | Tokens held back from the window |
| `compaction.keepRecentTokens` | `20000` | Recent conversation kept in full |
| `compaction.modelOverrides` | none | Per-model `reserveTokens` and `keepRecentTokens`, keyed by exact `provider/modelId` |

Set them in `~/.pig/agent/settings.json` or `<project-dir>/.pig/settings.json` (see [settings](/docs/latest/settings)):

```json
{
  "compaction": {
    "enabled": true,
    "reserveTokens": 16384,
    "keepRecentTokens": 20000
  }
}
```

Raise `reserveTokens` if requests still fail as too large. Raise `keepRecentTokens` to keep more recent detail, which compacts more often. Disabling auto-compaction (`"enabled": false`) still allows manual `/compact`.

### Per-model overrides

Use `compaction.modelOverrides` to tune token budgets for individual models:

```json
{
  "compaction": {
    "reserveTokens": 16384,
    "keepRecentTokens": 20000,
    "modelOverrides": {
      "some-provider/big-model": {
        "reserveTokens": 400000
      }
    }
  }
}
```

Keys are exact, case-sensitive `provider/modelId` strings, including any slashes in the model ID. `reserveTokens` and `keepRecentTokens` fall back independently from the model override to the ordinary setting to the built-in default, and must be non-negative safe integers; invalid values produce an error when read, and `enabled` remains global. Global and project settings merge recursively before lookup, so a global model-specific entry beats a project-wide fallback unless the project overrides that model entry too. Resolved values apply to manual compaction, threshold checks, overflow recovery, and `preparation.settings`; branch summarization settings are unaffected.

## Related

- [Settings](/docs/latest/settings) lists every compaction key.
- [Sessions](/docs/latest/sessions) covers what the session file keeps.
- [Slash commands](/docs/latest/slash-commands) lists `/compact`.
