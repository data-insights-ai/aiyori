// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The api may run INFO memory and nothing else of INFO, the narrowest
// grant of what rho-kit samples for the Redis memory alerts (go-redis
// sends exactly "info memory"); work may run no INFO, so its collector is
// refused once and waits; redis-exporter may read INFO and the latest
// latency and touch no key or channel (secrets.sh).
func TestRedisUsersReadOnlyTheirInfo(t *testing.T) {
	t.Parallel()
	users := redisACL(t)
	api, work := users["api"], users["work"]
	if api == nil || work == nil {
		t.Fatalf("secrets.sh: no api or work user in %v", users)
	}
	var info []string
	for _, rule := range api {
		if strings.Contains(strings.ToLower(rule), "info") {
			info = append(info, rule)
		}
	}
	if !onlyMemoryInfoAfterDangerous(api, info) {
		t.Errorf("api: INFO rules %v in %v, want only +info|memory after -@dangerous", info, api)
	}
	for _, rule := range work {
		if strings.Contains(strings.ToLower(rule), "info") && rule != "+client|setinfo" {
			t.Errorf("work: %s grants INFO", rule)
		}
	}
	exporter, want := users["redis-exporter"], []string{"resetchannels", "-@all", "+ping", "+info", "+latency|latest"}
	if i := slices.Index(exporter, "resetchannels"); i < 0 || !slices.Equal(exporter[i:], want) {
		t.Errorf("redis-exporter: rules %v, want only ping, INFO and the latest latency", exporter)
	}
}

// redisACL are the rules of each user in the ACL file secrets.sh writes.
func redisACL(t *testing.T) map[string][]string {
	t.Helper()
	data, err := os.ReadFile("secrets.sh")
	if err != nil {
		t.Fatal(err)
	}
	users := map[string][]string{}
	for line := range strings.Lines(string(data)) {
		if fields := strings.Fields(line); len(fields) > 2 && fields[0] == "user" {
			users[fields[1]] = fields[2:]
		}
	}
	return users
}

// onlyMemoryInfoAfterDangerous reports whether the api's only INFO rule is
// +info|memory and comes after -@dangerous, which would otherwise deny it again.
func onlyMemoryInfoAfterDangerous(api, info []string) bool {
	return slices.Equal(info, []string{"+info|memory"}) && slices.Contains(api, "-@dangerous") &&
		slices.Index(api, "-@dangerous") <= slices.Index(api, "+info|memory")
}
