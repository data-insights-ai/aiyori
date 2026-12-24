// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Epochs is the delivery service with every group in one epoch.
type Epochs struct{ Current int64 }

// Admits implements chat.Epochs.
func (e *Epochs) Admits(ctx context.Context, _ uuid.UUID, epoch int64, then func(context.Context) error) error {
	if epoch != e.Current {
		return chat.ErrStaleEpoch
	}
	return then(ctx)
}

// Encrypted makes the channel an end-to-end encrypted one and answers its
// epochs, which start at 1.
func (h *Harness) Encrypted(channelID uuid.UUID) *Epochs {
	h.Stack.Store.SetEncrypted(channelID)
	e := &Epochs{Current: 1}
	h.Stack.Service.SetEpochs(e)
	return e
}

// NewSealed is a sealed document as a device makes it now, in epoch.
func (h *Harness) NewSealed(epoch int64) documents.NewSealed {
	message := uuid.NewV7()
	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(h.Now.UnixMilli())) //nolint:gosec // a time after 1970
	copy(message[:6], ms[2:])
	return documents.NewSealed{
		DocumentID: uuid.NewV7(), MessageID: message, Ciphertext: base64.StdEncoding.EncodeToString([]byte("a message")), Epoch: epoch,
		Schema: documents.SchemaVersion, Ref: uuid.NewV7(), Snapshot: "the first text",
	}
}

// Sealed is an entry a device made on version in epoch.
func Sealed(kind documents.EntryKind, version int, epoch int64) documents.NewEntry {
	return documents.NewEntry{
		Kind: kind, Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Epoch: epoch, Sealed: "sealed " + string(kind),
	}
}
