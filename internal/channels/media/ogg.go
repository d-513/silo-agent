package media

import (
	"bytes"
	"encoding/binary"
)

// preSkip is the samples (at 48 kHz) a decoder drops from the start: libopus's
// lookahead in its VoIP mode.
const preSkip = 312

// pagePackets is how many packets share an Ogg page: one a page would cost
// 28 bytes every 20 ms, about a third of the voice itself.
const pagePackets = 50

// writeOggOpus writes mono Opus packets of step samples (at 48 kHz) as an
// Ogg Opus stream (RFC 7845): the head, the tags, then the audio. A page's
// granule counts every sample decoded up to it, the encoder's delay
// (preSkip) included, so the last says where the audio truly ends: preSkip
// plus its total samples at 48 kHz. The packets must cover that much.
func writeOggOpus(out *bytes.Buffer, packets [][]byte, step int, inputRate uint32, total uint64) {
	const serial = 0x51104f60
	seq := uint32(0)
	page := func(kind byte, granule uint64, ps [][]byte) {
		var segs []byte
		var body []byte
		for _, p := range ps {
			n := len(p)
			for ; n >= 255; n -= 255 {
				segs = append(segs, 255)
			}
			segs = append(segs, byte(n))
			body = append(body, p...)
		}
		h := make([]byte, 27, 27+len(segs)+len(body))
		copy(h, "OggS")
		h[5] = kind
		binary.LittleEndian.PutUint64(h[6:], granule)
		binary.LittleEndian.PutUint32(h[14:], serial)
		binary.LittleEndian.PutUint32(h[18:], seq)
		h[26] = byte(len(segs))
		h = append(append(h, segs...), body...)
		binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
		out.Write(h)
		seq++
	}

	head := make([]byte, 19)
	copy(head, "OpusHead")
	head[8] = 1 // version
	head[9] = 1 // mono
	binary.LittleEndian.PutUint16(head[10:], preSkip)
	binary.LittleEndian.PutUint32(head[12:], inputRate)
	page(0x02, 0, [][]byte{head})

	vendor := "Silo"
	tags := append([]byte("OpusTags"), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(tags[8:], uint32(len(vendor)))
	tags = append(append(tags, vendor...), 0, 0, 0, 0)
	page(0, 0, [][]byte{tags})

	end := preSkip + total
	for at := 0; at < len(packets); at += pagePackets {
		upto := min(at+pagePackets, len(packets))
		granule := uint64(upto * step)
		kind := byte(0)
		if upto == len(packets) {
			kind, granule = 0x04, end
		}
		page(kind, granule, packets[at:upto])
	}
}

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

// oggCRC is the page checksum Ogg uses (its CRC field read as zero).
func oggCRC(page []byte) uint32 {
	var crc uint32
	for _, b := range page {
		crc = crc<<8 ^ crcTable[byte(crc>>24)^b]
	}
	return crc
}
