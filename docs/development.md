# Development

Notes for people who want to change Sarban. The guide for users is in the [README](../README.md).

## Build

```bash
go test ./...
./build.sh
cp -R "build/Sarban.app" /Applications/
```

It needs [Go](https://go.dev/dl/) and the Xcode command line tools (`xcode-select --install`). Your own build has the version "dev" and does not look for updates.

## Release

Add the changes of the new version at the top of *What's new* in `frontend/index.html`, in words for users. Commit everything. Then test and build on your Mac, push a tag with the new version, and make the release:

```bash
go test ./... &&
VERSION=1.2.0 ARCHS="arm64 amd64" ./build.sh &&
ditto -c -k --keepParent build/Sarban.app build/Sarban-macos.zip &&
git tag -m "1.2.0" v1.2.0 &&
git push origin main v1.2.0 &&
gh release create v1.2.0 build/Sarban-macos.zip --verify-tag --generate-notes
```

`build.sh` signs the app with the key "Sarban" from your keychain. Before a release, check that its last line says `signed with: Sarban`. With the same key, macOS sees each update as the same app. The key is self-signed, so macOS still asks at the first start. Without the key, the build works, but the app has no fixed identity.

GitHub can also do the build and the release, but it does not have the key, so use it only if your Mac cannot. It does not start by itself, because the wait for a Mac there can be long. Push the tag, and then start it in place of the steps on your Mac:

```bash
gh workflow run release.yml --ref v1.2.0
```

The app looks for the file name `Sarban-macos.zip`, so do not change it. The app checks the SHA-256 sum that GitHub gives, and then replaces itself.

## Telegram

1. Make a new bot with @BotFather.
2. In Settings, turn on Telegram, save the token, click "Find my ID" and send the bot a message.

"Answer Claude with buttons" adds one `PermissionRequest` hook to `~/.claude/settings.json`. Claude Code then runs `sarban hook`, which gives the question to the app. The dialog in VS Code or Paseo still works, and the first answer counts. When you turn this off, the app removes the hook. A copy of the first version of the file is in `~/Library/Application Support/sarban`.

"Done" messages for Paseo chats are not sent if you already read the chat. After the delay, the app looks at `requiresAttention` in the Paseo database. Paseo keeps a chat that is already open at the end as unread until you click in its text field or come back to its window.

The token is in the macOS keychain. Only taps from your private chat count.

## Caps Lock light

`light.m` uses `HIDCapsLockLED`, a private part of macOS, so an update of macOS can break it. It works only on the built-in keyboard. After a crash, the light can stay on or off; the next start of the app makes it normal again.

## Command line

`sarban set theme=dark` and the other commands in `sarban help` go through `cli.sock` to the running app. The app makes the change and tells the window, because the window keeps a copy of all settings.

A new setting must also be in `settingKeys` in `cli.go`; a test checks this. The bot token comes from stdin, because other processes can see the arguments of a command.

## Files

| File | Content |
| --- | --- |
| `sessions.go` | Reads the chats from `~/.claude` |
| `paseo.go` | Finds the Paseo chats in `~/.paseo/paseo.db` (read only) |
| `projects.go`, `sounds.go` | Image and sound of each project; makes the tunes |
| `monitor.go` | Finds out when a chat is done or needs you |
| `app.go` | Methods for the window, signals, links to VS Code and Paseo |
| `cli.go` | Commands for agents, to change the settings from a shell |
| `hook.go`, `bridge.go`, `answers.go`, `telegram.go` | Answers from Telegram |
| `update.go` | Finds and installs updates from the GitHub releases |
| `native.m`, `native.go` | Menu bar icon and notifications |
| `light.m` | Blinks the Caps Lock light. Based on [pi-caps-blink](https://github.com/bstncartwright/pi-caps-blink) (MIT) |
| `frontend/` | The window. `art.js` makes the card images |

The files in `~/.claude` and `~/.paseo` are internal to Claude Code and Paseo, so an update can change them.
