package infra_test

import (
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
