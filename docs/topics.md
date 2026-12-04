# Topics

Topics provide project-local, human-readable long-term memory in `.topics/`, where topic folders hold the ground truth and sessions act as ephemeral working buffers.

## Directory Layout

Topics live under `.topics/` in the project working directory and can be nested arbitrarily. Any folder containing `topic.md` is discovered as a topic. Dotfiles and dotdirs (such as `.git/` or `.jj/`) are ignored so `.topics/` can optionally be managed as its own independent VCS repository.

```text
.topics/
  sessions-and-memory/
    topic.md          # durable knowledge: goals, decisions, open questions
    state.md          # fast-changing handoff + active session ID while unflushed
    notes/
      ux.md           # on-demand deep dives and verbatim artifacts
```

Each file uses Markdown with YAML frontmatter:

- **`topic.md`**: `title`, `status` (`active` or `closed`), `mode` (`auto` or `manual`), `created`, `updated`, `branch`, `rev`, `tags`. Text between the frontmatter and the first `## ` heading serves as the summary preamble shown in the TUI banner.
- **`state.md`**: `updated`, `branch`, `rev`, and `session` (only present while the current session has unflushed turns for crash/interruption recovery).
- **`notes/*.md`**: `title`, `updated`, `summary`. Only the frontmatter `title`/`summary` is injected into the prompt as a compact manifest; the full note is read on demand via `topic_read_note`.

VCS provenance (`branch` and `rev`) is always read from the **parent project repository** (preferring `jj` when `.jj/` exists, falling back to `git`), never from `.topics/` itself.

## CLI Startup

- `zot` — starts with topic mode **off** (ephemeral unscoped session).
- `zot -c` / `zot --continue` — opens the most recently updated topic in `.topics/` (by `updated` timestamp, falling back to file mtime) and resumes its unflushed `session` buffer if present. If `.topics/` does not exist or has no topics, `-c` falls back to continuing the most recent raw session.
- `zot --topic <path>` — opens the specified topic directly (exact path or unambiguous substring match).

## Interactive Commands

| Command | Behavior |
|---|---|
| `/topic` | Open the interactive topic picker dialog (live filter, mode/status badges, timestamps) |
| `/topic <path>` | Switch to a topic (supports slash autocomplete and unambiguous substring match) |
| `/topic new <path> [title]` | Scaffold a new topic folder (`topic.md` + `state.md`) and activate it with a fresh session |
| `/topic capture <path> [title]` | Scaffold a new topic and attach the current unscoped session to it in place (no LLM call or screen clear) |
| `/topic off` | Disable topic machinery and start an ephemeral unscoped session |
| `/topic mode [auto\|manual]` | Show or change the active topic's update mode (persisted in `topic.md`) |
| `/topic save` | Relay the current session into the topic, reset the session buffer, clear `session:` in `state.md`, clear the TUI, and print the updated summary card |
| `/topic show` | Reload and display the active topic's summary card |
| `/topic edit [state]` | Print the full path to `topic.md` (or `state.md`) for editing |

## Update Modes

Each topic stores `mode: auto` or `mode: manual` in `topic.md`:

- **`auto` (default on `/topic new`)**:
  - During a session, the agent can quietly update `state.md`, `topic.md`, and `notes/*.md` via built-in topic tools (`topic_read_note`, `topic_update_state`, `topic_update`, `topic_write_note`).
  - When the auto-compaction threshold is reached, zot automatically relays unflushed turns into the topic and resets the session buffer instead of running generic transcript compaction. Switching topics, `/topic off`, and exiting leave the unflushed session intact so resuming the topic picks up right where you left off (use `/topic save` to flush and reset on demand).
  - If a relay fails or is cancelled, `state.md` keeps its `session:` link and the buffer is left intact so no work is lost.
- **`manual`**:
  - Nothing in `.topics/` is modified automatically. The agent only writes when you explicitly ask or when you run `/topic save`.

## Interaction with `--no-tools`

Like extension tools, active topic tools (`topic_read_note`, `topic_update_state`, `topic_update`, `topic_write_note`) and `/topic save` remain available when zot is launched with `--no-tools` (which disables built-in workspace tools, built-in MCP, and server tools). Use `/topic off` to disable topic tools and topic context for a session.
