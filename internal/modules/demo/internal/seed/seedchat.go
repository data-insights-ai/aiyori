// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func parseID(raw string) (types.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return types.UUID{}, fmt.Errorf("demo: id %q: %w", raw, err)
	}
	return types.UUID(id), nil
}

// channels makes the group, then each channel with its members and its
// first thread, and asks the assistant in the first.
func (s *seeder) channels(ctx context.Context) error {
	groupID, err := s.group(ctx)
	if err != nil {
		return err
	}
	var mine api.ChannelList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/channels?limit=100", out: &mine, as: s.admin().key}); err != nil {
		return err
	}
	for i, ch := range s.text.Channels {
		id, err := s.channel(ctx, mine.Items, ch, groupID)
		if err != nil {
			return err
		}
		if err := s.thread(ctx, id, ch, i == 0); err != nil {
			return err
		}
	}
	return nil
}

// group makes the group of the second and third person, once.
func (s *seeder) group(ctx context.Context) (string, error) {
	admin := s.admin().key
	var list api.GroupList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/groups", out: &list, as: admin}); err != nil {
		return "", err
	}
	if i := slices.IndexFunc(list.Items, func(g api.Group) bool { return g.Handle == s.text.Group.Handle }); i >= 0 {
		return list.Items[i].Id.String(), nil
	}
	members := []types.UUID{s.people[1].id, s.people[2].id}
	req := api.GroupRequest{Handle: s.text.Group.Handle, DisplayName: s.text.Group.Name, MemberIds: &members}
	var created api.Group
	if err := s.do(ctx, call{method: http.MethodPost, path: "/groups", body: req, out: &created, as: admin}); err != nil {
		return "", err
	}
	return created.Id.String(), nil
}

// channel finds or makes ch, with everyone in a public one, the group and
// the admin in a private one, and the assistant where ch has it.
func (s *seeder) channel(ctx context.Context, mine []api.Channel, ch channel, groupID string) (string, error) {
	admin := s.admin().key
	if i := slices.IndexFunc(mine, func(c api.Channel) bool { return c.Name != nil && *c.Name == ch.Name }); i >= 0 {
		return mine[i].Id.String(), nil
	}
	kind := api.ChannelRequestKindPublic
	if ch.Private {
		kind = api.ChannelRequestKindPrivate
	}
	var created api.Channel
	req := api.ChannelRequest{Kind: kind, Name: ch.Name, Topic: &ch.Topic}
	if err := s.do(ctx, call{method: http.MethodPost, path: "/channels", body: req, out: &created, as: admin}); err != nil {
		return "", err
	}
	id := created.Id.String()
	var members []types.UUID
	switch {
	case ch.Private:
		group, err := parseID(groupID)
		if err != nil {
			return "", err
		}
		link := call{method: http.MethodPost, path: "/channels/" + id + "/groups", body: api.ChannelGroupRequest{GroupId: group}, as: admin}
		if err := s.do(ctx, link); err != nil {
			return "", err
		}
	default:
		for _, p := range s.people[1:] {
			members = append(members, p.id)
		}
	}
	if ch.Assistant {
		assistant, err := parseID(s.assistant)
		if err != nil {
			return "", err
		}
		members = append(members, assistant)
	}
	for _, m := range members {
		if err := s.do(ctx, call{method: http.MethodPost, path: "/channels/" + id + "/members", body: api.MemberRequest{UserId: m}, as: admin}); err != nil {
			return "", err
		}
	}
	return id, nil
}

// thread posts ch's thread, the file on its first post where ch has it,
// unless its first post is there already; ask adds the question to the
// assistant as a reply.
func (s *seeder) thread(ctx context.Context, channelID string, ch channel, ask bool) error {
	var list api.MessageList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/channels/" + channelID + "/messages?limit=100", out: &list, as: s.admin().key}); err != nil {
		return err
	}
	if slices.ContainsFunc(list.Items, func(m api.Message) bool { return m.Markdown == ch.Thread[0].Text }) {
		return nil
	}
	var root *types.UUID
	for i, p := range ch.Thread {
		msg := api.NewMessage{Markdown: p.Text, ThreadRootId: root}
		if i == 0 && ch.Attach {
			attachment, err := s.upload(ctx, channelID, s.people[p.Author].key)
			if err != nil {
				return err
			}
			msg.AttachmentIds = &api.AttachmentIds{attachment}
		}
		posted, err := s.post(ctx, channelID, s.people[p.Author].key, msg)
		if err != nil {
			return err
		}
		if root == nil {
			root = &posted.Id
		}
	}
	if !ask {
		return nil
	}
	question := api.NewMessage{Markdown: "<@" + s.assistant + "> " + s.text.Question, ThreadRootId: root}
	_, err := s.post(ctx, channelID, s.people[1].key, question)
	return err
}

func (s *seeder) post(ctx context.Context, channelID string, as credential, msg api.NewMessage) (api.Message, error) {
	var posted api.Message
	err := s.do(ctx, call{method: http.MethodPost, path: "/channels/" + channelID + "/messages", body: msg, out: &posted, as: as})
	return posted, err
}

func (s *seeder) upload(ctx context.Context, channelID string, as credential) (types.UUID, error) {
	var attachment api.Attachment
	path := "/channels/" + channelID + "/attachments?" + url.Values{"name": {s.text.File.Name}}.Encode()
	err := s.do(ctx, call{method: http.MethodPost, path: path, raw: []byte(s.text.File.Text), out: &attachment, as: as})
	return attachment.Id, err
}
