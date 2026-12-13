// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// promValue is the value promtool prints for an instant query's first
// series ("series => 94 @[1796548941.198]").
func promValue(out string) (float64, bool) {
	_, rest, ok := strings.Cut(out, "=> ")
	if !ok {
		return 0, false
	}
	field, _, _ := strings.Cut(rest, " ")
	v, err := strconv.ParseFloat(field, 64)
	return v, err == nil
}

// memUsage is the bytes docker stats prints a container uses
// ("72.73MiB / 1GiB").
func memUsage(row []string) (float64, bool) {
	if len(row) != 2 {
		return 0, false
	}
	used, _, _ := strings.Cut(row[1], " / ")
	units := []struct {
		suffix string
		scale  float64
	}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"kB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"B", 1}}
	for _, u := range units {
		if num, ok := strings.CutSuffix(strings.TrimSpace(used), u.suffix); ok {
			v, err := strconv.ParseFloat(num, 64)
			return v * u.scale, err == nil
		}
	}
	return 0, false
}

// tableStats are a table's sequential scans, the rows they read, its
// index scans so far, and its rows and bytes now.
type tableStats [5]int64

// tables are each table's stats.
func (o *observer) tables(ctx context.Context) map[string]tableStats {
	got, err := o.psql(ctx, `select schemaname || '.' || relname, seq_scan, seq_tup_read, coalesce(idx_scan, 0), n_live_tup,
		pg_total_relation_size(relid) from pg_stat_user_tables`)
	if err != nil {
		return nil
	}
	out := map[string]tableStats{}
	for _, r := range got {
		var v tableStats
		if len(r) == 6 {
			for i := range v {
				v[i], _ = strconv.ParseInt(r[i+1], 10, 64)
			}
			out[r[0]] = v
		}
	}
	return out
}

func mib(v float64) string { return fmt.Sprintf("%.0f MiB", v/(1<<20)) }

// writeLast writes the newest sample.
func (o *observer) writeLast(out io.Writer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.series) == 0 {
		return
	}
	s := o.series[len(o.series)-1]
	var parts []string
	for _, g := range gauges {
		if v, ok := s.gauges[g.name]; ok {
			if g.bytes {
				parts = append(parts, g.name+" "+mib(v))
			} else {
				parts = append(parts, fmt.Sprintf("%s %.0f", g.name, v))
			}
		}
	}
	for _, c := range containers {
		if v, ok := s.memory[c]; ok {
			parts = append(parts, c+" "+mib(v))
		}
	}
	for _, login := range slices.Sorted(maps.Keys(s.conns)) {
		c := s.conns[login]
		parts = append(parts, fmt.Sprintf("db %s %d (%d active)", cmp.Or(login, "-"), c[0], c[1]))
	}
	_, _ = fmt.Fprintf(out, "server: %s\n", strings.Join(parts, ", "))
}

// writeEnd writes the samples over the run, the queries that took the
// most time (pg_stat_statements) or were seen running long, and the
// tables read whole most.
func (o *observer) writeEnd(ctx context.Context, out io.Writer) {
	if o.compose == "" {
		return
	}
	o.writeSeries(out)
	if o.statements {
		o.writeStatements(ctx, out)
	}
	o.writeSlow(out)
	o.writeScans(ctx, out)
}

func (o *observer) writeSeries(out io.Writer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, _ = fmt.Fprintln(out, "\nserver over the run:")
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "time\tapi goroutines\tapi in flight\tapi refused\tapi heap\tapi\tpostgres\tredis\tredis used\tdb connections")
	for _, s := range o.series {
		var conns int
		for _, c := range s.conns {
			conns += c[0]
		}
		_, _ = fmt.Fprintf(tw, "%s\t%.0f\t%.0f\t%.0f\t%s\t%s\t%s\t%s\t%s\t%d\n", s.at.Format(time.TimeOnly),
			s.gauges["api goroutines"], s.gauges["api in flight"], s.gauges["api refused"],
			mib(s.gauges["api heap"]), mib(s.memory["api"]), mib(s.memory["postgres"]), mib(s.memory["redis"]), mib(s.gauges["redis used"]), conns)
	}
	_ = tw.Flush()
}

func (o *observer) writeStatements(ctx context.Context, out io.Writer) {
	got, err := o.psql(ctx, fmt.Sprintf(`select calls, round(total_exec_time)::bigint, round(mean_exec_time::numeric, 2), round(max_exec_time::numeric, 1),
		left(regexp_replace(query, '\s+', ' ', 'g'), 160) from pg_stat_statements s join pg_database d on d.oid = s.dbid
		where d.datname = '%s' order by total_exec_time desc limit %d`, database, topN))
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(out, "\nqueries by total time (pg_stat_statements, since the run began):")
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "calls\ttotal ms\tmean ms\tmax ms\tquery")
	for _, r := range got {
		_, _ = fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	_ = tw.Flush()
}

func (o *observer) writeSlow(out io.Writer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	queries := slices.SortedFunc(maps.Keys(o.slow), func(a, b string) int { return cmp.Compare(o.slow[b].seen, o.slow[a].seen) })
	_, _ = fmt.Fprintf(out, "\nqueries seen running over %s or waiting for a lock (every %s): %d\n", slowAfter, activeEvery, len(queries))
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "seen\tlock waits\tlongest\tquery")
	for _, q := range queries[:min(topN, len(queries))] {
		s := o.slow[q]
		_, _ = fmt.Fprintf(tw, "%d\t%d\t%s\t%s\n", s.seen, s.locked, ms(s.longest), q)
	}
	_ = tw.Flush()
}

// writeScans writes the tables whose sequential scans read the most rows
// during the run, with their size, so a scan of a table the planner reads
// whole because it is small shows beside one that grows with the data.
func (o *observer) writeScans(ctx context.Context, out io.Writer) {
	now := o.tables(ctx)
	read := map[string]tableStats{}
	for t, v := range now {
		from := o.tablesFrom[t]
		read[t] = tableStats{v[0] - from[0], v[1] - from[1], v[2] - from[2], v[3], v[4]}
	}
	names := slices.SortedFunc(maps.Keys(read), func(a, b string) int { return cmp.Compare(read[b][1], read[a][1]) })
	_, _ = fmt.Fprintln(out, "\ntables by rows read in sequential scans during the run, with their size now:")
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "table\trows\tsize\tseq scans\trows read\tper scan\tindex scans")
	for _, t := range names[:min(topN, len(names))] {
		if r := read[t]; r[1] > 0 {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%d\t%d\t%d\t%d\n", t, r[3], mib(float64(r[4])), r[0], r[1], r[1]/max(r[0], 1), r[2])
		}
	}
	_ = tw.Flush()
}
