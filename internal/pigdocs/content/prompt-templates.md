> PiG can create prompt templates. Ask it to build one for your workflow.

# Prompt Templates

Prompt templates turn Markdown files into reusable `/` commands. Use one when
you want to reuse the same prompt without adding executable behavior or a
larger set of supporting instructions.

A template can accept arguments and appear in command completion. PiG can load
templates from personal configuration, project configuration, an explicit path,
or a [Package](packages.md). Project configuration loads only after
[project trust](trust.md) is granted.

## Create a template

Create `~/.pig/agent/prompts/review.md`:

```markdown
---
description: Review staged git changes
argument-hint: "[focus]"
---
Review the staged changes (`git diff --cached`). Focus on ${1:-correctness, security, and error handling}.
```

- The filename becomes the command name, so `review.md` becomes `/review`.
- `description` is optional and appears in command completion. If omitted, PiG
  uses the first non-empty line.
- `argument-hint` is optional. When set, it is displayed before the description
  in the autocomplete dropdown. Use `<angle brackets>` for required arguments
  and `[square brackets]` for optional ones.

Run `/reload` after adding or changing a template in an active session.

### Argument Hints

```markdown
---
description: Review PRs from URLs with structured issue and code analysis
argument-hint: "<PR-URL>"
---
```

This renders in the autocomplete dropdown as:

```text
→ pr   <PR-URL>      : Review PRs from URLs with structured issue and code analysis
  is   <issue>       : Analyze GitHub issues (bugs or feature requests)
  wr   [instructions]: Finish the current task end-to-end
  cl  : Audit changelog entries before release
```

## Use a template

Type `/` followed by the template name in the editor. Autocomplete shows
available templates with descriptions.

```text
/review                           # Expands review.md
/component Button                 # Expands with argument
/component Button "click handler" # Multiple arguments
```

PiG expands the template before the resulting text enters the agent. Extensions
receive the raw input first through the `input` event unless an extension
command with the same name handles it.

### Arguments

Templates support positional arguments, defaults, and simple slicing:

| Syntax | Result |
|---|---|
| `$1`, `$2`, … | One positional argument |
| `$@` or `$ARGUMENTS` | All arguments joined with spaces |
| `${1:-default}` | First argument when present/non-empty, otherwise `default` |
| `${@:-default}` or `${ARGUMENTS:-default}` | All arguments when present/non-empty, otherwise `default` |
| `${@:N}` | Arguments starting at 1-indexed position `N` |
| `${@:N:L}` | `L` arguments starting at position `N` |

Arguments follow shell-like quoting, so `/review "API compatibility"` supplies
one argument containing a space. A quote only starts quoting at the beginning
of an argument, so apostrophes inside words such as `doesn't` stay as text, and
a quote with no closing match is kept as text. Inside a quoted argument, a
backslash before the same quote character keeps it as text, so
`/review "the \"fast\" path"` supplies `the "fast" path`; other backslashes are
kept as typed.

Example:

```markdown
---
description: Create a component
---
Create a React component named $1 with features: $@
```

Default values are useful for optional arguments:

```markdown
Summarize the current state in ${1:-7} bullet points.
```

Usage: `/component Button "onClick handler" "disabled support"`

## Add it to PiG

### Locations

PiG loads prompt templates from:

- Global: `~/.pig/agent/prompts/*.md`
- Project: `.pig/prompts/*.md` (only after the project is trusted)
- Packages: `prompts/` directories or `pi.prompts` entries in `package.json`
- Settings: `prompts` array with files or directories
- CLI: `--prompt-template <path>` (repeatable)

Disable discovery with `--no-prompt-templates`.

### Loading Rules

- Conventional prompt directories (`prompts/`) load direct `.md` children only
  (non-recursive).
- Settings and packages can select nested Markdown files; a package manifest
  can narrow discovery with explicit paths and globs. See
  [Settings](settings.md) and [Packages](packages.md).
- Project templates become commands in the editor after trust is granted.
  Review their content before trusting an unfamiliar project. See
  [Project Trust](trust.md) and [Security](security.md).
