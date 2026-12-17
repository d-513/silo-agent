package telegram

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"

	"silo.agent/internal/channels"
	"silo.agent/internal/channels/media"
	"silo.agent/internal/db"
)

func TestSplitMessage(t *testing.T) {
	long := strings.Repeat("word ", 3000) // 15000 chars
	parts := splitMessage(long, 4000)
	if len(parts) < 2 {
		t.Fatalf("expected split, got %d part(s)", len(parts))
	}
	total := 0
	for i, p := range parts {
		if len(p) > 4000 {
			t.Fatalf("part %d too long: %d", i, len(p))
		}
		total += len(strings.Fields(p))
	}
	if total != len(strings.Fields(long)) {
		t.Fatalf("words lost: %d != %d", total, len(strings.Fields(long)))
	}
}

func TestSplitMessageShort(t *testing.T) {
	parts := splitMessage("hello", 4000)
	if len(parts) != 1 || parts[0] != "hello" {
		t.Fatalf("got %v", parts)
	}
}

func TestLoadPeersFromState(t *testing.T) {
	a := &Adapter{
		clients:   map[string]*telegram.Client{},
		selfs:     map[string]*tg.User{},
		peers:     map[string]map[string]peerRef{},
		seen:      map[string]map[int]struct{}{},
		noHistory: map[string]bool{},
	}
	ch := &db.Channel{
		ID:        "ch1",
		StateJSON: `{"Kind":"select","Values":{"peer:user:5":"{\"kind\":\"user\",\"id\":5,\"access_hash\":9,\"username\":\"bob\"}"}}`,
	}
	a.loadPeers(ch)
	ref, ok := a.peer("ch1", "user:5")
	if !ok {
		t.Fatal("peer not restored from state")
	}
	if ref.AccessHash != 9 || ref.Username != "bob" {
		t.Fatalf("peer restored wrong: %+v", ref)
	}
	// Persisting again must reuse the key.
	st := a.peersState("ch1")
	if _, ok := st["peer:user:5"]; !ok {
		t.Fatalf("peer not serialized: %#v", st)
	}
	if a.inputPeerFor("ch1", "user:5") == nil {
		t.Fatal("input peer not rebuilt after restart")
	}
}

func TestPeerRefRoundTrip(t *testing.T) {
	ref := peerRef{Kind: "channel", ID: 42, AccessHash: 99, Title: "Team"}
	if ref.externalID() != "channel:42" {
		t.Fatalf("external id %q", ref.externalID())
	}
	ip := ref.inputPeer()
	if ip == nil {
		t.Fatal("nil input peer")
	}
}

func TestTelegramShowsPhotos(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n")
	for _, tc := range []struct {
		name string
		f    channels.Attachment
		want media.Kind
	}{
		{"png", channels.Attachment{Mime: "image/png", Data: png}, media.Photo},
		{"at the cap", channels.Attachment{Data: append(png, make([]byte, maxPhotoBytes-len(png))...)}, media.Photo},
		{"past the cap", channels.Attachment{Data: append(png, make([]byte, maxPhotoBytes)...)}, media.Document},
		{"gif", channels.Attachment{Mime: "image/gif", Data: []byte("GIF89a")}, media.Document},
		{"pdf", channels.Attachment{Mime: "application/pdf", Data: []byte("%PDF-")}, media.Document},
	} {
		if got := media.Sort(tc.f, shows).Kind; got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTelegramWaveformIsFiveBits(t *testing.T) {
	got := telegramWaveform([]byte{100, 0, 100, 0, 100, 0, 100, 0})
	// 31,0,31,0,… packed low bits first: 0x1f, then 31 at bit 10, 20 and 30.
	want := []byte{0x1f, 0x7c, 0xf0, 0xc1, 0x07}
	if !bytes.Equal(got, want) {
		t.Fatalf("% x, want % x", got, want)
	}
}

func TestMediaOf(t *testing.T) {
	a := &Adapter{clients: map[string]*telegram.Client{}}
	photo := &tg.Photo{ID: 1, Sizes: []tg.PhotoSizeClass{
		&tg.PhotoStrippedSize{Type: "i"},
		&tg.PhotoSize{Type: "s", W: 90, H: 90, Size: 100},
		&tg.PhotoSizeProgressive{Type: "y", W: 1280, H: 720, Sizes: []int{500, 9000}},
		&tg.PhotoSize{Type: "m", W: 320, H: 320, Size: 2000},
	}}
	got := a.mediaOf("c", &tg.MessageMediaPhoto{Photo: photo})
	if len(got) != 1 || got[0].Size != 9000 || got[0].Mime != "image/jpeg" || got[0].Voice {
		t.Fatalf("photo = %+v", got)
	}

	voice := &tg.Document{ID: 2, MimeType: "audio/ogg", Size: 44, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Voice: true}}}
	got = a.mediaOf("c", &tg.MessageMediaDocument{Document: voice})
	if len(got) != 1 || !got[0].Voice || got[0].Name != "voice.ogg" || got[0].Mime != "audio/ogg" {
		t.Fatalf("voice = %+v", got)
	}

	song := &tg.Document{ID: 3, MimeType: "audio/mpeg", Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}, &tg.DocumentAttributeFilename{FileName: "song.mp3"}}}
	got = a.mediaOf("c", &tg.MessageMediaDocument{Document: song})
	if len(got) != 1 || got[0].Voice || got[0].Name != "song.mp3" {
		t.Fatalf("audio file = %+v", got)
	}

	sticker := &tg.Document{ID: 4, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeSticker{}}}
	if got := a.mediaOf("c", &tg.MessageMediaDocument{Document: sticker}); got != nil {
		t.Fatalf("sticker = %+v", got)
	}
	if got := a.mediaOf("c", &tg.MessageMediaGeo{}); got != nil {
		t.Fatalf("geo = %+v", got)
	}
	if _, err := a.mediaOf("gone", &tg.MessageMediaDocument{Document: voice})[0].Fetch(t.Context()); err == nil {
		t.Fatal("a download with no client passed")
	}
}

// A restarted channel's old worker must not drop the new worker's client.
func TestDropClientLeavesANewerClient(t *testing.T) {
	a := &Adapter{clients: map[string]*telegram.Client{}, selfs: map[string]*tg.User{},
		peers: map[string]map[string]peerRef{}, seen: map[string]map[int]struct{}{}, noHistory: map[string]bool{}}
	old, cur := &telegram.Client{}, &telegram.Client{}
	a.putClient("ch", old)
	a.putClient("ch", cur)
	a.dropClient("ch", old)
	if a.client("ch") != cur {
		t.Fatal("the old worker dropped the new client")
	}
	a.dropClient("ch", cur)
	if a.client("ch") != nil {
		t.Fatal("the client outlived its worker")
	}
}
