package files

import (
	"encoding/binary"
	"io"
	"strings"
)

// estimateDuration measures a track's length in whole seconds from its
// container: MP3 frame headers (using the Xing/Info frame count when present,
// otherwise estimating from the average bitrate), FLAC's STREAMINFO block, or
// WAV's fmt/data chunks. ok=false when the format cannot be measured this way
// (M4A, OGG, …) or the file is not parseable.
func estimateDuration(r io.ReadSeeker, contentType string) (seconds int, ok bool) {
	switch {
	case strings.HasPrefix(contentType, "audio/mpeg"):
		return mp3Duration(r)
	case strings.HasPrefix(contentType, "audio/flac"):
		return flacDuration(r)
	case strings.HasPrefix(contentType, "audio/wav"), strings.HasPrefix(contentType, "audio/x-wav"):
		return wavDuration(r)
	default:
		return 0, false
	}
}

// MPEG audio frame header constants and lookup tables.
const (
	mp3VersionMPEG1  = 3
	mp3VersionMPEG2  = 2
	mp3VersionMPEG25 = 0

	mp3LayerIII = 1
	mp3LayerII  = 2
	mp3LayerI   = 3
)

// mp3Bitrate returns the frame bitrate in kbps for a version/layer/index
// combo, or 0 for invalid indexes (0 and 15 are reserved).
func mp3Bitrate(version, layer, index int) int {
	table := map[[2]int][]int{
		{mp3VersionMPEG1, mp3LayerI}:   {0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
		{mp3VersionMPEG1, mp3LayerII}:  {0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
		{mp3VersionMPEG1, mp3LayerIII}: {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
		{mp3VersionMPEG2, mp3LayerI}:   {0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
		{mp3VersionMPEG2, mp3LayerII}:  {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
		{mp3VersionMPEG2, mp3LayerIII}: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
	if index <= 0 || index >= 15 {
		return 0
	}
	key := [2]int{version, layer}
	if version == mp3VersionMPEG25 {
		key[0] = mp3VersionMPEG2 // 2.5 shares the 2.x bitrate table
	}
	row, ok := table[key]
	if !ok {
		return 0
	}
	return row[index]
}

func mp3SampleRate(version, index int) int {
	table := map[int][]int{
		mp3VersionMPEG1:  {44100, 48000, 32000},
		mp3VersionMPEG2:  {22050, 24000, 16000},
		mp3VersionMPEG25: {11025, 12000, 8000},
	}
	if index < 0 || index >= 3 {
		return 0
	}
	return table[version][index]
}

func mp3SamplesPerFrame(version, layer int) int {
	switch layer {
	case mp3LayerI:
		return 384
	case mp3LayerII:
		return 1152
	default: // Layer III
		if version == mp3VersionMPEG1 {
			return 1152
		}
		return 576
	}
}

// mp3SideInfoSize is the number of bytes between the frame header and the
// audio data in Layer III frames, where the Xing/Info header lives.
func mp3SideInfoSize(version, channelMode int) int {
	mono := channelMode == 3
	if version == mp3VersionMPEG1 {
		if mono {
			return 17
		}
		return 32
	}
	if mono {
		return 9
	}
	return 17
}

// id3SyncsafeInt decodes the 7-bit-per-byte ID3v2 size.
func id3SyncsafeInt(b []byte) int {
	return int(b[0])<<21 | int(b[1])<<14 | int(b[2])<<7 | int(b[3])
}

// skipID3v2 seeks past a leading ID3v2 tag and returns the offset where the
// audio starts (0 when there is no tag).
func skipID3v2(r io.ReadSeeker) (int64, bool) {
	var header [10]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, false
	}
	if string(header[:3]) != "ID3" {
		return 0, true
	}
	size := int64(id3SyncsafeInt(header[6:10])) + 10
	if header[5]&0x10 != 0 {
		size += 10 // footer present
	}
	return size, true
}

// mp3XingFrames reads the frame count from a Xing/Info header if the frame at
// frameStart carries one. The header sits after the Layer III side info.
func mp3XingFrames(r io.ReadSeeker, frameStart, sideInfoSize int) (int, bool) {
	if _, err := r.Seek(int64(frameStart+4+sideInfoSize), io.SeekStart); err != nil {
		return 0, false
	}
	var marker [4]byte
	if _, err := io.ReadFull(r, marker[:]); err != nil {
		return 0, false
	}
	if string(marker[:]) != "Xing" && string(marker[:]) != "Info" {
		return 0, false
	}
	var flags [4]byte
	if _, err := io.ReadFull(r, flags[:]); err != nil {
		return 0, false
	}
	if binary.BigEndian.Uint32(flags[:])&0x1 == 0 {
		return 0, false
	}
	var frames [4]byte
	if _, err := io.ReadFull(r, frames[:]); err != nil {
		return 0, false
	}
	n := int(binary.BigEndian.Uint32(frames[:]))
	if n == 0 {
		return 0, false
	}
	return n, true
}

func mp3Duration(r io.ReadSeeker) (int, bool) {
	audioStart, ok := skipID3v2(r)
	if !ok {
		return 0, false
	}

	// Scan for a plausible first frame header (up to 2 MiB in case the file
	// has junk before the audio, e.g. album art stored outside the tag).
	const maxScan = 2 << 20
	for offset := int64(0); offset < maxScan; offset++ {
		if _, err := r.Seek(audioStart+offset, io.SeekStart); err != nil {
			return 0, false
		}
		var header [4]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return 0, false
		}
		if header[0] != 0xFF || header[1]&0xE0 != 0xE0 {
			continue
		}
		version := int((header[1] >> 3) & 0x3)
		layer := int((header[1] >> 1) & 0x3)
		if version == 1 || layer == 0 {
			continue // reserved values
		}
		bitrate := mp3Bitrate(version, layer, int((header[2]>>4)&0xF))
		sampleRate := mp3SampleRate(version, int((header[2]>>2)&0x3))
		if bitrate == 0 || sampleRate == 0 {
			continue
		}

		// Layer III frames can carry an exact frame count in the Xing header.
		if layer == mp3LayerIII {
			sideInfo := mp3SideInfoSize(version, int((header[3]>>6)&0x3))
			if frames, ok := mp3XingFrames(r, int(audioStart+offset), sideInfo); ok {
				samples := mp3SamplesPerFrame(version, layer)
				return frames * samples / sampleRate, true
			}
		}

		// No Xing header: estimate from the remaining bytes at the average
		// bitrate, dropping a trailing ID3v1 tag first.
		fileSize, err := r.Seek(0, io.SeekEnd)
		if err != nil {
			return 0, false
		}
		audioBytes := fileSize - (audioStart + offset)
		if audioBytes >= 128 {
			if _, err := r.Seek(fileSize-128, io.SeekStart); err == nil {
				var tag [3]byte
				if _, err := io.ReadFull(r, tag[:]); err == nil && string(tag[:]) == "TAG" {
					audioBytes -= 128
				}
			}
		}
		if audioBytes <= 0 {
			return 0, false
		}
		return int(audioBytes * 8 / (int64(bitrate) * 1000)), true
	}
	return 0, false
}

func flacDuration(r io.ReadSeeker) (int, bool) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, false
	}
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return 0, false
	}
	var blockHeader [4]byte
	if _, err := io.ReadFull(r, blockHeader[:]); err != nil {
		return 0, false
	}
	if blockHeader[0]&0x7F != 0 {
		return 0, false // first block must be STREAMINFO
	}
	blockLen := int(blockHeader[1])<<16 | int(blockHeader[2])<<8 | int(blockHeader[3])
	if blockLen < 18 {
		return 0, false
	}
	// Read the fixed header portion: 10 bytes of sizes, then the packed
	// sampleRate(20) | channels(3) | bps(5) | totalSamples(36).
	var info [18]byte
	if _, err := io.ReadFull(r, info[:]); err != nil {
		return 0, false
	}
	packed := binary.BigEndian.Uint64(info[10:18])
	sampleRate := int(packed >> 44)
	totalSamples := int64(packed & 0xFFFFFFFFF)
	if sampleRate == 0 || totalSamples <= 0 {
		return 0, false
	}
	return int(totalSamples / int64(sampleRate)), true
}

func wavDuration(r io.ReadSeeker) (int, bool) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, false
	}
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, false
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return 0, false
	}

	var byteRate, dataSize uint32
	for {
		var chunkHeader [8]byte
		if _, err := io.ReadFull(r, chunkHeader[:]); err != nil {
			return 0, false
		}
		id := string(chunkHeader[:4])
		size := binary.LittleEndian.Uint32(chunkHeader[4:8])
		dataStart, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, false
		}

		switch id {
		case "fmt ":
			read := int64(size)
			if read > 16 {
				read = 16
			}
			var fmt [16]byte
			if _, err := io.ReadFull(r, fmt[:read]); err != nil {
				return 0, false
			}
			if read >= 12 {
				byteRate = binary.LittleEndian.Uint32(fmt[8:12])
			}
		case "data":
			dataSize = size
		}

		// Advance to the next chunk boundary (chunks pad to even sizes).
		next := dataStart + int64(size) + int64(size&1)
		if _, err := r.Seek(next, io.SeekStart); err != nil {
			return 0, false
		}
		if id == "data" {
			break
		}
	}
	if byteRate == 0 || dataSize == 0 {
		return 0, false
	}
	return int(dataSize / byteRate), true
}
