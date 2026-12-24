# HuntRoom

HuntRoom is a command-line tool for creating and organizing private Telegram forum groups for authorized security research. It records each room's Bot API chat ID and topic IDs so your own bot or AI agent can post to the right topic.

## Install

Once the repository is published:

```sh
go install github.com/micho0x/huntroom/cmd/huntroom@latest
```

The installed executable is `huntroom`.

## Setup

Run:

```sh
huntroom setup
```

Get an `api_id` and `api_hash` at <https://my.telegram.org/apps>. HuntRoom signs in as your Telegram **user** with MTProto. It does not use a bot token. Login phone number, code, and 2FA password are requested only when needed; sensitive prompts do not echo input. HuntRoom refuses to sign up a new Telegram account.

Setup lets you optionally select a bot, choose a folder for new rooms, and set default topics. A new empty folder is deferred until the first room is created because Telegram rejects empty folders.

Local data is stored in `$HUNTROOM_HOME` when set, or in `os.UserConfigDir()/huntroom`. The directory is private (`0700`) and JSON/session files are private (`0600`). `config.json`, `rooms.json`, and `session.json` are local account data and must never be committed.

## Commands

| Command | Description |
| --- | --- |
| `huntroom` | Run setup if needed; otherwise open the numbered menu. |
| `huntroom setup` | Run or rerun setup. |
| `huntroom new [name] [--force]` | Create a room. If `name` is omitted, prompt for it. `--force` permits replacing an existing room record; it never deletes the old Telegram group. |
| `huntroom topics` / `huntroom -ct` | Edit default topics, then optionally change the folder for future rooms. |
| `huntroom folder` | Change the folder used for future rooms. Existing rooms are not moved. |
| `huntroom list` | List locally recorded rooms; works offline. |
| `huntroom list --json` | Emit the room map and topic IDs as JSON on stdout. |
| `huntroom resume [name]` | Finish an incomplete room, or all incomplete rooms when no name is given. |
| `huntroom logout` | Log out and remove the local Telegram session file. |
| `huntroom -h`, `huntroom --help`, `huntroom -help` | Show help. |

Once setup is complete, `new <name>`, `list`, and `resume` can run without a terminal as long as they do not need interactive input. Setup, editing topics, choosing another folder, and confirming a replacement require a terminal.

A room created with incomplete steps remains recorded along with the folder, bot, and topic snapshot configured when it was created. HuntRoom does not delete groups automatically. The command exits with status `2` if it created a room but still has pending work; run the printed `huntroom resume <name>` command to continue.

## Using recorded IDs

`huntroom list --json` returns data like:

```json
{
  "acme": {
    "chat_id": -1001234567890,
    "status": "complete",
    "topics": {"Leads": 3, "Alerts": 5, "Findings": 9}
  }
}
```

Your bot can use the Telegram Bot API `sendMessage` method with the room's `chat_id` and the topic ID as `message_thread_id`. HuntRoom itself does not send or read messages and never needs the bot token.

## Security and responsible use

- Telegram groups are **not end-to-end encrypted**. Do not store target users' personal data or real credentials in them.
- Follow each program's rules and scope. These rules apply to your use of HuntRoom too.
- Automating a Telegram user account carries a risk of account limits or bans. Use it responsibly and stop if Telegram restricts the account.
- A full-admin bot can manage topics and has broad group permissions. If its token leaks, every room the bot is in may be exposed. The default is full rights; to use only `manage_topics` and `pin_messages`, set `bot_rights` to `"minimal"` in `config.json`. Protect the bot token.
- The Telegram session file gives full access to your Telegram account. Protect it like a password; never print, share, or commit it.
- HuntRoom has no telemetry and makes network connections only to Telegram.

## Manual account test checklist

Automated tests use fakes and do not contact Telegram. To manually validate on an account you control:

1. Set `HUNTROOM_HOME` to a disposable private directory and run `huntroom setup`.
2. Verify the login appears under Telegram **Settings → Devices** with device model `HuntRoom`.
3. Choose a test bot with group access enabled, or skip the bot, then select or create a folder and configure topics.
4. Run `huntroom new huntroom-test`; confirm the private forum, topics, folder placement, and bot admin permissions in Telegram.
5. Run `huntroom list --json`; use the returned `chat_id` and topic ID with your own bot's `sendMessage` and `message_thread_id` in a test room.
6. Test `huntroom topics`, `huntroom folder`, and `huntroom -ct`; confirm these only affect future rooms.
7. Interrupt a disposable room creation if practical, then run `huntroom resume` and confirm existing topics are reused rather than duplicated.
8. Run `huntroom logout` and verify the local session file is removed.

Never use real target credentials or personal data for this test.
