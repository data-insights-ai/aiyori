// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// What the observer asks the stack (deploy/OPERATIONS.md, Monitoring):
// Prometheus through promtool in its container, PostgreSQL as its
// superuser over the container's socket, and Docker for the containers'
// memory.
const (
	promURL     = "http://127.0.0.1:9090"
	database    = "aiyori"
	activeEvery = 10 * time.Second
	// slowAfter: an active query older than this is a slow one.
	slowAfter = 100 * time.Millisecond
	topN      = 10
)

// containers are the services whose memory the report follows.
var containers = []string{"api", "work", "postgres", "redis"}

// gauges are the Prometheus series a sample reads, by the name it shows,
// and whether they count bytes. api refused counts the requests the api's
// in-flight limit refused since it started.
var gauges = []struct {
	name, query string
	bytes       bool
}{
	{"api goroutines", `sum(go_goroutines{job="api"})`, false},
	{"api in flight", `sum(bulkhead_in_flight{job="api",name="api_requests"})`, false},
	{"api refused", `sum(bulkhead_acquisitions_total{job="api",name="api_requests",outcome="full"})`, false},
	{"api heap", `sum(go_memstats_heap_inuse_bytes{job="api"})`, true},
	{"redis used", `max(redis_memory_used_bytes)`, true},
}

// sampleOf is what the stack said at one time.
type sampleOf struct {
	at     time.Time
	gauges map[string]float64
	memory map[string]float64
	// conns are the database's connections by login: all, and active.
	conns map[string][2]int
}

// sighting is a query seen running long or waiting for a lock.
type sighting struct {
	seen, locked int
	longest      time.Duration
}

// observer follows the stack's metrics over a run; with no compose
// command it says nothing.
type observer struct {
	compose string
	out     io.Writer
	run     func(ctx context.Context, name string, args ...string) (string, error)

	mu         sync.Mutex
	statements bool
	series     []sampleOf
	slow       map[string]*sighting
	tablesFrom map[string]tableStats
}

func newObserver(compose string, out io.Writer) *observer {
	return &observer{compose: compose, out: out, run: command, slow: map[string]*sighting{}}
}

func command(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output() //nolint:gosec // the operator's compose command, with fixed arguments
	return string(out), err
}

func (o *observer) psql(ctx context.Context, sql string) ([][]string, error) {
	out, err := o.run(ctx, o.compose, "exec", "-T", "postgres", "psql", "-U", "postgres", "-d", database, "-AtF", "\t", "-c", sql)
	if err != nil {
		return nil, fmt.Errorf("psql: %w", err)
	}
	return rows(out), nil
}

func rows(out string) [][]string {
	var rs [][]string
	for line := range strings.Lines(out) {
		if line = strings.TrimRight(line, "\n"); line != "" {
			rs = append(rs, strings.Split(line, "\t"))
		}
	}
	return rs
}

// begin notes whether pg_stat_statements is on, empties it so the run's
// queries are the only ones it holds, and keeps the tables' scans to
// count the run's from.
func (o *observer) begin(ctx context.Context) {
	if o.compose == "" {
		return
	}
	got, err := o.psql(ctx, "select count(*) from pg_extension where extname = 'pg_stat_statements'")
	o.statements = err == nil && len(got) == 1 && got[0][0] == "1"
	if o.statements {
		_, _ = o.psql(ctx, "select pg_stat_statements_reset()")
	}
	o.tablesFrom = o.tables(ctx)
	if !o.statements {
		_, _ = fmt.Fprintln(o.out, "observe: pg_stat_statements is off; the slow queries are those seen running (docs/how-to/run-a-load-test.md)")
	}
}

// watch looks at the running queries every activeEvery.
func (o *observer) watch(ctx context.Context) {
	if o.compose == "" {
		return
	}
	t := time.NewTicker(activeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			o.active(ctx)
		}
	}
}

func (o *observer) active(ctx context.Context) {
	got, err := o.psql(ctx, fmt.Sprintf(`select (extract(epoch from now() - query_start) * 1000)::bigint, coalesce(wait_event_type, ''),
		left(regexp_replace(query, '\s+', ' ', 'g'), 200) from pg_stat_activity
		where datname = '%s' and state = 'active' and backend_type = 'client backend' and pid <> pg_backend_pid()`, database))
	if err != nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range got {
		if len(r) != 3 {
			continue
		}
		var running int64
		_, _ = fmt.Sscan(r[0], &running)
		took := time.Duration(running) * time.Millisecond
		if took < slowAfter && r[1] != "Lock" {
			continue
		}
		s := o.slow[r[2]]
		if s == nil {
			s = &sighting{}
			o.slow[r[2]] = s
		}
		s.seen++
		s.longest = max(s.longest, took)
		if r[1] == "Lock" {
			s.locked++
		}
	}
}

// sample reads the gauges, the containers' memory and the database's
// connections now.
func (o *observer) sample(ctx context.Context) {
	if o.compose == "" {
		return
	}
	s := sampleOf{at: time.Now(), gauges: map[string]float64{}, memory: map[string]float64{}, conns: map[string][2]int{}}
	for _, g := range gauges {
		out, err := o.run(ctx, o.compose, "exec", "-T", "prometheus", "promtool", "query", "instant", promURL, g.query)
		if v, ok := promValue(out); err == nil && ok {
			s.gauges[g.name] = v
		}
	}
	// Compose names a container after its project, which
	// COMPOSE_PROJECT_NAME may set for a second stack beside the first.
	project := cmp.Or(os.Getenv("COMPOSE_PROJECT_NAME"), "aiyori") + "-"
	names := make([]string, len(containers))
	for i, c := range containers {
		names[i] = project + c + "-1"
	}
	if out, err := o.run(ctx, "docker", append([]string{"stats", "--no-stream", "--format", "{{.Name}}\t{{.MemUsage}}"}, names...)...); err == nil {
		for _, r := range rows(out) {
			if v, ok := memUsage(r); ok {
				s.memory[strings.TrimSuffix(strings.TrimPrefix(r[0], project), "-1")] = v
			}
		}
	}
	if got, err := o.psql(ctx, fmt.Sprintf(`select coalesce(usename, ''), count(*), count(*) filter (where state = 'active')
		from pg_stat_activity where datname = '%s' and pid <> pg_backend_pid() group by 1`, database)); err == nil {
		for _, r := range got {
			var all, active int
			if len(r) == 3 {
				_, _ = fmt.Sscan(r[1], &all)
				_, _ = fmt.Sscan(r[2], &active)
				s.conns[r[0]] = [2]int{all, active}
			}
		}
	}
	o.mu.Lock()
	o.series = append(o.series, s)
	o.mu.Unlock()
}

// drainFor bounds the wait for the relay after the history.
const drainFor = 10 * time.Minute

// drained waits until the relay delivered every outbox entry, so a run
// after the history does not hear its backlog; without the stack's
// database it returns at once.
func (o *observer) drained(ctx context.Context) {
	if o.compose == "" {
		return
	}
	start := time.Now()
	for time.Since(start) < drainFor {
		got, err := o.psql(ctx, `select count(*) from outbox.outbox_entries where status in ('pending', 'processing')`)
		if err != nil || len(got) != 1 || got[0][0] == "0" {
			_, _ = fmt.Fprintf(o.out, "outbox: the relay delivered what was waiting in %s\n", time.Since(start).Round(time.Second))
			return
		}
		sleep(ctx, 2*time.Second)
	}
}
