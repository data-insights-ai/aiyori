// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// currentRelease is the manifests recorded for the release a way back by
// hand starts from: its Jobs of the restore and an api by image.
const currentRelease = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: recorded-as-running\n  namespace: aiyori-example\n" +
	"---\napiVersion: v1\ndata:\n  backup-recipients.txt: |\n    age1test\nkind: ConfigMap\nmetadata:\n  name: backup-recipients\n  namespace: aiyori-example\n" +
	"---\napiVersion: batch/v1\nkind: Job\nmetadata:\n  labels:\n    aiyori.io/job: backup\n  name: backup\n  namespace: aiyori-example\n" +
	"---\napiVersion: batch/v1\nkind: Job\nmetadata:\n  labels:\n    aiyori.io/job: close-anonymous-polls\n" +
	"  name: close-anonymous-polls\n  namespace: aiyori-example\n"

// wayBack is the record of an upgrade from v0.1.35 to v0.2.0, after which
// the head moved on; stopped is whether that upgrade stopped v0.1.35.
func wayBack(command, stopped string) deployRun {
	return deployRun{command: command, running: "v0.2.0", previous: currentRelease, wantOK: true, fields: map[string]string{
		"data.audit-head": "7:new:ab01:1", "data.previous-version": "v0.1.35", "data.previous-audit-head": "7:old:ab01:1",
		"data.previous-stopped": stopped, "binaryData.previous-manifests\\.gz": gzipped(previousRelease),
		"data.backup-audit-head": "7:old:ab01:1",
	}}
}

// anchors are the heads the Job audit-verify was given, in order.
func anchors(calls string) (heads []string) {
	for call := range strings.Lines(calls) {
		if _, head, ok := strings.Cut(call, "create configmap release --from-literal=audit-head="); ok {
			heads = append(heads, strings.Fields(head)[0])
		}
	}
	return heads
}

// A signal once migrate ran (the terminal hangs up, Ctrl-C, a runner's
// end) goes back to the release before, as a failure does, and leaves
// neither a file nor a word behind that nobody can read.
func TestDeployGoesBackWhenItIsStopped(t *testing.T) {
	t.Parallel()
	for _, signal := range []string{"HUP", "INT", "TERM"} {
		t.Run(signal, func(t *testing.T) {
			t.Parallel()
			calls, out := deployRun{running: "v0.3.0", previous: previousRelease, signal: signal, signalAt: "job/rekey"}.run(t)
			inOrder(t, calls, "job/rekey", "apply --server-side --force-conflicts -l !aiyori.io/job -f -", "rollout status deployment/web")
			if !strings.Contains(out, "rolled back; the release before runs again") {
				t.Errorf("did not go back:\n%s", out)
			}
		})
	}
}

// The keys a deploy generates for the store lie in its own directory for
// temporary files, which goes with it when it fails or is stopped there
// (runApplying checks it is empty).
func TestDeployLeavesNoGeneratedKeysBehind(t *testing.T) {
	t.Parallel()
	const push = "kind: PushSecret"
	for name, d := range map[string]deployRun{
		"failed": {running: "v0.3.0", failApply: push},
		"HUP":    {running: "v0.3.0", signal: "HUP", signalAt: push},
		"INT":    {running: "v0.3.0", signal: "INT", signalAt: push},
		"TERM":   {running: "v0.3.0", signal: "TERM", signalAt: push},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls, out, applied := d.runApplying(t)
			if !strings.Contains(applied, push) || strings.Contains(calls, "job/migrate") {
				t.Errorf("did not end at the generated keys:\n%s\n%s", calls, out)
			}
		})
	}
}

// rollback goes back by hand to the release the record names as the one
// before. After a stop that is with its database, from the Job backup, and
// its chain is verified against the head kept with that database, not
// the newer one, which would fail it. The record then names that release.
func TestDeployRollsBackByHand(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stopped, anchor string
		env             []string
		restores        bool
	}{
		"after a stop":                   {"yes", "7:old:ab01:1", nil, true},
		"without a stop":                 {"", "7:new:ab01:1", nil, false},
		"the provider restored it first": {"yes", "7:old:ab01:1", []string{"DATABASE_RESTORED=yes"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := wayBack("rollback", c.stopped)
			d.env = c.env
			calls, out, applied := d.runApplying(t)
			if restored := strings.Contains(calls, "attach -i job/restore -c restore"); restored != c.restores {
				t.Errorf("restored the database %v:\n%s", restored, calls)
			}
			if c.restores {
				inOrder(t, calls, "scale deployment/api deployment/work --replicas=0", "aiyori.io/job=reset", "attach -i job/restore -c restore")
			}
			inOrder(t, calls, "apply --server-side --force-conflicts -l !aiyori.io/job -f -", "rollout status deployment/web", "job/audit-verify")
			if closed := strings.Contains(calls, "job/close-anonymous-polls"); closed != (c.stopped == "") {
				t.Errorf("closed the anonymous polls %v:\n%s", closed, calls)
			}
			if strings.Contains(calls, "job/migrate") || strings.Contains(calls, "job/backup") {
				t.Errorf("migrated or replaced the backup:\n%s", calls)
			}
			if got := anchors(calls); !slices.Equal(got, []string{c.anchor, "7:1:ab01:1"}) {
				t.Errorf("verified against %v, want %s, then the new head for the monthly check\n%s", got, c.anchor, out)
			}
			replaced := map[string]string{"yes": "7:new:ab01:1"}[c.stopped]
			lastRecord(t, applied).isBefore(t, replaced)
		})
	}
}

// isBefore checks the record after a rollback: the release before, the
// head it verified with, the one it replaced, and no further way back.
func (r record) isBefore(t *testing.T, replaced string) {
	t.Helper()
	for key, want := range map[string]string{"version": "v0.1.35", "audit-head": "7:1:ab01:1", "previous-version": "", "replaced-audit-head": replaced} {
		if r.Data[key] != want {
			t.Errorf("recorded %s %q, want %q", key, r.Data[key], want)
		}
	}
	if r.unzipped(t, "manifests.gz") != previousRelease {
		t.Error("recorded other manifests than it applied")
	}
}

// restore puts the last Job backup's database under the running release,
// which migrates it, and verifies the chain against the head kept when
// that backup was taken; the way back stays recorded.
func TestDeployRestoresTheBackupByHand(t *testing.T) {
	t.Parallel()
	calls, _, applied := wayBack("restore", "yes").runApplying(t)
	inOrder(t, calls, "scale deployment/api deployment/work --replicas=0", "aiyori.io/job=reset", "attach -i job/restore -c restore",
		"wait --for=condition=complete job/migrate", "wait --for=condition=complete job/rekey",
		"apply --server-side --force-conflicts -l !aiyori.io/job -f -", "job/audit-verify")
	if got := anchors(calls); !slices.Equal(got, []string{"7:old:ab01:1", "7:1:ab01:1"}) {
		t.Errorf("verified against %v", got)
	}
	record := lastRecord(t, applied)
	if record.Data["version"] != "v0.2.0" || record.Data["previous-version"] != "v0.1.35" || record.unzipped(t, "manifests.gz") != currentRelease {
		t.Errorf("record after the restore: %v", record.Data)
	}
}

// Both commands refuse, before anything changes, what they could not
// finish: no recorded way back, no identity, a record that leaves the
// instance; and a version once stopped is refused as a plain deploy.
func TestDeployRefusesAWayBackItCouldNotFinish(t *testing.T) {
	t.Parallel()
	none := wayBack("rollback", "yes")
	none.fields = nil
	noIdentity := wayBack("rollback", "yes")
	noIdentity.noIdentity = true
	escaping := wayBack("rollback", "yes")
	escaping.fields["binaryData.previous-manifests\\.gz"] = gzipped("kind: ClusterRole\nmetadata:\n  name: escaping\n")
	unrecorded := deployRun{command: "restore"}
	deployed := wayBack("", "yes")
	deployed.version = "v0.1.35"
	for name, c := range map[string]struct {
		d    deployRun
		want string
	}{
		"no way back":        {none, "names no release to go back to"},
		"no identity":        {noIdentity, "BACKUP_IDENTITY"},
		"leaves the tenant":  {escaping, "names no release to go back to"},
		"no record":          {unrecorded, "no deploy of aiyori-example is recorded"},
		"deployed as before": {deployed, "deploy.sh rollback "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.d.wantOK = false
			calls, out := c.d.run(t)
			if !strings.Contains(out, c.want) || strings.Contains(calls, "apply") || strings.Contains(calls, "scale") {
				t.Errorf("not refused with %q before anything changed:\n%s\n%s", c.want, out, calls)
			}
		})
	}
}

// A rollback stopped or failing halfway says to run it again, and one
// whose chain fails says that the release runs and records it.
func TestDeployRollbackThatDoesNotFinish(t *testing.T) {
	t.Parallel()
	stopped := wayBack("rollback", "")
	stopped.wantOK, stopped.signal, stopped.signalAt = false, "TERM", "rollout status deployment/work"
	calls, out := stopped.run(t)
	if !strings.Contains(out, "run it again: deploy/kubernetes/deploy.sh rollback ") || strings.Contains(calls, "job/audit-verify") {
		t.Errorf("stopped rollback:\n%s", out)
	}
	broken := wayBack("rollback", "")
	broken.wantOK, broken.failJob = false, "audit-verify"
	_, out, applied := broken.runApplying(t)
	record := lastRecord(t, applied)
	if !strings.Contains(out, "treat it as an incident") || record.Data["version"] != "v0.1.35" || record.Data["audit-head"] != "7:new:ab01:1" {
		t.Errorf("broken chain: %v\n%s", record.Data, out)
	}
}

// The log of the Job audit-verify is the instance's namespace's, so a
// tenant's to influence, and its last line goes into the record the
// platform keeps, which steers the next deploy. Only a head goes there: a
// quote, a field or a line of its own fails the deploy, which goes back.
func TestDeployRecordsNothingButAHead(t *testing.T) {
	t.Parallel()
	for name, log := range map[string]string{
		"a quote and a field": `7:1:ab01:1" , "version": "v9.9.9`,
		"a line of its own":   "7:1:ab01:1\nprevious-version: v0.0.1",
		"a carriage return":   "7:1:ab01:1\rversion: v9.9.9",
		"a shell's words":     "7:$(id):ab01:1",
		"not a head's shape":  "7:1:ab01:1:9",
		"nothing":             " ",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls, out, applied := deployRun{running: "v0.3.0", previous: previousRelease, auditLog: log}.runApplying(t)
			if !strings.Contains(out, "ended its log with no head") || !strings.Contains(out, "rolled back; the release before runs again") {
				t.Errorf("did not refuse the head and go back:\n%s", out)
			}
			if strings.Contains(applied, "\n  manifests.gz: ") || strings.Contains(calls, "v9.9.9") {
				t.Errorf("wrote a record:\n%s", calls)
			}
		})
	}
}

// What the record holds is written back into it, so a value deploy.sh did
// not write there stops every command before anything changes, and so does
// a record that cannot be read: its head is not one that was never kept.
func TestDeployRefusesARecordWithForeignValues(t *testing.T) {
	t.Parallel()
	const hostile = `7:old:ab01:1","version":"v9.9.9`
	for path, value := range map[string]string{
		"data.audit-head": hostile, "data.previous-audit-head": hostile, "data.backup-audit-head": hostile,
		"data.replaced-audit-head": hostile, "data.held-audit-head": hostile,
		"data.previous-version": "v0.1.35\n  audit-head: x", "data.previous-stopped": "yes\"", "data.redis-acl": `1", "version": "v9.9.9`,
	} {
		for _, command := range []string{"", "rollback", "restore"} {
			t.Run(path+" "+command, func(t *testing.T) {
				t.Parallel()
				d := wayBack(command, "yes")
				d.wantOK, d.fields[path] = false, value
				calls, out := d.run(t)
				if !strings.Contains(out, "is not what deploy.sh writes there") || strings.Contains(calls, "apply") || strings.Contains(calls, "patch") {
					t.Errorf("not refused before anything changed:\n%s\n%s", out, calls)
				}
			})
		}
	}
	t.Run("unreadable", func(t *testing.T) {
		t.Parallel()
		d := wayBack("", "")
		d.wantOK, d.unreadable = false, true
		calls, out := d.run(t)
		if !strings.Contains(out, "Forbidden") || strings.Contains(calls, "apply") {
			t.Errorf("went on without the head it could not read:\n%s\n%s", out, calls)
		}
	})
}

// The Job backup replaces the volume's last one: a way back that needed
// that one is taken out of the record first, one that needs no database
// stays.
func TestDeployForgetsAWayBackWhoseBackupIsReplaced(t *testing.T) {
	t.Parallel()
	for stopped, forgotten := range map[string]bool{"yes": true, "": false} {
		d := wayBack("", stopped)
		d.wantOK, d.failJob = false, "backup"
		calls, _ := d.run(t)
		patched := strings.Contains(calls, `"backup-audit-head":"7:new:ab01:1","previous-version":""`)
		if patched != forgotten || !strings.Contains(calls, `patch configmap release-example --type merge -p {"data":{"backup-audit-head":"7:new:ab01:1"`) {
			t.Errorf("stopped %q: forgot the way back %v:\n%s", stopped, patched, calls)
		}
	}
}

// A deploy after a restore by the provider starts the chain from the
// restored one only when the operator says so, and keeps the old head.
func TestDeployStartsTheChainAnewOnlyAfterARestore(t *testing.T) {
	t.Parallel()
	for name, env := range map[string][]string{"not stated": nil, "stated": {"DATABASE_RESTORED=yes"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := wayBack("", "")
			d.version, d.env = "v0.3.0", env
			calls, out, applied := d.runApplying(t)
			want := map[bool]string{true: "7:new:ab01:1", false: "--dry-run=client"}[env == nil]
			if got := anchors(calls); !slices.Equal(got, []string{want, "7:1:ab01:1"}) {
				t.Errorf("verified against %v, want %q first", got, want)
			}
			if kept := lastRecord(t, applied).Data["replaced-audit-head"]; (kept == "7:new:ab01:1") != (env != nil) {
				t.Errorf("kept the old head %q", kept)
			}
			waivedAnchor(t, out, applied, env != nil)
		})
	}
}

// The head kept before survives a check that does not pass, also where the
// operator's word lets the chain start anew: a failure puts it back where
// the monthly check reads it, and a deploy that nothing could end leaves it
// in the record, from where the next one takes it.
func TestDeployKeepsTheHeadUntilTheChainPassed(t *testing.T) {
	t.Parallel()
	for name, noPlatform := range map[string]bool{"on a shared platform": false, "in a namespace of its own": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := wayBack("", "")
			d.version, d.env, d.noPlatform = "v0.3.0", []string{"DATABASE_RESTORED=yes"}, noPlatform
			d.wantOK, d.failJob = false, "audit-verify"
			calls, out, applied := d.runApplying(t)
			if strings.Contains(out, "WITHOUT AN ANCHOR") || strings.Contains(applied, "reason: AuditAnchorWaived") {
				t.Errorf("said the anchor was waived by a check that failed:\n%s", out)
			}
			_, after, _ := strings.Cut(calls, "wait --for=condition=complete job/audit-verify")
			if !noPlatform {
				if got := anchors(after); !slices.Equal(got, []string{"7:new:ab01:1"}) {
					t.Errorf("put back %v", got)
				}
				return
			}
			inOrder(t, calls, `patch configmap release --type merge -p {"data":{"audit-head":"","held-audit-head":"7:new:ab01:1"}}`,
				"job/audit-verify", `patch configmap release --type merge -p {"data":{"audit-head":"7:new:ab01:1","held-audit-head":""}}`)
		})
	}
	cut := wayBack("", "")
	cut.version, cut.noPlatform, cut.fields["data.audit-head"], cut.fields["data.held-audit-head"] = "v0.3.0", true, "", "7:new:ab01:1"
	calls, out, applied := cut.runApplying(t)
	waivedAnchor(t, out, applied, false)
	inOrder(t, calls, `patch configmap release --type merge -p {"data":{"audit-head":"7:new:ab01:1"`, "job/audit-verify")
	if record := lastRecord(t, applied); record.Data["held-audit-head"] != "" || record.Data["audit-head"] != "7:1:ab01:1" {
		t.Errorf("record: %v", record.Data)
	}
}

// waivedAnchor checks whether the chain was verified without the head kept
// before, and that this is said, in the record and an event.
func waivedAnchor(t *testing.T, out, applied string, want bool) {
	t.Helper()
	said := strings.Contains(out, "WARNING: THE AUDIT CHAIN IS VERIFIED WITHOUT AN ANCHOR")
	event := strings.Contains(applied, "reason: AuditAnchorWaived")
	recorded := lastRecord(t, applied).Data["anchor-waived"] != ""
	if said != want || event != want || recorded != want {
		t.Errorf("waived the anchor: said %v, event %v, recorded %v; want %v\n%s", said, event, recorded, want, out)
	}
}

// Without a head for the database it puts back, a way back says that the
// chain goes unanchored; the last backup of a release that keeps one with
// it is refused, and so is an empty chain's head once the chain had entries.
func TestDeployNeedsTheHeadOfADatabase(t *testing.T) {
	t.Parallel()
	old := wayBack("rollback", "yes")
	old.fields["data.previous-audit-head"] = ""
	_, out, applied := old.runApplying(t)
	waivedAnchor(t, out, applied, true)

	older := wayBack("restore", "yes")
	older.fields["data.backup-audit-head"] = ""
	_, out, applied = older.runApplying(t)
	waivedAnchor(t, out, applied, true)

	refused := wayBack("restore", "yes")
	refused.running, refused.wantOK = "v0.5.1", false
	refused.fields["data.backup-audit-head"] = ""
	calls, out := refused.run(t)
	if !strings.Contains(out, "holds no audit head for the last Job backup") || strings.Contains(calls, "scale") {
		t.Errorf("not refused before anything changed:\n%s", out)
	}

	empty := wayBack("", "")
	empty.wantOK, empty.auditLog = false, "0:::"
	_, out = empty.run(t)
	if !strings.Contains(out, "saw no entry, but the chain had some") {
		t.Errorf("took an empty chain's head:\n%s", out)
	}
}

// A deploy without a version, as after a changed setting, records the
// release that runs: the recorded one while the api's image stays, else
// the image's tag; an image by digest alone names none, which it says.
// The way back stays for the same release.
func TestDeployWithoutAVersionRecordsTheRelease(t *testing.T) {
	t.Parallel()
	image := func(image string) string {
		return previousRelease + "---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\n  namespace: aiyori-example\nspec:\n" +
			"  template:\n    spec:\n      containers:\n      - image: " + image + "\n        name: api\n"
	}
	rendered := ""
	for _, o := range ofKind(render(t, "overlays/instance"), "Deployment") {
		if o.Metadata.Name == "api" {
			rendered = o.Spec.Template.Spec.Containers[0].Image
		}
	}
	for name, c := range map[string]struct{ recorded, want, says string }{
		"the same image": {image(rendered), "v0.3.0", ""},
		"another image":  {image("ghcr.io/o/aiyori:v0.2.9"), "", "deploy with vX.Y.Z"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := deployRun{running: "v0.3.0", previous: c.recorded, noVersion: true, wantOK: true,
				fields: map[string]string{"data.previous-version": "v0.2.9", "binaryData.previous-manifests\\.gz": gzipped(previousRelease)}}
			_, out, applied := d.runApplying(t)
			record := lastRecord(t, applied)
			if record.Data["version"] != c.want || !strings.Contains(out, c.says) {
				t.Errorf("recorded %q, want %q\n%s", record.Data["version"], c.want, out)
			}
			if c.want == "v0.3.0" && record.Data["previous-version"] != "v0.2.9" {
				t.Errorf("lost the way back: %v", record.Data)
			}
		})
	}
}

// Every deploy schedules the monthly check of the audit chain: the Job
// audit-verify's own pod, starting again while it fails, so Prometheus
// sees it. A credential that may not write CronJobs is named, and the
// deploy stands.
func TestDeploySchedulesTheMonthlyAudit(t *testing.T) {
	t.Parallel()
	_, _, applied := deployRun{running: "v0.3.0", wantOK: true}.runApplying(t)
	var cron struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Namespace string            `yaml:"namespace"`
			Labels    map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
		Spec struct {
			Schedule    string `yaml:"schedule"`
			JobTemplate struct {
				Spec spec `yaml:"spec"`
			} `yaml:"jobTemplate"`
		} `yaml:"spec"`
	}
	for doc := range strings.SplitSeq(applied, "\n---\n") {
		if strings.Contains(doc, "kind: CronJob\n") {
			if err := yaml.Unmarshal([]byte(doc), &cron); err != nil {
				t.Fatalf("%v:\n%s", err, doc)
			}
		}
	}
	if cron.Kind != "CronJob" || cron.Metadata.Namespace != "aiyori-example" || cron.Spec.Schedule != "0 4 1 * *" || cron.Metadata.Labels["aiyori.io/job"] != "" {
		t.Fatalf("CronJob %+v", cron)
	}
	var job spec
	for _, o := range ofKind(render(t, "overlays/instance"), "Job") {
		if o.Metadata.Name == "audit-verify" {
			job = o.Spec
		}
	}
	got, want := cron.Spec.JobTemplate.Spec.Template, job.Template
	if got.Spec.RestartPolicy != "OnFailure" || got.Metadata.Labels["app.kubernetes.io/name"] != "audit-verify" {
		t.Errorf("pod %+v", got)
	}
	got.Spec.RestartPolicy = want.Spec.RestartPolicy
	a, _ := yaml.Marshal(got)
	b, _ := yaml.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("the CronJob's pod differs from the Job's:\n%s\n%s", a, b)
	}

	_, out, _ := deployRun{running: "v0.3.0", failApply: "kind: CronJob", wantOK: true}.runApplying(t)
	if !strings.Contains(out, "is not scheduled: this credential needs") {
		t.Errorf("did not name the missing right:\n%s", out)
	}
}

// Prometheus finds the api, the work role and the monthly check by the pods
// of their Services, also those that are not ready: the ones it must see
// down.
func TestPrometheusSeesPodsThatAreNotReady(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("base/prometheus/prometheus.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api-pods", "work", "audit-verify"} {
		if !strings.Contains(string(b), "names: ["+name+"]") {
			t.Errorf("Prometheus does not look for %s", name)
		}
		found := false
		for _, o := range ofKind(render(t, "overlays/production"), "Service") {
			found = found || o.Metadata.Name == name && o.Spec.PublishNotReadyAddresses
		}
		if !found {
			t.Errorf("%s hides the pods that are not ready", name)
		}
	}
}

// deploy.sh runs under /bin/sh, on Debian dash, which ends at a signal
// without its EXIT trap unless the script traps the signal too.
func TestDeployParsesUnderDash(t *testing.T) {
	t.Parallel()
	dash, err := exec.LookPath("dash")
	if err != nil {
		t.Skip("no dash on this machine; CI's /bin/sh is dash")
	}
	out, err := exec.CommandContext(t.Context(), dash, "-n", filepath.Join(".", "deploy.sh")).CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
