package manifest

import (
	"strings"
	"testing"
)

func policyDoc(block string) []byte {
	return []byte(validDoc + "  container_expiration_policy:\n" + block)
}

func TestParseAcceptsContainerExpirationPolicy(t *testing.T) {
	cases := []struct{ name, block string }{
		{"every key", `    enabled: true
    cadence: 7d
    keep_n: 10
    older_than: 30d
    name_regex: .*
    name_regex_keep: v.*
`},
		{"no count and no age limit", `    enabled: true
    keep_n: 0
    older_than: 0d
    name_regex: .*
`},
		{"disabled", "    enabled: false\n"},
		{"disabled beside a null", "    enabled: false\n    keep_n: null\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, errs := Parse(policyDoc(testCase.block)); len(errs) > 0 {
				t.Errorf("errs = %v, want none", errs)
			}
		})
	}
}

type policyRejection struct{ name, block, want string }

func assertPolicyRejections(t *testing.T, cases []policyRejection) {
	t.Helper()
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, errs := Parse(policyDoc(testCase.block))
			if len(errs) != 1 {
				t.Fatalf("errs = %v, want one", errs)
			}
			if !strings.Contains(errs[0].Error(), testCase.want) {
				t.Errorf("error %q does not mention %q", errs[0], testCase.want)
			}
		})
	}
}

func TestParseRejectsAnIncompleteContainerExpirationPolicy(t *testing.T) {
	assertPolicyRejections(t, []policyRejection{
		{
			"without enabled",
			"    keep_n: 10\n",
			"spec.container_expiration_policy.enabled",
		},
		{
			"enabled without keep_n",
			"    enabled: true\n    older_than: 30d\n    name_regex: .*\n",
			"spec.container_expiration_policy.keep_n",
		},
		{
			"enabled with a null keep_n",
			"    enabled: true\n    keep_n: null\n    older_than: 30d\n    name_regex: .*\n",
			"spec.container_expiration_policy.keep_n",
		},
		{
			"enabled without older_than",
			"    enabled: true\n    keep_n: 10\n    name_regex: .*\n",
			"spec.container_expiration_policy.older_than",
		},
		{
			"enabled without name_regex",
			"    enabled: true\n    keep_n: 10\n    older_than: 30d\n",
			"spec.container_expiration_policy.name_regex",
		},
		{
			"enabled with an empty name_regex",
			"    enabled: true\n    keep_n: 10\n    older_than: 30d\n    name_regex: \"\"\n",
			"spec.container_expiration_policy.name_regex",
		},
	})
}

func TestParseRejectsADisabledContainerExpirationPolicyHoldingAnotherKey(t *testing.T) {
	assertPolicyRejections(t, []policyRejection{
		{
			"disabled beside cadence",
			"    enabled: false\n    cadence: 7d\n",
			"spec.container_expiration_policy.cadence",
		},
		{
			"disabled beside keep_n",
			"    enabled: false\n    keep_n: 0\n",
			"spec.container_expiration_policy.keep_n",
		},
		{
			"disabled beside older_than",
			"    enabled: false\n    older_than: 30d\n",
			"spec.container_expiration_policy.older_than",
		},
		{
			"disabled beside name_regex",
			"    enabled: false\n    name_regex: .*\n",
			"spec.container_expiration_policy.name_regex",
		},
		{
			"disabled beside name_regex_keep",
			"    enabled: false\n    name_regex_keep: v.*\n",
			"spec.container_expiration_policy.name_regex_keep",
		},
	})
}

func TestParseRejectsAContainerExpirationPolicyValueGitLabDoesNotAccept(t *testing.T) {
	assertPolicyRejections(t, []policyRejection{
		{
			"unknown cadence",
			"    enabled: true\n    cadence: 2d\n",
			"1d, 7d, 14d, 1month, 3month",
		},
		{
			"unknown keep_n",
			"    enabled: true\n    keep_n: 3\n",
			"0, 1, 5, 10, 25, 50, 100",
		},
		{
			"fractional keep_n",
			"    enabled: true\n    keep_n: 0.9\n",
			"keep_n 0.9 must be one of: 0, 1, 5, 10, 25, 50, 100",
		},
		{
			"quoted keep_n",
			"    enabled: true\n    keep_n: \"10\"\n",
			"keep_n 10 must be one of: 0, 1, 5, 10, 25, 50, 100",
		},
		{
			"unknown older_than",
			"    enabled: true\n    older_than: 2d\n",
			"0d, 1d, 3d, 7d, 14d, 30d, 60d, 90d, 180d, 365d, 730d, 1095d",
		},
	})
}
