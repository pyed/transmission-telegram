package bot

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/pyed/transmission-telegram/v2/internal/config"
	"github.com/pyed/transmission-telegram/v2/internal/state"
)

// In a group, the bot acts only on what is meant for it. It takes no notice
// of the rest: it answers nothing, asks nothing of Telegram or Transmission,
// logs nothing, and notifications do not start going to the group. In a
// private chat, it takes every message as one for it.
func TestInAGroupOnlyWhatIsForTheBotCounts(t *testing.T) {
	const (
		ignored = "ignored"  // as if the message had not come
		noReply = "no reply" // nothing to do, but the chat is the last one used
		stopped = "<b>Stopped:</b> all torrents"
		added   = "<b>Added:</b> <code>7</code> Test Torrent"
		unknown = "No such command, try /help"
	)
	const botID = 123456 // testBotToken's
	text := func(text string) models.Message { return models.Message{Text: text} }
	replyTo := func(to *models.Message, reply models.Message) models.Message {
		reply.ReplyToMessage = to
		return reply
	}
	file := func(name, mimeType string) models.Message {
		return models.Message{Document: &models.Document{FileID: "test-file-id", FileName: name, MimeType: mimeType}}
	}
	ours := &models.Message{Text: "✅ Finished", From: &models.User{ID: botID, IsBot: true}}
	theirs := &models.Message{Text: "what now?", From: &models.User{ID: 999}}
	// In a topic, a message that replies to none has the one that created
	// the topic here, which may be the bot's own.
	topicStart := &models.Message{From: &models.User{ID: botID, IsBot: true}, ForumTopicCreated: &models.ForumTopicCreated{Name: "Films"}}

	for _, test := range []struct {
		name           string
		message        models.Message
		group, private string // what the bot does in each
	}{
		{"talk that starts as a command does", text("stop all the noise please"), ignored, stopped},
		{"talk", text("good morning"), ignored, unknown},
		{"a command's name without the slash", text("stop all"), ignored, stopped},
		{"a link", text("https://example.com/news"), ignored, added},
		{"a link with .torrent only in its query", text("https://example.com/get?file=ubuntu.torrent"), ignored, added},
		{"a magnet link after talk", text("see magnet:?xt=urn:btih:abc"), ignored, unknown},
		{"a path", text("/mnt/films is full"), ignored, unknown},
		{"a slash", text("/ is full"), ignored, noReply},
		{"a file", file("manual.pdf", "application/pdf"), ignored, added},
		{"a file that is a reply to the bot", replyTo(ours, file("manual.pdf", "application/pdf")), ignored, added},
		{"a photo", models.Message{Photo: []models.PhotoSize{{FileID: "test-file-id"}}}, ignored, noReply},
		{"someone being added", models.Message{NewChatMembers: []models.User{{ID: botID, IsBot: true}}}, ignored, noReply},
		{"a reply to someone else", replyTo(theirs, text("stop all")), ignored, stopped},
		{"talk in a topic the bot created", replyTo(topicStart, text("stop all")), ignored, stopped},
		{"another bot's command", text("/stop@OtherBot all"), ignored, ignored},
		{"another bot's command in a reply to the bot", replyTo(ours, text("/stop@OtherBot all")), ignored, ignored},

		{"a command", text("/stop all"), stopped, stopped},
		{"a command with the bot's name", text("/Stop@" + testBotUsername + " all"), stopped, stopped},
		{"a command in a reply to someone else", replyTo(theirs, text("/stop all")), stopped, stopped},
		{"a command in a topic the bot created", replyTo(topicStart, text("/stop all")), stopped, stopped},
		{"a command there is not", text("/nosuch"), unknown, unknown},
		{"a magnet link", text("magnet:?xt=urn:btih:abc"), added, added},
		{"a magnet link with options", text("MAGNET:?xt=urn:btih:abc d=/films paused"),
			added + " · in <code>/films</code> · paused", added + " · in <code>/films</code> · paused"},
		{"a link to a .torrent file", text("https://example.com/ubuntu.torrent"), added, added},
		{"any link with /add", text("/add https://example.com/news"), added, added},
		{"a reply to the bot", replyTo(ours, text("stop all")), stopped, stopped},
		{"a link in a reply to the bot", replyTo(ours, text("https://example.com/news")), added, added},
		{"talk in a reply to the bot", replyTo(ours, text("thank you")), unknown, unknown},
		{"a .torrent file", file("ubuntu.torrent", ""), added, added},
		{"a .torrent file in capitals", file("UBUNTU.TORRENT", "application/octet-stream"), added, added},
		{"a torrent file by its type", file("download", "application/x-bittorrent"), added, added},
	} {
		for _, chat := range []models.Chat{
			{ID: -4001, Type: models.ChatTypeGroup},
			{ID: -1001, Type: models.ChatTypeSupergroup},
			{ID: 12345, Type: models.ChatTypePrivate},
		} {
			t.Run(test.name+"/"+string(chat.Type), func(t *testing.T) {
				b, ft, fts := buttonBot(t)
				b.username = testBotUsername
				ft.fileBytes = fakeTorrent
				var logs strings.Builder
				b.Logger = slog.New(slog.NewTextHandler(&logs, nil))
				// requests counts those made to Telegram and Transmission.
				requests := func() int {
					ft.mu.Lock()
					defer ft.mu.Unlock()
					fts.mu.Lock()
					defer fts.mu.Unlock()
					n := len(fts.rpcMethods)
					for _, calls := range ft.calls {
						n += calls
					}
					return n
				}
				before := requests()

				sent := test.message
				sent.From, sent.Chat = &models.User{ID: 12345}, chat
				b.handleUpdate(context.Background(), nil, &models.Update{Message: &sent})

				want := test.group
				if chat.Type == models.ChatTypePrivate {
					want = test.private
				}
				var last int64
				b.State.Read(func(data *state.Data) { last = data.LastChat })
				got := strings.Join(ft.sentTexts(), "\n")
				switch {
				case got != "":
				case last == chat.ID:
					got = noReply
				default:
					got = ignored
				}
				if got != want {
					t.Errorf("the bot's answer: %q, want %q", got, want)
				}
				if used := last == chat.ID; used != (want != ignored) {
					t.Errorf("notifications go to chat %d, after a message in %d", last, chat.ID)
				}
				if made := requests() - before; want == ignored && made != 0 {
					t.Errorf("an ignored message made %d requests", made)
				}
				if want == ignored && logs.Len() != 0 {
					t.Errorf("an ignored message was logged:\n%s", logs.String())
				}
			})
		}
	}
}

// Links to .torrent files are known by their path, whatever else they carry,
// and by nothing else.
func TestTorrentLinks(t *testing.T) {
	for link, want := range map[string]bool{
		"magnet:?xt=urn:btih:abc&dn=50%":                    true,
		"Magnet:?xt=urn:btih:abc":                           true,
		"http://example.com/ubuntu.torrent":                 true,
		"HTTPS://example.com:8080/a/Ubuntu%2026.TORRENT":    true,
		"https://example.com/ubuntu.torrent?passkey=x/y":    true,
		"https://example.com/ubuntu.torrent#files":          true,
		"https://example.com/100%_free.torrent":             true, // not a valid escape, but sites make such links
		"https://example.com/":                              false,
		"https://example.com/ubuntu.torrents":               false,
		"https://example.com/ubuntu.torrent/comments":       false,
		"https://example.com/get?file=ubuntu.torrent":       false,
		"https://example.com/get#/ubuntu.torrent":           false,
		"https://example.torrent":                           false,
		"https://example.com?from=https://x/ubuntu.torrent": false,
		"ftp://example.com/ubuntu.torrent":                  false,
		"ubuntu.torrent":                                    false,
	} {
		if got := torrentLink.MatchString(link); got != want {
			t.Errorf("%s is a link to a torrent: %v, want %v", link, got, want)
		}
	}
}

// Only explicit requests can add ordinary links alongside torrent links.
func TestMixedLinksInGroups(t *testing.T) {
	const file = "https://example.com/a.torrent"
	const news = "https://example.com/news"
	const magnet = "magnet:?xt=urn:btih:abc"
	const mixed = file + " " + news + " " + magnet + " paused"
	for _, test := range []struct {
		name  string
		chat  models.ChatType
		text  string
		reply bool
		want  []string
	}{
		{"group", models.ChatTypeGroup, mixed, false, []string{file, magnet}},
		{"supergroup", models.ChatTypeSupergroup, mixed, false, []string{file, magnet}},
		{"command", models.ChatTypeGroup, "/add " + mixed, false, []string{file, news, magnet}},
		{"reply", models.ChatTypeSupergroup, mixed, true, []string{file, news, magnet}},
		{"private", models.ChatTypePrivate, mixed, false, []string{file, news, magnet}},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, _, fts := buttonBot(t)
			update := message(test.text)
			update.Message.Chat.Type = test.chat
			if test.reply {
				update.Message.ReplyToMessage = &models.Message{From: &models.User{ID: b.API.ID(), IsBot: true}}
			}
			b.handleUpdate(context.Background(), nil, update)
			adds := fts.addRequests()
			if len(adds) != len(test.want) {
				t.Fatalf("got %d adds, want %d: %q", len(adds), len(test.want), adds)
			}
			for i, link := range test.want {
				if !strings.Contains(adds[i], link) || !strings.Contains(adds[i], `"paused":true`) {
					t.Errorf("add %d = %s, want %s paused", i, adds[i], link)
				}
			}
		})
	}
}

// Strangers' talk in a group is ignored as a master's is. What they send the
// bot is logged with their user ID, as the README says, and in setup mode it
// is answered with it.
func TestStrangersInAGroup(t *testing.T) {
	ft := newFakeTelegram(t)
	b := newTestBot(t, ft.newBot(t), nil)
	b.username = testBotUsername
	var logs strings.Builder
	b.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	ctx := context.Background()

	for _, test := range []struct {
		masters config.MasterSlice
		replies int // to a command
	}{{config.MasterSlice{"999"}, 0}, {config.MasterSlice{config.SetupMaster}, 1}} {
		b.Config.Masters = test.masters
		logs.Reset()
		b.handleUpdate(ctx, nil, message("good morning"))
		if texts := ft.sentTexts(); len(texts) != 0 || logs.Len() != 0 {
			t.Fatalf("masters %q: talk was answered %q and logged %q", test.masters, texts, logs.String())
		}
		b.handleUpdate(ctx, nil, message("/start@OtherBot"))
		if texts := ft.sentTexts(); len(texts) != 0 || logs.Len() != 0 {
			t.Errorf("masters %q: another bot's command was answered %q and logged %q", test.masters, texts, logs.String())
		}
		logs.Reset()
		b.handleUpdate(ctx, nil, message("/start@"+testBotUsername))
		if !strings.Contains(logs.String(), "user_id=12345") {
			t.Errorf("masters %q: a stranger's command was logged as %q", test.masters, logs.String())
		}
		if texts := ft.sentTexts(); len(texts) != test.replies || len(texts) > 0 && !strings.Contains(texts[0], "<code>12345</code>") {
			t.Errorf("masters %q: a stranger's command was answered %q, want %d replies", test.masters, texts, test.replies)
		}
	}
}
