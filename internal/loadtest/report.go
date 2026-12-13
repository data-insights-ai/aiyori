// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

// soak holds every person connected at the full rate for Duration,
// reporting every Report.
func (r *runner) soak(ctx context.Context) {
	r.activate(ctx, r.cfg.People)
	end := time.After(r.cfg.Duration)
	t := time.NewTicker(r.cfg.Report)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-end:
			r.report(ctx, fmt.Sprintf("last %s, %d people", r.cfg.Report, r.connected()), r.rec.Cut())
			return
		case <-t.C:
			r.report(ctx, fmt.Sprintf("last %s, %d people", r.cfg.Report, r.connected()), r.rec.Cut())
		}
	}
}

// ramp adds Step people every StepFor, at the rate that many post, and
// stops at the first step that degraded or once every person is in.
func (r *runner) ramp(ctx context.Context) {
	for k := 0; ctx.Err() == nil; k++ {
		n := rampActive(r.cfg.Step, k, r.cfg.People)
		r.activate(ctx, n)
		sleep(ctx, r.cfg.StepFor)
		w := r.rec.Cut()
		r.report(ctx, fmt.Sprintf("step %d, %d people", k+1, n), w)
		if why := degraded(w, r.cfg.MaxP95, r.cfg.MaxPushP95, r.cfg.MaxErrors); why != "" {
			_, _ = fmt.Fprintf(r.out, "ramp: degraded at %d people: %s\n", n, why)
			return
		}
		if n == r.cfg.People {
			_, _ = fmt.Fprintf(r.out, "ramp: all %d people in without degrading\n", n)
			return
		}
	}
}

func (r *runner) report(ctx context.Context, title string, w *Window) {
	_, _ = fmt.Fprintf(r.out, "\n== %s (%s)\n", title, time.Now().Format(time.TimeOnly))
	writeWindow(r.out, w)
	r.obs.sample(ctx)
	r.obs.writeLast(r.out)
}

// final reports the whole run and what the server did over it.
func (r *runner) final(ctx context.Context) {
	_, _ = fmt.Fprintf(r.out, "\n== whole run\n")
	writeWindow(r.out, r.rec.Total())
	r.obs.writeEnd(ctx, r.out)
}

// writeWindow writes the latency of each operation, the failures by
// status, the posts' lag and the events heard.
func writeWindow(out io.Writer, w *Window) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintln(tw, "operation\tcount\t/s\tp50\tp95\tp99\tmax\tfailed\t")
	for _, name := range slices.Sorted(maps.Keys(w.Ops)) {
		s := w.Ops[name]
		h := s.latency
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%.1f\t%s\t%s\t%s\t%s\t%s\t\n", name, h.n, perSecond(h.n, w.Length),
			ms(h.quantile(0.5)), ms(h.quantile(0.95)), ms(h.quantile(0.99)), ms(h.max), failures(s.failures))
	}
	l := w.Lag
	_, _ = fmt.Fprintf(tw, "push lag\t%d\t%.1f\t%s\t%s\t%s\t%s\t\t\n", l.n, perSecond(l.n, w.Length),
		ms(l.quantile(0.5)), ms(l.quantile(0.95)), ms(l.quantile(0.99)), ms(l.max))
	_ = tw.Flush()
	total, failed := w.Requests()
	_, _ = fmt.Fprintf(out, "requests %d, failed %d; events heard: %s\n", total, failed, counts(w.Events))
}

func perSecond(n int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / d.Seconds()
}

func ms(d time.Duration) string {
	if d < 10*time.Millisecond {
		return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
	}
	return d.Round(time.Millisecond).String()
}

// failures are the counts by status, "0" for no answer.
func failures(by map[int]int64) string {
	var parts []string
	for _, code := range slices.Sorted(maps.Keys(by)) {
		parts = append(parts, fmt.Sprintf("%d×%d", by[code], code))
	}
	return strings.Join(parts, " ")
}

// counts are a map's entries, the largest first.
func counts(by map[string]int64) string {
	keys := slices.SortedFunc(maps.Keys(by), func(a, b string) int { return cmp.Or(cmp.Compare(by[b], by[a]), cmp.Compare(a, b)) })
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %d", k, by[k])
	}
	return strings.Join(parts, ", ")
}
