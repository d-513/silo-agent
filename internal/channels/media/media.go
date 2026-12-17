// Package media decides how a platform should show a file a Bot sends: as a
// photo, a video, audio, a voice note or a document. Every adapter asks it
// with what its platform draws inline (Shows), so the rules for reading a
// file's real type, the size caps and turning audio into a voice note live in
// one place instead of once per adapter.
package media

import (
	"net/http"
	"path"
	"slices"
	"strings"

	"silo.agent/internal/channels"
)

// Kind is how a file is sent.
type Kind int

const (
	Document Kind = iota // a download, whatever it is
	Photo                // drawn inline as a picture
	Video                // played inline
	Audio                // played inline as a track
	Voice                // a voice note: Ogg/Opus, with its length and waveform
)

func (k Kind) String() string {
	return [...]string{"document", "photo", "video", "audio", "voice"}[k]
}

// Shows is what a platform draws inline rather than as a download. A type it
// does not list, or a file over its cap, is a document.
type Shows struct {
	Photo []string // image types shown as a photo, read from the bytes
	Video []string // video types played inline
	Audio []string // audio types played inline
	// Voice: the platform takes Ogg/Opus voice notes, so audio it cannot play
	// (a WAV, which is what the Bot's speak makes) becomes one.
	Voice bool

	PhotoMax int // bytes; 0 is no cap
	MediaMax int // bytes, for video, audio and voice; 0 is no cap
}

// File is a file as it will be sent: its Mime is what it is sent as, and a
// voice note's Data is the converted Ogg/Opus.
type File struct {
	channels.Attachment
	Kind     Kind
	Seconds  int    // a voice note's length
	Waveform []byte // a voice note's loudness in 64 steps of 0–100
}

// Sort says how a platform that shows s should send f.
func Sort(f channels.Attachment, s Shows) File {
	if strings.TrimSpace(f.Name) == "" {
		f.Name = "file"
	}
	sniffed := clean(http.DetectContentType(f.Data))
	mime := clean(f.Mime)
	if mime == "" || mime == "application/octet-stream" {
		mime = sniffed
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	fits := func(max int) bool { return max <= 0 || len(f.Data) <= max }
	as := func(k Kind, m string) File {
		f.Mime = m
		return File{Attachment: f, Kind: k}
	}

	// An image's type is read from its bytes: a name can say .png over a
	// JPEG, and a phone then shows nothing.
	if strings.HasPrefix(sniffed, "image/") && slices.Contains(s.Photo, sniffed) && fits(s.PhotoMax) {
		return as(Photo, sniffed)
	}
	if slices.Contains(s.Video, mime) && fits(s.MediaMax) {
		return as(Video, mime)
	}
	if slices.Contains(s.Audio, mime) && fits(s.MediaMax) {
		return as(Audio, mime)
	}
	if s.Voice && convertible(mime, sniffed) {
		// What cannot be converted (no libopus, an odd WAV) is still sent, as a file.
		if v, err := VoiceNote(f); err == nil && (s.MediaMax <= 0 || len(v.Data) <= s.MediaMax) {
			return v
		}
	}
	return as(Document, mime)
}

// convertible is whether VoiceNote can read the audio.
func convertible(mime, sniffed string) bool {
	switch mime {
	case "audio/wav", "audio/x-wav", "audio/wave", "audio/vnd.wave", "audio/mpeg", "audio/mp3":
		return true
	}
	return sniffed == "audio/wave" || sniffed == "audio/mpeg"
}

// clean is a media type without its parameters, in lower case.
func clean(m string) string {
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = m[:i]
	}
	return strings.ToLower(strings.TrimSpace(m))
}

// rename gives name another extension.
func rename(name, ext string) string {
	return strings.TrimSuffix(name, path.Ext(name)) + ext
}
