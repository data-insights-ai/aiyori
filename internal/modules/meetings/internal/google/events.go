// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
)

// TranscriptReady is the Workspace Events type of a transcript Meet
// wrote: its data names the transcript, its subject the space.
const TranscriptReady = "google.workspace.meet.transcript.v2.fileGenerated"

// FollowScope implements meetings.Follower.
func (c *Client) FollowScope() string { return ReadScope }

// pubsubTopic is a Pub/Sub topic's full name, as the migration checks it.
var pubsubTopic = regexp.MustCompile(`^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/topics/[A-Za-z][A-Za-z0-9._~+%-]{2,254}$`)

// serviceAccount is a Google service account's email.
var serviceAccount = regexp.MustCompile(`^[a-z0-9-]{1,100}@[a-z0-9.-]{1,140}\.gserviceaccount\.com$`)

// CheckPush implements meetings.Follower: a Pub/Sub topic's full name, and
// the email of the service account its push subscription authenticates
// as.
func (c *Client) CheckPush(p meetings.Push) error {
	if !pubsubTopic.MatchString(p.Topic) {
		return meetings.Invalid("pubsubTopic", "a topic's full name, projects/<project>/topics/<topic>")
	}
	if !serviceAccount.MatchString(p.Account) {
		return meetings.Invalid("pushServiceAccount", "the email of the service account the push subscription authenticates as")
	}
	return nil
}

// subscription is a Workspace Events subscription as Google answers it.
type subscription struct {
	Name       string    `json:"name"`
	ExpireTime time.Time `json:"expireTime"`
}

// operation is a long-running operation of the Workspace Events API:
// done with the subscription as its response, or with an error.
type operation struct {
	Done     bool         `json:"done"`
	Response subscription `json:"response"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Subscribe implements meetings.Follower: a subscription of the person
// to the space's transcripts, published to topic, for as long as Google
// allows (7 days, the events carrying no resource). Google keeps one per
// person and space; when it has it already, that one is looked up.
func (c *Client) Subscribe(ctx context.Context, as meetings.Actor, space, topic string) (meetings.Subscription, error) {
	body, err := json.Marshal(map[string]any{
		"targetResource":       target(space),
		"eventTypes":           []string{TranscriptReady},
		"notificationEndpoint": map[string]string{"pubsubTopic": topic},
	})
	if err != nil {
		return meetings.Subscription{}, err
	}
	var op operation
	err = c.send(ctx, as.Access, http.MethodPost, c.events+"/v1/subscriptions", body, &op)
	if errors.Is(err, errExists) {
		return c.find(ctx, as.Access, space)
	}
	if err != nil {
		return meetings.Subscription{}, err
	}
	return op.subscription()
}

// Renew implements meetings.Follower: the subscription's lifetime set to
// the most Google allows (ttl 0) from now. One that lapsed is ErrGone.
func (c *Client) Renew(ctx context.Context, as meetings.Actor, name string) (meetings.Subscription, error) {
	if !subscriptionName.MatchString(name) {
		return meetings.Subscription{}, meetings.Invalid("subscription", "a Workspace Events subscription")
	}
	var op operation
	if err := c.send(ctx, as.Access, http.MethodPatch, c.events+"/v1/"+name+"?updateMask=ttl", []byte(`{"ttl":"0s"}`), &op); err != nil {
		return meetings.Subscription{}, err
	}
	return op.subscription()
}

// find is the person's subscription to the space's transcripts.
func (c *Client) find(ctx context.Context, access, space string) (meetings.Subscription, error) {
	filter := fmt.Sprintf(`event_types:%q AND target_resource=%q`, TranscriptReady, target(space))
	var list struct {
		Subscriptions []subscription `json:"subscriptions"`
	}
	if err := c.send(ctx, access, http.MethodGet, c.events+"/v1/subscriptions?filter="+url.QueryEscape(filter), nil, &list); err != nil {
		return meetings.Subscription{}, err
	}
	if len(list.Subscriptions) == 0 {
		return meetings.Subscription{}, fmt.Errorf("%w: Google has the subscription and does not list it", meetings.ErrUnavailable)
	}
	return list.Subscriptions[0].checked()
}

// subscription is the operation's subscription; one still running is
// tried again later, when Google has it (find).
func (op operation) subscription() (meetings.Subscription, error) {
	switch {
	case op.Error != nil:
		return meetings.Subscription{}, fmt.Errorf("%w: the subscription failed: %s", meetings.ErrUnavailable, op.Error.Message)
	case !op.Done:
		return meetings.Subscription{}, fmt.Errorf("%w: the subscription is being made", meetings.ErrUnavailable)
	}
	return op.Response.checked()
}

// checked is s as the module keeps it, after its name and end are
// checked against what the migration stores.
func (s subscription) checked() (meetings.Subscription, error) {
	if !subscriptionName.MatchString(s.Name) || s.ExpireTime.IsZero() {
		return meetings.Subscription{}, fmt.Errorf("%w: the subscription has no name or end", meetings.ErrUnavailable)
	}
	return meetings.Subscription{Name: s.Name, Expires: s.ExpireTime}, nil
}

// target is the Workspace Events name of a Meet space.
func target(space string) string { return "//meet.googleapis.com/" + space }

// SpaceOf is the Meet space a Workspace Events subject names
// (//meet.googleapis.com/spaces/x); empty for anything else.
func SpaceOf(subject string) string {
	space, ok := strings.CutPrefix(subject, "//meet.googleapis.com/")
	if !ok || !spaceName.MatchString(space) {
		return ""
	}
	return space
}

// TranscriptRoute hands each transcript Meet announces to receive, by
// the space (the event's subject), the subscription (its source) and the
// transcript's name; a message that names no transcript, or neither the
// space nor the subscription, is dropped.
func TranscriptRoute(receive func(ctx context.Context, ev meetings.CallEvent) error) push.Route {
	return push.Route{Match: push.CloudEvent(TranscriptReady), Handle: func(ctx context.Context, m push.Message) error {
		var data struct {
			Transcript struct {
				Name string `json:"name"`
			} `json:"transcript"`
		}
		ev := meetings.CallEvent{Tool: meetings.ToolGoogle, Space: SpaceOf(m.Subject()), Subscription: subscriptionOf(m.Attributes["ce-source"])}
		if json.Unmarshal(m.Data, &data) != nil || ev.Space == "" && ev.Subscription == "" || !TranscriptName.MatchString(data.Transcript.Name) {
			return nil
		}
		ev.Transcript = data.Transcript.Name
		return receive(ctx, ev)
	}}
}

// subscriptionOf is the subscription a Workspace Events source names
// (//workspaceevents.googleapis.com/subscriptions/x); empty for anything
// else.
func subscriptionOf(source string) string {
	name, ok := strings.CutPrefix(source, "//workspaceevents.googleapis.com/")
	if !ok || !subscriptionName.MatchString(name) {
		return ""
	}
	return name
}
