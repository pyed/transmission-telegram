# transmission-telegram

[![CI](https://github.com/pyed/transmission-telegram/actions/workflows/ci.yml/badge.svg)](https://github.com/pyed/transmission-telegram/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/pyed/transmission-telegram)](https://goreportcard.com/report/github.com/pyed/transmission-telegram)
[![Release](https://img.shields.io/github/v/release/pyed/transmission-telegram)](https://github.com/pyed/transmission-telegram/releases)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

### Manage and monitor your Transmission BitTorrent client through Telegram.

<img src="https://raw.github.com/pyed/transmission-telegram/master/demo.gif" width="450" />

---

## Features

- 📋 **Lists and cards**: lists come ten torrents a page, with a button for each torrent that opens its card. A card pauses, resumes, verifies, reannounces, and removes its torrent, with or without its data (asking first), and `/files` skips files or changes their priority.
- ➕ **Adding**: send magnet links, URLs, or `.torrent` files, and choose their folder and labels, or add them paused.
- 🔔 **Notifications**: torrents that finish, including those that finished while the bot was down; Transmission going down and coming back; torrent errors; and low disk space. Each chat, or each topic of a group with topics, chooses which it gets.
- 📊 **Status and digests**: a pinned status message that stays up to date, and a summary every day, week, or month.
- 🐢 **Speed and order**: global limits, turtle mode and its schedule, the download queue, labels, and moving data to another folder.
- 🔒 **Careful**: only the users you name may use the bot, secrets stay out of logs and replies, and a button never acts on another torrent than its own.
- 🧩 **Runs anywhere**: binaries for Linux, macOS, Windows, and FreeBSD, a container image for five platforms, and `-install` to start it with the system.

---

## Quick start

1. Create a bot: send `/newbot` to [@BotFather](https://t.me/BotFather), and copy the token it gives you.
2. Start transmission-telegram with the placeholder master `1`, a setup mode in which the bot tells whoever writes to it their Telegram user ID, and does nothing else:

   ```bash
   TT_BOT_TOKEN=123456789:replace-with-your-token transmission-telegram -master=1
   ```

3. Send your bot any message. It answers with your user ID.
4. Start it again with your user ID, and send `/help`:

   ```bash
   TT_BOT_TOKEN=123456789:replace-with-your-token transmission-telegram -master=123456789
   ```

`/whoami` shows your user ID, and the chat's, at any time. When Transmission is not on the same machine, or asks for a password, add `-url` and `TR_AUTH` (see [Configuration](#configuration)).

---

## Installation

### Pre-compiled binaries

Download an archive for Linux, macOS, Windows, or FreeBSD from the [Releases](https://github.com/pyed/transmission-telegram/releases) page. Each release includes SHA-256 checksums, and from 2.2.1, attestations that its archives and image were built by this repository's release workflow, which the [GitHub CLI](https://cli.github.com) checks:

```bash
gh attestation verify transmission-telegram_v2.2.1_linux_amd64.tar.gz --repo pyed/transmission-telegram
gh attestation verify oci://ghcr.io/pyed/transmission-telegram:2.2.1 --repo pyed/transmission-telegram
```

### With Go

Go 1.26 or newer is required. An older 1.26 release downloads Go 1.26.12 as specified in `go.mod`.

```bash
go install github.com/pyed/transmission-telegram/v2@latest
```

### With Docker

The image is `ghcr.io/pyed/transmission-telegram`, for amd64, arm64, armv7, armv6, and 386; see [Docker](#docker).

### Start with the system

`-install` saves the settings you give it, from flags, a config file, or the environment, to a config file only you can read, checks that Telegram takes the token and that Transmission answers, and installs a service that runs `transmission-telegram -config FILE`:

- **Linux** (systemd): run as yourself, a user service, which starts at boot when your user may linger; with `sudo`, a system service that runs as you.
- **macOS** (launchd): a LaunchAgent that starts when you log in; with `sudo`, a LaunchDaemon that starts at boot.
- **Windows**: from an elevated prompt, a service that starts with Windows. It runs as LocalSystem, so it runs a copy of the program in `%ProgramData%\transmission-telegram`, which holds its settings, state, and logs too, and which only administrators can change. Run `-install` again after upgrading, so that the service runs the new version.

```bash
TT_BOT_TOKEN=123456789:replace-with-your-token transmission-telegram -install \
  -master=123456789 -url=http://localhost:9091/transmission/rpc
```

It says where it saved the settings and where the logs are, and how to restart the service after editing the settings. `transmission-telegram -uninstall` removes the service and keeps the settings.

---

## Configuration

`transmission-telegram` is configured with command-line flags, a config file, or environment variables:

| Flag | Environment variable | Description |
|---|---|---|
| `-token` | `TT_BOT_TOKEN` (`TT_BOTT` legacy) | Telegram bot token (*required*) |
| `-master` | `TT_MASTERS` | Authorized Telegram user ID or username (*required*; repeatable, or separated by commas); `1` alone is the setup mode of the [Quick start](#quick-start) |
| `-url` | `TR_URL` | Transmission RPC URL (default: `http://localhost:9091/transmission/rpc`) |
| `-username` | `TR_AUTH` (`user:password`) | Transmission RPC username |
| `-password` | `TR_AUTH` (`user:password`) | Transmission RPC password |
| `-proxy` | `TT_PROXY` | Proxy to reach Telegram through, such as `socks5://user:password@proxy:1080` (default: the one in `HTTPS_PROXY`, if any; see [Behind a proxy](#behind-a-proxy)) |
| `-config` | — | Read settings from a file (see below) |
| `-state` | `TT_STATE` | File where the bot keeps what it remembers: where notifications go, each chat's sort order, status message and digest, which torrents were not done (default: `transmission-telegram/state.json` in the user's config directory; `/config/state.json` in the Docker image) |
| `-logfile` | — | Send logs to a file only its owner can read, moved aside to `FILE.1` at 10 MiB (default: standard output) |
| `-watch-interval` | — | How often to check Transmission for notifications (default: `10s`) |
| `-low-disk` | — | Free space below which chats that chose `disk` notifications are warned (default: `5GB`; `0` turns it off) |
| `-no-live` | — | Don't keep editing replies to show live speeds |
| `-install` | — | Save the settings to a config file and start the bot with the system (see [Start with the system](#start-with-the-system)) |
| `-uninstall` | — | Stop starting the bot with the system; its settings are kept |
| `-transmission-logfile` | — | Deprecated and ignored: notifications come from Transmission's RPC |
| `-version` | — | Print the version and exit |

Flags given on the command line win over a config file, and the file over environment variables. Prefer numeric Telegram user IDs for `-master`: a username its owner gives up can be claimed by someone else, who would then control the bot, so the bot warns about usernames at startup. Keep the token and passwords out of command lines on shared machines, where other users can see them; use the environment or a config file instead.

A config file holds a flag name and its value per line, without quotes; a true-or-false flag may stand alone, and lines starting with `#` are comments. Since it holds the bot token, make it readable only by you (`chmod 600`); the bot warns at startup when others can read it.

```ini
# transmission-telegram -config /path/to/transmission-telegram.conf
token = 123456789:replace-with-your-token
master = 123456789
url = http://localhost:9091/transmission/rpc
username = transmission
password = replace-with-the-password
```

### Behind a proxy

Where Telegram is blocked, set `-proxy`, `TT_PROXY`, or `proxy` in the config file to an HTTP or SOCKS5 proxy, such as `http://user:password@proxy:3128` or `socks5://proxy:1080`. This setting applies only to Telegram. `-install` saves it with the other settings.

- The URL starts with `http://`, `socks5://`, or `socks5h://`, or with `https://` for an HTTP proxy that is itself reached over TLS. The proxy also looks up Telegram's address, so it does not matter whether your network can.
- In the username and password, write characters such as `/`, `#`, `?`, and `%` as `%2F`, `%23`, `%3F`, and `%25`.
- MTProto proxies, which `tg://proxy` and `t.me/proxy` links are for, work only in Telegram apps.
- In Docker, `localhost` is the bot's own container. A proxy on the Docker host is at `host.docker.internal`, as in the [standalone example](#standalone).

Without an explicit Telegram proxy, Telegram requests follow `HTTPS_PROXY` and `NO_PROXY`. An explicit Telegram proxy takes precedence over both.

Transmission always follows the environment. An `http://` RPC URL uses `HTTP_PROXY` if set, and an `https://` URL uses `HTTPS_PROXY` if set. To connect directly, include the RPC host in `NO_PROXY` (for example, `NO_PROXY=transmission` in Compose). Localhost and loopback addresses already bypass environment proxies. `-install` does not save these environment variables. The bot does not read `ALL_PROXY`.

---

## Using the bot

### Lists and cards

List commands show ten torrents a page, with ◀ ▶ buttons and a numbered button for each torrent that opens its card. A card shows the torrent's status, progress, speeds, time left, size, ratio, folder, labels, error, and trackers, with buttons to pause or resume it, refresh the card, verify its data, reannounce it, list its files, and remove it, or remove it with its data, which asks first. `/head`, `/tail`, `/active`, `/speed`, and `/info` keep their speeds up to date for about a minute, unless `-no-live` is set.

Card and file buttons keep working after the bot restarts. Page buttons, and the question `/deldata` asks, are forgotten when it does; send the command again.

`/sort` orders this chat's lists, and is remembered: `id`, `name`, `age`, `size`, `progress`, `downspeed`, `upspeed`, `download`, `upload`, or `ratio`, with `rev` before it for the reverse, as in `/sort rev size`.

### Adding torrents

`/add` takes magnet links and links to `.torrent` files, any number of them, and then options:

- `d=FOLDER` (or `dir=`) downloads into that folder;
- `l=LABEL` (or `label=`) labels them, and may be given more than once (labels need Transmission 3.00 or newer);
- `paused` adds them without starting them.

Pasting a link without `/add` also adds it, with the options after it, and so does sending a `.torrent` file, with the options as its caption. In a [group](#groups), a link needs `/add` unless it is a magnet link or its path ends in `.torrent`. A torrent Transmission already has is reported as already added.

### Speed limits and turtle mode

`/limit` shows the global speed limits and turtle mode; `/limit down 500 up 100` sets the limits in KB/s, `0` or `off` removes one, and `/limit off` removes both. `/downlimit` and `/uplimit` set one each.

`/turtle` switches turtle mode, Transmission's alternative speed limits, on or off. `/turtle limits 50 10` sets those limits, of 1 KB/s or more, and `/turtle schedule 01:00-07:00 weekdays` has Transmission switch turtle mode on and off by itself; give the days as `weekdays`, `weekends`, or names such as `mon,wed,fri`, and `/turtle schedule off` to stop.

### Notifications

The bot watches Transmission over RPC and tells chats about:

- **completed**: torrents that finish downloading, each with a button that opens its card, or in one message when more than three finish at once; and those that finished while the bot was not running, when it is back.
- **outages**: Transmission not answering three checks in a row, once, and answering again.
- **errors**: torrents that get a new tracker or local error (not passing tracker warnings), grouped by message.
- **disk**: free space where Transmission downloads falling below `-low-disk`, once until it recovers.

Send `/notify` in a chat to see what it gets, and `/notify on`, `/notify off`, or `/notify <kind> on|off` to change it. Until any chat chooses, completions and outages go to the chat, or topic, a master used last, as in earlier versions; the bot remembers that chat across restarts in its state file. Notifications Telegram does not take at first are tried again for a day.

### Status message and digests

`/status` pins a message in the chat, without notifying anyone, that shows the speeds against the limits in force, what Transmission transferred this session, how many torrents are downloading, seeding, and failing, and the free space. The bot updates it every minute, and its 🔄 button at once; `/status` again moves it to a new message, and `/status off` stops it. In a group, the bot needs the right to pin messages.

`/digest 08:00` sends a summary every day at 08:00: the torrents that finished and were added since the last one, with their labels, what Transmission uploaded and downloaded, the torrents by state with their errors, and the free space. `/digest 08:00 weekly` sends it on Mondays, `/digest 08:00 monthly` on the 1st, `/digest now` shows one at once, and `/digest off` stops it. A digest missed while the bot was down comes when it is back. Times are in the bot's time zone, which the `TZ` environment variable sets in Docker.

### Groups

Add the bot to a group to use it there; only masters can, and messages from anyone else are ignored. People talk to each other in a group, so the bot acts only on:

- commands with their slash, which may carry the bot's name, as in `/list@YourBot`; commands meant for another bot are ignored;
- messages that start with a magnet link or a link whose path ends in `.torrent`. The bot adds only those two kinds of links from the message. To add other links, use `/add` or reply to the bot.
- `.torrent` files;
- text that replies to one of the bot's messages, where commands may leave out the slash, as in a private chat.

It ignores everything else. With privacy mode on, as BotFather sets it, the bot sees only commands and replies to its messages, so add links with `/add`. It sees every message when it is an admin, which pinning `/status` takes, or with privacy mode off.

In a group with topics, each topic is like a chat of its own. The bot answers in the topic a command or button came from, and `/notify`, `/status`, and `/digest` apply to the topic they are sent in, so that one topic can get completions and another errors and outages. When a topic is deleted, the bot forgets what was set up in it: its notifications stop, rather than going to another topic, and its digest and status message end. A closed topic refuses the bot's messages unless the bot is an admin that can manage topics.

---

## Commands

<!-- BEGIN COMMANDS: made from internal/bot/commands.go; go test ./internal/bot -run TestREADMEListsEveryCommand -update rewrites it -->

**Torrent lists**

| Command | Aliases | What it does |
|---|---|---|
| `/list [tracker]` | `/li`, `/ls` | List torrents, or only those of a tracker |
| `/head [n]` | `/he` | Show the first n torrents (5), updating live |
| `/tail [n]` | `/ta` | Show the last n torrents (5), updating live |
| `/active` | `/ac` | Show the torrents transferring now, updating live |
| `/downs` | `/dg` | List downloading and queued torrents |
| `/seeding` | `/sd` | List seeding and queued torrents |
| `/paused` | `/pa` | List stopped torrents |
| `/checking` | `/ch` | List torrents being verified |
| `/errors` | `/er` | List torrents with errors, and why |
| `/latest [n]` | `/la` | List the n newest torrents (5) |
| `/search <words>` | `/se` | Find torrents by words in their names |
| `/labels [label\|-]` | — | Count torrents per label, or list a label's torrents |
| `/queue [top\|up\|down\|bottom <id…>]` | `/qu` | Show the download queue, or move torrents in it |
| `/info <id…>` | `/in` | Show torrents' details, with buttons |
| `/files <id>` | `/fi` | List a torrent's files, to skip them or change their priority |

**Torrent control**

| Command | Aliases | What it does |
|---|---|---|
| `/add <link…> [d=folder] [l=label] [paused]` | `/ad` | Add torrents from links or magnets, or send .torrent files with the options as a caption |
| `/stop <id…\|all>` | `/sp` | Pause torrents |
| `/start <id…\|all>` | `/st` | Resume torrents |
| `/check <id…\|all>` | `/ck` | Verify torrents' data |
| `/move <id…> <folder>` | `/mv` | Move torrents' data to another folder |
| `/setlabel <id…> <label…\|->` | — | Set torrents' labels, or remove them with - |
| `/reannounce <id…\|all>` | `/ra` | Ask trackers for peers now |
| `/del <id…>` | `/rm` | Remove torrents and keep their data |
| `/deldata <id…> [confirm]` | — | Remove torrents and delete their data, after asking |

**Session and settings**

| Command | Aliases | What it does |
|---|---|---|
| `/status [off]` | — | Pin a status message that stays up to date |
| `/digest [HH:MM [weekly\|monthly]\|now\|off]` | — | Get a summary every day, week, or month |
| `/speed` | `/ss` | Show the current speeds, updating live |
| `/stats` | `/sa` | Show session and total statistics |
| `/count` | `/co` | Count torrents in each state |
| `/trackers` | `/tr` | Count torrents per tracker |
| `/sort [rev] <method>` | `/so` | Choose the order of lists |
| `/turtle [on\|off\|schedule …\|limits …]` | `/alt`, `/tu` | Switch the alternative speed limits, or set their schedule or limits |
| `/free [path]` | `/space`, `/disk` | Show free disk space |
| `/port` | — | Check whether peers can reach Transmission's port |
| `/limit [down N] [up N] \| off` | — | Show or set the global speed limits, in KB/s |
| `/downlimit [KB/s\|off]` | `/dl` | Show or set the global download limit; 0 or off removes it |
| `/uplimit [KB/s\|off]` | `/ul` | Show or set the global upload limit; 0 or off removes it |
| `/downloaddir <path>` | `/dd` | Set the default download folder |
| `/notify [on\|off\|<kind> on\|off]` | — | Choose the notifications this chat gets |
| `/whoami` | — | Show your Telegram user ID and this chat's ID |
| `/version` | `/ver` | Show Transmission's and the bot's versions |
| `/help` | — | List the commands |

<details>
<summary>The command menu, for BotFather</summary>

The bot sets Telegram's command menu itself, and keeps one set in BotFather. To set it yourself, send `/setcommands` to [@BotFather](https://t.me/BotFather), choose the bot, and paste:

```text
list - List torrents, or only those of a tracker
head - Show the first n torrents (5), updating live
tail - Show the last n torrents (5), updating live
active - Show the torrents transferring now, updating live
downs - List downloading and queued torrents
seeding - List seeding and queued torrents
paused - List stopped torrents
checking - List torrents being verified
errors - List torrents with errors, and why
latest - List the n newest torrents (5)
search - Find torrents by words in their names
labels - Count torrents per label, or list a label's torrents
queue - Show the download queue, or move torrents in it
info - Show torrents' details, with buttons
files - List a torrent's files, to skip them or change their priority
add - Add torrents from links or magnets, or send .torrent files with the options as a caption
stop - Pause torrents
start - Resume torrents
check - Verify torrents' data
move - Move torrents' data to another folder
setlabel - Set torrents' labels, or remove them with -
reannounce - Ask trackers for peers now
del - Remove torrents and keep their data
deldata - Remove torrents and delete their data, after asking
status - Pin a status message that stays up to date
digest - Get a summary every day, week, or month
speed - Show the current speeds, updating live
stats - Show session and total statistics
count - Count torrents in each state
trackers - Count torrents per tracker
sort - Choose the order of lists
turtle - Switch the alternative speed limits, or set their schedule or limits
free - Show free disk space
port - Check whether peers can reach Transmission's port
limit - Show or set the global speed limits, in KB/s
downlimit - Show or set the global download limit; 0 or off removes it
uplimit - Show or set the global upload limit; 0 or off removes it
downloaddir - Set the default download folder
notify - Choose the notifications this chat gets
whoami - Show your Telegram user ID and this chat's ID
version - Show Transmission's and the bot's versions
help - List the commands
```

</details>

<!-- END COMMANDS -->

---

## Docker

### Standalone

```bash
docker run -d --name transmission-telegram \
  --restart unless-stopped \
  --add-host=host.docker.internal:host-gateway \
  -e TT_BOT_TOKEN="<YOUR_BOT_TOKEN>" \
  -e TR_URL="http://host.docker.internal:9091/transmission/rpc" \
  -e TR_AUTH="<username>:<password>" \
  -e TZ="Etc/UTC" \
  -v transmission-telegram:/config \
  ghcr.io/pyed/transmission-telegram:latest \
  -master="<YOUR_NUMERIC_TELEGRAM_ID>"
```

The example connects to Transmission on the Docker host. When both run in Compose, use the Transmission service's name instead. The `/config` volume keeps the bot's state file, such as where notifications go, when the container is replaced. Set `TZ` to your time zone, such as `Europe/Berlin`, for `/digest` and `/status` times.

### Docker Compose

Create a local `.env` file (never commit it):

```dotenv
TT_BOT_TOKEN=123456789:replace-with-your-token
TELEGRAM_MASTER_ID=123456789
TRANSMISSION_PASSWORD=replace-with-a-strong-password
```

Then use:

```yaml
services:
  transmission:
    image: lscr.io/linuxserver/transmission:latest
    container_name: transmission
    environment:
      PUID: 1000
      PGID: 1000
      TZ: Etc/UTC
      USER: transmission
      PASS: ${TRANSMISSION_PASSWORD}
    volumes:
      - /path/to/config:/config
      - /path/to/downloads:/downloads
    ports:
      - "9091:9091"
      - "51413:51413"
      - "51413:51413/udp"
    restart: unless-stopped

  telegram-bot:
    image: ghcr.io/pyed/transmission-telegram:latest
    container_name: transmission-telegram
    depends_on:
      - transmission
    restart: unless-stopped
    environment:
      TT_BOT_TOKEN: ${TT_BOT_TOKEN}
      TR_URL: http://transmission:9091/transmission/rpc
      TR_AUTH: transmission:${TRANSMISSION_PASSWORD}
      TZ: Etc/UTC
    volumes:
      - /path/to/bot-config:/config
    command: ["-master=${TELEGRAM_MASTER_ID}"]
```

The image runs as user `1000:1000`, so a directory mounted at `/config` must be writable by that user (`sudo chown 1000:1000 /path/to/bot-config`). Without a writable `/config`, the bot still runs, but forgets its settings when the container is replaced.

---

## Security

- Treat the Telegram bot token, the Transmission credentials, and a proxy's password as secrets. Keep them in the environment, a config file only you can read, or a secret store, and never commit `.env` files. The bot never logs them, nor the credentials in a Transmission or proxy URL.
- Prefer numeric Telegram user IDs in `-master`, especially for bots that can delete torrent data.
- Keep Transmission's RPC on a trusted network, or behind access controls; never expose an endpoint without a password to the internet.
- Buttons name torrents by ID and info-hash, so an old button never acts on another torrent that came to have its ID. Removing a torrent's data always asks first, `/deldata` included; only `/deldata <id…> confirm`, meant for scripts, deletes at once, so use it carefully.

Please report vulnerabilities according to [SECURITY.md](SECURITY.md), not in a public issue.

---

## Troubleshooting

When Transmission cannot be used, the bot's log and its replies say why:

- **It refused the username or password (HTTP 401)**: they are `rpc-username` and `rpc-password` in Transmission's `settings.json`, or, in the Compose example, `USER` and `PASS`. After many wrong passwords, Transmission may refuse the right one too, until it restarts.
- **It refused this computer (HTTP 403)**: add the bot's address to `rpc-whitelist`, or turn `rpc-whitelist-enabled` off and have Transmission ask for a password.
- **It does not accept the host name (HTTP 421)**: add the name to `rpc-host-whitelist`, or have Transmission ask for a password (`rpc-authentication-required`).
- **A web page answered instead**: the URL must be the RPC's, `http://HOST:9091/transmission/rpc`, not the web interface's. In a browser, the right one says `409: Conflict`.
- **Connection refused**, in Docker: `localhost` is the bot's own container. Use the Transmission service's name in Compose, or `host.docker.internal` as in the [standalone example](#standalone).

Stop Transmission before you edit its `settings.json`: it writes the file again when it stops.

If the bot does not answer you at all, its log shows the user ID of anyone it ignores; yours must be in `-master`. In a group, it takes no notice of a command without its slash; see [Groups](#groups).

---

## Upgrading from 2.3.0

- **Groups**: the bot no longer takes what people say to each other as commands, or every file as a torrent. In a group, it acts only on commands with their slash, magnet links, links whose path ends in `.torrent`, `.torrent` files, and replies to its messages: send `/list` rather than `list`, and any other link with `/add`. Talking in a group, or adding the bot to it, no longer makes that group the chat notifications go to by default; send `/notify on` there to get them. Private chats work as before.

## Upgrading to 2.3.0

- **Groups with topics**: the bot answers in the topic a command or button came from, rather than in the General topic, and `/notify`, `/status`, and `/digest` apply to the topic they are sent in. What was set up before stays in the General topic; send those commands again in the topic you want instead.
- **State file**: once `/notify`, `/status`, or `/digest` is used in a topic, the bot saves its state file in a new format, which 2.2 refuses to read. To go back to 2.2 then, move the state file aside, which forgets notification choices, status messages, and digests. Until then, the file stays as 2.2 reads it.

## Upgrading to 2.2.1

- **Windows service**: from an elevated prompt, run the new version's `transmission-telegram -install -config "%AppData%\transmission-telegram\transmission-telegram.conf"`. The service then runs a copy of the program in `%ProgramData%\transmission-telegram`, which only administrators can change, and its settings, state, and logs move there; delete the old config file, which holds the bot token. In 2.2.0, any program running as you could change the program and settings that the service, running as LocalSystem, used.
- **Groups that become supergroups**: Telegram makes the supergroup a new chat. The bot now moves the group's notifications, digest, and sort order to it, rather than trying the old chat for a day and holding up other chats' notifications; send `/status` there again for a status message.
- **Replies with buttons** are always one message, with long names cut, so that page buttons and `/deldata`'s question work however long the names.
- **`/turtle limits 0`** is refused, as `/limit 0` is: a limit of 0 stalls every transfer while turtle mode is on.
- **`/reannounce` with IDs** names the torrents it asked about, and the IDs that name none.
- **A bot token with characters a token never has** stops the bot at start, rather than having it retry with the token in its log.

## Upgrading from 2.1

- **Install path**: install with `go install github.com/pyed/transmission-telegram/v2@latest`. The old `…/cmd/bot@latest` installed a development snapshot named `bot`.
- **Docker image**: use `ghcr.io/pyed/transmission-telegram`. The `pyed/transmission-telegram` image the 2.1 README named was never published. Mount a volume at `/config`, where the bot keeps its state file.
- **State file**: the bot now remembers, across restarts, where notifications go, each chat's sort order, and which torrents were not done, so that those finishing while it is down are announced when it is back.
- **`/deldata` asks first**: it shows the torrents and asks with buttons; `/deldata <id…> confirm` deletes at once, as before.
- **`0` removes a limit**: `/downlimit 0` and `/uplimit 0`, and `off`, now remove the limit, rather than setting one of 0 KB/s that stalls every transfer.
- **Groups**: commands addressed to another bot, as in `/stop@OtherBot all`, are now ignored.
- **`-transmission-logfile`** is ignored: Transmission 4 does not log completions at its default level, so notifications come from RPC on every version. Remove the flag when convenient.
- **Command menu**: the bot no longer replaces a menu set in BotFather.
- **Replies** use Telegram's HTML formatting, and show torrent names and paths exactly as they are.

Every command, alias, flag, and environment variable of 2.1 still works, and so do the buttons of 2.1 cards and the pause and resume buttons of 2.0 cards.

---

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for the local checks and the contribution workflow.

## License

Licensed under the [Apache License 2.0](LICENSE).
