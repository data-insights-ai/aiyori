// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Epochs is the delivery service with every group in one epoch of a
// generation.
type Epochs struct {
	Current    int64
	Generation int32
}

// Admits implements chat.Epochs.
func (e *Epochs) Admits(ctx context.Context, _ uuid.UUID, epoch int64, then func(context.Context, int32) error) error {
	if epoch != e.Current {
		return chat.ErrStaleEpoch
	}
	return then(ctx, e.Generation)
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
	binary.BigEndian.PutUint64(ms[:], uint64(h.Now.UnixMilli()))
	copy(message[:6], ms[2:])
	id := uuid.NewV7()
	first := Sealed(id, documents.EntrySnapshot, 0, epoch)
	return documents.NewSealed{
		DocumentID: id, MessageID: message, Ciphertext: base64.StdEncoding.EncodeToString([]byte("a message")), Epoch: epoch,
		Schema: first.Schema, Ref: first.Ref, Snapshot: first.Sealed,
	}
}

// Sealed is an entry of a document a device made on version in epoch, in
// the group's first generation.
func Sealed(id uuid.UUID, kind documents.EntryKind, version int, epoch int64) documents.NewEntry {
	e := documents.NewEntry{Kind: kind, Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Epoch: epoch}
	return Enveloped(id, e, 0)
}

// Enveloped is an entry with the envelope a device of a group in generation
// writes for what it says.
func Enveloped(id uuid.UUID, e documents.NewEntry, generation int32) documents.NewEntry {
	e.Sealed = fmt.Sprintf(
		`{"v":1,"k":%q,"g":%d,"e":%d,"l":0,"d":%q,"b":%d,"r":%q,"m":%d,"p":"","o":[],"n":"AAAA","c":"AAAA","s":"AAAA"}`,
		e.Kind, generation, e.Epoch, id, e.Version, e.Ref, e.Schema,
	)
	return e
}
