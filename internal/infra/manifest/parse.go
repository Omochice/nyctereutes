package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	goyaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/parser"
	"github.com/invopop/jsonschema"
)

var (
	// Signals a document whose kind this schema does not define.
	errUnknownKind = errors.New("unknown kind")
	// Signals a document written for a schema version this binary does not read.
	errUnsupportedAPIVersion = errors.New("unsupported apiVersion")
	// Signals a field the schema requires but the document leaves empty.
	errRequiredField = errors.New("required field is missing")
	// Signals a declared field that another declared field leaves without effect.
	errIneffectiveField = errors.New("field has no effect")
	// Signals an in-line "--- content" marker, which this parser does not accept.
	errInlineDocument = errors.New("unsupported inline document after ---")
	// Reports a document holding nothing but comments or whitespace; the
	// caller skips it the way it skips a blank one.
	errBlankDocument = errors.New("blank document")
)

// Parses a YAML stream of "---"-separated manifest documents against the
// schema, continuing past a broken document so one mistake does not hide the
// rest. Returned errors carry the 1-based document position; the returned
// documents are the ones that validated.
//
// The stream is split here rather than handed to goyaml whole: goyaml
// v1.19.2 silently drops every document after a consecutive-separator empty
// document (in both the parser and decoder APIs), and a validator must never
// lose sight of a document. Each fragment is then parsed on its own, so a
// syntax error is also confined to its document.
func Parse(data []byte) ([]*Repository, []error) {
	// A leading UTF-8 BOM (written by some Windows editors, permitted at
	// stream start by the YAML spec) would otherwise glue itself onto the
	// first key and surface as a baffling unsupported-apiVersion error.
	data = bytes.TrimPrefix(data, []byte("\ufeff"))

	var repos []*Repository
	var errs []error
	for _, frag := range splitStream(data) {
		repo, err := parseDocument(frag)
		if errors.Is(err, errBlankDocument) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("document %d: %w", frag.number, err))
			continue
		}
		repos = append(repos, repo)
	}
	return repos, errs
}

// One "---"-delimited chunk of a stream: its content, its 1-based document
// position, and the file line its content starts on.
type documentFragment struct {
	body      []byte
	number    int
	startLine int
}

// Splits a stream on "---" separator lines (see isSeparator). A line that
// merely starts with dashes ("----", "--- inline") belongs to its document
// and is judged by the YAML parser. The chunk before the first separator is special: when blank, the
// marker is the first document's own opening and no document exists there,
// while a later blank chunk is a real (empty) document that keeps its
// position in the numbering.
func splitStream(data []byte) []documentFragment {
	var fragments []documentFragment
	var current [][]byte
	currentStart := 1
	number := 0
	leading := true

	flush := func(nextStart int) {
		body := bytes.Join(current, []byte("\n"))
		blank := len(bytes.TrimSpace(body)) == 0
		if !leading || !blank {
			number++
			if !blank {
				fragments = append(fragments, documentFragment{body: body, number: number, startLine: currentStart})
			}
		}
		leading = false
		current = nil
		currentStart = nextStart
	}

	for index, line := range bytes.Split(data, []byte("\n")) {
		if isSeparator(line) {
			separatorLine := index + 1
			flush(separatorLine + 1)
			continue
		}
		current = append(current, line)
	}
	flush(0)
	return fragments
}

// Reports whether line is a document separator: the "---" marker alone or
// followed only by a comment. YAML permits a comment on the marker line, and
// treating it as content would leave two documents in one fragment and
// surface a misleading inline-document error.
func isSeparator(line []byte) bool {
	rest, found := bytes.CutPrefix(bytes.TrimRight(line, " \t\r"), []byte("---"))
	if !found {
		return false
	}
	if len(rest) == 0 {
		return true
	}
	// A comment needs whitespace after the marker; "----" or "---#x" is a
	// plain scalar and stays with its document.
	if rest[0] != ' ' && rest[0] != '\t' {
		return false
	}
	return bytes.HasPrefix(bytes.TrimLeft(rest, " \t"), []byte("#"))
}

// Validates one document. The fragment is padded with newlines up to its
// position in the file before parsing, so every goyaml error annotation
// points at the line the user sees in their editor, not at a
// fragment-relative one. The kind and apiVersion are probed leniently first,
// so a foreign document is reported as such instead of as a pile of
// unknown-field errors; only then does the full schema decode strictly.
func parseDocument(frag documentFragment) (*Repository, error) {
	padded := make([]byte, 0, frag.startLine-1+len(frag.body))
	padded = append(padded, bytes.Repeat([]byte("\n"), frag.startLine-1)...)
	padded = append(padded, frag.body...)

	file, err := parser.ParseBytes(padded, 0)
	if err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	if len(file.Docs) > 1 {
		return nil, errInlineDocument
	}
	if len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return nil, errBlankDocument
	}
	body := file.Docs[0].Body

	var probe struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
	}
	if err := goyaml.NodeToValue(body, &probe); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	if probe.Kind != KindRepository {
		return nil, fmt.Errorf("%w %q", errUnknownKind, probe.Kind)
	}
	if probe.APIVersion != APIVersion {
		return nil, fmt.Errorf("%w %q", errUnsupportedAPIVersion, probe.APIVersion)
	}

	var repo Repository
	if err := goyaml.NodeToValue(body, &repo, goyaml.DisallowUnknownField()); err != nil {
		return nil, fmt.Errorf("parse %s: %w", KindRepository, err)
	}
	if err := repo.validate(); err != nil {
		return nil, err
	}
	return &repo, nil
}

// The checks the schema types cannot express themselves.
// Metadata must address a GitLab project and the catalog needs a description.
// Automatic rebase needs a merge method it applies to.
// The default title template must fit on one line.
// A container expiration policy may hold only the keys its enabled value allows.
// The child resources must be individually valid and distinctly identified.
func (repo *Repository) validate() error {
	if repo.Metadata.Name == "" {
		return fmt.Errorf("%w: metadata.name", errRequiredField)
	}
	if repo.Metadata.Owner == "" {
		return fmt.Errorf("%w: metadata.owner", errRequiredField)
	}
	// GitLab rejects publishing a project to the CI/CD Catalog without a
	// description, so a manifest that asks for the catalog while leaving the
	// description empty could never apply; catching it here turns a remote
	// rejection into a local validation error.
	if repo.Spec.CICatalog != nil && *repo.Spec.CICatalog {
		if repo.Spec.Description == nil || *repo.Spec.Description == "" {
			return fmt.Errorf("%w: spec.description is required when spec.ci_catalog is true", errRequiredField)
		}
	}
	if err := validateMergeSettings(&repo.Spec); err != nil {
		return err
	}
	if err := repo.Spec.ContainerExpirationPolicy.validate(); err != nil {
		return err
	}
	if err := validateSchedules(repo.Spec.PipelineSchedules); err != nil {
		return err
	}
	return validateProtectedBranches(repo.Spec.ProtectedBranches)
}

func validateMergeSettings(spec *RepositorySpec) error {
	if err := validateAutomaticRebase(spec); err != nil {
		return err
	}
	return validateDefaultTitleTemplate(spec.MRDefaultTitleTemplate)
}

func validateAutomaticRebase(spec *RepositorySpec) error {
	if spec.AutomaticRebaseEnabled == nil {
		return nil
	}
	if spec.MergeMethod == nil {
		return fmt.Errorf("%w: spec.merge_method is required when spec.automatic_rebase_enabled is set", errRequiredField)
	}
	if !SupportsAutomaticRebase(*spec.MergeMethod) {
		return fmt.Errorf("%w: spec.automatic_rebase_enabled when spec.merge_method is %s",
			errIneffectiveField, *spec.MergeMethod)
	}
	return nil
}

func validateDefaultTitleTemplate(template *string) error {
	if template == nil || !strings.ContainsAny(*template, "\r\n") {
		return nil
	}
	return fmt.Errorf("%w: spec.%s must be a single line without a trailing line break",
		errInvalidValue, fieldMRDefaultTitleTemplate)
}

// Pins the document header in the generated schema to the single version and
// kind parseDocument accepts, so an editor reports a foreign document the way
// the parser does.
func (Repository) JSONSchemaExtend(schema *jsonschema.Schema) {
	schema.Properties.Value(fieldAPIVersion).Const = APIVersion
	schema.Properties.Value(fieldKind).Const = KindRepository
}

// Restates the cross-field rules above as the conditionals the generated
// schema can express, so an editor flags the combination before an apply
// reaches GitLab. It sits on the spec rather than on the document because the
// rule only refers to sibling fields of the spec.
func (RepositorySpec) JSONSchemaExtend(schema *jsonschema.Schema) {
	schema.Properties.Value(fieldMRDefaultTitleTemplate).Pattern = `^[^\r\n]*$`
	schema.DependentRequired = map[string][]string{fieldAutomaticRebaseEnabled: {fieldMergeMethod}}
	schema.AllOf = []*jsonschema.Schema{
		whenFieldIs(fieldCICatalog, true, &jsonschema.Schema{Required: []string{fieldDescription}}),
		whenFieldIs(fieldMergeMethod, valueMerge, &jsonschema.Schema{
			Not: &jsonschema.Schema{Required: []string{fieldAutomaticRebaseEnabled}},
		}),
	}
}

func whenFieldIs(field string, value any, then *jsonschema.Schema) *jsonschema.Schema {
	condition := &jsonschema.Schema{
		Properties: jsonschema.NewProperties(),
		Required:   []string{field},
	}
	condition.Properties.Set(field, &jsonschema.Schema{Const: value})
	return &jsonschema.Schema{If: condition, Then: then}
}

// Signals two schedules in one document sharing a description.
var errDuplicateSchedule = errors.New("duplicate pipeline schedule description")

// Checks each schedule and rejects a repeated description. The description is
// what pairs a declared schedule with a live one, and GitLab does not enforce
// uniqueness, so a repeat would leave that pairing undecidable.
func validateSchedules(schedules []PipelineSchedule) error {
	seen := make(map[string]struct{}, len(schedules))
	for index, schedule := range schedules {
		if err := schedule.validate(index); err != nil {
			return err
		}
		if _, repeated := seen[schedule.Description]; repeated {
			return fmt.Errorf("%w: %q", errDuplicateSchedule, schedule.Description)
		}
		seen[schedule.Description] = struct{}{}
	}
	return nil
}

// Signals two protected branches in one document sharing a name.
var errDuplicateProtectedBranch = errors.New("duplicate protected branch name")

// GitLab answers a second protection of the same name with 409, so a repeated name is refused before an apply meets it.
func validateProtectedBranches(branches []ProtectedBranch) error {
	seen := make(map[string]struct{}, len(branches))
	for index, branch := range branches {
		if err := branch.validate(index); err != nil {
			return err
		}
		if _, repeated := seen[branch.Name]; repeated {
			return fmt.Errorf("%w: %q", errDuplicateProtectedBranch, branch.Name)
		}
		seen[branch.Name] = struct{}{}
	}
	return nil
}
