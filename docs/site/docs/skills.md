# Skills

A skill is a block of task-specific instructions you load into a session. An extension adds a *capability* (a tool, a command); a skill adds *knowledge*: how to do a particular job well, in your own words, without writing code. PiG tells the model which skills exist, and the model reads a skill's instructions when the task matches it. You can also load one yourself with `/skill:<name>`.

Use a skill when the thing you want to reuse is a procedure or a convention, not a new tool: your commit-message format, how to run this repo's tests, the steps for cutting a release. Skills can bundle scripts, references, and assets alongside their instructions.

PiG implements the [Agent Skills specification](https://agentskills.io/specification). Most invalid fields produce warnings rather than stopping startup.

## Create a skill

A skill is a directory containing `SKILL.md`, optionally with supporting files:

```text
pdf-tools/
├── SKILL.md
├── scripts/
│   └── extract.sh
├── references/
│   └── formats.md
└── assets/
    └── template.json
```

Start `SKILL.md` with YAML frontmatter followed by direct instructions:

```markdown
---
name: pdf-tools
description: Extract text and tables from PDF files. Use when reading, converting, or inspecting PDFs.
---

# PDF tools

Read `references/formats.md` before converting a document. Run scripts relative to this skill directory.
```

The description determines when the model considers loading the skill. State both what the skill does and when it applies; avoid vague descriptions such as "Helps with PDFs."

Use relative paths from the skill directory when referring to bundled files. PiG tells the model where the skill lives so it can resolve those paths.

### What a skill is on disk

A minimal skill is a directory named for the skill containing `SKILL.md`:

```text
~/.pig/agent/skills/commit/SKILL.md
```

```markdown
---
name: commit
description: Write a commit message in this repo's format.
---

Write commits as `type(scope): summary`. Keep the summary under 72 chars.
Explain *why* in the body, not what. Never mention tooling.
```

- **`name`** - the skill's identifier (defaults to the directory name).
- **`description`** - a one-line routing summary.
- **body** - the instructions. PiG does not put the body in the system prompt. It lists each skill's name, description and file location there, and the model opens the file with its `read` tool when it needs the body. When the `read` tool is not available to the model, the hint names no tool. `/skill:<name>` puts the body in your message (see [Worked example](#worked-example)).

## Understand how skills load

At startup, PiG scans configured skill locations and adds each skill's name, description, and path to the system prompt, without adding the full instructions.

When a task matches, the model reads `SKILL.md` and follows its instructions, keeping detailed guidance out of context until needed. A model might miss a relevant skill, so use `/skill:<name>` when you want to force it. Arguments after `/skill:<name>` are appended to the loaded instructions as a user request:

```text
/skill:pdf-tools extract report.pdf
```

Set `disable-model-invocation: true` in the frontmatter when a skill should be available only through its `/skill:<name>` command; the skill then stays out of the system prompt list. The `enableSkillCommands` [setting](/docs/latest/settings) controls whether skill commands appear in interactive command discovery; manually entered `/skill:<name>` commands still work.

### Load a skill

Explicitly, for one run:

```bash
pig --skill commit
pig --skill ./path/to/skill-dir      # a direct path also works
```

From a piglet, so it loads every time that agent runs (see [piglets](/docs/latest/piglets)):

```yaml
skills:
  - name: commit
    origins: [local:./skills/commit]
```

Every skill entry in a Piglet needs `origins`, usually a declared `package:<alias>` member or `local:<relative-path>`. A bare name has no origin, and `pig piglet validate` rejects it with `FAIL: skill "commit": no origin specified` (`coding/piglet/origins.go:262`).

## Add it to PiG

Place the skill in your user or project skills directory. Directories containing `SKILL.md` are discovered recursively.

PiG also supports the Agent Skills locations `~/.agents/skills/` and `.agents/skills/`. Project `.agents/skills/` directories are discovered from the working directory through its ancestors, stopping at the repository root when one exists, or the filesystem root outside a repository.

PiG accepts standalone Markdown skills at the root of a skill directory, but a directory containing `SKILL.md` is the portable form and should be preferred. See [Settings](/docs/latest/settings) and [Packages](/docs/latest/packages) for additional locations.

Project skills can instruct the model to run scripts or modify files. Review unfamiliar skills and their supporting files before granting project trust ([Security](/docs/latest/security)).

### Discovery

Beyond explicit `--skill` and Piglet entries, PiG can discover Skills already present in a project or your home directory. Treat discovery as a local convenience, not as the dependency contract for an agent you hand to someone else. Portable Piglets declare Skill origins.

PiG scans:

- `~/.pig/agent/skills/` for your own skills,
- `~/.agents/skills/` for user-level skills shared with other agents,
- `.agents/skills/` at each directory from the workspace up to the repository root, or the filesystem root outside a repository,
- `.pig/skills/` in the workspace.

`~/.pig/skills/` (without `agent`) is not scanned. A skill there is silently ignored. Project skills load only after you trust the project ([Security](/docs/latest/security)).

The `skills` setting adds files and directories and filters discovered skills ([Settings](/docs/latest/settings)). A leading `~` expands to your home directory in plain entries and in `!`, `+`, `-` and wildcard entries, for example `"!~/claude-backup/skills/pdf"`, as in Pi 1.12.0. Pi 1.1.0 matched such a pattern against the literal text, so it matched nothing (Pi #10765).

A piglet controls whether this scan runs, so a locked-down agent picks up nothing it did not declare:

```yaml
discovery:
  skills: [workspace]  # project Package/convention skills only
```

## Write portable frontmatter

The Agent Skills specification defines these fields:

| Field | Purpose |
|---|---|
| `name` | Command and display name |
| `description` | Routing description shown to the model |
| `license` | License name or bundled license file |
| `compatibility` | Environment requirements |
| `metadata` | Additional key-value metadata |
| `allowed-tools` | Experimental pre-approved tool list (parsed but ignored by PiG) |
| `disable-model-invocation` | Hide the skill from automatic model selection |

Names use lowercase letters, numbers, and hyphens, with no leading, trailing, or consecutive hyphens. They can contain at most 64 characters; descriptions can contain at most 1024.

PiG neither requires nor warns when the declared name differs from the parent directory. Other Agent Skills implementations may enforce that requirement, so matching names remain the portable choice.

Malformed `SKILL.md` files and declared skills without descriptions are not loaded. Name collisions keep the first discovered skill and produce a warning.

## Worked example

Create the skill from the format above:

```bash
mkdir -p ~/.pig/agent/skills/commit
cat > ~/.pig/agent/skills/commit/SKILL.md <<'EOF'
---
name: commit
description: Write a commit message in this repo's format.
---

Write commits as `type(scope): summary`. Keep the summary under 72 chars.
Explain *why* in the body, not what. Never mention tooling.
EOF
```

Start PiG and type `/skill:`. The list shows each skill with its scope: `[u]` for your own, `[p]` for the project's. Checked on PiG, with two project skills and two user skills:

```text
→ skill:cat     [p] Skill cat.
  skill:dog     [p] Skill dog.
  skill:commit  [u] Write a commit message in this repo's format.
  skill:amy     [u] Skill amy.
```

Type `/skill:commit write one for my change` and press `Enter`. PiG sends the skill's body with your words. The model receives this message (checked in the provider request):

```text
<skill name="commit" location="/home/you/.pig/agent/skills/commit/SKILL.md">
References are relative to /home/you/.pig/agent/skills/commit.

Write commits as `type(scope): summary`. Keep the summary under 72 chars.
Explain *why* in the body, not what. Never mention tooling.
</skill>

write one for my change
```

Without the `/skill:` prefix, the model still knows the skill exists, because the system prompt carries this block, and it can read the file when your request matches the description:

```text
<available_skills>
  <skill>
    <name>commit</name>
    <description>Write a commit message in this repo&apos;s format.</description>
    <location>/home/you/.pig/agent/skills/commit/SKILL.md</location>
  </skill>
</available_skills>
```

`--no-skills` leaves the block out and removes the `/skill:` commands. `enableSkillCommands: false` hides `/skill:` commands from interactive command discovery while manually entered `/skill:<name>` commands still work ([Settings](/docs/latest/settings)).

## Validate and share a skill

Run PiG from a location where the skill is discoverable, then inspect the startup diagnostics and `/skill:<name>` command. Run `/reload` after editing a skill during an active session.

### Share a skill

Use a [Package](/docs/latest/packages) to distribute one or more skills through npm or git, or publish them to a marketplace. Keep environment setup inside the skill and declare any required runtime dependencies in the Package. A Package can carry skills alongside extensions, prompts, and themes.

For examples, see the [Anthropic skills collection](https://github.com/anthropics/skills) and [Pi skills collection](https://github.com/badlogic/pi-skills).

## See also

- [concepts](/docs/latest/concepts) - where skills sit among resources, packages, and piglets.
- [piglets](/docs/latest/piglets) - declaring a skill set as part of an agent, with discovery toggles.
- [packages](/docs/latest/packages) - sharing and installing skills.
- [upstream Pi's skills documentation](https://pi.dev/docs/latest/skills) - the reference implementation's skill format and locations.
