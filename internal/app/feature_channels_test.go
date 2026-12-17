package app_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/apptest"
	"silo.agent/internal/channels"
	"silo.agent/internal/db"
	"silo.agent/internal/ids"
	"silo.agent/internal/llm"
	"silo.agent/internal/llm/dummy"
)

// newInboundChannel registers a fake adapter and creates an enabled, inbound
// channel bound to one external chat.
func newInboundChannel(t *testing.T, h *apptest.H, botID string, adapter *apptest.FakeAdapter, slug, external string) db.Channel {
	t.Helper()
	created, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
		BotId: botID, Adapter: slug, Name: "Inbox", Enabled: true, Inbound: true,
		ExternalId: external, TargetTitle: "Target",
		Secrets: map[string]string{"token": "s3cret"},
	}))
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	var ch db.Channel
	if err := h.DB.First(&ch, "id = ?", created.Msg.GetId()).Error; err != nil {
		t.Fatal(err)
	}
	return ch
}

func waitSent(t *testing.T, adapter *apptest.FakeAdapter, want string) channels.Outbound {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range adapter.Messages() {
			if m.Text == want {
				return m
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("adapter never delivered %q; got %+v", want, adapter.Messages())
	return channels.Outbound{}
}

// freshChat opens a new web chat: the dummy provider routes on the first
// Test_ token of a conversation, so each scripted exchange needs its own.
func freshChat(t *testing.T, h *apptest.H, botID string) string {
	t.Helper()
	c, err := h.Client.CreateChat(h.Ctx(), connect.NewRequest(&v1.CreateChatRequest{BotId: botID}))
	if err != nil {
		t.Fatal(err)
	}
	return c.Msg.GetId()
}

func channelChats(h *apptest.H, channelID string) []db.Chat {
	var chats []db.Chat
	h.DB.Where("channel_id = ?", channelID).Find(&chats)
	return chats
}

func TestChannelInboundStartsRunAndDeliversSections(t *testing.T) {
	slug := apptest.UniqueSlug("inchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t)
	bot := h.CreateBot("Inbound")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-9")
	host := adapter.WaitHost(t)

	dummy.Reset()
	dummy.Script("Test_41",
		dummy.Turn{Text: "pong<section_send />"},
		dummy.Turn{Text: "again<section_send />"},
	)
	err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-9", Title: "Nine", Text: "Test_41_Input"})
	if err != nil {
		t.Fatal(err)
	}
	out := waitSent(t, adapter, "pong")
	if out.ExternalID != "chat-9" {
		t.Fatalf("section went to %q, want the conversation it came from", out.ExternalID)
	}

	chats := channelChats(h, ch.ID)
	if len(chats) != 1 || chats[0].ExternalID != "chat-9" || chats[0].Title != "Nine" || chats[0].BotID != bot.GetId() {
		t.Fatalf("channel conversation %+v", chats)
	}

	// A second message from the same conversation reuses its chat.
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-9", Text: "Test_41_Input, once more"}); err != nil {
		t.Fatal(err)
	}
	waitSent(t, adapter, "again")
	if n := len(channelChats(h, ch.ID)); n != 1 {
		t.Fatalf("%d chats for one conversation", n)
	}

	// The channel's chats stay out of the web chat list.
	list, err := h.Client.ListChats(h.Ctx(), connect.NewRequest(&v1.ListChatsRequest{BotId: bot.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Msg.GetChats() {
		if c.GetId() == chats[0].ID {
			t.Fatal("a channel conversation is listed as a web chat")
		}
	}
}

// A platform that answers in threads (Slack) names, on each message, where its
// answer belongs; everything the conversation's runs deliver goes there until a
// message names another place or none.
func TestChannelAnswersGoWhereTheMessageAsked(t *testing.T) {
	slug := apptest.UniqueSlug("threadchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t)
	bot := h.CreateBot("Threads")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-7")
	host := adapter.WaitHost(t)

	dummy.Reset()
	dummy.Script("Test_47",
		dummy.Turn{Text: "in the thread<section_send />"},
		dummy.Turn{Text: "at the top<section_send />"},
	)
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-7", Text: "Test_47_Input", ReplyTo: "1700.1"}); err != nil {
		t.Fatal(err)
	}
	if out := waitSent(t, adapter, "in the thread"); out.ReplyTo != "1700.1" || out.ExternalID != "chat-7" {
		t.Fatalf("answer went to %q/%q, want the thread the message asked for", out.ExternalID, out.ReplyTo)
	}
	waitIdle(t, h, ch.ID)
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-7", Text: "Test_47_Input, at the top now"}); err != nil {
		t.Fatal(err)
	}
	if out := waitSent(t, adapter, "at the top"); out.ReplyTo != "" {
		t.Fatalf("answer went to thread %q after a message that named none", out.ReplyTo)
	}
}

// waitIdle waits until no run of the channel's conversations is live.
func waitIdle(t *testing.T, h *apptest.H, channelID string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int64
		h.DB.Model(&db.Run{}).Where("channel_id = ? AND status = ?", channelID, "running").Count(&n)
		if n == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the channel's run never ended")
}

func TestChannelInboundIgnoredWhenSendOnlyOrUnbound(t *testing.T) {
	slug := apptest.UniqueSlug("quietchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t)
	bot := h.CreateBot("Quiet")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-1")
	host := adapter.WaitHost(t)

	// Send-only: tools write to it, nothing it hears starts a run.
	h.DB.Model(&db.Channel{}).Where("id = ?", ch.ID).Update("inbound", false)
	ch.Inbound = false
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-1", Text: "ignored"}); err != nil {
		t.Fatal(err)
	}
	// No target chosen yet: nothing to read from.
	ch.Inbound, ch.ExternalID = true, ""
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-1", Text: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if n := len(channelChats(h, ch.ID)); n != 0 {
		t.Fatalf("%d conversations were created", n)
	}
}

func TestChatsToolReadsChannelHistoryFromAdapterThenLocalLog(t *testing.T) {
	slug := apptest.UniqueSlug("histchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("History")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-7")
	host := adapter.WaitHost(t)

	dummy.Reset()
	dummy.Script("Test_43", dummy.Turn{Text: "noted<section_send />"})
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-7", Title: "Seven", Text: "Test_43_Input"}); err != nil {
		t.Fatal(err)
	}
	waitSent(t, adapter, "noted")
	conv := channelChats(h, ch.ID)[0]

	read := func(marker string) string {
		dummy.Script(marker,
			dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "chats", Arguments: `{"chat":"` + conv.ID + `"}`}}},
			dummy.Turn{Text: "read it"},
		)
		runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), marker+"_Input")
		h.WaitRun(runID)
		return toolResults(h, runID)["chats"]
	}

	// The platform's own history wins when the adapter can give it.
	adapter.HistoryMsgs = []channels.Message{{Author: "Alice", Text: "from the platform"}, {Out: true, Text: "bot reply"}}
	got := read("Test_44")
	if !strings.Contains(got, "Alice: from the platform") || !strings.Contains(got, "Bot: bot reply") || !strings.Contains(got, "via ") {
		t.Fatalf("adapter history: %q", got)
	}

	// A bot account cannot read it (BOT_METHOD_INVALID): fall back to the log.
	adapter.HistoryErr = context.DeadlineExceeded
	got = read("Test_45")
	if !strings.Contains(got, "User: Test_43_Input") || !strings.Contains(got, "Bot: noted") || strings.Contains(got, "from the platform") {
		t.Fatalf("local history: %q", got)
	}

	// With no argument it lists this Bot's chats with their kind.
	dummy.Script("Test_46",
		dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "chats", Arguments: `{}`}}},
		dummy.Turn{Text: "listed"},
	)
	runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), "Test_46_Input")
	h.WaitRun(runID)
	if got := toolResults(h, runID)["chats"]; !strings.Contains(got, conv.ID) || !strings.Contains(got, "(channel)") {
		t.Fatalf("chat list: %q", got)
	}
}

func TestChatsToolReadsAChannelNobodyHasWrittenFrom(t *testing.T) {
	slug := apptest.UniqueSlug("readchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("Reader")
	created, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
		BotId: bot.GetId(), Adapter: slug, Name: "Alerts", Enabled: true, Inbound: false,
		ExternalId: "room-1", TargetTitle: "Room", Secrets: map[string]string{"token": "s3cret"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
		BotId: bot.GetId(), Adapter: slug, Name: "Unbound", Enabled: true,
		Secrets: map[string]string{"token": "s3cret"},
	})); err != nil {
		t.Fatal(err)
	}
	other := h.CreateBot("Stranger")
	if _, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
		BotId: other.GetId(), Adapter: slug, Name: "Elsewhere", Enabled: true, ExternalId: "room-2",
		Secrets: map[string]string{"token": "s3cret"},
	})); err != nil {
		t.Fatal(err)
	}

	dummy.Reset()
	turn := 50
	read := func(args string) string {
		t.Helper()
		turn++
		marker := "Test_" + strconv.Itoa(turn)
		dummy.Script(marker,
			dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "chats", Arguments: args}}},
			dummy.Turn{Text: "done"},
		)
		runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), marker+"_Input")
		h.WaitRun(runID)
		return toolResults(h, runID)["chats"]
	}

	// A channel that has only ever sent is read by its name or id, the way
	// send_channel names it, and reading leaves no conversation behind.
	adapter.HistoryMsgs = []channels.Message{{Author: "Alice", Text: "any news?"}, {Out: true, Text: "deploy finished"}}
	for _, name := range []string{"Alerts", created.Msg.GetId()} {
		got := read(`{"chat":"` + name + `"}`)
		if !strings.Contains(got, "Alice: any news?") || !strings.Contains(got, "Bot: deploy finished") {
			t.Fatalf("read by %q: %q", name, got)
		}
	}
	if n := len(channelChats(h, created.Msg.GetId())); n != 0 {
		t.Fatalf("reading made %d conversations", n)
	}

	// It is listed, so the Bot can find it; one with no target has nothing to read.
	if got := read(`{}`); !strings.Contains(got, "Alerts") || strings.Contains(got, "Unbound") {
		t.Fatalf("list: %q", got)
	}
	if got := read(`{"chat":"Unbound"}`); !strings.Contains(got, "no chat selected") {
		t.Fatalf("unbound: %q", got)
	}

	// A channel's name is unique on its Bot and a chat's title is not.
	titled := freshChat(t, h, bot.GetId())
	h.DB.Model(&db.Chat{}).Where("id = ?", titled).Update("title", "Alerts")
	if got := read(`{"chat":"Alerts"}`); !strings.Contains(got, "Alice: any news?") {
		t.Fatalf("a chat's title hid the channel: %q", got)
	}

	// A platform with no history says so: empty would read as a quiet channel.
	adapter.HistoryErr = errors.New("history is not available over WhatsApp")
	got := read(`{"chat":"Alerts"}`)
	if !strings.Contains(got, "history is not available over WhatsApp") || strings.Contains(got, "no messages") {
		t.Fatalf("no history: %q", got)
	}

	// Another Bot's channel stays out of reach.
	if got := read(`{"chat":"Elsewhere"}`); !strings.Contains(got, "unknown chat") {
		t.Fatalf("another Bot's channel: %q", got)
	}
}

func TestChatsToolSaysWhenItFellBackToTheLocalLog(t *testing.T) {
	slug := apptest.UniqueSlug("logchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("Log")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-3")
	host := adapter.WaitHost(t)

	dummy.Reset()
	dummy.Script("Test_71", dummy.Turn{Text: "noted<section_send />"})
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-3", Title: "Three", Text: "Test_71_Input"}); err != nil {
		t.Fatal(err)
	}
	waitSent(t, adapter, "noted")

	adapter.HistoryErr = errors.New("history is not available for bot accounts")
	dummy.Script("Test_72",
		dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "chats", Arguments: `{"chat":"Inbox"}`}}},
		dummy.Turn{Text: "read it"},
	)
	runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), "Test_72_Input")
	h.WaitRun(runID)
	got := toolResults(h, runID)["chats"]
	if !strings.Contains(got, "User: Test_71_Input") || !strings.Contains(got, "not available for bot accounts") {
		t.Fatalf("local log by channel name: %q", got)
	}
}

func TestDeleteChannelClearsItsConversationsSecretsAndRules(t *testing.T) {
	slug := apptest.UniqueSlug("delchan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t)
	bot := h.CreateBot("Cleanup")
	ch := newInboundChannel(t, h, bot.GetId(), adapter, slug, "chat-3")
	host := adapter.WaitHost(t)

	dummy.Reset()
	dummy.Script("Test_47", dummy.Turn{Text: "hi<section_send />"})
	if err := host.DeliverInbound(context.Background(), &ch, channels.Inbound{ExternalID: "chat-3", Text: "Test_47_Input"}); err != nil {
		t.Fatal(err)
	}
	waitSent(t, adapter, "hi")
	h.DB.Create(&db.Rule{ID: ids.New(), BotID: bot.GetId(), Connector: "channels", Action: ch.ID, Decision: "allow"})

	count := func(model any, where string, args ...any) int64 {
		var n int64
		h.DB.Model(model).Where(where, args...).Count(&n)
		return n
	}
	if count(&db.Secret{}, "bot_id = ? AND name LIKE ?", bot.GetId(), "channel."+ch.ID+".%") == 0 || len(channelChats(h, ch.ID)) == 0 {
		t.Fatal("setup: the channel should have a secret and a conversation")
	}

	if _, err := h.Client.DeleteChannel(h.Ctx(), connect.NewRequest(&v1.DeleteChannelRequest{BotId: bot.GetId(), Id: ch.ID})); err != nil {
		t.Fatal(err)
	}
	if n := len(channelChats(h, ch.ID)); n != 0 {
		t.Fatalf("%d conversations survive the channel", n)
	}
	if n := count(&db.Secret{}, "bot_id = ? AND name LIKE ?", bot.GetId(), "channel."+ch.ID+".%"); n != 0 {
		t.Fatalf("%d channel secrets survive", n)
	}
	if n := count(&db.Rule{}, "bot_id = ? AND connector = ? AND action = ?", bot.GetId(), "channels", ch.ID); n != 0 {
		t.Fatalf("%d channel rules survive", n)
	}
	if n := count(&db.Channel{}, "id = ?", ch.ID); n != 0 {
		t.Fatal("the channel row survives")
	}
}

// removableAdapter is a fake adapter that ends a session of its own when its
// channel is deleted, as the WhatsApp adapter does.
type removableAdapter struct {
	*apptest.FakeAdapter
	err     error
	removed chan db.Channel
}

func (r *removableAdapter) Remove(_ context.Context, ch *db.Channel, _ channels.Host) error {
	r.removed <- *ch
	return r.err
}

func TestDeleteChannelLetsTheAdapterEndItsSession(t *testing.T) {
	for name, removeErr := range map[string]error{"clean": nil, "failing": context.DeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			slug := apptest.UniqueSlug("rmchan")
			adapter := &removableAdapter{FakeAdapter: apptest.NewFakeAdapter(slug), err: removeErr, removed: make(chan db.Channel, 1)}
			channels.Register(adapter)
			h := apptest.New(t)
			bot := h.CreateBot("Unlink")
			ch := newInboundChannel(t, h, bot.GetId(), adapter.FakeAdapter, slug, "chat-4")

			if _, err := h.Client.DeleteChannel(h.Ctx(), connect.NewRequest(&v1.DeleteChannelRequest{BotId: bot.GetId(), Id: ch.ID})); err != nil {
				t.Fatalf("a session that cannot be ended must not block the delete: %v", err)
			}
			select {
			case got := <-adapter.removed:
				if got.ID != ch.ID || got.BotID != bot.GetId() {
					t.Fatalf("Remove got %+v", got)
				}
			default:
				t.Fatal("the adapter was never asked to end its session")
			}
			var n int64
			h.DB.Model(&db.Channel{}).Where("id = ?", ch.ID).Count(&n)
			if n != 0 {
				t.Fatal("the channel row survives")
			}
		})
	}
}

// A Bot names a channel the way the prompt lists it, "Support (adapter: x)":
// by its name in any case or by its adapter; a name that fits none or several
// is answered with the channels there are.
func TestChannelIsFoundByAnyNameTheBotGivesIt(t *testing.T) {
	slug := apptest.UniqueSlug("namechan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("Names")
	add := func(name, external string) {
		t.Helper()
		if _, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
			BotId: bot.GetId(), Adapter: slug, Name: name, Enabled: true,
			ExternalId: external, TargetTitle: "Target", Secrets: map[string]string{"token": "s3cret"},
		})); err != nil {
			t.Fatal(err)
		}
	}
	add("Support", "chat-1")

	dummy.Reset()
	turn := 70
	send := func(name, text string) string {
		t.Helper()
		turn++
		marker := "Test_" + strconv.Itoa(turn)
		dummy.Script(marker,
			dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "channel", Arguments: `{"channel":"` + name + `","text":"` + text + `"}`}}},
			dummy.Turn{Text: "done"},
		)
		runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), marker+"_Input")
		h.WaitRun(runID)
		return toolResults(h, runID)["channel"]
	}

	for _, name := range []string{"support", strings.ToUpper(slug)} {
		if got := send(name, "by "+name); !strings.Contains(got, "sent to Support") {
			t.Fatalf("send by %q: %q", name, got)
		}
		waitSent(t, adapter, "by "+name)
	}

	if got := send("nowhere", "lost"); !strings.Contains(got, `unknown channel "nowhere"`) || !strings.Contains(got, `"Support" (adapter: `+slug+`)`) {
		t.Fatalf("unknown name: %q", got)
	}

	// Two channels on one adapter: the adapter alone names neither.
	add("Alerts", "chat-2")
	if got := send(slug, "which"); !strings.Contains(got, "fits several") || !strings.Contains(got, `"Alerts"`) {
		t.Fatalf("ambiguous adapter: %q", got)
	}
	if got := send("alerts", "exact"); !strings.Contains(got, "sent to Alerts") {
		t.Fatalf("send to Alerts: %q", got)
	}
}

// send_channel carries workspace files: the image itself reaches the platform,
// a missing file sends nothing, and a platform that refuses the file says the
// text may have gone ahead.
func TestSendChannelCarriesFiles(t *testing.T) {
	slug := apptest.UniqueSlug("filechan")
	adapter := apptest.NewFakeAdapter(slug)
	channels.Register(adapter)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("Sender")
	if _, err := h.Client.CreateChannel(h.Ctx(), connect.NewRequest(&v1.CreateChannelRequest{
		BotId: bot.GetId(), Adapter: slug, Name: "WhatsApp", Enabled: true,
		ExternalId: "chat-1", TargetTitle: "Target", Secrets: map[string]string{"token": "s3cret"},
	})); err != nil {
		t.Fatal(err)
	}
	h.StartWorker(bot.GetId())
	h.WaitBotStatus(bot.GetId(), "online")
	png := []byte("\x89PNG\r\n\x1a\nimage")
	if _, err := h.Client.PutFile(h.Ctx(), connect.NewRequest(&v1.PutFileRequest{BotId: bot.GetId(), Path: "out/chart.png", Data: png})); err != nil {
		t.Fatal(err)
	}

	dummy.Reset()
	turn := 90
	send := func(args string) string {
		t.Helper()
		turn++
		marker := "Test_" + strconv.Itoa(turn)
		dummy.Script(marker,
			dummy.Turn{ToolCalls: []llm.ToolCall{{Name: "channel", Arguments: args}}},
			dummy.Turn{Text: "done"},
		)
		runID, _ := h.Send(bot.GetId(), freshChat(t, h, bot.GetId()), marker+"_Input")
		h.WaitRun(runID)
		return toolResults(h, runID)["channel"]
	}

	// A file alone, no text.
	if got := send(`{"channel":"whatsapp","files":["out/chart.png"]}`); !strings.Contains(got, "sent to WhatsApp with chart.png") {
		t.Fatalf("send: %q", got)
	}
	sent := adapter.Messages()
	if len(sent) != 1 || len(sent[0].Files) != 1 || string(sent[0].Files[0].Data) != string(png) || sent[0].Files[0].Mime != "image/png" {
		t.Fatalf("adapter got %+v", sent)
	}

	if got := send(`{"channel":"whatsapp","text":"here","files":["out/chart.png","nope.png"]}`); !strings.Contains(got, "nope.png") {
		t.Fatalf("missing file: %q", got)
	}
	if len(adapter.Messages()) != 1 {
		t.Fatal("sent something when a file was missing")
	}

	if got := send(`{"channel":"whatsapp"}`); !strings.Contains(got, "text or files required") {
		t.Fatalf("empty: %q", got)
	}

	adapter.SendFileErr = errors.New("413 too large")
	if got := send(`{"channel":"whatsapp","text":"here","files":["out/chart.png"]}`); !strings.Contains(got, "413") || !strings.Contains(got, "may already have been delivered") {
		t.Fatalf("refused file: %q", got)
	}
}
