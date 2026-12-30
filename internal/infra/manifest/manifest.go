// Package manifest defines the gh-infra YAML schema types that the infra
// commands read and emit.
package manifest

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	goyaml "github.com/goccy/go-yaml"
	"github.com/invopop/jsonschema"
)

// Signals that no supported YAML encoding decodes back to the document.
var errNotRoundTrippable = errors.New("manifest does not survive a yaml round trip")

// Signals an encoding that parses but decodes into a different document.
var errLossyEncoding = errors.New("decoded document differs from the source")

// Signals a manifest enum value outside its allowed set.
var errInvalidValue = errors.New("invalid value")

// Encodes a manifest document to YAML. Every emitter goes through this
// function so the document encoding style has a single owner; what precedes a
// document, the schema modeline and the stream separator, belongs to whoever
// assembles the stream. Multiline
// values become literal blocks, which requires the LF-normalized values the
// import produces: a literal block cannot carry a bare CR.
//
// Each encoding is verified by decoding it back, because goyaml can emit
// unparseable or lossy documents for representable values: literal blocks
// carry no indentation indicator, so a multiline value whose first line
// starts with whitespace does not parse, and a newline-only value decodes
// back as empty. The attempts run from prettiest to safest; JSON escaping
// represents every string.
func Marshal(doc *Repository) ([]byte, error) {
	doc = canonicalizeLists(doc)

	attempts := [][]goyaml.EncodeOption{
		{goyaml.UseLiteralStyleIfMultiline(true)},
		{},
		{goyaml.JSON()},
	}
	var lastErr error
	for _, opts := range attempts {
		out, err := goyaml.MarshalWithOptions(doc, opts...)
		if err != nil {
			return nil, fmt.Errorf("marshal manifest: %w", err)
		}
		if err := roundTrips(out, doc); err != nil {
			lastErr = err
			continue
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: %w", errNotRoundTrippable, lastErr)
}

// Puts a document into the form decoding it back would produce, so the
// round-trip comparison below is not tripped by a value the schema itself
// rewrites. Two rewrites exist: topics carries no omitempty, so nil and empty
// emit alike as [], and a bare ref decodes as a branch ref.
//
// The schedules are cloned because the struct copy above shares the caller's
// backing array, and canonicalizing a ref writes through it.
func canonicalizeLists(doc *Repository) *Repository {
	canonical := *doc
	if canonical.Spec.Topics == nil {
		canonical.Spec.Topics = []string{}
	}
	canonical.Spec.PipelineSchedules = slices.Clone(canonical.Spec.PipelineSchedules)
	for index := range canonical.Spec.PipelineSchedules {
		canonical.Spec.PipelineSchedules[index].Ref = canonicalRef(canonical.Spec.PipelineSchedules[index].Ref)
	}
	return &canonical
}

// Reports why out does not decode back into a document equal to doc, or nil
// when it does. The decode error must be preserved, not reduced to a bool: it
// is the only message that names the field and value that cannot round-trip
// (an enum value outside the schema, for example), so swallowing it would
// leave an import failure with no actionable cause.
func roundTrips(out []byte, doc *Repository) error {
	var back Repository
	if err := goyaml.Unmarshal(out, &back); err != nil {
		return fmt.Errorf("decode emitted yaml: %w", err)
	}
	if !reflect.DeepEqual(&back, doc) {
		return errLossyEncoding
	}
	return nil
}

const (
	// The schema version stamped on every manifest document. It is
	// nyctereutes-specific, not gh-infra's: the platform is GitLab and the fields
	// and value shapes differ, so the two formats are not interchangeable.
	APIVersion = "nyctereutes/v1"

	// KindRepository tags a document describing a single GitLab project.
	KindRepository = "Repository"
)

// The manifest keys that have to be spelled out rather than reached through a
// struct field: the required-field checks report them and the schema hooks name
// them, and a struct tag cannot name a constant. A key spelled alike on two
// types is one entry, because these name the key rather than the field.
const (
	fieldAPIVersion             = "apiVersion"
	fieldAutomaticRebaseEnabled = "automatic_rebase_enabled"
	fieldCICatalog              = "ci_catalog"
	fieldCron                   = "cron"
	fieldDescription            = "description"
	fieldKind                   = "kind"
	fieldMergeMethod            = "merge_method"
	fieldMRDefaultTitleTemplate = "mr_default_title_template"
	fieldName                   = "name"
	fieldRef                    = "ref"
)

// A single GitLab project's desired state as a manifest document. Only the
// header and the metadata are marked required for the generated schema; a
// document carrying no spec parses, so demanding one would reject a manifest
// the parser accepts.
type Repository struct {
	APIVersion string             `yaml:"apiVersion" jsonschema:"required"`
	Kind       string             `yaml:"kind" jsonschema:"required"`
	Metadata   RepositoryMetadata `yaml:"metadata" jsonschema:"required"`
	Spec       RepositorySpec     `yaml:"spec"`
}

// Identifies which GitLab project a [Repository] document targets.
type RepositoryMetadata struct {
	Name  string `yaml:"name" jsonschema:"required"`
	Owner string `yaml:"owner" jsonschema:"required"`
}

// Spells the project the way GitLab addresses it, so no caller has to join the two halves itself.
func (m RepositoryMetadata) FullPath() string {
	return m.Owner + "/" + m.Name
}

const (
	valueDisabled = "disabled"
	valueEnabled  = "enabled"
	valueInternal = "internal"
	valuePrivate  = "private"
	valuePublic   = "public"
)

// Who can see a GitLab project: "private", "internal" or "public".
type Visibility string

// Rejects values outside the visibility set at decode time.
func (visibility *Visibility) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, "visibility", visibility.allowedValues())
	if err != nil {
		return err
	}
	*visibility = Visibility(value)
	return nil
}

// Reports the visibilities to the schema generator, which cannot see through
// UnmarshalYAML.
func (visibility Visibility) JSONSchema() *jsonschema.Schema {
	return enumSchema(visibility.allowedValues())
}

func (*Visibility) allowedValues() []string {
	return []string{valuePrivate, valueInternal, valuePublic}
}

// How far a project feature is opened up: "disabled", "private" or "enabled".
type AccessLevel string

// Rejects values outside the access-level set at decode time; notably
// "public", which only the public-capable toggles accept.
func (level *AccessLevel) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, "access level", level.allowedValues())
	if err != nil {
		return err
	}
	*level = AccessLevel(value)
	return nil
}

// Reports the access levels to the schema generator, which cannot see through
// UnmarshalYAML.
func (level AccessLevel) JSONSchema() *jsonschema.Schema {
	return enumSchema(level.allowedValues())
}

func (*AccessLevel) allowedValues() []string {
	return []string{valueDisabled, valuePrivate, valueEnabled}
}

// An access level for the two toggles (pages, package_registry) that
// additionally accept "public", exposing the feature to everyone even on a
// private project. A separate type keeps "public" rejectable on the other
// feature fields.
type PublicAccessLevel string

// Rejects values outside the public-capable access-level set at decode time.
func (level *PublicAccessLevel) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, "access level", level.allowedValues())
	if err != nil {
		return err
	}
	*level = PublicAccessLevel(value)
	return nil
}

// Reports the public-capable access levels to the schema generator, which
// cannot see through UnmarshalYAML.
func (level PublicAccessLevel) JSONSchema() *jsonschema.Schema {
	return enumSchema(level.allowedValues())
}

func (*PublicAccessLevel) allowedValues() []string {
	return []string{valueDisabled, valuePrivate, valueEnabled, valuePublic}
}

const (
	valueMerge       = "merge"
	valueRebaseMerge = "rebase_merge"
	valueFastForward = "ff"
)

// How GitLab lands an accepted merge request on the target branch: "merge" (a
// merge commit), "rebase_merge" (a merge commit atop a rebased, semi-linear
// history) or "ff" (fast-forward, adding no merge commit).
type MergeMethod string

// Rejects values outside the merge-method set at decode time.
func (method *MergeMethod) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, "merge method", method.allowedValues())
	if err != nil {
		return err
	}
	*method = MergeMethod(value)
	return nil
}

// Reports the merge methods to the schema generator, which cannot see through
// UnmarshalYAML.
func (method MergeMethod) JSONSchema() *jsonschema.Schema {
	return enumSchema(method.allowedValues())
}

func (*MergeMethod) allowedValues() []string {
	return []string{valueMerge, valueRebaseMerge, valueFastForward}
}

// Reports whether automatic rebase before merge can take effect under the method.
func SupportsAutomaticRebase(method MergeMethod) bool {
	return method == valueRebaseMerge || method == valueFastForward
}

// Whether GitLab squashes a merge request's commits: "never", "always", or a
// choice left to each merge request that starts "default_on" or "default_off".
type SquashOption string

// Rejects values outside the squash-option set at decode time.
func (option *SquashOption) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, "squash option", option.allowedValues())
	if err != nil {
		return err
	}
	*option = SquashOption(value)
	return nil
}

// Reports the squash options to the schema generator, which cannot see through
// UnmarshalYAML.
func (option SquashOption) JSONSchema() *jsonschema.Schema {
	return enumSchema(option.allowedValues())
}

func (*SquashOption) allowedValues() []string {
	return []string{"never", "always", "default_on", "default_off"}
}

// Builds the schema of a manifest enum from its allowed values, so each enum
// type states its values once, in the method decoding already consults.
func enumSchema(allowed []string) *jsonschema.Schema {
	values := make([]any, 0, len(allowed))
	for _, value := range allowed {
		values = append(values, value)
	}
	return &jsonschema.Schema{Type: "string", Enum: values}
}

// Decodes a scalar enum value, rejecting anything outside allowed with an
// error that lists the allowed values, so a typo in a hand-edited manifest
// is self-explanatory.
func enumValue(data []byte, kind string, allowed []string) (string, error) {
	var value string
	if err := goyaml.Unmarshal(data, &value); err != nil {
		return "", fmt.Errorf("decode %s: %w", kind, err)
	}
	if !slices.Contains(allowed, value) {
		return "", fmt.Errorf("%w: %s %q must be one of: %s",
			errInvalidValue, kind, value, strings.Join(allowed, ", "))
	}
	return value, nil
}

// What a document declares about a GitLab project: its basic settings, then the
// child resources it owns. Pointer fields distinguish "unset" (omitted from
// YAML) from a zero value that is an intentional setting.
type RepositorySpec struct {
	Description *string     `yaml:"description,omitempty"`
	Visibility  *Visibility `yaml:"visibility,omitempty"`
	// Placed after visibility to match their spot in the settings UI.
	RequestAccessEnabled       *bool `yaml:"request_access_enabled,omitempty"`
	EnforceAuthChecksOnUploads *bool `yaml:"enforce_auth_checks_on_uploads,omitempty"`
	Archived                   *bool `yaml:"archived,omitempty"`
	// GitLab's CI/CD Catalog resource toggle, read as isCatalogResource and
	// written through the catalogResources GraphQL mutations rather than the
	// projects REST endpoint. GitLab refuses to publish a project to the catalog
	// without a description, a prerequisite validate enforces.
	CICatalog *bool `yaml:"ci_catalog,omitempty"`
	// No omitempty: an explicit empty topic list must survive export so the YAML
	// fully represents the project's current state. Plain rather than omitzero,
	// unlike the schedules below, because topics arrive on the same response as
	// the rest of the project: there is no reading of a project in which they
	// went unread, so the third state has nothing to describe.
	Topics        []string `yaml:"topics"`
	DefaultBranch *string  `yaml:"default_branch,omitempty"`
	// GitLab's merge_method, from Settings > Merge requests > Merge method:
	// whether an accepted MR lands as a merge commit, a semi-linear merge or a
	// fast-forward.
	MergeMethod                     *MergeMethod  `yaml:"merge_method,omitempty"`
	AutomaticRebaseEnabled          *bool         `yaml:"automatic_rebase_enabled,omitempty"`
	ResolveOutdatedDiffDiscussions  *bool         `yaml:"resolve_outdated_diff_discussions,omitempty"`
	PrintingMergeRequestLinkEnabled *bool         `yaml:"printing_merge_request_link_enabled,omitempty"`
	RemoveSourceBranchAfterMerge    *bool         `yaml:"remove_source_branch_after_merge,omitempty"`
	SquashOption                    *SquashOption `yaml:"squash_option,omitempty"`
	// Merge checks from Settings > Merge requests: an accepted MR is gated on a
	// green pipeline and on resolved threads. allow_merge_on_skipped_pipeline
	// relaxes the pipeline gate, treating a skipped pipeline as a success.
	OnlyAllowMergeIfPipelineSucceeds          *bool `yaml:"only_allow_merge_if_pipeline_succeeds,omitempty"`
	AllowMergeOnSkippedPipeline               *bool `yaml:"allow_merge_on_skipped_pipeline,omitempty"`
	OnlyAllowMergeIfAllDiscussionsAreResolved *bool `yaml:"only_allow_merge_if_all_discussions_are_resolved,omitempty"`
	// Commit message and MR description templates from Settings > Merge
	// requests; GitLab reports null for an unset template, hence pointers.
	SuggestionCommitMessage   *string                    `yaml:"suggestion_commit_message,omitempty"`
	MergeCommitTemplate       *string                    `yaml:"merge_commit_template,omitempty"`
	SquashCommitTemplate      *string                    `yaml:"squash_commit_template,omitempty"`
	MRDefaultTitleTemplate    *string                    `yaml:"mr_default_title_template,omitempty"`
	MergeRequestsTemplate     *string                    `yaml:"merge_requests_template,omitempty"`
	Features                  *RepositoryFeatures        `yaml:"features,omitempty"`
	ContainerExpirationPolicy *ContainerExpirationPolicy `yaml:"container_expiration_policy,omitempty"`
	// Placed after the project's own settings because a schedule is a child
	// resource rather than a setting. omitzero, not omitempty, so the three
	// states stay apart: nil says nothing about the live schedules, an empty
	// list declares that none should exist, and a populated one declares exactly
	// those. omitempty would drop the empty list as well, collapsing the first
	// two states into one and leaving a deletion as the only thing silence could
	// mean.
	PipelineSchedules []PipelineSchedule `yaml:"pipeline_schedules,omitzero"`
	ProtectedBranches []ProtectedBranch  `yaml:"protected_branches,omitzero"`
}

// The per-feature access levels of a GitLab project; an unset feature is
// omitted. Fields follow the settings-UI display order rather than the API's,
// so the emitted YAML reads like the settings page.
type RepositoryFeatures struct {
	Issues        *AccessLevel `yaml:"issues,omitempty"`
	Repository    *AccessLevel `yaml:"repository,omitempty"`
	MergeRequests *AccessLevel `yaml:"merge_requests,omitempty"`
	Forking       *AccessLevel `yaml:"forking,omitempty"`
	// GitLab's builds_access_level, exposed under the friendlier "ci" key.
	CICD                  *AccessLevel       `yaml:"ci,omitempty"`
	ContainerRegistry     *AccessLevel       `yaml:"container_registry,omitempty"`
	Analytics             *AccessLevel       `yaml:"analytics,omitempty"`
	Requirements          *AccessLevel       `yaml:"requirements,omitempty"`
	SecurityAndCompliance *AccessLevel       `yaml:"security_and_compliance,omitempty"`
	Wiki                  *AccessLevel       `yaml:"wiki,omitempty"`
	Snippets              *AccessLevel       `yaml:"snippets,omitempty"`
	PackageRegistry       *PublicAccessLevel `yaml:"package_registry,omitempty"`
	ModelExperiments      *AccessLevel       `yaml:"model_experiments,omitempty"`
	ModelRegistry         *AccessLevel       `yaml:"model_registry,omitempty"`
	Pages                 *PublicAccessLevel `yaml:"pages,omitempty"`
	Monitor               *AccessLevel       `yaml:"monitor,omitempty"`
	Environments          *AccessLevel       `yaml:"environments,omitempty"`
	FeatureFlags          *AccessLevel       `yaml:"feature_flags,omitempty"`
	Infrastructure        *AccessLevel       `yaml:"infrastructure,omitempty"`
	Releases              *AccessLevel       `yaml:"releases,omitempty"`
}
