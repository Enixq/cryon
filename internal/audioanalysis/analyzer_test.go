package audioanalysis

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestAnalyzePCM16(t *testing.T) {
	const sampleRate = 44100
	const channels = 2
	const frames = sampleRate * 2
	pcm := make([]byte, frames*channels*2)
	for frame := 0; frame < frames; frame++ {
		sample := int16(math.Sin(2*math.Pi*440*float64(frame)/sampleRate) * 0.35 * 32767)
		for channel := 0; channel < channels; channel++ {
			binary.LittleEndian.PutUint16(pcm[(frame*channels+channel)*2:], uint16(sample))
		}
	}

	features, err := AnalyzePCM16(pcm, sampleRate, channels)
	if err != nil {
		t.Fatalf("AnalyzePCM16() error = %v", err)
	}
	if features.DurationMs < 1990 || features.DurationMs > 2010 {
		t.Fatalf("duration = %d ms, want about 2000 ms", features.DurationMs)
	}
	if features.Energy < 0.2 || features.Peak < 0.3 {
		t.Fatalf("energy/peak = %.3f/%.3f, want non-silent signal", features.Energy, features.Peak)
	}
	if len(features.BandEnergy) != 8 || len(features.Embedding) == 0 || features.Fingerprint == "" {
		t.Fatalf("incomplete features: %+v", features)
	}
}

func TestAnalyzeWAVAcceptsExtensiblePCM(t *testing.T) {
	const sampleRate = 16000
	const channels = 1
	pcm := make([]byte, 512*2)
	for frame := 0; frame < 512; frame++ {
		binary.LittleEndian.PutUint16(pcm[frame*2:], uint16(int16(math.Sin(2*math.Pi*220*float64(frame)/sampleRate)*12000)))
	}
	fmtChunk := make([]byte, 40)
	binary.LittleEndian.PutUint16(fmtChunk[0:], 0xFFFE)
	binary.LittleEndian.PutUint16(fmtChunk[2:], channels)
	binary.LittleEndian.PutUint32(fmtChunk[4:], sampleRate)
	binary.LittleEndian.PutUint32(fmtChunk[8:], sampleRate*channels*2)
	binary.LittleEndian.PutUint16(fmtChunk[12:], channels*2)
	binary.LittleEndian.PutUint16(fmtChunk[14:], 16)
	binary.LittleEndian.PutUint16(fmtChunk[16:], 22)
	binary.LittleEndian.PutUint16(fmtChunk[18:], 16)
	binary.LittleEndian.PutUint32(fmtChunk[20:], 0)
	binary.LittleEndian.PutUint16(fmtChunk[24:], 1)
	data := make([]byte, 12+8+len(fmtChunk)+8+len(pcm))
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:12], "WAVE")
	offset := 12
	copy(data[offset:offset+4], "fmt ")
	binary.LittleEndian.PutUint32(data[offset+4:], uint32(len(fmtChunk)))
	copy(data[offset+8:], fmtChunk)
	offset += 8 + len(fmtChunk)
	copy(data[offset:offset+4], "data")
	binary.LittleEndian.PutUint32(data[offset+4:], uint32(len(pcm)))
	copy(data[offset+8:], pcm)

	features, err := AnalyzeWAV(data)
	if err != nil {
		t.Fatalf("AnalyzeWAV() error = %v", err)
	}
	if features.SampleRate != sampleRate || features.Channels != channels {
		t.Fatalf("format = %d Hz/%d channels, want %d Hz/%d channels", features.SampleRate, features.Channels, sampleRate, channels)
	}
}
