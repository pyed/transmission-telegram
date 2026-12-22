package bot

import (
	"regexp"
	"strings"

	"github.com/go-telegram/bot/models"
)

// In a group, the bot may see every message: Telegram shows them all to an
// admin, which pinning /status takes, and to a bot with privacy mode off.
// People there talk to each other, so the bot acts only on what is meant for
// it, and "stop all the noise please" stops no torrents. In a private chat,
// every message is meant for it.

// slashCommand matches a command with its slash. A word with a second slash
// is a path, as in "/mnt/films is full".
var slashCommand = regexp.MustCompile(`^/[^/@][^/]*$`)

// torrentLink matches a magnet link, and a web link whose path ends in
// .torrent; any other may be one that people share with each other.
var torrentLink = regexp.MustCompile(`(?i)^(magnet:|https?://[^/?#]+/[^?#]*\.torrent([?#]|$))`)

func inGroup(message *models.Message) bool {
	return message.Chat.Type == models.ChatTypeGroup || message.Chat.Type == models.ChatTypeSupergroup
}

// meantForUs reports whether a message is meant for the bot: in a group, one
// that starts with a command or a link to a torrent, a torrent file, or text
// that replies to the bot. A command may still be another bot's, which
// addressedToUs tells.
func (b *Bot) meantForUs(message *models.Message, words []string) bool {
	if !inGroup(message) {
		return true
	}
	if len(words) == 0 {
		return isTorrentFile(message.Document)
	}
	return slashCommand.MatchString(words[0]) || torrentLink.MatchString(words[0]) || b.repliesToUs(message)
}

// isTorrentFile reports whether a document, if there is one, is a .torrent
// file, by its name or its type.
func isTorrentFile(document *models.Document) bool {
	return document != nil && (strings.HasSuffix(strings.ToLower(document.FileName), ".torrent") ||
		strings.EqualFold(document.MimeType, "application/x-bittorrent"))
}

// repliesToUs reports whether a message replies to one of the bot's own. In
// a topic, a message that replies to none carries the one that created the
// topic instead, which is no reply to the bot, even if the bot created it.
func (b *Bot) repliesToUs(message *models.Message) bool {
	to := message.ReplyToMessage
	return to != nil && to.ForumTopicCreated == nil && to.From != nil && to.From.ID == b.API.ID()
}
