// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package files is chat's files: uploads to a channel, their downloads,
// a channel's list of files, files an assistant attaches to its answer,
// and the purge of what no message holds. It bounds the transfers open at
// once, which modules writing to the same blob store (custom emoji) share.
// It builds on chat's kernel (chat.Kernel); attaching an upload to a
// message stays in the root, inside the transaction that posts it.
package files

import (
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Service is chat's files. Every method acts for the caller in the
// context, but those that name the caller.
type Service struct {
	k     chat.Kernel
	store Store
	// uploads and downloads hold a slot per open transfer (WithMaxUploads,
	// WithMaxDownloads and their PerCaller options).
	maxUploads, maxCallerUploads     int
	maxDownloads, maxCallerDownloads int
	uploads, downloads               *concurrency.KeyedSlots[uuid.UUID]
	// thumbs holds a slot per thumbnail being made (thumbnailing).
	thumbs chan struct{}
	// accountQuota and workspaceQuota bound what the files not deleted
	// take, of one uploader and of all (WithQuota); 0 bounds nothing.
	accountQuota, workspaceQuota int64
	stored                       storedTotal
	// scanner checks uploads for malware (SetScanner); nil checks none.
	// scans is its queue's wake-up and measures (RunScans).
	scanner Scanner
	scans   scanQueue
}

// Option changes how a Service is built.
type Option func(*Service)

// DefaultMaxUploads, DefaultMaxDownloads and their PerCaller twins are
// how many uploads and downloads are open at once, in all and for one
// account, unless the With options say otherwise.
const (
	DefaultMaxUploads            = 8
	DefaultMaxUploadsPerCaller   = 2
	DefaultMaxDownloads          = 8
	DefaultMaxDownloadsPerCaller = 2
)

// DefaultAccountQuota and DefaultWorkspaceQuota are what the files of one
// account and of the workspace take at most, unless WithQuota says
// otherwise: well above what people share in a chat, so a script or a
// lost client cannot fill the blob store.
const (
	DefaultAccountQuota   int64 = 10 << 30
	DefaultWorkspaceQuota int64 = 1 << 40
)

// WithQuota bounds what the files not deleted take, of one account and
// of the workspace; 0 bounds nothing. An upload beyond either is refused
// (ErrTooLarge).
func WithQuota(account, workspace int64) Option {
	return func(s *Service) { s.accountQuota, s.workspaceQuota = account, workspace }
}

// WithMaxUploads bounds the uploads open at once; more wait for a slot.
// The blob store has a bound of its own on the files it encrypts at once
// (rho-kit's encryption, one per CPU); this one comes first, so waiting
// uploads queue per account here.
func WithMaxUploads(n int) Option {
	return func(s *Service) { s.maxUploads = n }
}

// WithMaxDownloads bounds the downloads open at once; more wait for a
// slot, so slow readers cannot hold every connection to the blob store.
func WithMaxDownloads(n int) Option {
	return func(s *Service) { s.maxDownloads = n }
}

// WithMaxDownloadsPerCaller bounds the downloads one account (with any of
// its keys) has open at once, so slow readers of one account cannot take
// every slot of WithMaxDownloads.
func WithMaxDownloadsPerCaller(n int) Option {
	return func(s *Service) { s.maxCallerDownloads = n }
}

// New builds files on chat's core and store.
func New(core *chat.Service, store Store, opts ...Option) *Service {
	s := &Service{k: core.Kernel(), store: store,
		maxUploads: DefaultMaxUploads, maxCallerUploads: DefaultMaxUploadsPerCaller,
		maxDownloads: DefaultMaxDownloads, maxCallerDownloads: DefaultMaxDownloadsPerCaller,
		thumbs:       make(chan struct{}, thumbnailing),
		accountQuota: DefaultAccountQuota, workspaceQuota: DefaultWorkspaceQuota,
		scans: newScanQueue(),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.uploads = concurrency.NewKeyedSlots[uuid.UUID](max(s.maxUploads, 1), max(s.maxCallerUploads, 1))
	s.downloads = concurrency.NewKeyedSlots[uuid.UUID](max(s.maxDownloads, 1), max(s.maxCallerDownloads, 1))
	return s
}
