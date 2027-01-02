<div align="center">

<img src="assets/icon.svg" width="112" alt="">

# Sarban

**All your Claude Code chats on one calm board.**

See who needs you, who is working, and who is done.

[**Download for Mac**](https://github.com/mort3za/sarban/releases/latest/download/Sarban-macos.zip) · [All versions](https://github.com/mort3za/sarban/releases)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/board-dark.png">
  <img src="docs/board-light.png" width="880" alt="The Sarban board with three columns: Needs you, Working and Idle">
</picture>

</div>

<br>

You start one chat with Claude, then another, then five more. Soon one of them waits for your answer, and you don't notice.

Sarban is a small Mac app that watches them for you. It shows your chats from **VS Code** and **[Paseo](https://paseo.sh)** in one place, and calls you when it is your turn.

## What you get

**One look is enough.** Every chat is a card in one of three columns: *Needs you*, *Working* or *Idle*. Yellow always means that Claude waits for you.

**One click to the chat.** Click a card and the chat opens in its own app. Click the info button on the card to read the last messages, the open question, the cost and more.

**A sound for each project.** Every project has its own picture and its own tune, so you can hear which one is ready. Don't like one? Change it in *Projects*, or choose the same sound for all. You can also add a project there before its first chat.

**Quiet when you want.** Click the bell, or *Mute all signals* in the menu bar, to stop all sounds, notifications, Telegram messages and the blinking light. Click it again and everything is as before.

**Always in the menu bar.** Close the window if you like. The small icon at the top of your screen still shows what your chats do.

**A light on your keyboard.** On a MacBook with macOS 26 or newer, the Caps Lock light can blink when a chat needs you, and also while a chat works. It is off at first: turn it on under *Signals* in *Settings*. Your typing stays the same.

**Answers from your phone.** Connect Telegram, and Claude's questions come to you with buttons. Allow, deny, choose an option or write your own reply, also when you are away from your desk.

## Install

You need a Mac with macOS 14 or newer (Apple silicon or Intel), and Claude Code in VS Code or Paseo.

**1.** Download [Sarban-macos.zip](https://github.com/mort3za/sarban/releases/latest/download/Sarban-macos.zip) and open it.

**2.** Move **Sarban** to your Applications folder and open it.

**3.** The first time, macOS stops the app, because Apple does not know it. Open **System Settings → Privacy & Security**, scroll down and click **Open Anyway**.

Your chats are already there: no account, no setup.

When there is a new version, a small **Update** button comes in the top right corner. Click it when you have time: Sarban installs the update and starts again.

You can also [build the app yourself](docs/development.md#build).

## Answer from your phone

This part is optional and takes a few minutes.

1. In Telegram, open **@BotFather** and make a new bot. It gives you a token, which is a long code.
2. In Sarban, open **Settings** and turn on **Send messages to Telegram**.
3. Paste the token and click **Save**.
4. Click **Find my ID**, then send "hello" to your new bot.

Now Claude can reach you anywhere. You can still answer on your Mac: the first answer counts. Keep your Mac awake and Sarban open while you are away.

## Let Claude change the settings

You can also ask Claude, or another agent, to set up Sarban for you: "Make Sarban dark and turn off the sounds." The agent does it with commands in the terminal, and the open window changes at once.

Agents do not know these commands, so give them this line, for example in your `CLAUDE.md`:

```
To change the settings of the Sarban app, run: /Applications/Sarban.app/Contents/MacOS/sarban help
```

Sarban must be open. The commands can do everything that you see in *Settings*, except install an update.

Be careful with Telegram: the chat that you connect can allow what Claude asks for, and an agent can change that chat with a command. So let Claude ask you before it runs `sarban`, and do not put it in the list of commands that are always allowed.

## Useful keys

| Key | What it does |
| :-- | :-- |
| <kbd>N</kbd> | Go to the first chat that needs you |
| <kbd>↵</kbd> | Show the details of a chat |
| <kbd>Space</kbd> or <kbd>O</kbd> | Open the chat in its app |
| <kbd>P</kbd> | Projects: pictures, sounds and new chats |
| <kbd>⌘</kbd> <kbd>F</kbd> | Search |
| <kbd>M</kbd> | Mute all signals, on or off |
| <kbd>T</kbd> | Light or dark |
| <kbd>?</kbd> | Show all keys |

## Your chats stay yours

Sarban reads your chats on your Mac and sends them nowhere. It has no account and no tracking. A few times a day, it asks GitHub if there is a new version. You can turn this off in *Settings*.

Telegram is the one exception, and it is off until you turn it on. Then the titles of your chats and Claude's questions and commands go through Telegram to your private chat. Claude's full reply goes there only when you tap **Show full message**. Your bot token stays in the macOS keychain. For the answer buttons, Sarban adds one small entry to the settings of Claude Code, and removes it when you turn them off.

## Questions

**Is there a version for Windows or Linux?**
No, only for the Mac. The menu bar icon, the notifications and the sounds use parts of macOS.

**Which version do I have?**
Open the **Sarban** menu at the top of the screen and click *About Sarban*. *What's New* shows the changes of each version, and *Check for Updates…* looks for a new one now.

**I don't see one of my chats.**
Sarban shows chats from VS Code and Paseo, but not chats that run in a terminal. Closed chats from the last 7 days are hidden at first: turn on *Closed* in *Filter*.

**A chat was done, but I heard nothing.**
Look at the bell at the top: when it says *Muted*, click it. Also, short work, under one minute, stays silent. You can change this time in *Settings*.

**I want a sound when Claude needs me, too.**
Turn on *Play a sound* under *When a chat needs you* in *Settings*. At first, you only get a notification.

**It stopped working after an update of Claude Code or Paseo.**
Sarban reads files that belong to these apps, and an update can change them. Please open an issue.

<br>

<div align="center">
<sub>Sarban is an independent project. It is not made by Anthropic or Paseo.<br>
Want to change something? Read the <a href="docs/development.md">development notes</a>.</sub>
</div>
