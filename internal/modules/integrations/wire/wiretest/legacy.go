// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// IncomingWebhook stores an incoming webhook of the channel, posting as
// account, as release 0.4.9 created it for the caller of ctx, on the
// module in built. No operation creates one since 0.5.0, but its URL
// still takes posts (ADR 0037). It answers the URL and the token.
func IncomingWebhook(ctx context.Context, built []module.Built, channelID, account uuid.UUID) (url, token string, err error) {
	i := slices.IndexFunc(built, func(b module.Built) bool { return b.Name == integrations.ModuleName })
	if i < 0 {
		return "", "", errors.New("no integrations module in the list")
	}
	service, ok := built[i].Offers.(*integrations.Service)
	if !ok {
		return "", "", errors.New("the integrations module offers no service")
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return "", "", err
	}
	in := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindIncoming, Name: "ci", ChannelID: channelID, AccountID: account,
		CreatedBy: p.UserID, CreatedAt: time.Now(),
	}
	issued, err := service.Issue(&in)
	if err != nil {
		return "", "", err
	}
	return issued.URL, issued.Secret, service.Insert(ctx, integrations.WebhooksEvent(channelID), in)
}
