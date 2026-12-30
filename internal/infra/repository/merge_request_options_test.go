package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Omochice/nyctereutes/internal/infra/manifest"
)

func mergeRequestOptions() []string {
	return []string{
		"resolve_outdated_diff_discussions",
		"printing_merge_request_link_enabled",
		"remove_source_branch_after_merge",
	}
}

func TestFetchRepositoryMapsMergeRequestOptions(t *testing.T) {
	for _, enabled := range mergeRequestOptions() {
		t.Run(enabled, func(t *testing.T) {
			attrs := make([]string, 0, 1+len(mergeRequestOptions()))
			attrs = append(attrs, `"visibility":"private"`)
			for _, option := range mergeRequestOptions() {
				attrs = append(attrs, fmt.Sprintf("%q:%t", option, option == enabled))
			}
			out, spec := exportSpec(t, "{"+strings.Join(attrs, ",")+"}")
			for _, option := range mergeRequestOptions() {
				if got := spec[option]; got != (option == enabled) {
					t.Errorf("spec.%s = %v, want %t\n%s", option, got, option == enabled, out)
				}
			}
		})
	}
}

func TestMergeRequestOptionDriftIsPlannedAndWritten(t *testing.T) {
	enabled, disabled := true, false
	cases := []struct {
		name  string
		spec  manifest.RepositorySpec
		state rawProject
	}{
		{
			name:  "resolve_outdated_diff_discussions",
			spec:  manifest.RepositorySpec{ResolveOutdatedDiffDiscussions: &disabled},
			state: rawProject{ResolveOutdatedDiffDiscussions: &enabled},
		},
		{
			name:  "printing_merge_request_link_enabled",
			spec:  manifest.RepositorySpec{PrintingMergeRequestLinkEnabled: &disabled},
			state: rawProject{PrintingMergeRequestLinkEnabled: &enabled},
		},
		{
			name:  "remove_source_branch_after_merge",
			spec:  manifest.RepositorySpec{RemoveSourceBranchAfterMerge: &disabled},
			state: rawProject{RemoveSourceBranchAfterMerge: &enabled},
		},
	}
	for _, attr := range cases {
		t.Run(attr.name, func(t *testing.T) {
			desired := &manifest.Repository{
				Metadata: manifest.RepositoryMetadata{Owner: "group", Name: "proj"},
				Spec:     attr.spec,
			}
			changes := Diff(desired, &CurrentState{rawProject: attr.state})
			if len(changes) != 1 || changes[0].Field != attr.name {
				t.Fatalf("changes = %+v, want one %s update", changes, attr.name)
			}

			writer := &recordingWriter{}
			results := NewApplier(writer).Apply(context.Background(), changes)
			if len(results) != 1 || results[0].Err != nil {
				t.Fatalf("results = %+v, want one successful result", results)
			}
			want := "api projects/group%2Fproj --method PUT -f " + attr.name + "=false"
			if got := strings.Join(writer.calls[0].args, " "); got != want {
				t.Errorf("glab args = %q, want %q", got, want)
			}
		})
	}
}
