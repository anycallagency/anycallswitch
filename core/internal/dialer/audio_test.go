package dialer

import (
	"encoding/binary"
	"math"
	"testing"
)

// A tone in a stereo file of 44,100 samples a second keeps its length, its pitch and nearly its loudness.
func TestNormalizeWAV(t *testing.T) {
	const rate, secs = 44100, 3
	pcm := make([]int16, 2*rate*secs)
	for i := 0; i < rate*secs; i++ {
		v := int16(10000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		pcm[2*i], pcm[2*i+1] = v, v
	}
	in := pcmWAV(pcm)
	binary.LittleEndian.PutUint16(in[22:], 2)
	binary.LittleEndian.PutUint32(in[24:], rate)
	out, n, err := NormalizeWAV(in)
	if err != nil || n != secs || len(out) != 44+2*8000*secs {
		t.Fatalf("%d seconds, %d bytes, %v", n, len(out), err)
	}
	ups, loud := 0, 0.0
	last := 0.0
	for i := 44; i < len(out); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(out[i:])))
		if last < 0 && v >= 0 {
			ups++
		}
		last, loud = v, max(loud, math.Abs(v))
	}
	if ups < 440*secs-2 || ups > 440*secs+2 || loud < 9500 || loud > 10100 {
		t.Fatalf("%d waves, loudest %.0f", ups, loud)
	}
}
