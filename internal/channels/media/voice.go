package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"silo.agent/internal/channels"
	"silo.agent/internal/speech"
	"silo.agent/internal/speech/opus"
)

// VoiceMime is what a voice note is sent as.
const VoiceMime = "audio/ogg; codecs=opus"

// maxVoiceSeconds is the longest audio made a voice note: past an hour it is
// a recording, better sent as the file it is.
const maxVoiceSeconds = 60 * 60

// waveformSteps is how many loudness steps a voice note's waveform has
// (WhatsApp draws 64).
const waveformSteps = 64

// VoiceNote turns a WAV or an MP3 into an Ogg/Opus voice note with libopus,
// which the control plane already loads for calls: no ffmpeg needed.
func VoiceNote(f channels.Attachment) (File, error) {
	pcm, rate, err := decode(f)
	if err != nil {
		return File{}, err
	}
	if len(pcm) < 2 || rate <= 0 {
		return File{}, errors.New("the audio is empty")
	}
	samples := len(pcm) / 2
	seconds := (samples + rate - 1) / rate
	if seconds > maxVoiceSeconds {
		return File{}, fmt.Errorf("%d s is too long for a voice note", seconds)
	}
	// Opus takes these rates as they are; any other is brought to 48 kHz.
	encRate := rate
	switch rate {
	case 8000, 12000, 16000, 24000, 48000:
	default:
		pcm, encRate = speech.Resample(pcm, rate, 48000), 48000
	}
	enc, err := opus.NewEncoder(encRate)
	if err != nil {
		return File{}, err
	}
	defer enc.Close()

	n := enc.FrameSamples()
	frame := make([]int16, n)
	var packets [][]byte
	all := len(pcm) / 2
	// The encoder hands the audio back preSkip late: run it that much longer,
	// or the end is cut off.
	for at := 0; at < all+preSkip*encRate/48000; at += n {
		for i := range frame {
			frame[i] = 0
			if at+i < all {
				frame[i] = int16(binary.LittleEndian.Uint16(pcm[2*(at+i):]))
			}
		}
		pkt, err := enc.Encode(frame)
		if err != nil {
			return File{}, err
		}
		packets = append(packets, pkt)
	}
	var out bytes.Buffer
	writeOggOpus(&out, packets, 48000*opus.FrameMs/1000, uint32(rate), uint64(int64(all)*48000/int64(encRate)))

	f.Data = out.Bytes()
	f.Mime = VoiceMime
	f.Name = rename(f.Name, ".ogg")
	return File{Attachment: f, Kind: Voice, Seconds: seconds, Waveform: waveform(pcm)}, nil
}

// decode reads 16-bit mono PCM out of a WAV or an MP3.
func decode(f channels.Attachment) ([]byte, int, error) {
	if pcm, rate, err := speech.ReadWAV(f.Data); err == nil {
		return pcm, rate, nil
	}
	pcm, rate, err := speech.DecodeMP3(bytes.NewReader(f.Data))
	if err != nil {
		return nil, 0, fmt.Errorf("%s is neither a 16-bit WAV nor an MP3", f.Name)
	}
	return pcm, rate, nil
}

// waveform is the audio's loudness in waveformSteps steps of 0–100, scaled to
// its loudest step so a quiet recording still draws.
func waveform(pcm []byte) []byte {
	all := len(pcm) / 2
	peaks := make([]int, waveformSteps)
	loudest := 1
	for i := range all {
		v := int(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
		if v < 0 {
			v = -v
		}
		step := i * waveformSteps / all
		peaks[step] = max(peaks[step], v)
		loudest = max(loudest, v)
	}
	out := make([]byte, waveformSteps)
	for i, p := range peaks {
		out[i] = byte(p * 100 / loudest)
	}
	return out
}
