package dialer

import (
	"encoding/binary"
	"errors"
	"math"
)

// MaxAudioSeconds is the longest campaign message accepted.
const MaxAudioSeconds = 120

// ulawToPCM decodes one G.711 μ-law byte.
func ulawToPCM(u byte) int16 {
	u = ^u
	t := (int(u&0x0f) << 3) + 0x84
	t <<= (u & 0x70) >> 4
	if u&0x80 != 0 {
		return int16(0x84 - t)
	}
	return int16(t - 0x84)
}

// alawToPCM decodes one G.711 A-law byte.
func alawToPCM(a byte) int16 {
	a ^= 0x55
	t := int(a&0x0f) << 4
	seg := (a & 0x70) >> 4
	switch seg {
	case 0:
		t += 8
	case 1:
		t += 0x108
	default:
		t += 0x108
		t <<= seg - 1
	}
	if a&0x80 != 0 {
		return int16(t)
	}
	return int16(-t)
}

// WAVFromULaw wraps raw 8 kHz μ-law audio as 16-bit PCM WAV (the format Asterisk's wav player reads).
func WAVFromULaw(u []byte) []byte {
	pcm := make([]int16, len(u))
	for i, b := range u {
		pcm[i] = ulawToPCM(b)
	}
	return pcmWAV(pcm)
}

func pcmWAV(pcm []int16) []byte {
	out := make([]byte, 44+2*len(pcm))
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+2*len(pcm)))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], 1) // mono
	binary.LittleEndian.PutUint32(out[24:], 8000)
	binary.LittleEndian.PutUint32(out[28:], 16000)
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(2*len(pcm)))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(out[44+2*i:], uint16(v))
	}
	return out
}

// NormalizeWAV reads an uploaded WAV file (PCM 8/16/24/32-bit, μ-law or A-law, any rate,
// mono or stereo) and returns 8 kHz mono 16-bit WAV plus its length in seconds.
func NormalizeWAV(in []byte) ([]byte, int, error) {
	bad := errors.New("Upload a WAV file (PCM, μ-law or A-law). MP3 and other formats are not read; convert the file to WAV first.")
	if len(in) < 44 || string(in[0:4]) != "RIFF" || string(in[8:12]) != "WAVE" {
		return nil, 0, bad
	}
	var format, channels, bits uint16
	var rate uint32
	var data []byte
	for p := 12; p+8 <= len(in); {
		id := string(in[p : p+4])
		size := int(binary.LittleEndian.Uint32(in[p+4:]))
		body := in[p+8:]
		if size > len(body) {
			size = len(body)
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, 0, bad
			}
			format = binary.LittleEndian.Uint16(body[0:])
			channels = binary.LittleEndian.Uint16(body[2:])
			rate = binary.LittleEndian.Uint32(body[4:])
			bits = binary.LittleEndian.Uint16(body[14:])
			if format == 0xFFFE && size >= 26 { // WAVE_FORMAT_EXTENSIBLE: the real format is in the sub-format GUID
				format = binary.LittleEndian.Uint16(body[24:])
			}
		case "data":
			data = body[:size]
		}
		p += 8 + size + size%2
	}
	if data == nil || channels == 0 || channels > 8 || rate < 4000 || rate > 192000 {
		return nil, 0, bad
	}
	var width int
	var sample func(b []byte) float64
	switch {
	case format == 1 && bits == 8:
		width, sample = 1, func(b []byte) float64 { return float64(int(b[0])-128) * 256 }
	case format == 1 && bits == 16:
		width, sample = 2, func(b []byte) float64 { return float64(int16(binary.LittleEndian.Uint16(b))) }
	case format == 1 && bits == 24:
		width, sample = 3, func(b []byte) float64 { return float64(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24) >> 16) }
	case format == 1 && bits == 32:
		width, sample = 4, func(b []byte) float64 { return float64(int32(binary.LittleEndian.Uint32(b)) >> 16) }
	case format == 3 && bits == 32:
		width, sample = 4, func(b []byte) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))) * 32767 }
	case format == 7 && bits == 8:
		width, sample = 1, func(b []byte) float64 { return float64(ulawToPCM(b[0])) }
	case format == 6 && bits == 8:
		width, sample = 1, func(b []byte) float64 { return float64(alawToPCM(b[0])) }
	default:
		return nil, 0, bad
	}
	frame := width * int(channels)
	n := len(data) / frame
	if n == 0 {
		return nil, 0, errors.New("The WAV file has no sound in it.")
	}
	if n/int(rate) > MaxAudioSeconds {
		return nil, 0, errors.New("The message is too long. Keep it under 2 minutes.")
	}
	// read while it is converted: a copy of the whole file as numbers would need many times its size in memory
	mono := func(i int) float64 {
		var sum float64
		for c := 0; c < int(channels); c++ {
			off := i*frame + c*width
			sum += sample(data[off : off+width])
		}
		return sum / float64(channels)
	}
	pcm := resample(mono, n, int(rate), 8000)
	return pcmWAV(pcm), (len(pcm) + 7999) / 8000, nil
}

// resample changes the sample rate of the n samples at gives: averaging when going down (a simple low-pass),
// linear steps when going up.
func resample(at func(i int) float64, n, from, to int) []int16 {
	ratio := float64(from) / float64(to)
	out := make([]int16, int(float64(n)/ratio))
	for i := range out {
		start := float64(i) * ratio
		var v float64
		if ratio > 1 {
			a, b := int(start), min(int(start+ratio), n)
			for j := a; j < b; j++ {
				v += at(j)
			}
			v /= float64(max(b-a, 1))
		} else {
			j := int(start)
			f := start - float64(j)
			if v = at(j); f > 0 {
				v = v*(1-f) + at(min(j+1, n-1))*f
			}
		}
		out[i] = int16(max(-32768, min(32767, math.Round(v))))
	}
	return out
}

// WAVSeconds is the length of a normalized (8 kHz 16-bit mono) WAV.
func WAVSeconds(w []byte) int {
	if len(w) <= 44 {
		return 0
	}
	return (len(w) - 44 + 15999) / 16000
}
