package repository

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/Omochice/nyctereutes/internal/infra/manifest"
)

const (
	limitedPolicy = `{"cadence":"7d","enabled":true,"keep_n":10,"older_than":"30d",` +
		`"name_regex":"dev-.*","name_regex_keep":"v.*"}`
	unlimitedPolicy = `{"cadence":"1d","enabled":true,"keep_n":null,"older_than":null,` +
		`"name_regex":".*","name_regex_keep":null}`
	disabledPolicy = `{"cadence":"1d","enabled":false,"keep_n":10,"older_than":"90d",` +
		`"name_regex":".*","name_regex_keep":null}`
	namelessPolicy = `{"cadence":"1d","enabled":true,"keep_n":10,"older_than":"30d",` +
		`"name_regex":null,"name_regex_keep":null}`
	unreportedPolicy = `null`
)

func stateWithPolicy(t *testing.T, policy string) *CurrentState {
	t.Helper()
	state, err := parseProject([]byte(`{"container_expiration_policy":` + policy + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func enabledPolicy(
	keep manifest.PolicyKeepN, age manifest.PolicyAge, regex string,
) *manifest.ContainerExpirationPolicy {
	return &manifest.ContainerExpirationPolicy{
		Enabled: new(true), KeepN: &keep, OlderThan: &age, NameRegex: &regex,
	}
}

func withOptionalKeys(
	policy *manifest.ContainerExpirationPolicy, cadence manifest.PolicyCadence, regexKeep string,
) *manifest.ContainerExpirationPolicy {
	policy.Cadence, policy.NameRegexKeep = &cadence, &regexKeep
	return policy
}

func withCadence(
	policy *manifest.ContainerExpirationPolicy, cadence manifest.PolicyCadence,
) *manifest.ContainerExpirationPolicy {
	policy.Cadence = &cadence
	return policy
}

func TestToManifestExportsAContainerExpirationPolicy(t *testing.T) {
	cases := []struct {
		name, live string
		want       *manifest.ContainerExpirationPolicy
	}{
		{"every key", limitedPolicy, withOptionalKeys(enabledPolicy(10, "30d", "dev-.*"), "7d", "v.*")},
		{"null limits as zero", unlimitedPolicy, withCadence(enabledPolicy(0, "0d", ".*"), "1d")},
		{"disabled alone", disabledPolicy, &manifest.ContainerExpirationPolicy{Enabled: new(false)}},
		{"unreported", unreportedPolicy, nil},
		{"enabled without a name_regex", namelessPolicy, nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := ToManifest(stateWithPolicy(t, testCase.live)).Spec.ContainerExpirationPolicy
			if !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("policy = %+v, want %+v", got, testCase.want)
			}
		})
	}
}

func TestExpirationPolicyLacksNameRegexOnlyWhenEnabledWithoutOne(t *testing.T) {
	for live, want := range map[string]bool{
		namelessPolicy:      true,
		limitedPolicy:       false,
		unreportedPolicy:    false,
		`{"enabled":false}`: false,
	} {
		if got := stateWithPolicy(t, live).ExpirationPolicyLacksNameRegex(); got != want {
			t.Errorf("%s: got %v, want %v", live, got, want)
		}
	}
}

func policyChanges(t *testing.T, desired *manifest.ContainerExpirationPolicy, live string) []Change {
	t.Helper()
	return Diff(&manifest.Repository{
		Metadata: manifest.RepositoryMetadata{Owner: ownerGroup, Name: nameProj},
		Spec:     manifest.RepositorySpec{ContainerExpirationPolicy: desired},
	}, stateWithPolicy(t, live))
}

type policyDrift struct {
	name, live string
	desired    *manifest.ContainerExpirationPolicy
	wantLines  []string
	wantBody   string
}

func policyDrifts() []policyDrift {
	return []policyDrift{
		{
			"dropped limits", limitedPolicy,
			withOptionalKeys(enabledPolicy(0, "0d", "dev-.*"), "7d", ""),
			[]string{"keep_n: 10 → 0", "older_than: 30d → 0d", "name_regex_keep: v.* → (none)"},
			`{"keep_n":null,"name_regex_keep":"","older_than":null}`,
		},
		{
			"enabling", disabledPolicy,
			withOptionalKeys(enabledPolicy(25, "90d", ".*"), "7d", "v.*"),
			[]string{
				"enabled: false → true", "cadence: 1d → 7d", "keep_n: 10 → 25", "name_regex_keep: (none) → v.*",
			},
			`{"cadence":"7d","enabled":true,"keep_n":25,"name_regex_keep":"v.*"}`,
		},
		{
			"disabling", limitedPolicy,
			&manifest.ContainerExpirationPolicy{Enabled: new(false)},
			[]string{"enabled: true → false"},
			`{"enabled":false}`,
		},
		{
			"no limits on an unreported policy", unreportedPolicy,
			enabledPolicy(0, "0d", ".*"),
			[]string{
				"enabled: false → true", "keep_n: (none) → 0", "older_than: (none) → 0d", "name_regex: (none) → .*",
			},
			`{"enabled":true,"keep_n":null,"name_regex":".*","older_than":null}`,
		},
	}
}

func TestDiffListsEachContainerExpirationPolicyKeyThatDiffers(t *testing.T) {
	for _, testCase := range policyDrifts() {
		t.Run(testCase.name, func(t *testing.T) {
			changes := policyChanges(t, testCase.desired, testCase.live)
			if len(changes) != 1 {
				t.Fatalf("changes = %+v, want one", changes)
			}
			lines := changes[0].Lines()
			got := make([]string, len(lines))
			for index, line := range lines {
				got[index] = line.Lead + " " + line.Transition.Old + " → " + line.Transition.New
			}
			want := make([]string, len(testCase.wantLines))
			for index, line := range testCase.wantLines {
				want[index] = "~ container_expiration_policy." + line
			}
			if !slices.Equal(got, want) {
				t.Errorf("lines = %q, want %q", got, want)
			}
		})
	}
}

func TestApplyPutsTheChangedContainerExpirationPolicyKeysTogether(t *testing.T) {
	for _, testCase := range policyDrifts() {
		t.Run(testCase.name, func(t *testing.T) {
			writer := &recordingWriter{}
			changes := policyChanges(t, testCase.desired, testCase.live)
			results := NewApplier(writer).Apply(context.Background(), changes)
			if len(results) != 1 || results[0].Err != nil || len(writer.calls) != 1 {
				t.Fatalf("results = %+v, calls = %d, want one successful call", results, len(writer.calls))
			}
			want := `{"container_expiration_policy_attributes":` + testCase.wantBody + `}`
			if got := string(writer.calls[0].stdin); got != want {
				t.Errorf("body = %s, want %s", got, want)
			}
		})
	}
}

func TestDiffFindsNoContainerExpirationPolicyDrift(t *testing.T) {
	disabled := &manifest.ContainerExpirationPolicy{Enabled: new(false)}
	cases := []struct {
		name, live string
		desired    *manifest.ContainerExpirationPolicy
	}{
		{"omitted block", limitedPolicy, nil},
		{"omitted cadence and name_regex_keep", limitedPolicy, enabledPolicy(10, "30d", "dev-.*")},
		{"zero limits against null", unlimitedPolicy, enabledPolicy(0, "0d", ".*")},
		{"disabled against leftover values", disabledPolicy, disabled},
		{"disabled against an unreported policy", unreportedPolicy, disabled},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if changes := policyChanges(t, testCase.desired, testCase.live); len(changes) != 0 {
				t.Errorf("changes = %+v, want none", changes)
			}
		})
	}
}
