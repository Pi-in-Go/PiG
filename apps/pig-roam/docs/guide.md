# Using PiG Roam

[Install](#install) · [Start](#start) · [Sign in](#sign-in) · [Phones and other computers](#phones-and-other-computers) · [Update](#update) · [Your data](#your-data) · [Move from Pi Roam](#move-from-pi-roam) · [When something is wrong](#when-something-is-wrong) · [Uninstall](#uninstall)

## Install

On macOS and Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.ps1 | iex
```

| System | What you get |
| --- | --- |
| macOS | **PiG Roam** in Applications, and the `pig-roam` command |
| Linux | The `pig-roam` command, which also opens the window, and an entry in the desktop's menu |
| Android (Termux) | The `pig-roam` command, a server you open in the phone's browser |
| Windows | **PiG Roam** in the Start menu, and the `pig-roam` command. The setup program on the [releases page](https://github.com/Pi-in-Go/PiG/releases?q=apps%2Fpig-roam) installs the same |

On macOS and Linux, the command goes to `~/.local/bin`. If your shell does not find `pig-roam`, the installer prints the line to add to your shell's settings.

PiG Roam also needs Node.js 22.19 or newer and the `pig` agent. The installer fetches what is missing. If you installed another way, the desktop app offers to do it when it opens, or you run:

```sh
pig-roam setup
```

A Node.js fetched this way stays inside PiG Roam's own folder and does not change any other you have. To choose one yourself, set `PIG_NODE` to its path. On Android, install Node.js first with `pkg install nodejs`.

To read the installer before you run it, open [`install.sh`](../install.sh) or [`install.ps1`](../install.ps1). The first lines list the options, such as the version to install.

## Start

Open **PiG Roam** from your applications, or run `pig-roam`. Without the desktop app, use a browser:

```sh
pig-roam start     # runs in the background and prints a link to open
pig-roam status    # says whether it runs, and on which port
pig-roam stop
```

The first time, PiG Roam asks for a model provider. Sign in to it or paste its key, then choose **Coding** to start a session. Press `Cmd+K` (`Ctrl+K` on Windows and Linux) to search for any session, setting or command.

## Sign in

The desktop app signs you in by itself. In a browser, open the link that `pig-roam start` prints. Each link works once. For another browser, or after you sign out, make a new one:

```sh
pig-roam owner-link
```

Whoever opens the link is you, with all your access. Do not share it.

## Write while the agent works

You can send a message before the agent is done. An agent that takes messages while it works reads it at once. Others get it when the answer ends, and until then it waits above the message field, where you can take it back.

Stop ends the answer and puts what waited back in your message field. A saved chat goes on when you close its page: open it again to see the rest.

## Phones and other computers

PiG Roam answers only your own computer unless you say otherwise. To reach it from other devices, or to let other people in, run it like this:

```sh
pig-roam stop
pig-roam server --host 0.0.0.0 --allow-remote
```

Then run `pig-roam owner-link`, replace `127.0.0.1` in the link with your computer's address on the network, and open it on the other device.

**Use this only on a network you trust.** The connection is not encrypted. To connect from elsewhere, use a private network such as Tailscale and give `--host` your computer's address there. Do not open the port to the internet.

Another way, from a computer that can reach yours with `ssh`, needs no change to how PiG Roam runs:

```sh
ssh -L 8799:127.0.0.1:8799 you@your-computer
```

Leave that open, and use the link from `pig-roam owner-link` as it is.

Terminals stay closed to other devices, because a terminal can do everything you can. `--allow-remote-terminal` opens them.

## Work with other people

Invite somebody to a project, and you work in its chats together. No account and no other service is needed, only a way for them to reach your PiG Roam (see above).

1. Open the project's **…** menu, press **Share…**, choose a role and press **Create invite link**.
2. Send them the link. It works once, and for a week. When PiG Roam says that the link only works on this computer, type your computer's address below it, for example `http://your-computer:8799`. It is remembered. `PIG_ROAM_PUBLIC_URL` sets it for the whole server.
3. They open it and give their name.

A **member** reads the project's chats, sends messages, stops the agent and answers what it asks. A **guest** only reads. Both see messages and answers as they appear, with the name of whoever wrote them. Only you make chats, choose the model and change settings.

**Make members only of people you trust with your computer.** The agent works there as you, with your files and your providers, whoever asks it.

To end it, take the person out of the project: what they have open closes within seconds, and their waiting messages do not run.

## Update

When a newer version is out, an **Update** button appears at the top of the window. Open it, press **Update now**, and then **Restart now**. In a terminal, run `pig-roam update`, then quit PiG Roam and open it again, or run `pig-roam restart`. `pig-roam update --check` only says whether there is a newer version.

An update replaces the app and keeps your sessions and settings. Each download is checked against the checksum published with it, and the version you have stays when anything goes wrong. Running the installer again also updates.

PiG Roam asks GitHub for the list of releases while its page is open, at most every six hours. Set `PI_SKIP_VERSION_CHECK=1` to stop that.

`pig update` updates the agent.

## Your data

Everything is on your computer, in `~/.pig-roam/default`: sessions, settings, plugins and, encrypted, your keys. What you send to a model goes to the provider you chose.

To back it up, stop PiG Roam and copy the whole `~/.pig-roam` folder. The key that opens your saved keys is in a hidden folder beside `default`, so copy both. Keep the copy private.

To keep separate sets, give each a name: `pig-roam start --pi work`. `pig-roam list` shows them.

## Move from Pi Roam

```sh
pig-roam eat pi-roam --dry-run   # says what it would copy
pig-roam eat pi-roam
```

This makes a separate copy and leaves Pi Roam as it is. It copies settings and plugins. Stop Pi Roam and add `--include-data` to copy its chats too, and `--include-auth` to copy its sign-ins and keys. To use the copy, start PiG Roam with the folder that the command prints:

```sh
PIG_ROAM_HOME=~/.pig-roam/imports/pi-roam pig-roam start
```

## When something is wrong

| What you see | What to do |
| --- | --- |
| "this computer has no Node.js that PiG Roam can use" | Run `pig-roam setup`, then start PiG Roam again. |
| No agent, or no answers | Run `pig-roam harnesses`. If it lists none, run `pig-roam setup`. If it lists `pig`, check the provider in the settings. |
| "sign in first" | Open a new link from `pig-roam owner-link`. |
| Another program uses the port | `pig-roam start --port 8900` |
| "invalid Host header" | Open PiG Roam by the address you gave `--host`, not through another name that leads to `127.0.0.1`. |
| macOS will not open a downloaded app | Install with the command above. |
| Anything else | Read `~/.pig-roam/default/logs/server.log`, then [report it](https://github.com/Pi-in-Go/PiG/issues). Remove private details first. |

## Uninstall

Stop PiG Roam with `pig-roam stop`, and quit the app. Then remove:

- macOS: **PiG Roam** from Applications, and `~/.local/bin/pig-roam`
- Linux: `~/.local/bin/pig-roam` and `~/.local/share/applications/pig-roam.desktop`
- Windows: uninstall it in the system's settings

Your sessions and settings stay in `~/.pig-roam`. Delete that folder too if you no longer want them.
