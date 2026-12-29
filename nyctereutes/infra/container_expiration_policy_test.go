package infra_test

import (
	"context"
	"strings"
	"testing"
)

func projectWithPolicy(policy string) *fakeInfraGlab {
	return importFake(map[string]string{
		targetGroupProj: `{"description":"a tool","visibility":"private","topics":["go"],` +
			`"container_expiration_policy":` + policy + `}`,
	})
}

const livePolicy = `{"cadence":"7d","enabled":true,"keep_n":10,"older_than":"30d",` +
	`"name_regex":"dev-.*","name_regex_keep":"v.*","next_run_at":"2026-12-30T00:00:00.000Z"}`

func TestInfraImportExportsAContainerExpirationPolicyThatValidates(t *testing.T) {
	exit, stdout, stderr := runWithRunner(projectWithPolicy(livePolicy), "infra", "import", targetGroupProj)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
	}
	want := `  container_expiration_policy:
    enabled: true
    cadence: 7d
    keep_n: 10
    older_than: 30d
    name_regex: dev-.*
    name_regex_keep: v.*
  pipeline_schedules:`
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout missing\n%s\ngot\n%s", want, stdout)
	}

	path := writeManifest(t, t.TempDir(), "a.yaml", stdout)
	if exit, _, stderr := runWithRunner(&fakeInfraGlab{}, "infra", "validate", path); exit != 0 {
		t.Errorf("validate exit = %d, want 0\n%s", exit, stderr)
	}
}

func TestInfraImportReportsAnEnabledPolicyWithoutANameRegexAsLeftOut(t *testing.T) {
	runner := projectWithPolicy(`{"cadence":"1d","enabled":true,"keep_n":10,"older_than":"30d",` +
		`"name_regex":null,"name_regex_keep":null}`)
	exit, stdout, stderr := runWithRunner(runner, "infra", "import", targetGroupProj)
	if exit != 1 {
		t.Errorf("exit = %d, want 1 for a partial export", exit)
	}
	if !strings.Contains(stdout, "visibility: private") || strings.Contains(stdout, "container_expiration_policy") {
		t.Errorf("stdout should hold every setting but the policy\n%s", stdout)
	}
	want := "container_expiration_policy of group/proj is enabled without a name_regex"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}

	path := writeManifest(t, t.TempDir(), "a.yaml", stdout)
	if exit, _, stderr := runWithRunner(&fakeInfraGlab{}, "infra", "validate", path); exit != 0 {
		t.Errorf("validate exit = %d, want 0\n%s", exit, stderr)
	}
}

func policyManifest(block string) string {
	return `apiVersion: nyctereutes/v1
kind: Repository
metadata:
  name: proj
  owner: group
spec:
  visibility: private
` + block
}

const unlimitedPolicyBlock = `  container_expiration_policy:
    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: dev-.*
`

func TestInfraPlanShowsContainerExpirationPolicyDrift(t *testing.T) {
	path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(unlimitedPolicyBlock))
	exit, stdout, stderr := runWithRunner(projectWithPolicy(livePolicy), "infra", "plan", path)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
	}
	want := `group/proj
  ~ container_expiration_policy.keep_n: 10 → 0
  ~ container_expiration_policy.older_than: 30d → 0d
`
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
}

func projectToWrite(live string) *fakeApplyGlab {
	return &fakeApplyGlab{
		projects: projectWithPolicy(live).projects,
		branches: map[string]string{},
	}
}

func TestInfraApplyWritesAContainerExpirationPolicyInOneRequest(t *testing.T) {
	path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(unlimitedPolicyBlock))
	runner := projectToWrite(livePolicy)
	exit, _, stderr := runInfraApply("", runner, "infra", "apply", "--auto-approve", path)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
	}
	wantCall := "api projects/group%2Fproj --method PUT --header Content-Type: application/json --input -"
	if len(runner.writes) != 1 || runner.writes[0] != wantCall {
		t.Fatalf("writes = %q, want only %q", runner.writes, wantCall)
	}
	wantBody := `{"container_expiration_policy_attributes":{"keep_n":null,"older_than":null}}`
	if runner.writeBody[0] != wantBody {
		t.Errorf("body = %s, want %s", runner.writeBody[0], wantBody)
	}
}

func TestInfraApplyContinuesPastAFailedContainerExpirationPolicyWrite(t *testing.T) {
	path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(`  container_expiration_policy:
    enabled: false
  protected_branches:
    - name: main
`))
	runner := &policyRejectingWriter{projectToWrite(livePolicy)}
	exit, _, stderr := runInfraApply("", runner, "infra", "apply", "--auto-approve", path)
	if exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	if want := "apply container_expiration_policy on group/proj"; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if len(runner.writes) != 1 || !strings.Contains(runner.writes[0], "protected_branches") {
		t.Errorf("writes = %q, want the protected branch still created", runner.writes)
	}
}

type policyRejectingWriter struct{ *fakeApplyGlab }

func (w *policyRejectingWriter) RunWithStdin(ctx context.Context, body []byte, args ...string) ([]byte, error) {
	if strings.Contains(string(body), "container_expiration_policy") {
		return nil, errFetch500
	}
	return w.fakeApplyGlab.RunWithStdin(ctx, body, args...)
}
