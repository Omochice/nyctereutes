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

const unlimitedLivePolicy = `{"cadence":"1d","enabled":true,"keep_n":null,"older_than":null,` +
	`"name_regex":".*","name_regex_keep":null,"next_run_at":null}`

const disabledLivePolicy = `{"cadence":"1d","enabled":false,"keep_n":10,"older_than":"90d",` +
	`"name_regex":".*","name_regex_keep":null,"next_run_at":null}`

func TestInfraImportExportsAContainerExpirationPolicyThatValidates(t *testing.T) {
	cases := []struct{ name, live, want string }{
		{"enabled", livePolicy, `  container_expiration_policy:
    enabled: true
    cadence: 7d
    keep_n: 10
    older_than: 30d
    name_regex: dev-.*
    name_regex_keep: v.*
  pipeline_schedules:`},
		{"null limits as zero", unlimitedLivePolicy, `  container_expiration_policy:
    enabled: true
    cadence: 1d
    keep_n: 0
    older_than: 0d
    name_regex: .*
  pipeline_schedules:`},
		{"disabled alone", disabledLivePolicy, `  container_expiration_policy:
    enabled: false
  pipeline_schedules:`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			exit, stdout, stderr := runWithRunner(projectWithPolicy(testCase.live), "infra", "import", targetGroupProj)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
			}
			if !strings.Contains(stdout, testCase.want) {
				t.Errorf("stdout missing\n%s\ngot\n%s", testCase.want, stdout)
			}

			path := writeManifest(t, t.TempDir(), "a.yaml", stdout)
			if exit, _, stderr := runWithRunner(&fakeInfraGlab{}, "infra", "validate", path); exit != 0 {
				t.Errorf("validate exit = %d, want 0\n%s", exit, stderr)
			}
		})
	}
}

func TestInfraImportOmitsAnUnreportedContainerExpirationPolicy(t *testing.T) {
	runner := importFake(map[string]string{targetGroupProj: projJSON})
	exit, stdout, _ := runWithRunner(runner, "infra", "import", targetGroupProj)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if strings.Contains(stdout, "container_expiration_policy") {
		t.Errorf("stdout declares a policy GitLab did not report\n%s", stdout)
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

func TestInfraPlanShowsEachContainerExpirationPolicyKeyThatDiffers(t *testing.T) {
	cases := []struct{ name, live, block, want string }{
		{"changed keys only", livePolicy, `  container_expiration_policy:
    enabled: true
    cadence: 7d
    keep_n: 0
    older_than: 0d
    name_regex: dev-.*
    name_regex_keep: release-.*
`, `group/proj
  ~ container_expiration_policy.keep_n: 10 → 0
  ~ container_expiration_policy.older_than: 30d → 0d
  ~ container_expiration_policy.name_regex_keep: v.* → release-.*
`},
		{"enabling", disabledLivePolicy, `  container_expiration_policy:
    enabled: true
    cadence: 7d
    keep_n: 10
    older_than: 90d
    name_regex: .*
    name_regex_keep: v.*
`, `group/proj
  ~ container_expiration_policy.enabled: false → true
  ~ container_expiration_policy.cadence: 1d → 7d
  ~ container_expiration_policy.name_regex_keep: (none) → v.*
`},
		{"disabling", livePolicy, `  container_expiration_policy:
    enabled: false
`, `group/proj
  ~ container_expiration_policy.enabled: true → false
`},
		{"every declared key against an unreported policy", "null", `  container_expiration_policy:
    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: .*
`, `group/proj
  ~ container_expiration_policy.enabled: false → true
  ~ container_expiration_policy.keep_n: (none) → 0
  ~ container_expiration_policy.older_than: (none) → 0d
  ~ container_expiration_policy.name_regex: (none) → .*
`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(testCase.block))
			exit, stdout, stderr := runWithRunner(projectWithPolicy(testCase.live), "infra", "plan", path)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
			}
			if stdout != testCase.want {
				t.Errorf("stdout =\n%s\nwant\n%s", stdout, testCase.want)
			}
		})
	}
}

func TestInfraPlanFindsNoContainerExpirationPolicyDrift(t *testing.T) {
	cases := []struct{ name, live, block string }{
		{"omitted block", livePolicy, ""},
		{"omitted cadence and name_regex_keep", livePolicy, `  container_expiration_policy:
    enabled: true
    keep_n: 10
    older_than: 30d
    name_regex: dev-.*
`},
		{"zero limits against null", unlimitedLivePolicy, `  container_expiration_policy:
    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: .*
`},
		{"disabled against leftover values", disabledLivePolicy, `  container_expiration_policy:
    enabled: false
`},
		{"disabled against an unreported policy", "null", `  container_expiration_policy:
    enabled: false
`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(testCase.block))
			_, stdout, stderr := runWithRunner(projectWithPolicy(testCase.live), "infra", "plan", path)
			if stdout != "No changes.\n" {
				t.Errorf("stdout = %q, want no changes\n%s", stdout, stderr)
			}
		})
	}
}

func projectToWrite(live string) *fakeApplyGlab {
	return &fakeApplyGlab{
		projects: projectWithPolicy(live).projects,
		branches: map[string]string{},
	}
}

func TestInfraApplyWritesTheChangedContainerExpirationPolicyKeysTogether(t *testing.T) {
	cases := []struct{ name, live, block, want string }{
		{"dropped limits as null", livePolicy, `  container_expiration_policy:
    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: dev-.*
    name_regex_keep: ""
`, `{"keep_n":null,"name_regex_keep":"","older_than":null}`},
		{"enabling", disabledLivePolicy, `  container_expiration_policy:
    enabled: true
    cadence: 7d
    keep_n: 25
    older_than: 14d
    name_regex: dev-.*
    name_regex_keep: v.*
`, `{"cadence":"7d","enabled":true,"keep_n":25,"name_regex":"dev-.*","name_regex_keep":"v.*","older_than":"14d"}`},
		{"disabling", livePolicy, `  container_expiration_policy:
    enabled: false
`, `{"enabled":false}`},
		{"no limits on an unreported policy", "null", `  container_expiration_policy:
    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: .*
`, `{"enabled":true,"keep_n":null,"name_regex":".*","older_than":null}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			path := writeManifest(t, t.TempDir(), "a.yaml", policyManifest(testCase.block))
			runner := projectToWrite(testCase.live)
			exit, _, stderr := runInfraApply("", runner, "infra", "apply", "--auto-approve", path)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
			}
			wantCall := "api projects/group%2Fproj --method PUT --header Content-Type: application/json --input -"
			if len(runner.writes) != 1 || runner.writes[0] != wantCall {
				t.Fatalf("writes = %q, want only %q", runner.writes, wantCall)
			}
			wantBody := `{"container_expiration_policy_attributes":` + testCase.want + `}`
			if runner.writeBody[0] != wantBody {
				t.Errorf("body = %s, want %s", runner.writeBody[0], wantBody)
			}
		})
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
