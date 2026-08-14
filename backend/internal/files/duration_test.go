package files

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// mp3CBR builds an MPEG1 Layer III constant-bitrate file: one valid frame
// header followed by enough bytes for the requested duration at 128 kbps /
// 44.1 kHz (no Xing header, so duration is estimated from the bitrate).
func mp3CBR(seconds int) []byte {
	// 0xFF 0xFB: MPEG1, Layer III, no CRC. 0x90: 128 kbps, 44.1 kHz, no pad.
	header := []byte{0xFF, 0xFB, 0x90, 0x00}
	audioBytes := seconds * 128_000 / 8
	data := make([]byte, len(header)+audioBytes)
	copy(data, header)
	return data
}

// mp3Xing builds an MPEG1 Layer III stereo file whose first frame carries a
// Xing header declaring the exact frame count.
func mp3Xing(frames int) []byte {
	data := []byte{0xFF, 0xFB, 0x90, 0x00}   // header: MPEG1, Layer III, 128 kbps, 44.1 kHz
	data = append(data, make([]byte, 32)...) // side info (stereo)
	data = append(data, "Xing"...)
	flags := make([]byte, 4)
	binary.BigEndian.PutUint32(flags, 0x0001) // frame count present
	data = append(data, flags...)
	count := make([]byte, 4)
	binary.BigEndian.PutUint32(count, uint32(frames))
	data = append(data, count...)
	return data
}

// flacFile builds a FLAC file with a STREAMINFO block declaring the duration.
func flacFile(sampleRate uint32, totalSamples uint64) []byte {
	data := []byte("fLaC")
	data = append(data, 0x80) // last metadata block, type 0 (STREAMINFO)
	data = append(data, 0, 0, 34)
	info := make([]byte, 18)
	packed := uint64(sampleRate)<<44 | (totalSamples & 0xFFFFFFFFF)
	binary.BigEndian.PutUint64(info[10:18], packed)
	data = append(data, info...)
	data = append(data, make([]byte, 16)...) // MD5
	return data
}

// wavFile builds a PCM WAV file with the given data chunk size at 44.1 kHz
// stereo 16-bit (byte rate 176400).
func wavFile(dataBytes uint32) []byte {
	var data []byte
	data = append(data, "RIFF"...)
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, 36+dataBytes)
	data = append(data, size...)
	data = append(data, "WAVE"...)
	data = append(data, "fmt "...)
	chunkSize := make([]byte, 4)
	binary.LittleEndian.PutUint32(chunkSize, 16)
	data = append(data, chunkSize...)
	fmtChunk := make([]byte, 16)
	binary.LittleEndian.PutUint16(fmtChunk[0:2], 1)     // PCM
	binary.LittleEndian.PutUint16(fmtChunk[2:4], 2)     // stereo
	binary.LittleEndian.PutUint32(fmtChunk[4:8], 44100) // sample rate
	binary.LittleEndian.PutUint32(fmtChunk[8:12], 176400)
	binary.LittleEndian.PutUint16(fmtChunk[12:14], 4)
	binary.LittleEndian.PutUint16(fmtChunk[14:16], 16)
	data = append(data, fmtChunk...)
	data = append(data, "data"...)
	dataChunk := make([]byte, 4)
	binary.LittleEndian.PutUint32(dataChunk, dataBytes)
	data = append(data, dataChunk...)
	data = append(data, make([]byte, dataBytes)...)
	return data
}

func TestMP3DurationEstimate(t *testing.T) {
	file := mp3CBR(10)
	duration, ok := estimateDuration(bytes.NewReader(file), "audio/mpeg")
	if !ok || duration != 10 {
		t.Fatalf("expected 10s CBR estimate, got %d ok=%v", duration, ok)
	}
}

func TestMP3XingDuration(t *testing.T) {
	// 383 frames * 1152 samples / 44100 Hz ≈ 10.008 s → 10 s.
	file := mp3Xing(383)
	duration, ok := estimateDuration(bytes.NewReader(file), "audio/mpeg")
	if !ok || duration != 10 {
		t.Fatalf("expected 10s Xing duration, got %d ok=%v", duration, ok)
	}
}

func TestMP3DurationSkipsID3v2(t *testing.T) {
	tagged := taggedMP3("X", "Y", "Z", "Rock", nil)
	file := append(append([]byte{}, tagged...), mp3CBR(5)...)
	duration, ok := estimateDuration(bytes.NewReader(file), "audio/mpeg")
	if !ok || duration != 5 {
		t.Fatalf("expected 5s after skipping ID3v2, got %d ok=%v", duration, ok)
	}
}

func TestFLACDuration(t *testing.T) {
	file := flacFile(44100, 441_000) // 10 s
	duration, ok := estimateDuration(bytes.NewReader(file), "audio/flac")
	if !ok || duration != 10 {
		t.Fatalf("expected 10s FLAC duration, got %d ok=%v", duration, ok)
	}
}

func TestWAVDuration(t *testing.T) {
	file := wavFile(1_764_000) // 10 s at 176400 bytes/sec
	duration, ok := estimateDuration(bytes.NewReader(file), "audio/wav")
	if !ok || duration != 10 {
		t.Fatalf("expected 10s WAV duration, got %d ok=%v", duration, ok)
	}
}

func TestUnsupportedFormatsHaveNoDuration(t *testing.T) {
	if _, ok := estimateDuration(bytes.NewReader([]byte("fake m4a bytes")), "audio/mp4"); ok {
		t.Fatal("expected no duration for M4A")
	}
	if _, ok := estimateDuration(bytes.NewReader([]byte("not audio at all")), "text/plain"); ok {
		t.Fatal("expected no duration for non-audio")
	}
}
