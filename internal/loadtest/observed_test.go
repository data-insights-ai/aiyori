// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestTheStacksAnswersAreRead(t *testing.T) {
	if v, ok := promValue(`go_goroutines{instance="api:9090", job="api"} => 291 @[1796548941.198]` + "\n"); !ok || v != 291 {
		t.Errorf("promValue = %v, %v", v, ok)
	}
	if _, ok := promValue(""); ok {
		t.Error("no series gave a value")
	}
	for in, want := range map[string]float64{
		"72.5MiB / 1GiB": 72.5 * (1 << 20), "1.5GiB / 2GiB": 1.5 * (1 << 30), "512KiB / 1GiB": 512 << 10, "12MB / 1GB": 12e6,
	} {
		if got, ok := memUsage([]string{"aiyori-api-1", in}); !ok || got != want {
			t.Errorf("memUsage(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	if got := rows("a\t1\t2\n\nb\t3\t4\n"); len(got) != 2 || got[1][2] != "4" {
		t.Errorf("rows = %v", got)
	}
}

// The observer reads the stack through its compose command; a run sees
// the sample, the slow queries and the scans it was told of.
func TestTheObserverReportsWhatTheStackSaid(t *testing.T) {
	// The fake answers for the default project; a second stack in the
	// environment (COMPOSE_PROJECT_NAME) would name other containers.
	t.Setenv("COMPOSE_PROJECT_NAME", "")
	var out strings.Builder
	var scans int
	o := newObserver("compose", &out)
	o.run = func(_ context.Context, name string, args ...string) (string, error) {
		joined := name + " " + strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "pg_extension"):
			return "0\n", nil
		case strings.Contains(joined, "pg_stat_user_tables"):
			scans++
			return fmt.Sprintf("chat.messages\t%d\t%d\t2\t200000\t104857600\n", 10*scans, 4000*scans), nil
		case strings.Contains(joined, "promtool"):
			return "x => 300 @[1]\n", nil
		case name == "docker":
			return "aiyori-api-1\t100MiB / 1GiB\n", nil
		case strings.Contains(joined, "group by 1"):
			return "aiyori_app\t21\t3\n", nil
		case strings.Contains(joined, "query_start"):
			return "250\t\tselect * from chat.messages\n5\tLock\tupdate chat.channel_heads set seq = 1\n1\t\tselect 1\n", nil
		}
		return "", nil
	}
	ctx := t.Context()
	o.begin(ctx)
	o.active(ctx)
	o.sample(ctx)
	o.writeLast(&out)
	o.writeEnd(ctx, &out)
	for _, want := range []string{
		"pg_stat_statements is off", "api goroutines 300", "api 100 MiB", "db aiyori_app 21 (3 active)",
		"select * from chat.messages", "update chat.channel_heads", "200000  100 MiB  10         4000       400",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "select 1") {
		t.Error("a fast query without a lock wait was reported")
	}
}
