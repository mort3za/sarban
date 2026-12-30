# Development

Notes for people who want to change Claude Deck. The guide for users is in the [README](../README.md).

## Build

```bash
go test ./...
./build.sh
cp -R "build/Claude Deck.app" /Applications/
```

It needs Go and the Xcode command line tools.

## Telegram

1. Make a new bot with @BotFather.
2. In Settings, turn on Telegram, save the token, click "Find my ID" and send the bot a message.

"Answer Claude with buttons" adds one `PermissionRequest` hook to `~/.claude/settings.json`. Claude Code then runs `claude-deck hook`, which gives the question to the app. The dialog in VS Code or Paseo still works, and the first answer counts. When you turn this off, the app removes the hook. A copy of the first version of the file is in `~/Library/Application Support/claude-deck`.

The token is in the macOS keychain. Only taps from your private chat count.

## Files

| File | Content |
| --- | --- |
| `sessions.go` | Reads the chats from `~/.claude` |
| `paseo.go` | Finds the Paseo chats in `~/.paseo/paseo.db` (read only) |
| `projects.go`, `sounds.go` | Image and sound of each project; makes the tunes |
| `monitor.go` | Finds out when a chat is done or needs you |
| `app.go` | Methods for the window, signals, links to VS Code and Paseo |
| `hook.go`, `bridge.go`, `answers.go`, `telegram.go` | Answers from Telegram |
| `native.m`, `native.go` | Menu bar icon and notifications |
| `frontend/` | The window. `art.js` makes the card images |

The files in `~/.claude` and `~/.paseo` are internal to Claude Code and Paseo, so an update can change them.
