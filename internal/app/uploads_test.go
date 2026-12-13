// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// Every upload test runs on HTTP/1.1 and on HTTP/2, which Caddy speaks to
// the api: there a read deadline is a timer on the stream that fires even
// while nobody reads.
var protocols = map[string]bool{"HTTP/1.1": false, "HTTP/2": true}

// uploadPath is where ada uploads name.
func (s transferServer) uploadPath(name string) string {
	return "/api/v1/channels/" + s.channel + "/attachments?name=" + name
}

// startUpload sends an upload of length bytes whose body the test writes
// to the returned pipe; the channel gets its status, 0 for a broken one.
func (s transferServer) startUpload(ctx context.Context, t *testing.T, name string, length int64) (*io.PipeWriter, <-chan int) {
	t.Helper()
	body, w := io.Pipe()
	t.Cleanup(func() { w.Close() }) //nolint:errcheck // ends the request
	status := make(chan int, 1)
	go func() {
		res, err := s.do(ctx, http.MethodPost, s.uploadPath(name), body, length)
		if err != nil {
			status <- 0
			return
		}
		res.Body.Close() //nolint:errcheck // read-only
		status <- res.StatusCode
	}()
	return w, status
}

// waitForUpload waits until an upload holds its slot: chat stores its row
// only then.
func (s transferServer) waitForUpload(ctx context.Context, t *testing.T) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for len(s.store.Attachments()) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("the first upload never took its slot")
		case <-tick.C:
		}
	}
}

// trickle writes one byte every interval until n are written or ctx ends.
func trickle(ctx context.Context, w io.Writer, n int, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for range n {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := w.Write([]byte{0}); err != nil {
				return
			}
		}
	}
}

// More than the 512 bytes the handler sniffs before the upload waits for
// its slot.
const sniffed = 4 << 10

// A client that stops sending is cut off after the idle time, and its
// slot goes to the next upload (one slot in all here). It is told 408, its
// fault, not the server's: on HTTP/2, where it hears the answer while its
// body is still open (HTTP/1.1's client waits for its body to end).
func TestAStalledSenderLosesItsSlot(t *testing.T) {
	t.Parallel()
	for name, h2 := range protocols {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTransferServerOn(t, h2, testLimits(50*time.Millisecond), files.WithMaxUploads(1))
			ctx := t.Context() // as in TestAQueuedUploadOutlastsTheIdleTime
			stalled, cutOff := s.startUpload(ctx, t, "slow.bin", 1<<20)
			if _, err := stalled.Write(make([]byte, sniffed)); err != nil {
				t.Fatal(err)
			}
			s.waitForUpload(ctx, t)
			// The next upload, steadily, gets the slot once the stalled one is
			// cut off.
			if status, body := s.steadily().send(ctx, t, http.MethodPost, s.uploadPath("next.txt"), []byte("next")); status != http.StatusCreated {
				t.Errorf("upload after the stall: %d %s", status, body)
			}
			if h2 {
				if status := <-cutOff; status != http.StatusRequestTimeout {
					t.Errorf("the stalled upload: %d", status)
				}
			}
		})
	}
}

// An upload that queues for its slot longer than the idle time goes
// through once it gets it: its first bytes, read before it queued, leave no
// deadline behind. The first upload holds the one slot while the handler
// is held, and the queued one waits until a stalled upload on another
// server with the same idle time is cut off, proof that an idle time has
// passed since it queued.
func TestAQueuedUploadOutlastsTheIdleTime(t *testing.T) {
	t.Parallel()
	for name, h2 := range protocols {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			transfer := testLimits(100 * time.Millisecond)
			s := newTransferServerOn(t, h2, transfer, files.WithMaxUploads(1))
			witness := newTransferServerOn(t, h2, transfer)
			// No deadline of its own: every wait ends on an event, and go test's
			// timeout catches a hang, however slowly the machine runs.
			ctx := t.Context()
			release := s.bodies.hold("first.bin")
			first, firstDone := s.startUpload(ctx, t, "first.bin", sniffed)
			go sendAll(first, sniffed)
			s.bodies.waitHeld(ctx, t, "first.bin")
			second, secondDone := s.startUpload(ctx, t, "second.bin", sniffed)
			go sendAll(second, sniffed)
			if !s.bodies.readAtLeast(ctx, "second.bin", sniffLen) {
				t.Fatal("the second upload never reached the handler")
			}
			// The witness: cut off once it waited an idle time for its body.
			stalled, _ := witness.startUpload(ctx, t, "stalled.bin", 2*sniffed)
			if _, err := stalled.Write(make([]byte, sniffed)); err != nil {
				t.Fatal(err)
			}
			witness.bodies.waitEnded(ctx, t, "stalled.bin")
			release()
			if status := <-firstDone; status != http.StatusCreated {
				t.Errorf("first upload: %d", status)
			}
			if status := <-secondDone; status != http.StatusCreated {
				t.Errorf("queued upload: %d", status)
			}
		})
	}
}

// An uploader that declares a large file but sends a byte just inside
// every idle window is cut off soon after idle, because the rate counts
// what arrived, and its slot goes to the next upload (one slot in all).
func TestATrickledUploadLosesItsSlotWhateverItDeclares(t *testing.T) {
	t.Parallel()
	for name, h2 := range protocols {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			transfer := testLimits(100 * time.Millisecond)
			s := newTransferServerOn(t, h2, transfer, files.WithMaxUploads(1))
			ctx := t.Context() // as in TestAQueuedUploadOutlastsTheIdleTime
			slow, _ := s.startUpload(ctx, t, "slow.bin", chat.MaxAttachmentSize)
			if _, err := slow.Write(make([]byte, sniffed)); err != nil {
				t.Fatal(err)
			}
			s.waitForUpload(ctx, t)
			// One byte every quarter of the idle time: never idle, far below
			// 64 KiB/s.
			// The trickle goes on until the test ends: the next upload gets the
			// slot only if the trickle lost it, or hangs until go test's timeout.
			go trickle(ctx, slow, chat.MaxAttachmentSize, transfer.Idle/4)
			if status, body := s.steadily().send(ctx, t, http.MethodPost, s.uploadPath("next.txt"), []byte("next")); status != http.StatusCreated {
				t.Errorf("upload after the trickle: %d %s", status, body)
			}
		})
	}
}

// An upload that comes in pieces goes through, with a declared length or
// chunked: each piece is sent once the handler has read half of the one
// before (the client's transport holds back the tail of a write until
// more comes), so the server waits on the client before every piece. The
// transfer limits are the defaults and not under test: that a client is
// kept above the minimum rate and cut off below it is rho-kit's, proven on
// a clock its test moves by hand; the routes taking the settings is
// TestTransfersTakeTheirSettings.
func TestAnUploadInPiecesGoesThrough(t *testing.T) {
	t.Parallel()
	for name, h2 := range protocols {
		for _, chunked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s chunked=%v", name, chunked), func(t *testing.T) {
				t.Parallel()
				s := newTransferServerOn(t, h2, testLimits(30*time.Second))
				ctx := t.Context() // as in TestAQueuedUploadOutlastsTheIdleTime
				const chunk, chunks = 64 << 10, 8
				length := int64(chunk * chunks)
				if chunked {
					length = -1
				}
				w, done := s.startUpload(ctx, t, "steady.bin", length)
				go s.sendInPieces(ctx, w, "steady.bin", chunk, chunks)
				if status := <-done; status != http.StatusCreated {
					t.Errorf("upload in pieces: %d", status)
				}
			})
		}
	}
}

// sendInPieces writes chunks of chunk bytes to the upload name, each after
// the first once the handler has read half of the one before, and ends the
// body with the last: HTTP/2's transport may hold a declared length's
// last bytes back until the body ends, to send them with its end.
func (s transferServer) sendInPieces(ctx context.Context, w *io.PipeWriter, name string, chunk, chunks int64) {
	for i := range chunks {
		if i > 0 && !s.bodies.readAtLeast(ctx, name, (i-1)*chunk+chunk/2) {
			return
		}
		if _, err := w.Write(make([]byte, chunk)); err != nil {
			return
		}
	}
	w.Close() //nolint:errcheck // the body is complete
}

// sendAll writes n bytes and ends the body.
func sendAll(w *io.PipeWriter, n int) {
	if _, err := w.Write(make([]byte, n)); err == nil {
		w.Close() //nolint:errcheck // the body is complete
	}
}
