// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// NotifyParts are the services of notify's parts, which a module calls as
// it calls notify.
type NotifyParts struct {
	Inbox        *inbox.Service
	Preferences  *preferences.Service
	Availability *availability.Service
	Fanout       *fanout.Service
	// Waiting lists what waits for a person's yes from the modules'
	// sources (Provides.Proposals).
	Waiting *waiting.Service
}

// NotifyStore is a store of notify and every one of its parts
// (internal/notify/postgres, notifytest).
type NotifyStore interface {
	inbox.Store
	preferences.Store
	availability.Store
	fanout.Store
}

// NewNotifyParts builds notify's parts on core and its store.
func NewNotifyParts(core *notify.Service, store NotifyStore) NotifyParts {
	return NotifyParts{
		Inbox: inbox.New(core, store), Preferences: preferences.New(core, store),
		Availability: availability.New(core, store), Fanout: fanout.New(core, store), Waiting: waiting.New(),
	}
}

// Notifications is notify with its parts, for a port that asks more than
// one of them (the delivery module's, compliance's).
type Notifications struct {
	*notifyCore
	*inboxService
	*preferencesService
	*availabilityService
	*fanoutService
}

// notifyCore and the parts' aliases name the embedded services, whose
// types share the name Service.
type (
	notifyCore          = notify.Service
	inboxService        = inbox.Service
	preferencesService  = preferences.Service
	availabilityService = availability.Service
	fanoutService       = fanout.Service
)

// NewNotifications joins core and its parts.
func NewNotifications(core *notify.Service, parts NotifyParts) Notifications {
	return Notifications{core, parts.Inbox, parts.Preferences, parts.Availability, parts.Fanout}
}

// Notifications fills a port that asks notify and its parts.
func (c Core) Notifications() Notifications { return NewNotifications(c.Notify, c.NotifyParts) }
