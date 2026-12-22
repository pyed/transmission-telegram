# CLAUDE.md

Guidance for working on transmission-telegram, a Telegram bot that controls a
Transmission BitTorrent daemon over its RPC API. If a `HANDOFF.md` exists in the
repository root (it is local and never committed), read it first: it records the
work in progress and this machine's quirks.

The project is public and has users. Keep command names, aliases, flags and
environment variables working unless a change has been agreed, and say in the
README how to upgrade when one is.

## Layout

The module is `github.com/pyed/transmission-telegram/v2` (the `/v2` suffix is
what makes the v2 tags installable), with the main package at the root, so
`go install github.com/pyed/transmission-telegram/v2@latest` builds a binary
named `transmission-telegram`.

| Path | What it holds |
|---|---|
| `main.go` | Entry point: `run` does what the config asks: print the version, `-install`/`-uninstall`, or run the bot (logger, Transmission client, bot, completion watcher); `checkConnections` tries the settings for `-install` |
| `internal/redact` | `URL` and `Error` keep credentials and query tokens out of logged URLs and request errors |
| `internal/rpc` | `New` connects to Transmission as `transmission.New` does, with errors that say what to put right when something else than the RPC answers (401, 403, 421, a web page); use it instead |
| `internal/config` | Flags, the config file (`-config`, `file.go`) and the environment (`ParseFlags`: flags win over the file, the file over the environment); `Settings`, which `-install` saves; `MasterSlice` (authorized users); `Proxy` (`parseProxy`); `Version` |
| `internal/service` | `-install`/`-uninstall`: a systemd unit (Linux), launchd job (macOS), or Windows service that runs `-config FILE`; `Run` runs the bot under the Windows service manager. As root for an account (sudo), files in its home are written through `os.Root` (`writeAccountFile`), never following links out. The Windows service, as LocalSystem, runs a copy of the program in `%ProgramData%\transmission-telegram`, owned by the administrators and private to them and the system (`secureServiceDir`), with its settings, state, and logs. Tests use a fake `host` rooted in a temporary directory |
| `internal/bot/bot.go` | `Bot`, `New` (startup calls to Telegram, retried, errors with the token masked by `hideToken`), `request` (`place`, `withArgs`), `reply`, update dispatch (`dispatch`, `serveChat`, `handleUpdate`), panic recovery, `Background` (main's watcher), `SendHTML`/`OpenButton` for the watcher |
| `internal/bot/proxy.go` | `TelegramClient`: the HTTP client for every request to Telegram, through `-proxy` when it is set; `checkProxyAnswer` words an HTTP proxy's refusal, so that the proxy's own text, which may repeat its login, is never shown |
| `internal/bot/buttons.go` | The button router (`handleCallbackQuery`): verbs, v2.x `cmd:` buttons (`legacyPress`), `pressedTorrent`, `editPressed`, `answerCallback` |
| `internal/bot/card.go` | The torrent card: `cardFields`, `cardKeyboard`, actions (`a:`), removal (`y:`/`n:`), `sendCard`, `torrentFingerprint` |
| `internal/bot/screens.go` | Paged lists: `listing`, `listPage`, `replyList`, `fitNames`/`shorten`, and the `screenStore` of the last 500 list and question messages (`pg:`, `back`) |
| `internal/bot/files.go` | `/files` and its buttons (`fl:`, `fo:`, `fs:`, `fa:`, `c:`) |
| `internal/bot/status.go`, `digest.go` | `/status` (a pinned message updated every minute; `sr` button) and `/digest` (a summary every day, week, or month, its traffic from Transmission's cumulative statistics); both are saved in the state and run in the background from `Start` |
| `internal/bot/labels.go`, `queue.go`, `turtle.go` | `/labels` and `/setlabel` (RPC 16, Transmission 3.00), `/queue` and `/port`, `/turtle` with its schedule and limits |
| `internal/bot/commands.go` | `commandTable`: every command's name, aliases, arguments and help; dispatch, `/help` and the Telegram menu are generated from it |
| `internal/bot/telegram.go` | Sending: HTML helpers (`esc`, `plainText`), UTF-16 lengths, chunking between lines, `fitMessage`, the `.txt` fallback, `retryTelegram`, `edit`; `send` and `sendIn` take a `state.Place`, and `sendIn` returns the place a message went to |
| `internal/bot/migrate.go` | A group that became a supergroup: `followMigration` moves what the bot remembers (`state.Data.MoveChat`) to the new chat, which sending then uses |
| `internal/bot/topics.go` | Groups with topics: `topicOf` (the topic a message is in, which replies go to), and `forgetGoneTopic`, which drops what was set up in a deleted topic (`state.Data.ForgetTopic`) when sending finds it gone |
| `internal/bot/groups.go` | What counts in a group: `meantForUs`, which `handleUpdate` asks first, takes commands with their slash (`slashCommand`), links to torrents (`torrentLink`), torrent files, and text that replies to the bot (`repliesToUs`) |
| `internal/bot/format.go` | How torrents look: `torrentLine` (lists), `torrentBlock` (head, tail, active), `torrentCard` (info), icons, sizes, rates |
| `internal/bot/lists.go`, `info.go`, `session.go`, `settings.go`, `actions.go` | Commands by what they do |
| `internal/bot/live.go` | Live edits of the head, tail, active, speed and info replies |
| `internal/notify` | The `Watcher`: checks Transmission every `-watch-interval` and announces completions, outages, new errors and low disk space; `Kinds`, `Chats` and `KindsOf` say which chats and topics (`state.Place`) get what. `-transmission-logfile` is accepted but ignored |
| `internal/state` | The state file (`-state`/`TT_STATE`): `Data` is everything the bot remembers (last chat and topic, `/notify` choices, sorts, incomplete torrents and when the newest was added, menu, status messages, digests); `/notify`, `/status` and `/digest` are kept by `Place`, a chat and topic, written `-100123:45` (`place.go`); a file in which a topic has any of those is saved as format 2, any other as format 1, which 2.2 reads (it ignores `lastTopic`); a deleted topic's entries are removed (`ForgetTopic`); `Store.Update` saves atomically, 0600 |
| `internal/bot/notify.go`, `sorting.go` | `/notify`; each chat's sort order and `b.torrents` |
| `internal/logfile` | `-logfile`: a 0600 log file moved aside to `FILE.1` at 10 MiB |

Dependencies: `github.com/go-telegram/bot` (Telegram Bot API),
`github.com/pyed/transmission` (the RPC client, also maintained by pyed),
`github.com/dustin/go-humanize`, and `golang.org/x/sys` (the Windows service).

## Commands

```sh
go build ./... && go vet ./... && go test -count=1 ./...
GOARCH=386 go test -count=1 ./...          # 32-bit, as the 386/arm builds run
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.7.0 ./...
go mod tidy -diff
```

`go test -race` needs a C compiler; CI runs it on Linux. Always `set -o pipefail`
before piping test output into `tail` or `grep`, or a failure can hide.

```sh
go test ./internal/bot -run TestREADMEListsEveryCommand -update   # rewrite the README's command list
TT_TEST_TRANSMISSION_URL=http://localhost:9091/transmission/rpc TT_TEST_TRANSMISSION_AUTH=user:pass \
  go test -count=1 -run TestAgainstTransmission ./internal/bot/  # against a throwaway Transmission
```

CI's "Against Transmission" job runs `TestAgainstTransmission` against
linuxserver's Transmission 4.0.6 and 4.1.3 images, pinned by digest.

## Conventions

- Every handler gets the update's `ctx`, and every RPC and Telegram call takes
  it, so shutdown cancels work in flight.
- Never log or send the bot token, Transmission credentials, or a proxy's
  login. URLs go through `redact.URL` and request errors through
  `redact.Error`; configuration errors never repeat the URL. Telegram file
  URLs contain the token, so they are fetched in-process
  (`downloadTelegramFile`) and their errors are wrapped in
  `privateDownloadError`. Torrents uploaded in chat reach Transmission as
  metainfo, never as a URL.
- Every request to Telegram is made by `TelegramClient(cfg.Proxy)`: the
  library's (`WithHTTPClient`), file downloads (`b.telegram`), and the check
  of `-install`. Requests to Transmission use net/http's default transport
  (`internal/rpc`), which must stay as it is: a proxy set there would get them
  too. Transmission always follows `HTTP_PROXY` or `HTTPS_PROXY` by scheme,
  with `NO_PROXY` exclusions. Telegram follows `HTTPS_PROXY` and `NO_PROXY`
  only without an explicit proxy. Go reads these once per process and
  bypasses environment proxies for loopback addresses. Tests use
  `newTestProxy` (`internal/bot/proxy_test.go`), an HTTP or SOCKS5 proxy that
  alone knows the way to `telegram.invalid`, so that a request past it fails.
- Replies are HTML. Put everything that is not the bot's own markup (names,
  paths, errors, what users typed) through `esc`, and keep every tag within one
  line: long replies are split between lines. `TestRepliesAreValidHTMLAndShowNamesExactly`
  runs every command against hostile names; add new commands to it.
- A new command goes in `commandTable` only; the menu, `/help`, and dispatch
  follow, and `-update` rewrites the README's list from it
  (`TestREADMEListsEveryCommand` fails until it matches). Keep old names and
  aliases (`TestCommandsKeepTheirNamesAndAliases`), and give a new command a
  step in `TestAgainstTransmission` when it changes what Transmission does.
- Authorization is by user: `Config.Masters.Contains(username, userID)` for
  messages, and the same check on `cb.From` for button presses.
- In a group, `handleUpdate` ignores what is not meant for the bot
  (`meantForUs`), whoever sends it, before anything else: no reply, no log
  line, no `rememberChat`. In a private chat, every message is for the bot.
- Buttons: callback data is `<verb>:<arguments>`, at most 64 bytes, and names
  a torrent by ID and fingerprint (the first 16 characters of its info-hash,
  `torrentFingerprint`), so an old button never acts on another torrent that
  came to have its ID. Every press is answered, and only masters may press.
  Card (`a:`, `y:`, `n:`, `t:`, `c:`) and file (`fl:`, `fo:`, `fs:`, `fa:`)
  buttons carry all they need and work after restarts; `pg:`, `back` and
  `dd:` (the `/deldata` question) need the message in the `screenStore`, in
  memory, and say they are too old when it is gone. Removing data always asks
  first. A press ends the pressed card's live view (`stopLive`, which waits for
  an edit under way). The `cmd:` buttons of v2.x cards still work. Answers
  are cut to Telegram's 200 characters.
- A message with buttons is always one message (`send` cuts it with
  `fitMessage`, and `edit` cuts every edit): a reply in parts cannot be
  edited. Lists, files, and `/deldata`'s question cut long names with
  `fitNames` first, so that every entry shows.
- In a group with topics, each topic is a place of its own (`state.Place`):
  replies go to `r.place()` and what a button sends to `p.place()`, and
  `/notify`, `/status` and `/digest` are kept per place; sort orders and live
  views stay per chat. A command that hands its work on passes
  `r.withArgs(...)`, which keeps the topic. Topic 0 is a chat without topics,
  or its General topic; `topicOf` never gives 1.
- Messages and edits to a group that became a supergroup follow it
  (`migrate.go`); code that saves a place after sending uses `sendIn`'s.
- List commands make a `listing` in `b.listing`, which page buttons run again,
  so pages show fresh data; add a new list there and in `TestEveryListCommandHasPages`.
- Updates go through `dispatch`: the library hands them over one at a time
  (`WithNotAsyncHandlers`), and each master chat gets a queue and a goroutine
  of its own (`serveChat`), so a chat's commands run in order and chats run
  side by side. Shared state needs a lock. Background work goes through
  `b.launch`, which recovers panics and is counted in `b.wg` for shutdown;
  never block a chat's goroutine for long (live views run in the background
  through `startLive`, one per chat). `main` starts the watcher through
  `b.Background`, and the watcher recovers a panic in a check.
- Anything the bot must remember across restarts is a field of `state.Data`;
  change it with `Store.Update`, and only when it changed (every update writes
  and syncs the file). A save that fails keeps the change in memory and is
  logged, never fatal.
- Lists go through `b.torrents(ctx, chatID)`, which applies the chat's saved
  sort (stable, ties by ID); don't use the client's global `SetSort`.
- The watcher knows torrents by info-hash (IDs change when Transmission
  restarts), asks only for `watchFields`, and is tested through `check` with a
  fake clock and an in-memory `fakeTransmission` (`internal/notify`), which
  gives only the fields asked for. Until a chat uses `/notify`, completions
  and outages go to `state.Data.LastChat`. A torrent done when first seen is
  announced when it was added since the last look and downloaded anything
  (`finishedUnseen`): small ones finish between two looks. It goes by
  `addedDate`, never `doneDate`, which Transmission rewrites.
- Commands that take IDs and then free text (`/move`, `/setlabel`) take the
  leading numbers as IDs and the rest as the text, so folders may have spaces.
- `/add` options (`d=`, `l=`, `paused`) are parsed by `parseAddOptions`, also
  from a `.torrent` file's caption; labels are set with `torrent-set` after the
  add, since `torrent-add` takes them only from Transmission 4.0.
- Actions on several torrents look them up in one request
  (`torrentsNamed`), act in one more, and reply once (`summary`).
- Tests drive handlers directly against in-process fakes: `newFakeTelegram`
  (`internal/bot/testhelpers_test.go`: `script` scripts a method's answers,
  `callCount`, `sentTexts`/`sentChats`/`sentParseModes`/`sentDocuments`,
  `editsOf`, `waitForSent`) and `newFakeTransmission`
  (`internal/bot/actions_test.go`: `torrents`, `session`, `stats`,
  `addAnswer`, `stall`; `torrent-get` honours requested IDs). `req(args...)`
  is a command in chat 42, `message`/`messageIn` an update from master 12345
  in a supergroup, where commands need their slash.
  Add a regression test with every fix, and prove new tests can fail by
  breaking the code they guard.
- Timing-based tests use generous margins and run `-count=30` once before
  committing.
- Background loops (`watchStatus`, `watchDigest`) start in `Start` through
  `b.launch`, look once at once and then every minute; tests call
  `checkStatus`/`checkDigest` directly, with the clock set through `b.now`.

## Transmission facts (verified in its source)

- Torrent status: 0 stopped, 1 check pending, 2 checking, 3 download pending,
  4 downloading, 5 seed pending, 6 seeding.
- RPC answers HTTP 409 with `X-Transmission-Session-Id` until a request carries
  that header; `pyed/transmission` retries once with it.
- `torrent-get` with `ids: "recently-active"` returns the torrents active in the
  last 60 seconds plus a `removed` list of IDs.
- `torrent-add` answers `torrent-duplicate` for a torrent it already has;
  `pyed/transmission`'s `AddTorrent` returns either as if added.
- Speed limits are KB/s; a limit of 0 with the limit enabled stalls transfers.
  Alternative-speed times are minutes after midnight, and its day field is a
  bitmask (Sunday 1 … Saturday 64).
- Labels need RPC version 16 (Transmission 3.00).
- `doneDate` is not when a torrent was downloaded: 4.x sets it to `addedDate`
  for one added with its data, and 4.1 also to now when verifying finds one
  complete, or when it starts with one that has none. `addedDate` stays, and
  `downloadedEver` is 0 for data that was there already.
- In 4.x, a torrent has a tracker error only when its one tracker answers with
  one: never for one of several trackers, or for one that cannot be reached.
- Every torrent counts as recently active when Transmission starts.
- Refusals are web pages: 401 for a wrong password, and 403 once there were
  100 (in 4.x, if set to) until it restarts; 403 for an address not in
  `rpc-whitelist`; 421 for a host name not in `rpc-host-whitelist`, unless it
  asks for a password.
- Completion log lines: 3.x writes `NAME State changed from "Incomplete" to
  "Complete"` at info level, translated, with "Done" when some files are
  skipped. 4.x writes it unquoted at trace level, after a level token, so
  logfile-based notifications cannot work there.
- Transmission 4.1.0 (RPC 18, semver 6.0.0) added JSON-RPC 2.0 with snake_case
  names; the old protocol, which `pyed/transmission` speaks, is deprecated but
  still served.

## Telegram facts

- Message text is limited to 4,096 UTF-16 code units after entities are
  parsed; callback answers to 200; callback data to 64 bytes.
- With privacy mode on, a bot in a group sees only commands addressed to it and
  replies; with privacy mode off, or as an admin, it sees every message.
  Service messages, such as someone being added, come in either case.
- go-telegram/bot runs every update's handler in its own goroutine unless
  `WithNotAsyncHandlers` is set.
- A private chat's ID is the user's ID.
- A group upgraded to a supergroup becomes a new chat: requests to the old ID
  fail with 400 and `migrate_to_chat_id`, which go-telegram/bot returns as
  `*MigrateError`.
- In a group with topics (a forum), a message in a topic has
  `is_topic_message` and the topic's ID as `message_thread_id`; one in the
  General topic has neither. Replies in a group without topics carry a
  `message_thread_id` too, without `is_topic_message`. A message sent without
  `message_thread_id` goes to General; sending with 1, General's ID, fails
  with "message thread not found", as sending to a deleted topic does. A
  closed topic answers `TOPIC_CLOSED` unless the bot can manage topics.
- In a topic, a message that replies to none has the service message that
  created the topic (`forum_topic_created`) as its `reply_to_message`: the
  bot's own, in a topic the bot created.

## Git and releases

- Never commit, push, or tag without the user asking; branch first when on
  `master`, and never name a branch like a release tag.
- Commit messages: imperative subject with a conventional prefix (`fix:`,
  `feat:`, `build:`, `ci:`, `docs:`, `refactor:`, `test:`), then a body that
  explains the problem and the change. End with the `Co-Authored-By` trailer the
  system provides.
- Pushing a `v*` tag runs `.github/workflows/release.yml`: it runs all of CI
  (`ci.yml`, through `workflow_call`; CI's own `push` trigger is for branches
  only), builds archives for 11 platforms with checksums, attests their build
  provenance, publishes a GitHub release whose notes are the annotated tag's
  message after its first line (then GitHub's list of merged pull requests),
  and then pushes a five-platform image, also attested, to
  `ghcr.io/pyed/transmission-telegram` (tags `X.Y.Z`, `X.Y`, `vX.Y.Z`,
  `latest`). A tag with a `-`, such as `v2.3.0-rc.1`, is a pre-release. CI
  builds the same five platforms on every push. Never re-create a pushed tag;
  bump the patch version instead.
- Go versions: `go.mod` says `go 1.26.0` with `toolchain go1.26.12`; CI tests
  Go 1.26.12 and 1.27.5, and releases and the Docker build use 1.27.5. When
  govulncheck reports a fixed standard-library vulnerability, move the
  toolchain line, the CI matrix, `release.yml`, and the Dockerfile's `golang`
  image together.
- The Dockerfile's runtime stage must stay free of `RUN` steps, so buildx can
  build every platform without emulation.
- A tag message's lines that start with `#` are dropped by git's default
  cleanup, so release notes use bold lines, not Markdown headings.
- Dependabot opens monthly grouped updates for Go modules, Actions, and the
  Docker base images.
