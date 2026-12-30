package manifest

import (
	"strings"
	"testing"

	goyaml "github.com/goccy/go-yaml"
)

const levelEnabled AccessLevel = "enabled"

// A document with every optional field set, so marshalling exercises the full
// key sequence.
func fullRepository() *Repository {
	return &Repository{
		APIVersion: APIVersion,
		Kind:       KindRepository,
		Metadata:   RepositoryMetadata{Name: "proj", Owner: "group"},
		Spec: RepositorySpec{
			Description:                      new("a tool"),
			Visibility:                       new(Visibility("private")),
			RequestAccessEnabled:             new(true),
			EnforceAuthChecksOnUploads:       new(true),
			Archived:                         new(true),
			CICatalog:                        new(true),
			Topics:                           []string{"go"},
			DefaultBranch:                    new("main"),
			MergeMethod:                      new(MergeMethod("ff")),
			AutomaticRebaseEnabled:           new(true),
			ResolveOutdatedDiffDiscussions:   new(true),
			PrintingMergeRequestLinkEnabled:  new(true),
			RemoveSourceBranchAfterMerge:     new(true),
			SquashOption:                     new(SquashOption("default_on")),
			OnlyAllowMergeIfPipelineSucceeds: new(true),
			AllowMergeOnSkippedPipeline:      new(true),
			OnlyAllowMergeIfAllDiscussionsAreResolved: new(true),
			SuggestionCommitMessage:                   new("%{title}"),
			MergeCommitTemplate:                       new("%{title}"),
			SquashCommitTemplate:                      new("%{title}"),
			MRDefaultTitleTemplate:                    new("%{title}"),
			MergeRequestsTemplate:                     new("%{title}"),
			Features:                                  fullFeatures(),
			PipelineSchedules: []PipelineSchedule{{
				Description:  "nightly",
				Ref:          "refs/heads/main",
				Cron:         "0 3 * * *",
				CronTimezone: "UTC",
				Active:       true,
			}},
			ProtectedBranches: []ProtectedBranch{{
				Name:             "main",
				PushAccessLevel:  "maintainer",
				MergeAccessLevel: "maintainer",
			}},
		},
	}
}

func fullFeatures() *RepositoryFeatures {
	return &RepositoryFeatures{
		Issues:                new(levelEnabled),
		Repository:            new(levelEnabled),
		MergeRequests:         new(levelEnabled),
		Forking:               new(levelEnabled),
		CICD:                  new(levelEnabled),
		ContainerRegistry:     new(levelEnabled),
		Analytics:             new(levelEnabled),
		Requirements:          new(levelEnabled),
		SecurityAndCompliance: new(levelEnabled),
		Wiki:                  new(levelEnabled),
		Snippets:              new(levelEnabled),
		PackageRegistry:       new(PublicAccessLevel(levelEnabled)),
		ModelExperiments:      new(levelEnabled),
		ModelRegistry:         new(levelEnabled),
		Pages:                 new(PublicAccessLevel(levelEnabled)),
		Monitor:               new(levelEnabled),
		Environments:          new(levelEnabled),
		FeatureFlags:          new(levelEnabled),
		Infrastructure:        new(levelEnabled),
		Releases:              new(levelEnabled),
	}
}

// The spec keys and the features keys in the GitLab settings-UI display order
// the schema promises to emit.
func settingsUIKeyOrder() []string {
	return []string{
		"description", "visibility", "request_access_enabled",
		"enforce_auth_checks_on_uploads", "archived", "ci_catalog", "topics", "default_branch",
		"merge_method",
		"automatic_rebase_enabled",
		"resolve_outdated_diff_discussions", "printing_merge_request_link_enabled",
		"remove_source_branch_after_merge", "squash_option",
		"only_allow_merge_if_pipeline_succeeds", "allow_merge_on_skipped_pipeline",
		"only_allow_merge_if_all_discussions_are_resolved",
		"suggestion_commit_message", "merge_commit_template", "squash_commit_template",
		"mr_default_title_template", "merge_requests_template",
		"features",
		"issues", "repository", "merge_requests", "forking", "ci",
		"container_registry", "analytics", "requirements", "security_and_compliance",
		"wiki", "snippets", "package_registry", "model_experiments", "model_registry",
		"pages", "monitor", "environments", "feature_flags", "infrastructure",
		"releases",
		"pipeline_schedules",
	}
}

// A protected branch's own attributes in declaration order.
// Pinned apart from the spec keys for the reason [scheduleKeyOrder] gives: "name" is also a metadata key.
func protectedBranchKeyOrder() []string {
	return []string{"name", "push_access_level", "merge_access_level", "allow_force_push"}
}

// A schedule's own attributes in declaration order. They are pinned separately
// because "description" names one key on the spec and another on a schedule, so
// a single flat list would scan for the same string at two nesting levels.
func scheduleKeyOrder() []string {
	return []string{"description", "ref", "cron", "cron_timezone", "active"}
}

// goyaml's literal emitter writes no indentation indicator, so a multiline
// value whose first line starts with whitespace produces unparseable YAML,
// and a newline-only value decodes back as empty. GitLab stores templates
// verbatim (length-validated only), so such values do reach Marshal, which
// must emit a decodable document that reproduces them.
func TestMarshalSurvivesValuesLiteralStyleCannotRepresent(t *testing.T) {
	cases := []struct{ name, value string }{
		{"leading_space_first_line", "  a\nb"},
		{"leading_tab_first_line", "\ta\nb"},
		{"blank_first_line", " \nb"},
		{"newline_only", "\n"},
	}
	for _, attr := range cases {
		t.Run(attr.name, func(t *testing.T) {
			doc := fullRepository()
			doc.Spec.MergeCommitTemplate = new(attr.value)

			out, err := Marshal(doc)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var back Repository
			if err := goyaml.Unmarshal(out, &back); err != nil {
				t.Fatalf("emitted yaml does not parse: %v\n%s", err, out)
			}
			if got := back.Spec.MergeCommitTemplate; got == nil || *got != attr.value {
				t.Errorf("template did not survive the round trip: got %v, want %q\n%s", got, attr.value, out)
			}
		})
	}
}

// A multiline value must be emitted as a literal block (|-), not as a quoted
// string with escape sequences, so templates in the manifest read the way
// they are written in the settings UI.
func TestMarshalEmitsMultilineValuesAsLiteralBlocks(t *testing.T) {
	doc := fullRepository()
	doc.Spec.MergeCommitTemplate = new("%{title}\n\n%{description}")

	out, err := Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(out), "merge_commit_template: |-\n") {
		t.Errorf("multiline template not emitted as a literal block\n%s", out)
	}
}

// The emitted key order is carried solely by the field declaration order of
// the schema structs, so a struct reorder would silently change the output
// without this pin.
func TestRepositoryMarshalsKeysInSettingsUIOrder(t *testing.T) {
	out, err := Marshal(fullRepository())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	section := string(out)
	for _, key := range settingsUIKeyOrder() {
		idx := strings.Index(section, key+":")
		if idx < 0 {
			t.Fatalf("%s missing or out of settings-UI order\n%s", key, out)
		}
		section = section[idx+len(key):]
	}

	// The scan below reads what follows pipeline_schedules, so an empty fixture
	// would let it run on into the spec keys and blame the wrong nesting level.
	if len(fullRepository().Spec.PipelineSchedules) == 0 {
		t.Fatal("the fixture must declare a pipeline schedule to pin a schedule's key order")
	}
	for _, key := range scheduleKeyOrder() {
		idx := strings.Index(section, key+":")
		if idx < 0 {
			t.Fatalf("schedule attribute %s missing or out of declaration order\n%s", key, out)
		}
		section = section[idx+len(key):]
	}

	// The branches follow the schedules.
	// Their scan continues from where the schedule attributes left off rather than restarting at the document.
	if len(fullRepository().Spec.ProtectedBranches) == 0 {
		t.Fatal("the fixture must declare a protected branch to pin a branch's key order")
	}
	for _, key := range append([]string{"protected_branches"}, protectedBranchKeyOrder()...) {
		idx := strings.Index(section, key+":")
		if idx < 0 {
			t.Fatalf("protected branch attribute %s missing or out of declaration order\n%s", key, out)
		}
		section = section[idx+len(key):]
	}
}
