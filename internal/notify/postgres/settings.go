// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres/gen"
)

// day is one weekday's hours in the schedule column.
type day struct {
	Day   int `json:"day"`
	Start int `json:"start"`
	End   int `json:"end"`
}

func encodeSchedule(s notify.Schedule) ([]byte, error) {
	days := []day{}
	for d, h := range s.Days {
		if h != nil {
			days = append(days, day{Day: d, Start: h.Start, End: h.End})
		}
	}
	return json.Marshal(days)
}

func decodeSchedule(enabled bool, raw []byte) (notify.Schedule, error) {
	var days []day
	if err := json.Unmarshal(raw, &days); err != nil {
		return notify.Schedule{}, fmt.Errorf("decode schedule: %w", err)
	}
	s := notify.Schedule{Enabled: enabled}
	for _, d := range days {
		if d.Day >= 0 && d.Day < len(s.Days) {
			s.Days[d.Day] = &notify.Hours{Start: d.Start, End: d.End}
		}
	}
	return s, nil
}

func toSettings(r gen.NotifySetting) (notify.Settings, error) {
	schedule, err := decodeSchedule(r.ScheduleEnabled, r.Schedule)
	st := notify.Settings{
		UserID: r.UserID, Level: notify.Level(r.Level), Keywords: r.Keywords, TimeZone: r.TimeZone, Schedule: schedule,
		AppearOffline: r.AppearOffline, PushLevel: notify.Level(maybe.Value(r.PushLevel)), Sound: r.Sound,
		Reactions: notify.Reactions(r.Reactions), AssistantReactions: r.AssistantReactions,
	}
	if r.DndUntil != nil {
		st.DNDUntil = *r.DndUntil
	}
	return st, err
}

// SettingsOf implements notify.Store.
func (s *Store) SettingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]notify.Settings, error) {
	rows, err := s.q(ctx).SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]notify.Settings, len(rows))
	for _, r := range rows {
		if out[r.UserID], err = toSettings(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// KeywordSettings implements notify.Store.
func (s *Store) KeywordSettings(ctx context.Context) ([]notify.Settings, error) {
	rows, err := s.q(ctx).KeywordSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]notify.Settings, len(rows))
	for i, r := range rows {
		if out[i], err = toSettings(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// KeywordHolders implements notify.Store.
func (s *Store) KeywordHolders(ctx context.Context, most int) (int, error) {
	n, err := s.q(ctx).KeywordHolders(ctx, safecast.IntToInt32(most))
	return int(n), err
}

// PushAllCandidates implements notify.Store.
func (s *Store) PushAllCandidates(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).PushAllCandidates(ctx, channelID)
}

// PushAllCandidateCount implements notify.Store.
func (s *Store) PushAllCandidateCount(ctx context.Context, channelID uuid.UUID, most int) (int, error) {
	n, err := s.q(ctx).PushAllCandidateCount(ctx, gen.PushAllCandidateCountParams{ChannelID: channelID, Most: safecast.IntToInt32(most)})
	return int(n), err
}

// SaveSettings implements notify.Store.
func (s *Store) SaveSettings(ctx context.Context, st notify.Settings, at time.Time) error {
	p, err := settingsParams(st, at)
	if err != nil {
		return err
	}
	return s.q(ctx).SaveSettings(ctx, p)
}

// SettingsChangingBetween implements notify.Store.
func (s *Store) SettingsChangingBetween(ctx context.Context, since, until time.Time) ([]notify.Settings, error) {
	rows, err := s.q(ctx).SettingsChangingBetween(ctx, gen.SettingsChangingBetweenParams{Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	out := make([]notify.Settings, len(rows))
	for i, r := range rows {
		if out[i], err = toSettings(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// LockSettings implements notify.Store, in a transaction only: it adds
// the default row when the person has none, then holds it until the
// transaction ends.
func (s *Store) LockSettings(ctx context.Context, userID uuid.UUID, at time.Time) (notify.Settings, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return notify.Settings{}, errors.New("notify/postgres: LockSettings outside InTx")
	}
	p, err := settingsParams(notify.DefaultSettings(userID), at)
	if err != nil {
		return notify.Settings{}, err
	}
	if err := s.q(ctx).AddDefaultSettings(ctx, gen.AddDefaultSettingsParams(p)); err != nil {
		return notify.Settings{}, err
	}
	r, err := s.q(ctx).SettingsForUpdate(ctx, userID)
	if err != nil {
		return notify.Settings{}, err
	}
	return toSettings(r)
}

func settingsParams(st notify.Settings, at time.Time) (gen.SaveSettingsParams, error) {
	schedule, err := encodeSchedule(st.Schedule)
	if err != nil {
		return gen.SaveSettingsParams{}, fmt.Errorf("encode schedule: %w", err)
	}
	var until *time.Time
	if !st.DNDUntil.IsZero() {
		until = &st.DNDUntil
	}
	return gen.SaveSettingsParams{
		UserID: st.UserID, Level: string(st.Level), Keywords: st.Keywords, TimeZone: st.TimeZone,
		ScheduleEnabled: st.Schedule.Enabled, Schedule: schedule, DndUntil: until, AppearOffline: st.AppearOffline, UpdatedAt: at,
		PushLevel: text(st.PushLevel), Sound: st.Sound, Reactions: string(cmp.Or(st.Reactions, notify.ReactionsActivity)),
		AssistantReactions: st.AssistantReactions,
	}, nil
}

func toChannelSettings(r gen.NotifyChannelSetting) notify.ChannelSettings {
	return notify.ChannelSettings{
		ChannelID: r.ChannelID, Level: notify.Level(maybe.Value(r.Level)), PushLevel: notify.Level(maybe.Value(r.PushLevel)), Muted: r.Muted,
		IgnoreBroadcasts: r.IgnoreBroadcasts,
	}
}

// ChannelSettingsOfUser implements notify.Store.
func (s *Store) ChannelSettingsOfUser(ctx context.Context, userID uuid.UUID) ([]notify.ChannelSettings, error) {
	rows, err := s.q(ctx).ChannelSettingsOfUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]notify.ChannelSettings, len(rows))
	for i, r := range rows {
		out[i] = toChannelSettings(r)
	}
	return out, nil
}

// ChannelSettingsOf implements notify.Store.
func (s *Store) ChannelSettingsOf(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]notify.ChannelSettings, error) {
	rows, err := s.q(ctx).ChannelSettingsOf(ctx, gen.ChannelSettingsOfParams{ChannelID: channelID, UserIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]notify.ChannelSettings, len(rows))
	for _, r := range rows {
		out[r.UserID] = toChannelSettings(r)
	}
	return out, nil
}

// SaveChannelSettings implements notify.Store.
func (s *Store) SaveChannelSettings(ctx context.Context, userID uuid.UUID, c notify.ChannelSettings) error {
	if c.None() {
		return s.q(ctx).DeleteChannelSettings(ctx, gen.DeleteChannelSettingsParams{UserID: userID, ChannelID: c.ChannelID})
	}
	return s.q(ctx).SaveChannelSettings(ctx, gen.SaveChannelSettingsParams{
		UserID: userID, ChannelID: c.ChannelID, Level: text(c.Level), Muted: c.Muted, PushLevel: text(c.PushLevel), IgnoreBroadcasts: c.IgnoreBroadcasts,
	})
}
