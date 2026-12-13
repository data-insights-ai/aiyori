// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package loadtest drives a running Aiyori (the local Compose stack, make
// load) with many virtual people as the web app would: each signs in with
// a software passkey, holds a realtime connection, watches the presence
// of its team, posts, replies, reacts and reads, and follows the
// positions of its conversations and threads as web/src/features/chat/
// positions does. It reports the latency of each operation, errors by
// status, how long a post takes to reach the others' connections, and
// what the server's Prometheus, PostgreSQL and Docker say meanwhile
// (docs/how-to/run-a-load-test.md). It knows the API only, as an outside
// client of the contract (internal/api).
package loadtest

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"slices"
	"time"
)

// Modes of a run: ramp steps up the people connected until latency or
// errors degrade, soak holds them all at a fixed rate.
const (
	ModeRamp = "ramp"
	ModeSoak = "soak"
)

// Config is one run's settings, from the command line (Parse).
type Config struct {
	// URL is the instance's PUBLIC_URL, CAFile the PEM of the authority
	// its certificate is from (Caddy's local CA), empty for the system's.
	URL, CAFile string
	// AllowRemote is a host other than this machine the operator means
	// to load; it must be the URL's.
	AllowRemote string
	// State keeps the people and channels between runs; Invite is an
	// admin's invitation link (make dev-invite), needed until it has one.
	State, Invite string
	Mode          string
	// People are the virtual people; Team how many share a team channel.
	People, Team int
	// Rate is messages a second with every person connected; Large the
	// share of them in the company-wide channel, Replies the share that
	// answer in a thread, Reactions how many reactions per message.
	Rate, Large, Replies, Reactions float64
	// Duration is a soak's length; Step how many people a ramp adds every
	// StepFor; MaxP95, MaxPushP95 and MaxErrors where a ramp stops.
	Duration, StepFor, MaxP95, MaxPushP95 time.Duration
	Step                                  int
	MaxErrors                             float64
	// DropEvery closes one realtime connection that often, 0 never.
	DropEvery time.Duration
	// Report is how often the report is printed.
	Report time.Duration
	// History is how many messages the people have written before the
	// run, seeded once (seedHistory), so the planner sees a production's
	// volume.
	History int
	// Compose is the stack's compose command, for the server's metrics;
	// empty leaves them out.
	Compose string
}

// Parse reads a Config from args, writing usage errors to out.
func Parse(args []string, out io.Writer) (Config, error) {
	var c Config
	f := flag.NewFlagSet("aiyori-load", flag.ContinueOnError)
	f.SetOutput(out)
	f.StringVar(&c.URL, "url", "https://localhost:8443", "the instance's PUBLIC_URL")
	f.StringVar(&c.CAFile, "ca", "", "PEM file of the authority of the instance's certificate (Caddy's local CA)")
	f.StringVar(&c.AllowRemote, "allow-remote", "", "load this host, the URL's, though it is not this machine (it signs up people and writes messages there)")
	f.StringVar(&c.State, "state", "deploy/compose/.state/load.json", "file that keeps the people and channels between runs")
	f.StringVar(&c.Invite, "invite", "", "an admin's invitation link (make dev-invite), used while the state has no admin")
	f.StringVar(&c.Mode, "mode", ModeSoak, "ramp: add people until p95 or errors degrade; soak: all people at a fixed rate")
	f.IntVar(&c.People, "people", 1000, "virtual people")
	f.IntVar(&c.Team, "team", 20, "people per team channel")
	f.Float64Var(&c.Rate, "rate", 20, "messages a second with every person connected")
	f.Float64Var(&c.Large, "large", 0.05, "share of messages in the company-wide channel")
	f.Float64Var(&c.Replies, "replies", 0.15, "share of messages that reply in a thread")
	f.Float64Var(&c.Reactions, "reactions", 0.5, "reactions per message")
	f.DurationVar(&c.Duration, "duration", time.Hour, "length of a soak")
	f.IntVar(&c.Step, "step", 100, "people a ramp adds each step")
	f.DurationVar(&c.StepFor, "step-for", time.Minute, "length of a ramp's step")
	f.DurationVar(&c.MaxP95, "max-p95", 500*time.Millisecond, "a ramp stops at a step whose p95 is above this")
	f.DurationVar(&c.MaxPushP95, "max-push-p95", 2*time.Second, "a ramp stops at a step whose push lag p95 (a post until a connection hears it) is above this")
	f.Float64Var(&c.MaxErrors, "max-errors", 0.01, "a ramp stops at a step whose share of failed requests is above this")
	f.DurationVar(&c.DropEvery, "drop-every", 10*time.Second, "close one realtime connection this often, 0 never")
	f.DurationVar(&c.Report, "report", time.Minute, "how often to print the report")
	f.StringVar(&c.Compose, "compose", "deploy/compose/compose", "the stack's compose command for its metrics, empty for none")
	f.IntVar(&c.History, "history", 200000, "messages written before the run, with threads, reactions and read positions; seeded once per state")
	if err := f.Parse(args); err != nil {
		return Config{}, err
	}
	return c, c.check()
}

func (c Config) check() error {
	var errs []error
	if c.Mode != ModeRamp && c.Mode != ModeSoak {
		errs = append(errs, fmt.Errorf("-mode %q: ramp or soak", c.Mode))
	}
	if err := c.checkHost(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(append(errs, c.checkNumbers()...)...)
}

// local are the hosts of this machine, which a run loads without asking.
var local = []string{"localhost", "127.0.0.1", "::1"}

// checkHost refuses a URL of another machine unless -allow-remote names
// its host: one wrong flag would otherwise sign up a thousand people and
// write 200,000 messages on a real workspace.
func (c Config) checkHost() error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("-url %q: an https URL", c.URL)
	}
	host := u.Hostname()
	if slices.Contains(local, host) || host == c.AllowRemote {
		return nil
	}
	return fmt.Errorf("-url %q is not this machine: a load test signs up people and writes messages there; pass -allow-remote %s if that is meant", c.URL, host)
}

func (c Config) checkNumbers() []error {
	var errs []error
	if c.People < 1 || c.Team < 2 || c.Step < 1 || c.History < 0 {
		errs = append(errs, errors.New("-people, -step at least 1, -team at least 2, -history at least 0"))
	}
	if c.Rate <= 0 || c.Reactions < 0 || !share(c.Large) || !share(c.Replies) || !share(c.MaxErrors) {
		errs = append(errs, errors.New("-rate above 0, -reactions at least 0, -large, -replies and -max-errors from 0 to 1"))
	}
	if min(c.Duration, c.StepFor, c.Report, c.MaxP95, c.MaxPushP95) <= 0 || c.DropEvery < 0 {
		errs = append(errs, errors.New("-duration, -step-for, -report, -max-p95 and -max-push-p95 above 0, -drop-every at least 0"))
	}
	return errs
}

func share(v float64) bool { return v >= 0 && v <= 1 }
