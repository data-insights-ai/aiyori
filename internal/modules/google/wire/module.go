// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the google module's composition root
// (docs/adr/0018-feature-modules.md): it builds a person's calendars,
// Drive, documents and own mail on Google's client through the egress
// client's Meetings, registers Google as the connectors module's built-in
// connector, and renews the people's grants hourly. Only the module list
// in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/calendar"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive/extract"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// Name is the module's name: its fragment.
const Name = google.ModuleName

// renewEvery is how often the grants are renewed that Google might let
// lapse unused; the connectors module renews only those old enough.
const renewEvery = time.Hour

// keepsNothing is why the module has no part of a person's data.
const keepsNothing = "reads and changes a person's Google account in their name and keeps nothing of it; " +
	"their connections are the connectors module's"

// extractRole is the binary's role that reads a file's text
// (extract.Child).
const extractRole = "extract-text"

// Module is a person's own Google: calendars, Drive, documents and mail.
func Module() module.Module {
	return module.Module{
		Name: Name,
		// A person sends at most 60 mails and puts at most 60 drafts into their
		// Gmail an hour.
		Limits: []module.Limit{
			{Name: google.LimiterMailSenders, Count: 60, Window: time.Hour},
			{Name: google.LimiterDrafts, Count: 60, Window: time.Hour},
		},
		// The connectors module keeps the installation's Google app and the
		// people's Google connections, and Google is its built-in connector
		// (docs/explanation/connectors.md).
		Needs: []string{connectors.ModuleName},
		// The MCP server offers the assistant's tools, each calling the
		// operation behind it.
		MCPTools:  httpapi.MCPTools(),
		Configure: func(*module.Env) module.Build { return build },
		// The api reads a PDF's or an Office file's text in this role of
		// its own binary.
		Commands: []module.Command{{
			Name: extractRole, Standalone: true,
			Usage: "read a file of the kind named (pdf, docx, pptx, xlsx) on stdin and write its text to stdout, in bounds (the api runs it for Drive)",
			Run: func(ctx context.Context, _ *module.Env, _ module.CommandCore, args []string) error {
				return extract.Child(ctx, args, os.Stdin, os.Stdout, 4*drive.MaxText)
			},
		}},
	}
}

func build(core module.Core) (module.Provides, error) {
	if core.Egress == nil {
		return module.Provides{}, errors.New("google needs the egress client")
	}
	kept, err := module.Need[*connectors.Service](core, connectors.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	drafts, err := core.LimiterOf(google.LimiterDrafts)
	if err != nil {
		return module.Provides{}, err
	}
	senders, err := core.LimiterOf(google.LimiterMailSenders)
	if err != nil {
		return module.Provides{}, err
	}
	client := googleapi.New(core.Egress.Google(googleapi.Timeout, googleapi.MaxAnswer))
	service := google.NewService(google.Ports{
		Connections: googleConnections{kept}, Calendars: client, CalendarWriter: client, DriveWriter: client, Documents: client,
		Drive: client, Gmail: client, API: client, Drafts: drafts, Senders: senders, Kinds: core.Identity, Audit: core.Audit, Logger: core.Logger,
	})
	conns := connections.NewService(service)
	calendarParts := calendar.NewService(service, conns)
	ex := extractor()
	driveParts := drive.NewService(service, conns, ex)
	documentParts := documents.NewService(service, conns)
	myMailParts := mymail.NewService(service, conns, ex)
	// Google's tools reach a run through the connectors module, which
	// offers those an account the asker connected holds and writes
	// Google's catalog entry; it reads them through the core
	// (Provides.Builtins, module.Core.Builtins), since it is built first.
	connector := builtin{asked: service, google: client, tools: []toolCaller{
		calendar.NewTools(calendarParts), drive.NewTools(driveParts), documents.NewTools(documentParts), mymail.NewTools(myMailParts),
	}}
	if core.Background != nil {
		core.Background("google-grants", func(ctx context.Context) error {
			return module.Every(ctx, renewEvery, func(ctx context.Context) {
				if err := conns.RenewConnections(ctx); err != nil && ctx.Err() == nil {
					service.Logger.LogAttrs(ctx, slog.LevelError, "google grants renewal", slog.Any("error", err))
				}
			})
		})
	}
	return module.Provides{
		API: api.GooglePart{GoogleOperations: httpapi.NewHandlers(httpapi.Parts{
			Calendar: calendarParts, Drive: driveParts, Documents: documentParts, MyMail: myMailParts,
		})},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: module.Personal{None: keepsNothing},
		Builtins: []module.Builtin{connector},
		// The modules that use a person's Google grant beyond this one's
		// accesses add their scopes to every sign-in (google.Service.AskAlso).
		Offers: service,
	}, nil
}

// extractor runs the binary's extract-text role; none when the binary is
// not known, which reads no PDF or Office file.
func extractor() drive.Extractor {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return extract.NewRunner([]string{exe, extractRole}, 0)
}
