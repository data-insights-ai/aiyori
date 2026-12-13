// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"os"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/hostarchive"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres"
)

// importArchive is the role import-archive: the operator hands over the
// export at args[0] in the api's container, which the service stores and
// queues as it does an upload; the api analyzes it and an admin goes on
// on the import page. The service it builds only uploads: people are
// identity's core, which lists the admins, and the steps run in the api.
func importArchive(ctx context.Context, _ *module.Env, core module.CommandCore, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: import-archive <the export's zip in the container, as /import/export.zip>")
	}
	api := core.API
	if api == nil {
		return errors.New("import-archive runs as the api")
	}
	queue := &jobs.Queue{}
	queue.Use(api.Insert)
	service := imports.NewService(imports.Ports{
		Store: postgres.NewStore(api.Pool, api.Events, queue), Blobs: api.Blobs,
		People: module.NewAccounts(api.Identity, module.IdentityParts{}), Audit: api.Audit,
	}, imports.DefaultSettings)
	return hostarchive.Run(ctx, service, args[0], core.PublicURL+"/admin/imports", os.Stdout)
}
