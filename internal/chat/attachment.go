// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"io"
	"mime"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"
)

const (
	// MaxAttachmentSize bounds one upload, in bytes: the server's bound,
	// which the workspace may lower. internal/app/limits/bodies.go and
	// deploy/web/Caddyfile allow the request body a little more.
	MaxAttachmentSize = 25 << 20
	// MaxImportedFileSize bounds one file an import brings over, in bytes.
	// An import keeps every file of the source, whatever it allowed, so this
	// bounds only a broken archive; the uploads it holds are not limited by
	// MaxAttachmentSize.
	MaxImportedFileSize = 4 << 30
	// MaxAttachments bounds the files of one message, as the server's
	// bound the workspace may lower.
	MaxAttachments = 10
	maxFileName    = 255
)

// AttachmentState is how far an upload got.
type AttachmentState string

// The states. An upload is scanning while it is stored and while it waits
// for the malware scanner (ScanPending); without a scanner it is ready as
// soon as it is stored. Only a ready file is downloaded; a blocked one,
// in which the scanner found malware, never is.
const (
	AttachmentScanning AttachmentState = "scanning"
	AttachmentReady    AttachmentState = "ready"
	AttachmentBlocked  AttachmentState = "blocked"
)

// Scan is the malware scanner's word on a file; empty when no scanner was
// set up as it was stored. The values are the API's AttachmentScan.
type Scan string

// The words. Only ScanClean was checked and found clean; tooLarge,
// encrypted and unavailable are ready files nobody checked, which the
// reader is told before a download.
const (
	ScanNone        Scan = ""
	ScanPending     Scan = "pending"
	ScanClean       Scan = "clean"
	ScanInfected    Scan = "infected"
	ScanTooLarge    Scan = "tooLarge"
	ScanEncrypted   Scan = "encrypted"
	ScanUnavailable Scan = "unavailable"
)

// MaxThreat bounds the scanner's name for what it found, in characters.
const MaxThreat = 200

// inlineTypes are the types a browser may show in the page; every other
// type, SVG included (it can carry script), is offered as a download.
var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// Attachment is a file uploaded to a channel; MessageID is zero until a
// message attaches it.
type Attachment struct {
	ID          uuid.UUID
	ChannelID   uuid.UUID
	UploaderID  uuid.UUID
	MessageID   uuid.UUID
	Name        string
	ContentType string
	Size        int64
	State       AttachmentState
	CreatedAt   time.Time
	DeletedAt   *time.Time
	// KeptUntil is the send time of a scheduled message that holds the
	// upload: the purge counts its age from then (files.Service.KeepUploads).
	KeptUntil *time.Time
	// Thumbnail is the size of the image's small copy; zero without one
	// (files.Service.Upload makes it).
	Thumbnail Size
	// Scan is the malware scanner's word on it, Threat its name for what
	// it found in a blocked file.
	Scan   Scan
	Threat string
	// ScanAttempts counts the scanner's tries, the one under way included.
	ScanAttempts int
}

// Size is an image's width and height in pixels.
type Size struct{ Width, Height int }

// HasThumbnail reports whether the blob store keeps a small copy of the
// image under ThumbnailKey.
func (a Attachment) HasThumbnail() bool { return a.Thumbnail.Width > 0 && a.Thumbnail.Height > 0 }

// ThumbnailKey is where the image's small copy lives in the blob store.
func (a Attachment) ThumbnailKey() string { return "thumbnails/" + a.ID.String() }

// ThumbnailType is the thumbnail's media type: a JPEG stays one, every
// other image becomes a PNG, which keeps its transparency.
func (a Attachment) ThumbnailType() string {
	if a.ContentType == "image/jpeg" {
		return "image/jpeg"
	}
	return "image/png"
}

// Inline reports whether a browser may show the file in the page.
func (a Attachment) Inline() bool { return inlineTypes[a.ContentType] }

// Attached reports whether a message holds the file.
func (a Attachment) Attached() bool { return a.MessageID != (uuid.UUID{}) }

// BlobKey is where the file's bytes live in the blob store.
func (a Attachment) BlobKey() string { return "attachments/" + a.ID.String() }

// Upload is a file as it arrives. ContentType is detected from the bytes
// by the adapter (HTTP's sniffing algorithm), never what the client claims.
type Upload struct {
	Name        string
	ContentType string
	Body        io.Reader
}

// NormalizeFileName keeps the last path element, without control or
// format characters, at most maxFileName characters.
func NormalizeFileName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: name: not valid UTF-8", ErrInvalidInput)
	}
	name := path.Base(strings.ReplaceAll(raw, `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == "/" || name == ".." || utf8.RuneCountInString(name) > maxFileName {
		return "", fmt.Errorf("%w: name: 1 to %d characters", ErrInvalidInput, maxFileName)
	}
	return name, nil
}

// NormalizeContentType keeps the media type without parameters: only
// the type decides how a download is served.
func NormalizeContentType(raw string) string {
	media, _, err := mime.ParseMediaType(raw)
	if err != nil || media == "" {
		return "application/octet-stream"
	}
	return media
}

// withAttachments adds their files to listed messages of one channel.
func (s *Service) withAttachments(ctx context.Context, channelID uuid.UUID, views []MessageView) error {
	ids := make([]uuid.UUID, 0, len(views))
	for _, v := range views {
		if !v.Deleted() {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	files, err := s.store.AttachmentsOfMessages(ctx, channelID, ids)
	if err != nil {
		return err
	}
	for i := range views {
		views[i].Attachments = files[views[i].ID]
	}
	return nil
}
