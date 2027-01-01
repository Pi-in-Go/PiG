# Skills

> **Differs from Pi, or easy to get wrong**
> - User skills live in `~/.pig/agent/skills/` or `~/.agents/skills/`. PiG does not scan `~/.pig/skills/` or `~/.pi`.
> - Project skills (`.pig/skills/`, `.agents/skills/`) load only in a trusted project. With `-p` pass `--approve`.

A skill is a block of task-specific instructions and supporting files for a
session. An extension adds a *capability* (a tool, a command); a skill adds
*knowledge*: how to do a particular job well, in your own words, without
writing code. PiG advertises each available skill by name, description, and
path, and the model reads the full instructions only when the task needs them.

Use a skill when a workflow needs more context than a
[prompt template](prompt-templates.md) but does not need a new executable tool:
your commit-message format, how to run this repo's tests, or the steps for
cutting a release.

PiG implements the [Agent Skills specification](https://agentskills.io/specification).
Most invalid fields produce warnings rather than stopping startup.

## Create a skill

A skill is a directory named for the skill containing `SKILL.md` and optional
supporting files:

```text
~/.pig/agent/skills/pdf-tools/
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

- **`name`** — the skill's identifier (defaults to the directory name). Use
  lowercase letters, digits, and hyphens, at most 64 characters, with no
  leading, trailing, or doubled hyphen.
- **`description`** — required. State both what the skill does and when it
  applies. Avoid vague descriptions such as "Helps with PDFs", which do not
  give enough routing information. A skill with no description, or an empty
  one, is left out of the prompt, and the session still starts. Keep it to
  1024 characters or fewer.
- **body** — the instructions. PiG does not put the body in the system prompt;
  the model reads `SKILL.md` when the description matches the task. Use
  relative paths from the skill directory when referring to bundled files; PiG
  tells the model where the skill lives so it can resolve them.

## Understand how skills load

At startup, PiG scans configured skill locations and adds each skill's name,
description, and path to the system prompt. When a task matches, the model
reads `SKILL.md` and follows its instructions, keeping detailed guidance out of
context until needed.

Because a model might not load a relevant skill on its own, use `/skill:name`
to force it. Arguments after `/skill:name` are appended to the loaded
instructions as a user request:

```text
/skill:pdf-tools extract report.pdf
```

Set `disable-model-invocation: true` in frontmatter when a skill should be
available only through its explicit command. The `enableSkillCommands`
[setting](settings.md) controls whether skill commands appear in interactive
command discovery; manually entered `/skill:name` commands still work.

### Load a skill

Explicitly, for one run:

```bash
pig --skill commit
pig --skill ./path/to/skill-dir      # a direct path also works
pig --no-skills --skill commit       # disable discovery, load only explicit skills
```

From a piglet, so it loads every time that agent runs (see
[piglets](piglets.md)):

```yaml
skills:
  - name: commit
    origins: [local:./skills/commit]
  - learn-codebase        # a bare name resolves through the skills dir
```

For a portable Piglet, use ordered typed `origins`, usually a declared
`package:<alias>` member or `local:<relative-path>`. A bare name is convenient
on your machine but depends on a local skill already being installed under the
config tree (`~/.pig/agent/skills/<name>/SKILL.md`).

## Add it to PiG

Beyond explicit `--skill` and piglet entries, PiG discovers skills sitting in
your home directory or a trusted project. Treat discovery as a local
convenience, not as the dependency contract for an agent you hand to someone
else: portable piglets should declare skill origins.

PiG scans:

- `~/.pig/agent/skills/` for user-level skills,
- `~/.agents/skills/` for user-level skills in the Agent Skills location,
- `.agents/skills/` from the working directory through its ancestors, stopping
  at the repository root when one exists,
- `.pig/skills/` in the workspace.

PiG does not scan `~/.pig/skills/`. Directories containing `SKILL.md` are
discovered recursively. PiG also accepts some standalone Markdown skills, but a
directory containing `SKILL.md` is the portable form and should be preferred.
See [Settings](settings.md) and [Packages](packages.md) for additional
locations.

Project locations load only in a trusted project ([project trust](trust.md)).
Project skills can instruct the model to run scripts or modify files; review
unfamiliar skills and their supporting files before granting trust.

A piglet controls whether ambient discovery runs, so a locked-down agent picks
up nothing it did not declare:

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

Names use lowercase letters, numbers, and hyphens, with no leading, trailing,
or consecutive hyphens. They can contain at most 64 characters; descriptions
can contain at most 1024.

PiG neither requires nor warns when the declared `name` differs from the parent
directory. Other Agent Skills implementations may enforce that requirement, so
matching names remain the portable choice.

Malformed `SKILL.md` files and declared skills without descriptions are not
loaded. Name collisions keep the first discovered skill and produce a
`[Skill warnings]` warning.

## Validate and share a skill

Run PiG from a location where the skill is discoverable, then inspect startup
diagnostics and test `/skill:name`. Run `/reload` after editing a skill during
an active session.

Skills travel the same way as every other resource: bundle one or more skills
in a [package](packages.md) and `pig install` it, or publish it through npm or
git. Keep environment setup inside the skill and declare any required runtime
dependencies in the package.

For examples, see the
[Anthropic skills collection](https://github.com/anthropics/skills) and
[Pi skills collection](https://github.com/badlogic/pi-skills).

## See also

- [concepts](concepts.md) — where skills sit among resources, packages, and piglets.
- [piglets](piglets.md) — declaring a skill set as part of an agent, with discovery toggles.
- [packages](packages.md) — sharing and installing skills.
