// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package dictation

import "bytes"

// Format is a recording's container, detected from its bytes, never taken
// from the client: the service is told it by the file name's extension.
type Format struct {
	// Ext is the extension the OpenAI-compatible services read the
	// format from; ContentType the part's type.
	Ext, ContentType string
}

// The containers browsers record (MediaRecorder: WebM or Ogg with Opus,
// MP4 on Safari) and the common files an API caller sends.
var (
	formatWebM = Format{Ext: "webm", ContentType: "audio/webm"}
	formatOgg  = Format{Ext: "ogg", ContentType: "audio/ogg"}
	formatMP4  = Format{Ext: "m4a", ContentType: "audio/mp4"}
	formatWAV  = Format{Ext: "wav", ContentType: "audio/wav"}
	formatMP3  = Format{Ext: "mp3", ContentType: "audio/mpeg"}
	formatFLAC = Format{Ext: "flac", ContentType: "audio/flac"}
)

// formatOf names the container of audio by its magic bytes; false for
// anything else, which is refused before it leaves.
func formatOf(audio []byte) (Format, bool) {
	switch {
	case bytes.HasPrefix(audio, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return formatWebM, true
	case bytes.HasPrefix(audio, []byte("OggS")):
		return formatOgg, true
	case len(audio) >= 12 && string(audio[4:8]) == "ftyp":
		return formatMP4, true
	case len(audio) >= 12 && string(audio[:4]) == "RIFF" && string(audio[8:12]) == "WAVE":
		return formatWAV, true
	case bytes.HasPrefix(audio, []byte("ID3")), len(audio) >= 2 && audio[0] == 0xFF && audio[1]&0xE0 == 0xE0:
		return formatMP3, true
	case bytes.HasPrefix(audio, []byte("fLaC")):
		return formatFLAC, true
	}
	return Format{}, false
}
