// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// The server reads the cleartext header of what it orders (RFC 9420,
// section 6), never a key or content: enough that a member cannot post
// something no browser can process as the next commit of this channel's
// group, which would stop everyone (ADR 0006). The TLS presentation
// language decoding below covers only those header fields; no MLS library
// is needed for it.

// MLS wire formats and the fields the server checks.
const (
	mlsVersion       = 1
	wirePublic       = 1
	wirePrivate      = 2
	wireGroupInfo    = 4
	contentCommit    = 3
	credentialBasic  = 1
	senderMember     = 1
	senderExternal   = 2
	senderNewCommit  = 4
	cipherSuiteFirst = 1
)

var errFraming = errors.New("not an MLS message of this group")

// reader decodes the TLS presentation language, as MLS uses it.
type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil || n < 0 || len(r.b) < n {
		r.err = errFraming
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) u8() uint8 {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *reader) u16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func (r *reader) u32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}

func (r *reader) u64() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint64(b)
}

// vector reads an opaque<V>: a variable-length integer (RFC 9000, section
// 16, in its shortest form, as MLS requires) and that many bytes.
func (r *reader) vector() []byte {
	first := r.u8()
	var n uint64
	switch first >> 6 {
	case 0:
		n = uint64(first & 0x3f)
	case 1:
		n = uint64(first&0x3f)<<8 | uint64(r.u8())
		if n < 64 {
			r.err = errFraming
		}
	case 2:
		rest := r.take(3)
		if rest != nil {
			n = uint64(first&0x3f)<<24 | uint64(rest[0])<<16 | uint64(rest[1])<<8 | uint64(rest[2])
		}
		if n < 16384 {
			r.err = errFraming
		}
	default:
		r.err = errFraming
	}
	if n > uint64(len(r.b)) {
		r.err = errFraming
		return nil
	}
	return r.take(int(n))
}

// header is what the server checks of a commit.
type header struct {
	groupID  []byte
	epoch    uint64
	content  uint8
	external bool
	// The leaf an external commit joins with, which it carries in clear: its
	// signature key and its credential's identity ("user:device").
	key, identity []byte
}

// commitHeader reads the header of an MLSMessage holding a PublicMessage
// or PrivateMessage.
func commitHeader(data []byte) (header, error) {
	r := &reader{b: data}
	var h header
	if r.u16() != mlsVersion {
		return h, errFraming
	}
	switch r.u16() {
	case wirePublic:
		h.groupID, h.epoch = r.vector(), r.u64()
		switch r.u8() {
		case senderMember, senderExternal:
			r.u32()
		case senderNewCommit:
			h.external = true
		default:
			r.err = errFraming
		}
		r.vector()
		h.content = r.u8()
		if h.external && h.content == contentCommit {
			h.key, h.identity = r.joiner()
		}
	case wirePrivate:
		h.groupID, h.epoch, h.content = r.vector(), r.u64(), r.u8()
	default:
		return h, errFraming
	}
	return h, r.err
}

// joiner reads an external commit up to its joining leaf's credential
// (RFC 9420, sections 7.2 and 12.4): the proposals, the update path, which
// such a commit always has, and in its leaf node the encryption key, the
// signature key and a basic credential.
func (r *reader) joiner() (key, identity []byte) {
	r.vector()
	if r.u8() != 1 {
		r.err = errFraming
	}
	r.vector()
	key = r.vector()
	if r.u16() != credentialBasic {
		r.err = errFraming
	}
	return key, r.vector()
}

// groupInfoHeader reads the group id and epoch of an MLSMessage holding a
// GroupInfo, and checks its ciphersuite.
func groupInfoHeader(data []byte) (groupID []byte, epoch uint64, err error) {
	r := &reader{b: data}
	if r.u16() != mlsVersion || r.u16() != wireGroupInfo || r.u16() != mlsVersion || r.u16() != cipherSuiteFirst {
		return nil, 0, errFraming
	}
	groupID, epoch = r.vector(), r.u64()
	return groupID, epoch, r.err
}

// unsigned is an epoch as MLS writes it; check refused a negative one.
func unsigned(epoch int64) uint64 {
	return uint64(max(epoch, 0))
}

// GroupID is the MLS group id of the channel's group of a generation: the
// channel's id, then "#" and the generation after the first.
func GroupID(channelID uuid.UUID, generation int32) string {
	if generation == 0 {
		return channelID.String()
	}
	return channelID.String() + "#" + strconv.Itoa(int(generation))
}

// starts reports whether groupInfo is the GroupInfo of group at epoch 0.
func starts(groupInfo []byte, group string) bool {
	id, epoch, err := groupInfoHeader(groupInfo)
	return err == nil && string(id) == group && epoch == 0
}

// framed checks that the commit is a commit of group made from in.Epoch,
// external exactly when in.External and then joining as d, the committing
// device, with its registered key, and that the GroupInfo is of the epoch
// it leads to. The leaves of a member's commit are encrypted: members'
// browsers hold every leaf to its device's key themselves.
func (in NewCommit) framed(group string, d devices.Device) error {
	h, err := commitHeader(in.Commit)
	switch {
	case err != nil:
		return fmt.Errorf("%w: commit: %w", encryption.ErrInvalidInput, err)
	case string(h.groupID) != group, h.epoch != unsigned(in.Epoch), h.content != contentCommit:
		return fmt.Errorf("%w: commit: a commit of this channel's group made from epoch %d", encryption.ErrInvalidInput, in.Epoch)
	case h.external != in.External:
		return fmt.Errorf("%w: external: the commit says otherwise", encryption.ErrInvalidInput)
	case h.external && (string(h.identity) != d.UserID.String()+":"+d.ID.String() || !bytes.Equal(h.key, d.SignatureKey)):
		return fmt.Errorf("%w: commit: it joins as another device than deviceId, or with another key", encryption.ErrInvalidInput)
	}
	id, epoch, err := groupInfoHeader(in.GroupInfo)
	if err != nil || string(id) != group || epoch != unsigned(in.Epoch)+1 {
		return fmt.Errorf("%w: groupInfo: the GroupInfo of this channel's group at epoch %d", encryption.ErrInvalidInput, in.Epoch+1)
	}
	return nil
}
