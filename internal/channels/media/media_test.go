package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"

	"github.com/pion/webrtc/v4/pkg/media/oggreader"

	"silo.agent/internal/channels"
	"silo.agent/internal/speech"
	"silo.agent/internal/speech/opus"
)

var phone = Shows{
	Photo:    []string{"image/png", "image/jpeg"},
	Video:    []string{"video/mp4"},
	Audio:    []string{"audio/ogg", "audio/mpeg"},
	Voice:    true,
	PhotoMax: 1 << 10,
	MediaMax: 1 << 20,
}

var jpeg = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00")

func TestSortReadsWhatAFileIs(t *testing.T) {
	for name, c := range map[string]struct {
		f    channels.Attachment
		kind Kind
		mime string
	}{
		"photo by its bytes":  {channels.Attachment{Name: "a.png", Mime: "image/png", Data: jpeg}, Photo, "image/jpeg"},
		"photo past its cap":  {channels.Attachment{Name: "a.jpg", Data: append(jpeg, make([]byte, 2<<10)...)}, Document, "image/jpeg"},
		"a GIF":               {channels.Attachment{Name: "a.gif", Mime: "image/gif", Data: []byte("GIF89a")}, Document, "image/gif"},
		"video":               {channels.Attachment{Name: "a.mp4", Mime: "video/mp4", Data: []byte("v")}, Video, "video/mp4"},
		"video it can't play": {channels.Attachment{Name: "a.webm", Mime: "video/webm", Data: []byte("v")}, Document, "video/webm"},
		"audio with params":   {channels.Attachment{Name: "a.ogg", Mime: "Audio/Ogg; codecs=opus", Data: []byte("OggS")}, Audio, "audio/ogg"},
		"no mime":             {channels.Attachment{Data: []byte("plain words")}, Document, "text/plain"},
		"an unreadable WAV":   {channels.Attachment{Name: "a.wav", Mime: "audio/wav", Data: []byte("RIFF")}, Document, "audio/wav"},
	} {
		got := Sort(c.f, phone)
		if got.Kind != c.kind || got.Mime != c.mime || got.Name == "" {
			t.Errorf("%s: %v %q %q, want %v %q", name, got.Kind, got.Mime, got.Name, c.kind, c.mime)
		}
	}
	// A platform with no voice notes gets the WAV as the file it is.
	if got := Sort(channels.Attachment{Name: "a.wav", Mime: "audio/wav", Data: tone(t, 24000, 1)}, Shows{}); got.Kind != Document {
		t.Errorf("no voice notes: %v", got.Kind)
	}
}

func TestAWAVBecomesAVoiceNote(t *testing.T) {
	if err := opus.Load(""); err != nil {
		t.Skipf("no libopus on this host: %v", err)
	}
	for _, rate := range []int{24000, 44100} {
		got := Sort(channels.Attachment{Name: "reply.wav", Mime: "audio/wav", Data: tone(t, rate, 3)}, phone)
		if got.Kind != Voice || got.Mime != VoiceMime || got.Name != "reply.ogg" || got.Seconds != 3 || len(got.Waveform) != waveformSteps {
			t.Fatalf("%d Hz: %v %q %q %d s, %d steps", rate, got.Kind, got.Mime, got.Name, got.Seconds, len(got.Waveform))
		}
		// Every page's checksum holds, the head is Opus, and the last page
		// ends the audio where it ends.
		r, head, err := oggreader.NewWith(bytes.NewReader(got.Data))
		if err != nil {
			t.Fatal(err)
		}
		if head.Channels != 1 || head.SampleRate != uint32(rate) || head.PreSkip != preSkip {
			t.Fatalf("%d Hz: head %+v", rate, head)
		}
		var last uint64
		pages := 0
		for {
			_, ph, err := r.ParseNextPage()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("%d Hz page %d: %v", rate, pages, err)
			}
			last = ph.GranulePosition
			pages++
		}
		if want := uint64(preSkip + 3*48000); last != want {
			t.Fatalf("%d Hz: ends at %d, want %d", rate, last, want)
		}
		if pages < 4 { // head, tags, and 3 s of audio over several pages
			t.Fatalf("%d Hz: %d pages", rate, pages)
		}
		if len(got.Data) > 3*32000/8*3/2 {
			t.Fatalf("%d Hz: %d bytes for 3 s", rate, len(got.Data))
		}
	}
}

func TestWaveformFollowsTheLoudness(t *testing.T) {
	pcm := make([]byte, 2*6400)
	for i := 3200; i < 6400; i++ { // silent, then loud
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(20000)))
	}
	w := waveform(pcm)
	if w[0] != 0 || w[len(w)-1] != 100 {
		t.Fatalf("waveform %v", w)
	}
}

// tone is a WAV of a 440 Hz tone.
func tone(t *testing.T, rate, seconds int) []byte {
	t.Helper()
	pcm := make([]byte, 2*rate*seconds)
	for i := range rate * seconds {
		v := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(v))
	}
	return speech.WAV(pcm, rate)
}
