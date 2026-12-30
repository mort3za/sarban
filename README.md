<div align="center">

<img src="assets/icon.svg" width="112" alt="">

# Claude Deck

**All your Claude Code chats on one calm board.**

See who needs you, who is working, and who is done.

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/board-dark.png">
  <img src="docs/board-light.png" width="880" alt="The Claude Deck board with three columns: Needs you, Working and Idle">
</picture>

</div>

<br>

You start one chat with Claude, then another, then five more. Soon one of them waits for your answer, and you don't notice.

Claude Deck is a small Mac app that watches them for you. It shows your chats from **VS Code** and **[Paseo](https://paseo.sh)** in one place, and calls you when it is your turn.

## What you get

**One look is enough.** Every chat is a card in one of three columns: *Needs you*, *Working* or *Idle*. Yellow always means that Claude waits for you.

**One click to the chat.** Click the arrow on a card and the chat opens in its own app. Click the card to read the last messages, the open question, the cost and more.

**A sound for each project.** Every project has its own picture and its own tune, so you can hear which one is ready. Don't like one? Change it in *Projects*, or choose the same sound for all.

**Always in the menu bar.** Close the window if you like. The small icon at the top of your screen still shows what your chats do.

**Answers from your phone.** Connect Telegram, and Claude's questions come to you with buttons. Allow, deny, choose an option or write your own reply, also when you are away from your desk.

## Install

You need a Mac with macOS 14 or newer, and Claude Code in VS Code or Paseo.

There is no ready-made download yet, so your Mac builds the app itself. It takes three steps.

**1.** Install [Go](https://go.dev/dl/).

**2.** Open Terminal and install Apple's command line tools. A window opens; wait until it is finished. If you have the tools already, Terminal tells you.

```bash
xcode-select --install
```

**3.** Get Claude Deck, build it, and put it in your Applications folder:

```bash
git clone https://github.com/mort3za/negah.git
cd negah
./build.sh
cp -R "build/Claude Deck.app" /Applications/
```

Open **Claude Deck** from Applications. Your chats are already there: no account, no setup.

## Answer from your phone

This part is optional and takes a few minutes.

1. In Telegram, open **@BotFather** and make a new bot. It gives you a token, which is a long code.
2. In Claude Deck, open **Settings** and turn on **Send messages to Telegram**.
3. Paste the token and click **Save**.
4. Click **Find my ID**, then send "hello" to your new bot.

Now Claude can reach you anywhere. You can still answer on your Mac: the first answer counts. Keep your Mac awake and Claude Deck open while you are away.

## Useful keys

| Key | What it does |
| :-- | :-- |
| <kbd>N</kbd> | Go to the first chat that needs you |
| <kbd>↵</kbd> | Show the details of a chat |
| <kbd>Space</kbd> or <kbd>O</kbd> | Open the chat in its app |
| <kbd>P</kbd> | Projects: pictures, sounds and new chats |
| <kbd>⌘</kbd> <kbd>F</kbd> | Search |
| <kbd>T</kbd> | Light or dark |
| <kbd>?</kbd> | Show all keys |

## Your chats stay yours

Claude Deck reads your chats on your Mac and sends them nowhere. It has no account and no tracking.

Telegram is the one exception, and it is off until you turn it on. Then the titles of your chats and Claude's questions and commands go through Telegram to your private chat. Claude's full reply goes there only when you tap **Show full message**. Your bot token stays in the macOS keychain. For the answer buttons, Claude Deck adds one small entry to the settings of Claude Code, and removes it when you turn them off.

## Questions

**I don't see one of my chats.**
Claude Deck shows chats from VS Code and Paseo, but not chats that run in a terminal. Closed chats from the last 7 days are hidden at first: turn on *Closed* in *Filter*.

**A chat was done, but I heard nothing.**
Short work, under one minute, stays silent. You can change this time in *Settings*.

**I want a sound when Claude needs me, too.**
Turn on *Play a sound* under *When a chat needs you* in *Settings*. At first, you only get a notification.

**It stopped working after an update of Claude Code or Paseo.**
Claude Deck reads files that belong to these apps, and an update can change them. Please open an issue.

<br>

<div align="center">
<sub>Claude Deck is an independent project. It is not made by Anthropic or Paseo.<br>
Want to change something? Read the <a href="docs/development.md">development notes</a>.</sub>
</div>
