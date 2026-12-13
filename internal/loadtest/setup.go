// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// Setup's pace: the people signed up at once (each sign-up is two
// anonymous requests, which count against the address's limit), invited
// in one request, and joining at once.
const (
	signUpWorkers = 4
	inviteBatch   = 100
	joinWorkers   = 8
)

// setup brings the state to cfg.People people, each in its team's channel
// and the company-wide one, through the API: an admin from the
// invitation link, the others invited by it and signed up with their own
// passkeys. What the state holds already is kept.
func setup(ctx context.Context, cfg Config, c *client, log io.Writer) (*state, relyingParty, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, relyingParty{}, err
	}
	rp := relyingParty{origin: cfg.URL, id: u.Hostname()}
	s, err := loadState(cfg.State, cfg.URL, cfg.Team)
	if err != nil {
		return nil, rp, err
	}
	if err := s.admin(ctx, c, rp, cfg.Invite); err != nil {
		return nil, rp, err
	}
	for _, step := range []func(context.Context, *client, relyingParty, int, io.Writer) error{s.signUp, s.channels, s.join} {
		if err := step(ctx, c, rp, cfg.People, log); err != nil {
			return nil, rp, errors.Join(err, s.save())
		}
	}
	return s, rp, s.save()
}

func (s *state) admin(ctx context.Context, c *client, rp relyingParty, invite string) error {
	if s.Admin != nil {
		return c.signedIn(ctx, rp, s.Admin)
	}
	if invite == "" {
		return errors.New("the state has no admin yet: pass an admin's invitation link with -invite (make dev-invite)")
	}
	token, err := tokenOf(invite)
	if err != nil {
		return err
	}
	if s.Admin, err = c.register(ctx, rp, token, "Load Admin"); err != nil {
		return fmt.Errorf("admin: %w", err)
	}
	return s.save()
}

// signUp invites the people missing and signs each up.
func (s *state) signUp(ctx context.Context, c *client, rp relyingParty, people int, log io.Writer) error {
	for len(s.People) < people {
		from := len(s.People)
		emails := make([]string, min(inviteBatch, people-from))
		for i := range emails {
			emails[i] = emailOf(from + i)
		}
		tokens, err := c.invite(ctx, s.Admin, emails)
		if err != nil {
			return err
		}
		made := make([]*account, len(tokens))
		err = each(ctx, len(tokens), signUpWorkers, func(i int) error {
			a, err := c.register(ctx, rp, tokens[i], fmt.Sprintf("Load %05d", from+i))
			made[i] = a
			return err
		})
		if err != nil {
			return err
		}
		s.People = append(s.People, made...)
		if err := s.save(); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(log, "setup: %d of %d people signed up\n", len(s.People), people)
	}
	return nil
}

// channels creates the team channels missing and the company-wide one, as
// the admin.
func (s *state) channels(ctx context.Context, c *client, _ relyingParty, people int, _ io.Writer) error {
	for len(s.Teams) < teams(people, s.Team) {
		id, err := c.createChannel(ctx, s.Admin, fmt.Sprintf("load-team-%03d", len(s.Teams)))
		if err != nil {
			return err
		}
		s.Teams = append(s.Teams, id)
	}
	if s.Company != "" {
		return nil
	}
	id, err := c.createChannel(ctx, s.Admin, "load-company")
	s.Company = id
	return err
}

func (c *client) createChannel(ctx context.Context, admin *account, name string) (string, error) {
	var ch api.Channel
	req := api.ChannelRequest{Kind: api.ChannelRequestKindPublic, Name: name}
	err := c.do(ctx, call{op: "createChannel", method: http.MethodPost, path: "/channels", body: req, out: &ch, session: admin.Session, patient: true})
	return ch.Id.String(), err
}

// join has each person who has not join its team's channel and the
// company-wide one.
func (s *state) join(ctx context.Context, c *client, rp relyingParty, people int, log io.Writer) error {
	err := each(ctx, people, joinWorkers, func(i int) error {
		a := s.People[i]
		if a.Joined {
			return nil
		}
		if err := c.signedIn(ctx, rp, a); err != nil {
			return err
		}
		for _, ch := range []string{s.Teams[teamOf(i, s.Team)], s.Company} {
			if err := c.do(ctx, call{op: "joinChannel", method: http.MethodPost, path: "/channels/" + ch + "/join", session: a.Session, patient: true}); err != nil {
				return err
			}
		}
		a.Joined = true
		return nil
	})
	_, _ = fmt.Fprintf(log, "setup: %d people in %d team channels and the company-wide one\n", people, teams(people, s.Team))
	return err
}

// each runs f for 0 to n-1 on workers goroutines and returns the first
// error; after it, no further i starts.
func each(ctx context.Context, n, workers int, f func(i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, n) {
		wg.Go(func() {
			for i := range next {
				if err := f(i); err != nil {
					cancel(err)
				}
			}
		})
	}
feed:
	for i := range n {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return ctx.Err()
}
