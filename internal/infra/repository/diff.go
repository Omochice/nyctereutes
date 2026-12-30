package repository

import (
	"fmt"
	"strings"

	"github.com/Omochice/nyctereutes/internal/infra/manifest"
)

// The kind of drift a [Change] records.
type ChangeType string

const (
	// Marks a project the manifest declares but GitLab does not have.
	ChangeCreate ChangeType = "create"
	// Marks a field whose live value differs from the declared one.
	ChangeUpdate ChangeType = "update"
	// Marks a live child resource no declaration names. A project is never
	// deleted: one a manifest does not name is one it says nothing about.
	ChangeDelete ChangeType = "delete"
)

// Field names shared with the manifest struct tags, kept as constants so the
// scattered copies cannot drift apart.
const (
	fieldDescription                = "description"
	fieldVisibility                 = "visibility"
	fieldArchived                   = "archived"
	fieldCICatalog                  = "ci_catalog"
	fieldTopics                     = "topics"
	fieldRepository                 = "repository"
	fieldRequestAccessEnabled       = "request_access_enabled"
	fieldEnforceAuthChecksOnUploads = "enforce_auth_checks_on_uploads"
	fieldDefaultBranch              = "default_branch"
	fieldMergeMethod                = "merge_method"
	fieldAutomaticRebaseEnabled     = "automatic_rebase_enabled"

	fieldResolveOutdatedDiffDiscussions  = "resolve_outdated_diff_discussions"
	fieldPrintingMergeRequestLinkEnabled = "printing_merge_request_link_enabled"
	fieldRemoveSourceBranchAfterMerge    = "remove_source_branch_after_merge"
	fieldSquashOption                    = "squash_option"

	fieldOnlyAllowMergeIfPipelineSucceeds          = "only_allow_merge_if_pipeline_succeeds"
	fieldAllowMergeOnSkippedPipeline               = "allow_merge_on_skipped_pipeline"
	fieldOnlyAllowMergeIfAllDiscussionsAreResolved = "only_allow_merge_if_all_discussions_are_resolved"

	fieldSuggestionCommitMessage = "suggestion_commit_message"
	fieldMergeCommitTemplate     = "merge_commit_template"
	fieldSquashCommitTemplate    = "squash_commit_template"
	fieldMRDefaultTitleTemplate  = "mr_default_title_template"
	fieldMergeRequestsTemplate   = "merge_requests_template"
)

// One planned difference between a declared manifest and the live project: a
// whole project to create, or one field to update.
type Change struct {
	Type     ChangeType
	Name     string
	Field    string
	OldValue any
	NewValue any

	// The pipeline schedule a [fieldPipelineSchedules] change acts on, nil for
	// every other field. Typed rather than held in OldValue and NewValue, which
	// would make both the plan line and the write assert for it.
	Schedule *ScheduleChange
	// The protected branch a [fieldProtectedBranches] change acts on, typed for the same reason.
	ProtectedBranch  *ProtectedBranchChange
	ExpirationPolicy *ExpirationPolicyChange
}

// One line of a [Change] as a plan prints it.
type Line struct {
	// The whole line, or only what leads the two values of a one-line update.
	Lead string
	// Nil unless the line is a one-line update.
	Transition *Transition
}

// The two values a one-line update moves between.
type Transition struct {
	Old string
	New string
}

// Renders the line as plain text.
func (l Line) String() string {
	if l.Transition == nil {
		return l.Lead
	}
	return fmt.Sprintf("%s %s → %s", l.Lead, l.Transition.Old, l.Transition.New)
}

// Renders the change as plain text.
func (c Change) String() string {
	lines := c.Lines()
	texts := make([]string, len(lines))
	for index, line := range lines {
		texts[index] = line.String()
	}
	return strings.Join(texts, "\n")
}

// Renders the change as the lines a plan shows for it.
// The project header already carries the name, so neither a create nor an
// update line repeats it.
func (c Change) Lines() []Line {
	if c.Schedule != nil {
		return c.Schedule.lines(c.Type)
	}
	if c.ProtectedBranch != nil {
		return c.ProtectedBranch.lines(c.Type)
	}
	if c.ExpirationPolicy != nil {
		return c.ExpirationPolicy.lines()
	}
	switch c.Type {
	case ChangeCreate:
		return []Line{{Lead: "+ new repository"}}
	case ChangeUpdate:
		old := fmt.Sprintf("%v", c.OldValue)
		next := fmt.Sprintf("%v", c.NewValue)
		header := fmt.Sprintf("~ %s:", c.Field)
		// A single-line arrow buries a multi-line template's newlines, so such a
		// value is shown as a marked block instead.
		if strings.Contains(old, "\n") || strings.Contains(next, "\n") {
			lines := []Line{{Lead: header}}
			lines = append(lines, markLines(old, "-")...)
			return append(lines, markLines(next, "+")...)
		}
		return []Line{{Lead: header, Transition: &Transition{Old: old, New: next}}}
	case ChangeDelete:
		// Only a child resource is deleted, and one renders through its own type.
		return nil
	default:
		return nil
	}
}

// markLines prefixes every line of text with a diff marker, indented so the
// block sits under its field header. An empty line carries the bare marker.
func markLines(text, marker string) []Line {
	texts := strings.Split(text, "\n")
	lines := make([]Line, len(texts))
	for i, line := range texts {
		if line == "" {
			lines[i] = Line{Lead: "    " + marker}
		} else {
			lines[i] = Line{Lead: "    " + marker + " " + line}
		}
	}
	return lines
}

// Reports how the live project differs from the declared manifest: a create
// when GitLab lacks the project, otherwise one update per differing declared
// field.
func Diff(desired *manifest.Repository, current *CurrentState) []Change {
	name := desired.Metadata.FullPath()

	if current.IsNew {
		return []Change{{Type: ChangeCreate, Name: name, Field: fieldRepository, NewValue: name}}
	}

	var changes []Change
	spec := desired.Spec
	appendChanged(&changes, name, fieldDescription, spec.Description, string(current.Description))
	appendChanged(&changes, name, fieldVisibility, spec.Visibility, manifest.Visibility(current.Visibility))
	appendChanged(&changes, name, fieldArchived, spec.Archived, boolValue(current.Archived))
	// CatalogResource is a plain bool, not a reported pointer: the GraphQL read
	// always resolves it to true or false, so there is no "unreported" value to
	// fold to zero the way boolValue does for the REST booleans.
	appendChanged(&changes, name, fieldCICatalog, spec.CICatalog, current.CatalogResource)
	appendChanged(&changes, name, fieldRequestAccessEnabled,
		spec.RequestAccessEnabled, boolValue(current.RequestAccessEnabled))
	appendChanged(&changes, name, fieldEnforceAuthChecksOnUploads,
		spec.EnforceAuthChecksOnUploads, boolValue(current.EnforceAuthChecksOnUploads))
	appendChanged(&changes, name, fieldDefaultBranch, spec.DefaultBranch, string(current.DefaultBranch))
	diffMergeSettings(&changes, name, &spec, current)
	// A nil topics list is omitted and left as-is the way a nil pointer is for
	// the scalar fields; an explicit empty list clears the topics. Order
	// carries no meaning.
	if spec.Topics != nil && !sameStringSet(spec.Topics, current.Topics) {
		changes = append(changes, Change{
			Type: ChangeUpdate, Name: name, Field: fieldTopics,
			OldValue: current.Topics, NewValue: spec.Topics,
		})
	}
	// A nil features block manages no feature, so its access levels are left
	// as-is; a declared block still leaves its own nil fields untouched.
	if spec.Features != nil {
		diffFeatures(&changes, name, spec.Features, current)
	}
	changes = append(changes,
		diffExpirationPolicy(name, spec.ContainerExpirationPolicy, current.ContainerExpirationPolicy)...)
	// A nil declared list manages no schedule, the way a nil topics list does. A
	// nil live list was not read, and a plan says nothing about what it has not
	// seen; the command that made the read is what reports why.
	if spec.PipelineSchedules != nil && current.PipelineSchedules != nil {
		changes = append(changes, diffSchedules(name, spec.PipelineSchedules, current.PipelineSchedules)...)
	}
	if spec.ProtectedBranches != nil && current.ProtectedBranches != nil {
		changes = append(changes, diffProtectedBranches(name, spec.ProtectedBranches, *current.ProtectedBranches)...)
	}

	return changes
}

// Records drift for the settings of the project's merge requests settings page.
func diffMergeSettings(changes *[]Change, name string, spec *manifest.RepositorySpec, current *CurrentState) {
	appendChanged(changes, name, fieldMergeMethod, spec.MergeMethod, manifest.MergeMethod(current.MergeMethod))
	appendChanged(changes, name, fieldAutomaticRebaseEnabled,
		spec.AutomaticRebaseEnabled, boolValue(current.AutomaticRebaseEnabled))
	appendChanged(changes, name, fieldResolveOutdatedDiffDiscussions,
		spec.ResolveOutdatedDiffDiscussions, boolValue(current.ResolveOutdatedDiffDiscussions))
	appendChanged(changes, name, fieldPrintingMergeRequestLinkEnabled,
		spec.PrintingMergeRequestLinkEnabled, boolValue(current.PrintingMergeRequestLinkEnabled))
	appendChanged(changes, name, fieldRemoveSourceBranchAfterMerge,
		spec.RemoveSourceBranchAfterMerge, boolValue(current.RemoveSourceBranchAfterMerge))
	appendChanged(changes, name, fieldSquashOption, spec.SquashOption, manifest.SquashOption(current.SquashOption))
	appendChanged(changes, name, fieldOnlyAllowMergeIfPipelineSucceeds,
		spec.OnlyAllowMergeIfPipelineSucceeds, boolValue(current.OnlyAllowMergeIfPipelineSucceeds))
	appendChanged(changes, name, fieldAllowMergeOnSkippedPipeline,
		spec.AllowMergeOnSkippedPipeline, boolValue(current.AllowMergeOnSkippedPipeline))
	appendChanged(changes, name, fieldOnlyAllowMergeIfAllDiscussionsAreResolved,
		spec.OnlyAllowMergeIfAllDiscussionsAreResolved, boolValue(current.OnlyAllowMergeIfAllDiscussionsAreResolved))
	appendChanged(changes, name, fieldSuggestionCommitMessage,
		spec.SuggestionCommitMessage, textValue(current.SuggestionCommitMessage))
	appendChanged(changes, name, fieldMergeCommitTemplate,
		spec.MergeCommitTemplate, textValue(current.MergeCommitTemplate))
	appendChanged(changes, name, fieldSquashCommitTemplate,
		spec.SquashCommitTemplate, textValue(current.SquashCommitTemplate))
	appendChanged(changes, name, fieldMRDefaultTitleTemplate,
		spec.MRDefaultTitleTemplate, textValue(current.MRDefaultTitleTemplate))
	appendChanged(changes, name, fieldMergeRequestsTemplate,
		spec.MergeRequestsTemplate, textValue(current.MergeRequestsTemplate))
}

// Records drift for each declared per-feature access level, under a
// "features.<key>" field mirroring the manifest path.
func diffFeatures(changes *[]Change, name string, desired *manifest.RepositoryFeatures, current *CurrentState) {
	level := func(field string, want *manifest.AccessLevel, live reported) {
		appendChanged(changes, name, field, want, manifest.AccessLevel(live))
	}
	public := func(field string, want *manifest.PublicAccessLevel, live reported) {
		appendChanged(changes, name, field, want, manifest.PublicAccessLevel(live))
	}
	level("features.issues", desired.Issues, current.IssuesAccessLevel)
	level("features.repository", desired.Repository, current.RepositoryAccessLevel)
	level("features.merge_requests", desired.MergeRequests, current.MergeRequestsAccessLevel)
	level("features.forking", desired.Forking, current.ForkingAccessLevel)
	level("features.ci", desired.CICD, current.BuildsAccessLevel)
	level("features.container_registry", desired.ContainerRegistry, current.ContainerRegistryAccessLevel)
	level("features.analytics", desired.Analytics, current.AnalyticsAccessLevel)
	level("features.requirements", desired.Requirements, current.RequirementsAccessLevel)
	level("features.security_and_compliance", desired.SecurityAndCompliance, current.SecurityAndComplianceAccessLevel)
	level("features.wiki", desired.Wiki, current.WikiAccessLevel)
	level("features.snippets", desired.Snippets, current.SnippetsAccessLevel)
	public("features.package_registry", desired.PackageRegistry, current.PackageRegistryAccessLevel)
	level("features.model_experiments", desired.ModelExperiments, current.ModelExperimentsAccessLevel)
	level("features.model_registry", desired.ModelRegistry, current.ModelRegistryAccessLevel)
	public("features.pages", desired.Pages, current.PagesAccessLevel)
	level("features.monitor", desired.Monitor, current.MonitorAccessLevel)
	level("features.environments", desired.Environments, current.EnvironmentsAccessLevel)
	level("features.feature_flags", desired.FeatureFlags, current.FeatureFlagsAccessLevel)
	level("features.infrastructure", desired.Infrastructure, current.InfrastructureAccessLevel)
	level("features.releases", desired.Releases, current.ReleasesAccessLevel)
}

// A nil pointer is the live value GitLab did not report; it counts as the zero
// value so a manifest declaring that zero is not seen as drift.
func boolValue(b *bool) bool {
	return b != nil && *b
}

func textValue(t *freeText) string {
	if t == nil {
		return ""
	}
	return string(*t)
}

// Reports whether left and right hold the same elements ignoring order;
// repeats are significant.
func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	counts := make(map[string]int, len(left))
	for _, s := range left {
		counts[s]++
	}
	for _, s := range right {
		counts[s]--
		if counts[s] < 0 {
			return false
		}
	}
	return true
}

// Appends an update unless the manifest is silent about the field (desired is
// nil), in which case the live value is left as-is.
func appendChanged[Value comparable](changes *[]Change, name, field string, desired *Value, current Value) {
	if desired == nil || *desired == current {
		return
	}
	*changes = append(*changes, Change{
		Type: ChangeUpdate, Name: name, Field: field,
		OldValue: current, NewValue: *desired,
	})
}
