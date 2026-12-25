# HuntRoom

HuntRoom is a command-line tool that helps bug bounty hunters and authorized security researchers organize targets in Telegram. With one command it creates a private Telegram forum supergroup, creates your standard topics inside it, files the group into a chosen chat folder, and optionally invites and promotes your bot as an administrator.

HuntRoom records each room's Bot API `chat_id` and topic IDs locally so your own bot or AI agent can post directly into the right topic.

> **Important:** Always wrap room names in quotes when running CLI commands—especially when a name contains `&`, spaces, or other shell special characters (for example, `huntroom new "AT&T"` or `huntroom new "Acme Corp"`). It is recommended to quote the room name every time: `huntroom new "acme"`.

---

## Features

- Creates private Telegram forum supergroups (`megagroup=true`, `forum=true`) via MTProto as your **user** account (bots cannot create groups or manage folders).
- Creates your configured topics in order and records each topic's `message_thread_id`.
- Files new rooms into an existing normal or shared folder, or creates a new folder automatically once the first room exists.
- Optionally invites your bot and promotes it with either full supergroup admin rights or minimal (`manage_topics` + `pin_messages`) rights—**without** ever asking for or storing your bot token.
- Snapshots each room's topics, folder, bot, and rights at creation time so `huntroom resume` safely finishes interrupted rooms without duplicating topics or drifting to later config changes.
- Works non-interactively once set up (`new`, `list`, `resume`) for scripts and AI agents.
- Keeps local data private (`0700` directory, `0600` files) with atomic JSON writes and exclusive file locking.
- Zero telemetry. Network connections go only to Telegram.

---

## Prerequisites

- **Go 1.27 or newer** (to install from source).
- A **Telegram user account**.
- Telegram API credentials (`api_id` and `api_hash`) from <https://my.telegram.org/apps>.
- *(Optional)* A Telegram bot username (or numeric ID from an existing dialog) with group joining enabled via `/setjoingroups` in `@BotFather`.

---

## Installation

Once the repository is published:

```sh
go install github.com/micho0x/huntroom/cmd/huntroom@latest
```

To build from a local checkout:

```sh
git clone https://github.com/micho0x/huntroom.git
cd huntroom
go build ./cmd/huntroom
```

The resulting executable is `huntroom`.

---

## Quick Start

1. **Run setup:**

   ```sh
   huntroom setup
   ```

   Enter your `api_id` and `api_hash`, sign in with your phone number, login code, and 2FA password (if enabled), optionally select your bot, pick or name a folder, and confirm or customize your default topics.

2. **Create a room for a target:**

   ```sh
   huntroom new "acme"
   ```

3. **Inspect recorded room and topic IDs (offline):**

   ```sh
   huntroom list --json
   ```

---

## Setup Wizard

Running `huntroom setup` (or running `huntroom` before setup is complete) walks through these steps:

1. **API credentials** — Prompts for `api_id` (positive integer) and `api_hash` (32 hexadecimal characters) from <https://my.telegram.org/apps>.
2. **Telegram login** — Skipped if a valid session already exists. Uses MTProto as your user account and refuses to sign up a new account. Sensitive prompts (`api_hash`, phone number, login code, and 2FA password) do not echo input. The session appears under Telegram **Settings → Devices** as `HuntRoom`.
3. **Bot (optional)** — Accepts a bot `@username` or a numeric ID present in your dialogs (no bot token is requested). If `bot_nochats` is set, HuntRoom warns you to enable `/setjoingroups` in `@BotFather` and lets you retry or skip.
4. **Folder** — Fetches your folders from Telegram (ignoring **All chats** and labeling shared folders as `(shared)`), with **Create a new folder** always last. New folder titles can be up to 12 characters (default `HuntRoom`). Because Telegram rejects empty folders (`FILTER_INCLUDE_EMPTY`), a new folder is saved with ID `0` and created automatically when your first room is added.
5. **Default topics** — Displays the default list:
   - `Leads`
   - `Alerts`
   - `Notes`
   - `Findings`
   - `Recon`
   - `Scope&Policy`

   Accept them or enter your own and customize them in the topic editor (`[e]` Edit, `[a]` Add, `[d]` Delete, `[c]` Confirm). Topic names are trimmed, 1–128 characters, unique ignoring case, and cannot be `General` (reserved by Telegram).
6. **Summary & save** — Saves `config.json` only after every step completes. If you abort or hit an error while re-running `huntroom setup`, your previously completed configuration stays intact.

---

## Commands

| Command | Description |
| --- | --- |
| `huntroom` | Run setup if incomplete; otherwise open the numbered menu (New room, Edit topics, Change folder, List rooms, Help, Exit). |
| `huntroom setup` | Run or re-run the setup wizard. Existing values are offered as defaults. |
| `huntroom new ["name"] [--force]` | Create a private forum room. Prompts for the name if omitted. `--force` permits replacing an existing complete room record without prompting (it never deletes the old Telegram group). |
| `huntroom topics` / `huntroom -ct` | Edit default topics for future rooms, then optionally change the folder for future rooms. Existing rooms are never modified or moved. |
| `huntroom folder` | Change the folder used for future rooms. Existing rooms are not moved. |
| `huntroom list` | List recorded rooms (works offline). |
| `huntroom list --json` | Print the machine-readable room and topic ID map as JSON to stdout (works offline). |
| `huntroom resume ["name"]` | Finish one incomplete room, or all incomplete rooms when no name is given. |
| `huntroom logout` | Log out on Telegram and remove the local `session.json`. If interrupted with Ctrl+C before logout finishes, `session.json` is kept so you can retry. |
| `huntroom -h`, `huntroom --help`, `huntroom -help` | Show help and usage examples. |

### Quoting room names (important)

If a room name contains `&` or any other shell special character—such as spaces, parentheses, `;`, `|`, `*`, or `?`—you **must** wrap it in double quotes (`"..."`) so your shell does not interpret the characters or split the name into multiple arguments. **It is recommended to quote room names every time**, even for simple names:

```sh
huntroom new "acme"
huntroom new "AT&T"
huntroom new "Acme Corp (Prod)"
huntroom resume "AT&T"
```

Without quotes, a command like `huntroom new AT&T` is split by the shell into `huntroom new AT` (backgrounded) followed by a separate command `T`.

*(If a name itself contains `$`, backticks, `\`, or `"`, use single quotes `'...'` or escape those characters. Room names are trimmed and must be 1–128 characters. If you omit the name and enter it at the interactive `Room name:` prompt, quotes are not needed.)*

### Non-interactive usage & exit codes

Once setup is complete, `huntroom new "<name>"`, `huntroom list [--json]`, and `huntroom resume ["<name>"]` work without a terminal (suitable for scripts and AI agents), as long as no interactive choice is needed (such as confirming replacement of an existing complete room without `--force`, or picking a fallback folder when a folder is full).

| Exit code | Meaning |
| --- | --- |
| `0` | Success (or clean cancellation via Ctrl+C / EOF). |
| `1` | Error (invalid input, missing setup, missing terminal when input is required, corrupted/empty JSON, or failure before the initial room record was saved). |
| `2` | Room was created on Telegram, but one or more steps remain pending. Run the printed `huntroom resume "<name>"` command to continue. |

---

## Using Recorded IDs

`huntroom list --json` writes only this structure to stdout:

```json
{
  "acme": {
    "chat_id": -1001234567890,
    "status": "complete",
    "topics": {
      "Leads": 3,
      "Alerts": 5,
      "Notes": 7,
      "Findings": 9,
      "Recon": 11,
      "Scope&Policy": 13
    }
  }
}
```

- `chat_id` uses Telegram's Bot API supergroup formula: `-(1000000000000 + channel_id)`.
- Pass the room's `chat_id` and the topic ID as `message_thread_id` when calling the Bot API `sendMessage` method (or leave out `message_thread_id` to post to the built-in `General` topic):

```sh
curl -sS "https://api.telegram.org/bot<BOT_TOKEN>/sendMessage" \
  -H "Content-Type: application/json" \
  -d '{
    "chat_id": -1001234567890,
    "message_thread_id": 9,
    "text": "New finding logged for acme"
  }'
```

HuntRoom itself never sends or reads messages and never requires your bot token.

---

## Configuration & Local Data

HuntRoom stores all local state in `$HUNTROOM_HOME` when set, or in `os.UserConfigDir()/huntroom` otherwise (typically `~/.config/huntroom` on Linux, `~/Library/Application Support/huntroom` on macOS, and `%AppData%\huntroom` on Windows).

- Directory permissions: `0700`
- File permissions: `0600` (atomic temp-file write + rename + fsync, protected by an exclusive file lock)

| File | Purpose |
| --- | --- |
| `config.json` | Schema version, `setup_complete`, `api_id`, `api_hash`, `bot` (or `null`), `bot_rights`, `folder`, and `default_topics`. |
| `rooms.json` | Recorded rooms: name, `channel_id`, `access_hash`, `chat_id`, creation-time snapshot (`folder`, `bot`, `bot_rights`, `topic_snapshot`), topic name → ID map, completed steps, status, and timestamp. |
| `session.json` | Authenticated MTProto user session. |
| `huntroom.lock` | Exclusive lock file held while HuntRoom accesses session or data files. |

### Bot permissions (`bot_rights`)

- **`"full"`** *(default)*: Grants supergroup admin rights (`change_info`, `delete_messages`, `ban_users`, `invite_users`, `pin_messages`, `add_admins`, `manage_call`, `other`, `manage_topics`, `manage_ranks`, `manage_welcome_messages`, `manage_linked_peers`), with `anonymous` left off and channel-only/story rights omitted.
- **`"minimal"`**: Grants only `manage_topics` and `pin_messages`.

To switch to minimal rights for new rooms, set `"bot_rights": "minimal"` in `config.json`. Existing rooms are not modified.

---

## Troubleshooting & Rate Limits

HuntRoom uses `floodwait.NewSimpleWaiter()` (up to 3 retries, max 60s wait per attempt) plus a modest rate limiter. If Telegram requires a longer wait, HuntRoom prints the wait duration, preserves room state, and exits cleanly.

| Telegram error | What HuntRoom does |
| --- | --- |
| `FLOOD_WAIT_X` / `FLOOD_PREMIUM_WAIT_X` | Retries waits up to 60s (max 3 retries); for longer waits, prints the duration, keeps pending state, and exits. |
| `FRESH_CHANGE_ADMINS_FORBIDDEN` | Keeps the bot promotion step pending and tells you to run `huntroom resume` later. |
| `BOT_GROUPS_BLOCKED` | Tells you to enable `/setjoingroups` in `@BotFather`, then run `huntroom resume`. |
| `USER_RESTRICTED` | Stops and warns that the account is restricted for spam. |
| `CHANNELS_TOO_MUCH` | Stops and reports that the account has reached its group limit. |
| `AUTH_KEY_UNREGISTERED` / `SESSION_REVOKED` | Removes the dead local session file (when removable) and prompts you to run `huntroom setup` again. |
| Folder full (`100` free / `200` Premium) or folder limit reached | Explains why and lets you pick another folder interactively; without a terminal, leaves the folder step pending. |

Folder and bot steps are independent: a failure in one never skips the other, and HuntRoom never deletes a created Telegram group automatically.

---

## Security & Responsible Use

- **Not end-to-end encrypted:** Telegram forum groups are cloud chats, not E2EE. Do not store target users' personal data or real credentials in them.
- **Program rules apply:** Always follow each program's rules, scope, and data-handling requirements when using HuntRoom.
- **User-account automation risk:** Automating a Telegram user account via MTProto carries a risk of rate limits, temporary restrictions, or bans. Use HuntRoom responsibly and stop immediately if Telegram restricts your account.
- **Bot token blast radius:** With the default `"full"` rights, a leaked bot token exposes every room the bot is in with broad admin permissions. Protect your bot token and consider setting `"bot_rights": "minimal"` in `config.json`.
- **Protect local data:** `session.json` grants full access to your Telegram account. Treat `session.json`, `config.json`, and `rooms.json` as secrets—never print, share, or commit them (they are listed in `.gitignore`).
- **No telemetry:** HuntRoom makes network connections only to Telegram.

---

## Development & Testing

Automated tests use fakes and never contact Telegram or use a real account:

```sh
gofmt -l .
go vet ./...
go test -race ./...
go build ./...
```

### Manual account test checklist

To verify end-to-end against a Telegram account you control:

1. Set `HUNTROOM_HOME` to a disposable private directory and run `huntroom setup`.
2. Confirm the login appears under Telegram **Settings → Devices** as `HuntRoom`.
3. Choose a test bot with `/setjoingroups` enabled (or skip the bot), select or create a folder, and configure topics.
4. Run `huntroom new "huntroom-test"`; confirm the private forum, topics, folder placement, and bot admin rights in Telegram (especially all full-admin flags if using `"full"`).
5. Run `huntroom list --json` and post a test message using your own bot's `sendMessage` with the recorded `chat_id` and `message_thread_id`.
6. Test `huntroom new "AT&T"` (quoted) to verify names with `&` work cleanly.
7. Test `huntroom topics`, `huntroom folder`, and `huntroom -ct`; confirm they affect future rooms only.
8. Interrupt a disposable room creation if practical, then run `huntroom resume` and confirm existing topics are reused without duplicates.
9. Run `huntroom logout` and confirm `session.json` is removed.

Never use real target credentials or personal data during testing.

---

## Out of Scope

HuntRoom intentionally does **not** send or read Telegram messages, handle bot tokens, move or edit existing rooms, invite human users, perform bulk room creation, or provide a web/GUI interface.
