package audioanalysis

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
)

const schemaVersion = "cryon-local-audio-v1"

type Features struct {
	SchemaVersion    string    `json:"schemaVersion"`
	DurationMs       int       `json:"durationMs"`
	SampleRate       int       `json:"sampleRate"`
	Channels         int       `json:"channels"`
	Energy           float64   `json:"energy"`
	Peak             float64   `json:"peak"`
	ZeroCrossingRate float64   `json:"zeroCrossingRate"`
	Tempo            float64   `json:"tempo"`
	SpectralCentroid float64   `json:"spectralCentroid"`
	BandEnergy       []float64 `json:"bandEnergy"`
	Fingerprint      string    `json:"fingerprint"`
	Embedding        []float64 `json:"embedding"`
}

func AnalyzePCM16(pcm []byte, sampleRate, channels int) (Features, error) {
	if sampleRate < 8000 || sampleRate > 192000 {
		return Features{}, fmt.Errorf("invalid sample rate: %d", sampleRate)
	}
	if channels < 1 || channels > 8 {
		return Features{}, fmt.Errorf("invalid channel count: %d", channels)
	}
	frameBytes := channels * 2
	if len(pcm) < frameBytes*256 {
		return Features{}, errors.New("not enough PCM data for analysis")
	}
	frameCount := len(pcm) / frameBytes
	mono := make([]float64, frameCount)
	var energy, peak, zeroCrossings float64
	previous := 0.0
	for frame := 0; frame < frameCount; frame++ {
		base := frame * frameBytes
		var value float64
		for channel := 0; channel < channels; channel++ {
			value += float64(int16(binary.LittleEndian.Uint16(pcm[base+channel*2:]))) / 32768.0
		}
		value /= float64(channels)
		mono[frame] = value
		energy += value * value
		peak = math.Max(peak, math.Abs(value))
		if frame > 0 && ((value >= 0) != (previous >= 0)) {
			zeroCrossings++
		}
		previous = value
	}
	window, hop := 512, 256
	if frameCount < window {
		window, hop = 256, 128
	}
	frameEnergies := make([]float64, 0, maxInt(1, (frameCount-window)/hop+1))
	bands := make([]float64, 8)
	var centroidNumerator, centroidDenominator float64
	windowStep := hop * 2
	for start := 0; start+window <= frameCount; start += windowStep {
		windowEnergy := 0.0
		for i := 0; i < window; i++ {
			windowEnergy += mono[start+i] * mono[start+i]
		}
		frameEnergies = append(frameEnergies, math.Sqrt(windowEnergy/float64(window)))
		maxBin := window / 2
		if maxBin > 96 {
			maxBin = 96
		}
		for bin := 1; bin <= maxBin; bin++ {
			var realPart, imaginaryPart float64
			for i := 0; i < window; i++ {
				angle := 2 * math.Pi * float64(bin*i) / float64(window)
				value := mono[start+i] * (0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(window-1)))
				realPart += value * math.Cos(angle)
				imaginaryPart -= value * math.Sin(angle)
			}
			magnitude := realPart*realPart + imaginaryPart*imaginaryPart
			frequency := float64(bin*sampleRate) / float64(window)
			bands[frequencyBand(frequency)] += magnitude
			centroidNumerator += frequency * magnitude
			centroidDenominator += magnitude
		}
	}
	for i := range bands {
		bands[i] = math.Log1p(bands[i] / float64(maxInt(1, len(frameEnergies))))
	}
	features := Features{SchemaVersion: schemaVersion, DurationMs: int(math.Round(float64(frameCount) * 1000 / float64(sampleRate))), SampleRate: sampleRate, Channels: channels, Energy: math.Sqrt(energy / float64(frameCount)), Peak: peak, ZeroCrossingRate: zeroCrossings / float64(frameCount), Tempo: estimateTempo(frameEnergies, sampleRate, hop), SpectralCentroid: centroidNumerator / math.Max(centroidDenominator, 1e-12), BandEnergy: normalize(bands)}
	features.Embedding = embedding(features, frameEnergies)
	features.Fingerprint = fingerprint(features)
	return features, nil
}

func AnalyzeWAV(data []byte) (Features, error) {
	pcm, rate, channels, err := decodeWAV(data)
	if err != nil {
		return Features{}, err
	}
	return AnalyzePCM16(pcm, rate, channels)
}

func AnalyzeWAVFile(path string) (Features, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Features{}, err
	}
	return AnalyzeWAV(data)
}

func decodeWAV(data []byte) ([]byte, int, int, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, 0, errors.New("invalid WAV file")
	}
	var rate, channels, bits, format int
	var pcm []byte
	for offset := 12; offset+8 <= len(data); {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start, end := offset+8, offset+8+size
		if size < 0 || end > len(data) {
			return nil, 0, 0, errors.New("corrupt WAV file")
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, 0, 0, errors.New("incomplete WAV fmt chunk")
			}
			format = int(binary.LittleEndian.Uint16(data[start : start+2]))
			if format == 0xFFFE && size >= 40 && binary.LittleEndian.Uint16(data[start+24:start+26]) == 1 {
				format = 1
			}
			channels = int(binary.LittleEndian.Uint16(data[start+2 : start+4]))
			rate = int(binary.LittleEndian.Uint32(data[start+4 : start+8]))
			bits = int(binary.LittleEndian.Uint16(data[start+14 : start+16]))
		case "data":
			pcm = data[start:end]
		}
		offset = end
		if offset%2 != 0 {
			offset++
		}
	}
	if format != 1 || bits != 16 || rate == 0 || channels == 0 || len(pcm) == 0 {
		return nil, 0, 0, errors.New("only 16-bit PCM WAV is supported")
	}
	return pcm, rate, channels, nil
}

func frequencyBand(f float64) int {
	switch {
	case f < 120:
		return 0
	case f < 250:
		return 1
	case f < 500:
		return 2
	case f < 1000:
		return 3
	case f < 2000:
		return 4
	case f < 4000:
		return 5
	case f < 8000:
		return 6
	default:
		return 7
	}
}

func estimateTempo(energies []float64, rate, hop int) float64 {
	if len(energies) < 8 {
		return 0
	}
	onsets := make([]float64, len(energies))
	for i := 1; i < len(energies); i++ {
		onsets[i] = math.Max(0, energies[i]-energies[i-1])
	}
	bestLag, bestScore := 0, 0.0
	for bpm := 60; bpm <= 180; bpm++ {
		lag := int(math.Round(float64(rate) * 60 / float64(bpm) / float64(hop)))
		if lag <= 0 || lag >= len(onsets) {
			continue
		}
		score := 0.0
		for i := lag; i < len(onsets); i++ {
			score += onsets[i] * onsets[i-lag]
		}
		if score > bestScore {
			bestScore, bestLag = score, lag
		}
	}
	if bestLag == 0 {
		return 0
	}
	return 60 * float64(rate) / float64(bestLag*hop)
}

func embedding(features Features, energies []float64) []float64 {
	vector := make([]float64, 0, 32)
	vector = append(vector, features.BandEnergy...)
	vector = append(vector, features.Energy, features.Peak, features.ZeroCrossingRate, features.Tempo/180, features.SpectralCentroid/8000)
	for segment := 0; segment < 16; segment++ {
		start, end := segment*len(energies)/16, (segment+1)*len(energies)/16
		if end <= start {
			vector = append(vector, 0)
			continue
		}
		value := 0.0
		for _, item := range energies[start:end] {
			value += item
		}
		vector = append(vector, value/float64(end-start))
	}
	return normalize(vector)
}

func normalize(vector []float64) []float64 {
	result := append([]float64(nil), vector...)
	var norm float64
	for _, value := range result {
		norm += value * value
	}
	if norm == 0 {
		return result
	}
	norm = math.Sqrt(norm)
	for i := range result {
		result[i] /= norm
	}
	return result
}

func fingerprint(features Features) string {
	values := []string{strconv.Itoa(features.DurationMs), fmt.Sprintf("%.3f", features.Energy), fmt.Sprintf("%.3f", features.Peak), fmt.Sprintf("%.2f", features.Tempo), fmt.Sprintf("%.1f", features.SpectralCentroid)}
	for _, value := range features.BandEnergy {
		values = append(values, fmt.Sprintf("%.3f", value))
	}
	data, _ := json.Marshal(values)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
