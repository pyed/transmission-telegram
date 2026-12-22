// Package notify watches Transmission and tells chats what happened:
// torrents that finished or got an error, Transmission going down and
// coming back, and disk space running low.
package notify

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/pyed/transmission"
	"github.com/pyed/transmission-telegram/v2/internal/redact"
	"github.com/pyed/transmission-telegram/v2/internal/state"
)

// The kinds of notification a chat can choose with /notify.
const (
	Completed = "completed"
	Outages   = "outages"
	Errors    = "errors"
	Disk      = "disk"
)

// Kinds are every kind of notification, in the order /notify shows them.
var Kinds = []string{Completed, Outages, Errors, Disk}

// DefaultKinds are the notifications a chat gets until one chooses with
// /notify.
var DefaultKinds = []string{Completed, Outages}

const (
	defaultInterval = 10 * time.Second
	// fullSyncInterval is how often the watcher lists every torrent, rather
	// than only those active lately, to set right anything it missed.
	fullSyncInterval = 5 * time.Minute
	// recentWindow is how far back Transmission's "recently-active" reaches
	// (a minute), less a margin: after a longer gap the watcher lists every
	// torrent.
	recentWindow = 50 * time.Second
	// clockDifference is how far Transmission's clock may be behind the
	// bot's before a torrent added since the last look seems older than it.
	clockDifference = 5 * time.Minute
	// outageFailureThreshold is how many checks in a row must fail before
	// chats hear that Transmission is down.
	outageFailureThreshold = 3
	// diskInterval is how often free space is checked.
	diskInterval = 5 * time.Minute
	// maxSingleEvents is the most completions announced one message each;
	// more in one check come together.
	maxSingleEvents = 3
	// maxListed is the most torrents one notification names.
	maxListed = 30
	// maxPending and pendingLifetime bound the notifications kept to send
	// again after Telegram failed to take them.
	maxPending      = 100
	pendingLifetime = 24 * time.Hour
)

const (
	outageMessage   = "⚠️ Transmission is unreachable. I’ll keep retrying."
	recoveryMessage = "✅ Transmission is reachable again."
)

// watchFields are the torrent fields the watcher needs: a few, rather than
// the dozens a list fetches, since it asks every few seconds.
var watchFields = []string{
	"id", "hashString", "name", "status", "percentDone", "metadataPercentComplete",
	"sizeWhenDone", "error", "errorString", "addedDate", "downloadedEver",
}

// Transmission is what the watcher asks Transmission;
// *transmission.Client has it.
type Transmission interface {
	GetTorrentsByIDs(ctx context.Context, ids []int, fields ...string) (transmission.Torrents, error)
	GetRecentlyActive(ctx context.Context, fields ...string) (transmission.Torrents, []int, error)
	GetSession(ctx context.Context) (*transmission.Session, error)
	FreeSpace(ctx context.Context, path string) (freeBytes, totalBytes int64, err error)
}

// Sender sends an HTML message to a chat, or a topic of one, with markup
// unless it is nil.
type Sender func(ctx context.Context, to state.Place, text string, markup models.ReplyMarkup) error

// Watcher checks Transmission every Interval and tells the chats, and
// topics, that want them about what happened. Run it once.
type Watcher struct {
	Transmission Transmission
	State        *state.Store
	Send         Sender
	Logger       *slog.Logger
	// Interval is the time between checks; 10 seconds when zero.
	Interval time.Duration
	// LowDisk is the free space, in bytes, below which chats that want them
	// get a warning; 0 turns the warnings off.
	LowDisk uint64
	// Open, when set, gives a notification about one torrent a button that
	// opens the torrent's card.
	Open func(id int, hash string) models.ReplyMarkup

	now func() time.Time // tests set the clock

	initialized bool
	ids         map[int]string    // torrent ID to info-hash
	done        map[string]bool   // info-hash to whether it is done
	failed      map[string]string // info-hash to the error last seen
	away        map[string]bool   // possible offline completions awaiting reliable progress
	saved       []string          // the incomplete torrents as last saved
	newest      int64             // when the newest torrent seen was added, by Transmission's clock
	savedNewest int64             // newest as last saved
	hasBaseline bool              // a previous check was saved, even if it found no torrents
	lastCheck   time.Time
	lastFull    time.Time

	failures       int
	outageNotified bool

	diskLow  bool
	lastDisk time.Time

	pending []pendingMessage
}

// pendingMessage is a notification Telegram did not take, to try again.
type pendingMessage struct {
	to     state.Place
	text   string
	markup models.ReplyMarkup
	since  time.Time
}

// Run checks Transmission until ctx ends: once at once, so that what
// happened while the bot was away is told promptly, then every Interval.
func (w *Watcher) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = defaultInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		w.checkSafely(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// checkSafely checks once; a panic is logged, and the next check goes on,
// rather than ending notifications, or the bot.
func (w *Watcher) checkSafely(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.Logger.Error("Recovered from a panic in the notification watcher", "panic", recovered, "stack", string(debug.Stack()))
		}
	}()
	w.check(ctx)
}

func (w *Watcher) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

// check looks at Transmission once and announces what changed since the
// last look.
func (w *Watcher) check(ctx context.Context) {
	now := w.clock()
	w.resendPending(ctx, now)

	full := !w.initialized || now.Sub(w.lastFull) >= fullSyncInterval || now.Sub(w.lastCheck) > recentWindow
	var torrents transmission.Torrents
	var removed []int
	var err error
	if full {
		torrents, err = w.Transmission.GetTorrentsByIDs(ctx, nil, watchFields...)
	} else {
		torrents, removed, err = w.Transmission.GetRecentlyActive(ctx, watchFields...)
	}
	if err != nil {
		if ctx.Err() == nil {
			w.unanswered(ctx, err)
		}
		return
	}
	w.answered(ctx)
	lastLook := w.lastCheck
	w.lastCheck = now

	if !w.initialized {
		w.ids = make(map[int]string)
		w.done = make(map[string]bool)
		w.failed = make(map[string]string)
		w.away = make(map[string]bool)
		w.State.Read(func(data *state.Data) {
			w.saved = slices.Clone(data.Incomplete)
			if data.LastAdded != nil {
				w.newest, w.savedNewest = *data.LastAdded, *data.LastAdded
				w.hasBaseline = true
			}
			for _, hash := range data.Incomplete {
				w.away[hash] = true
			}
		})
	}
	if full {
		w.lastFull = now
		w.forgetAllBut(torrents)
	}
	for _, id := range removed {
		w.forget(w.ids[id])
		delete(w.ids, id)
	}

	var completed, failing transmission.Torrents
	var finishedAway transmission.Torrents
	for _, t := range torrents {
		w.ids[t.ID] = t.HashString
		w.newest = max(w.newest, t.AddedDate)
		if t.Status == transmission.StatusChecking || t.Status == transmission.StatusCheckPending {
			// Progress means nothing until verifying ends. At startup keep
			// the old completion status so the next check doesn't mistake
			// a recently announced torrent for a new download.
			if !w.initialized && !w.away[t.HashString] {
				if w.finishedUnseen(t, lastLook) {
					w.away[t.HashString] = true
				} else {
					w.done[t.HashString] = true
				}
			}
			continue
		}
		isDone := t.MetadataPercentComplete >= 1 && t.PercentDone >= 1
		wasDone, known := w.done[t.HashString]
		w.done[t.HashString] = isDone
		switch {
		case w.away[t.HashString]:
			delete(w.away, t.HashString)
			if isDone {
				finishedAway = append(finishedAway, t)
			}
		case known && !wasDone && isDone:
			completed = append(completed, t)
		case !known && isDone && w.finishedUnseen(t, lastLook):
			if w.initialized {
				completed = append(completed, t)
			} else {
				finishedAway = append(finishedAway, t)
			}
		}

		if t.Error == transmission.ErrorTrackerError || t.Error == transmission.ErrorLocalError {
			if w.initialized && w.failed[t.HashString] != t.ErrorString {
				failing = append(failing, t)
			}
			w.failed[t.HashString] = t.ErrorString
		} else {
			delete(w.failed, t.HashString)
		}
	}
	w.initialized = true

	if len(finishedAway) > 0 {
		w.announce(ctx, Completed, listed("✅ <b>Finished while the bot was away:</b>", finishedAway), nil)
	}
	w.announceCompleted(ctx, completed)
	w.announceErrors(ctx, failing)
	w.saveSeen()
	w.checkDisk(ctx, now)
}

// finishedUnseen reports whether t, which is done the first time the watcher
// sees it, was added and downloaded since the last look, as a small torrent
// is within seconds. One added with its data there already downloaded
// nothing. At the first look, t must be newer than every torrent the bot
// knew when it last ran, by Transmission's own clock.
func (w *Watcher) finishedUnseen(t *transmission.Torrent, lastLook time.Time) bool {
	if t.DownloadedEver == 0 {
		return false
	}
	if w.initialized {
		return t.AddedDate >= lastLook.Add(-clockDifference).Unix()
	}
	return w.hasBaseline && t.AddedDate > w.savedNewest
}

// forgetAllBut forgets the torrents not in torrents, which are all there
// are, including those not done when the bot last ran that were removed
// while it was away: they would otherwise stay in the state for good.
func (w *Watcher) forgetAllBut(torrents transmission.Torrents) {
	present := make(map[string]bool, len(torrents))
	for _, t := range torrents {
		present[t.HashString] = true
	}
	for id, hash := range w.ids {
		if !present[hash] {
			delete(w.ids, id)
		}
	}
	for hash := range w.away {
		if !present[hash] {
			delete(w.away, hash)
		}
	}
	for hash := range w.done {
		if !present[hash] {
			w.forget(hash)
		}
	}
}

func (w *Watcher) forget(hash string) {
	delete(w.done, hash)
	delete(w.failed, hash)
}

// announceCompleted tells chats about finished torrents: a message each,
// or one for them all when many finished together, as after a recheck.
func (w *Watcher) announceCompleted(ctx context.Context, completed transmission.Torrents) {
	if len(completed) > maxSingleEvents {
		w.announce(ctx, Completed, listed(fmt.Sprintf("✅ <b>%d torrents finished:</b>", len(completed)), completed), nil)
		return
	}
	for _, t := range completed {
		text := fmt.Sprintf("✅ <b>Finished:</b> <code>%d</code> %s", t.ID, html.EscapeString(t.Name))
		if t.SizeWhenDone > 0 {
			text += " (" + humanize.Bytes(t.SizeWhenDone) + ")"
		}
		w.announce(ctx, Completed, text, w.open(t))
	}
}

// announceErrors tells chats about torrents with a new error, one message
// for each error message, so that a tracker failing every torrent makes one.
// Tracker warnings, such as a tracker not answering for a while, are not
// errors.
func (w *Watcher) announceErrors(ctx context.Context, failing transmission.Torrents) {
	var messages []string
	groups := make(map[string]transmission.Torrents)
	for _, t := range failing {
		if _, seen := groups[t.ErrorString]; !seen {
			messages = append(messages, t.ErrorString)
		}
		groups[t.ErrorString] = append(groups[t.ErrorString], t)
	}
	for _, message := range messages {
		group := groups[message]
		reason := "<i>" + html.EscapeString(message) + "</i>"
		if len(group) == 1 {
			w.announce(ctx, Errors, fmt.Sprintf("⚠️ <b>Error:</b> <code>%d</code> %s\n%s", group[0].ID, html.EscapeString(group[0].Name), reason), w.open(group[0]))
			continue
		}
		w.announce(ctx, Errors, listed(fmt.Sprintf("⚠️ <b>%d torrents have an error:</b> %s", len(group), reason), group), nil)
	}
}

// listed is a heading over torrents, a line each, as many as a notification
// names.
func listed(heading string, torrents transmission.Torrents) string {
	lines := []string{heading}
	for i, t := range torrents {
		if i == maxListed {
			lines = append(lines, fmt.Sprintf("…and %d more", len(torrents)-maxListed))
			break
		}
		lines = append(lines, fmt.Sprintf("<code>%d</code> %s", t.ID, html.EscapeString(t.Name)))
	}
	return strings.Join(lines, "\n")
}

// saveSeen saves which torrents are not done yet, and when the newest was
// added, when either changed, so that the next start can tell which finished
// while the bot was away. Torrents not seen since the bot started, as while
// they are verified, keep their place.
func (w *Watcher) saveSeen() {
	var incomplete []string
	for hash, done := range w.done {
		if !done {
			incomplete = append(incomplete, hash)
		}
	}
	for hash := range w.away {
		incomplete = append(incomplete, hash)
	}
	slices.Sort(incomplete)
	incomplete = slices.Compact(incomplete)
	if w.hasBaseline && slices.Equal(incomplete, w.saved) && w.newest == w.savedNewest {
		return
	}
	if err := w.State.Update(func(data *state.Data) { data.Incomplete, data.LastAdded = incomplete, new(w.newest) }); err != nil {
		w.Logger.Warn("Could not save which torrents are not done", "error", err)
	}
	w.saved, w.savedNewest = incomplete, w.newest
	w.hasBaseline = true
}

// unanswered counts a failed check, and tells chats once Transmission has
// not answered several in a row.
func (w *Watcher) unanswered(ctx context.Context, err error) {
	w.failures++
	if w.failures == 1 {
		w.Logger.Warn("Notification watcher lost contact with Transmission", "error", redact.Error(err))
	}
	if w.failures >= outageFailureThreshold && !w.outageNotified {
		w.outageNotified = w.announce(ctx, Outages, html.EscapeString(outageMessage), nil) > 0
	}
}

// answered tells the chats that heard of an outage that it is over.
func (w *Watcher) answered(ctx context.Context) {
	if w.failures >= outageFailureThreshold {
		w.Logger.Info("Notification watcher reconnected to Transmission")
		if w.outageNotified {
			w.announce(ctx, Outages, html.EscapeString(recoveryMessage), nil)
		}
	}
	w.failures = 0
	w.outageNotified = false
}

// checkDisk warns chats that want it when free space where Transmission
// downloads falls below LowDisk; once more only after it has recovered.
func (w *Watcher) checkDisk(ctx context.Context, now time.Time) {
	if w.LowDisk == 0 || now.Sub(w.lastDisk) < diskInterval || len(w.chatsFor(Disk)) == 0 {
		return
	}
	w.lastDisk = now
	session, err := w.Transmission.GetSession(ctx)
	if err != nil {
		return
	}
	free, _, err := w.Transmission.FreeSpace(ctx, session.DownloadDir)
	if err != nil || free < 0 {
		return
	}
	switch {
	case uint64(free) < w.LowDisk && !w.diskLow:
		w.diskLow = true
		w.announce(ctx, Disk, fmt.Sprintf("💾 <b>Low disk space:</b> %s free in <code>%s</code>, below %s",
			humanize.Bytes(uint64(free)), html.EscapeString(session.DownloadDir), humanize.Bytes(w.LowDisk)), nil)
	case uint64(free) >= w.LowDisk+w.LowDisk/10:
		w.diskLow = false
	}
}

// announce sends text, with markup unless it is nil, to the chats and
// topics that want notifications of kind, and returns how many there were.
func (w *Watcher) announce(ctx context.Context, kind, text string, markup models.ReplyMarkup) int {
	places := w.chatsFor(kind)
	for _, to := range places {
		if err := w.Send(ctx, to, text, markup); err != nil {
			w.sendFailed(pendingMessage{to: to, text: text, markup: markup, since: w.clock()}, err)
		}
	}
	return len(places)
}

// open is the button that opens t's card, or nil without Open.
func (w *Watcher) open(t *transmission.Torrent) models.ReplyMarkup {
	if w.Open == nil {
		return nil
	}
	return w.Open(t.ID, t.HashString)
}

func (w *Watcher) chatsFor(kind string) []state.Place {
	var places []state.Place
	w.State.Read(func(data *state.Data) { places = Chats(data, kind) })
	return places
}

// sendFailed keeps a notification Telegram did not take, unless it refused
// it for good, to send again at the next check.
func (w *Watcher) sendFailed(message pendingMessage, err error) {
	if refused(err) {
		w.Logger.Warn("Telegram refused a notification", "chat_id", message.to.Chat, "topic", message.to.Topic, "error", err)
		return
	}
	if len(w.pending) >= maxPending {
		w.Logger.Warn("Dropping a notification Telegram did not take: too many are waiting",
			"chat_id", message.to.Chat, "topic", message.to.Topic)
		return
	}
	w.pending = append(w.pending, message)
}

// resendPending tries the notifications Telegram did not take again, in
// order, for up to a day.
func (w *Watcher) resendPending(ctx context.Context, now time.Time) {
	waiting := w.pending
	w.pending = nil
	for i, message := range waiting {
		if now.Sub(message.since) > pendingLifetime {
			continue
		}
		if err := w.Send(ctx, message.to, message.text, message.markup); err != nil {
			if refused(err) {
				continue
			}
			// Telegram still does not answer: keep this and the rest.
			w.pending = append(w.pending, waiting[i:]...)
			return
		}
	}
}

// refused reports whether Telegram refused a message for good: the chat
// blocked the bot or is gone, its topic is gone or closed, or the message
// is wrong.
// A group that became a supergroup is refused too: what is sent there
// never goes through, and waiting would hold up every other notification.
func refused(err error) bool {
	var migrated *tgbot.MigrateError
	return errors.Is(err, tgbot.ErrorForbidden) || errors.Is(err, tgbot.ErrorBadRequest) ||
		errors.Is(err, tgbot.ErrorNotFound) || errors.Is(err, tgbot.ErrorUnauthorized) || errors.Is(err, context.Canceled) ||
		errors.As(err, &migrated)
}

// Chats returns the chats, and topics, that get notifications of kind:
// those that chose it with /notify, or, until any has chosen, the chat and
// topic a master used last, for the default kinds.
func Chats(data *state.Data, kind string) []state.Place {
	if len(data.Notify) == 0 {
		if data.LastChat != 0 && slices.Contains(DefaultKinds, kind) {
			return []state.Place{data.Last()}
		}
		return nil
	}
	var places []state.Place
	for place, kinds := range data.Notify {
		if slices.Contains(kinds, kind) {
			places = append(places, place)
		}
	}
	slices.SortFunc(places, state.Place.Compare)
	return places
}

// Describe says what a kind of notification is about; lowDisk is the
// -low-disk limit.
func Describe(kind string, lowDisk uint64) string {
	switch kind {
	case Completed:
		return "torrents that finish downloading"
	case Outages:
		return "Transmission stops or starts answering"
	case Errors:
		return "torrents that get a new error"
	case Disk:
		if lowDisk == 0 {
			return "low disk space (off: -low-disk is 0)"
		}
		return "free space falls below " + humanize.Bytes(lowDisk)
	}
	return kind
}

// KindsOf returns the kinds of notification a chat, or topic, gets.
func KindsOf(data *state.Data, place state.Place) []string {
	if len(data.Notify) == 0 {
		if data.LastChat != 0 && place == data.Last() {
			return slices.Clone(DefaultKinds)
		}
		return nil
	}
	return slices.Clone(data.Notify[place])
}
