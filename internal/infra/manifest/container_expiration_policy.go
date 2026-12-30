package manifest

import (
	"fmt"
	"slices"
	"strings"

	goyaml "github.com/goccy/go-yaml"
	"github.com/invopop/jsonschema"
)

// When GitLab deletes the tags of a project's container images.
// Enabled decides which other keys the block may hold, and [ContainerExpirationPolicy.validate] enforces it.
type ContainerExpirationPolicy struct {
	Enabled       *bool          `yaml:"enabled,omitempty" jsonschema:"required"`
	Cadence       *PolicyCadence `yaml:"cadence,omitempty"`
	KeepN         *PolicyKeepN   `yaml:"keep_n,omitempty"`
	OlderThan     *PolicyAge     `yaml:"older_than,omitempty"`
	NameRegex     *string        `yaml:"name_regex,omitempty" jsonschema:"minLength=1"`
	NameRegexKeep *string        `yaml:"name_regex_keep,omitempty"`
}

const (
	fieldContainerExpirationPolicy = "container_expiration_policy"
	fieldEnabled                   = "enabled"
	fieldCadence                   = "cadence"
	fieldKeepN                     = "keep_n"
	fieldOlderThan                 = "older_than"
	fieldNameRegex                 = "name_regex"
	fieldNameRegexKeep             = "name_regex_keep"
)

// The keys an enabled policy has to spell out.
// GitLab reads an unset keep_n or older_than as no protection at all, so one left out could delete every tag.
func policyKeysRequiredWhenEnabled() []string {
	return []string{fieldNameRegex, fieldKeepN, fieldOlderThan}
}

func policyKeysForbiddenWhenDisabled() []string {
	return []string{fieldCadence, fieldKeepN, fieldOlderThan, fieldNameRegex, fieldNameRegexKeep}
}

// Restates the rules of validate as conditionals on enabled.
func (ContainerExpirationPolicy) JSONSchemaExtend(schema *jsonschema.Schema) {
	forbidden := make([]*jsonschema.Schema, 0, len(policyKeysForbiddenWhenDisabled()))
	for _, key := range policyKeysForbiddenWhenDisabled() {
		forbidden = append(forbidden, &jsonschema.Schema{Required: []string{key}})
	}
	schema.AllOf = []*jsonschema.Schema{
		whenFieldIs(fieldEnabled, true, &jsonschema.Schema{Required: policyKeysRequiredWhenEnabled()}),
		whenFieldIs(fieldEnabled, false, &jsonschema.Schema{Not: &jsonschema.Schema{AnyOf: forbidden}}),
	}
}

func (policy *ContainerExpirationPolicy) validate() error {
	if policy == nil {
		return nil
	}
	if policy.Enabled == nil {
		return fmt.Errorf("%w: spec.%s.%s", errRequiredField, fieldContainerExpirationPolicy, fieldEnabled)
	}
	declared := map[string]bool{
		fieldCadence:       policy.Cadence != nil,
		fieldKeepN:         policy.KeepN != nil,
		fieldOlderThan:     policy.OlderThan != nil,
		fieldNameRegex:     policy.NameRegex != nil,
		fieldNameRegexKeep: policy.NameRegexKeep != nil,
	}
	if !*policy.Enabled {
		for _, key := range policyKeysForbiddenWhenDisabled() {
			if declared[key] {
				return fmt.Errorf("%w: spec.%s.%s when enabled is false",
					errIneffectiveField, fieldContainerExpirationPolicy, key)
			}
		}
		return nil
	}
	for _, key := range policyKeysRequiredWhenEnabled() {
		if !declared[key] {
			return fmt.Errorf("%w: spec.%s.%s is required when enabled is true",
				errRequiredField, fieldContainerExpirationPolicy, key)
		}
	}
	if *policy.NameRegex == "" {
		return fmt.Errorf("%w: spec.%s.%s must not be empty",
			errRequiredField, fieldContainerExpirationPolicy, fieldNameRegex)
	}
	return nil
}

// How often GitLab runs a cleanup policy.
type PolicyCadence string

// Rejects a cadence GitLab does not accept.
func (cadence *PolicyCadence) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, fieldCadence, cadence.allowedValues())
	if err != nil {
		return err
	}
	*cadence = PolicyCadence(value)
	return nil
}

// Reports the cadences to the schema generator, which cannot see through UnmarshalYAML.
func (cadence PolicyCadence) JSONSchema() *jsonschema.Schema {
	return enumSchema(cadence.allowedValues())
}

func (*PolicyCadence) allowedValues() []string {
	return []string{"1d", "7d", "14d", "1month", "3month"}
}

// How old a tag has to be before a cleanup policy may delete it.
type PolicyAge string

// Lets a policy delete a tag of any age.
// GitLab has no such value and holds null instead.
const PolicyAnyAge PolicyAge = "0d"

// Rejects an age that is neither [PolicyAnyAge] nor one GitLab accepts.
func (age *PolicyAge) UnmarshalYAML(data []byte) error {
	value, err := enumValue(data, fieldOlderThan, age.allowedValues())
	if err != nil {
		return err
	}
	*age = PolicyAge(value)
	return nil
}

// Reports the ages to the schema generator, which cannot see through UnmarshalYAML.
func (age PolicyAge) JSONSchema() *jsonschema.Schema {
	return enumSchema(age.allowedValues())
}

func (*PolicyAge) allowedValues() []string {
	return []string{
		string(PolicyAnyAge), "1d", "3d", "7d", "14d", "30d", "60d", "90d", "180d", "365d", "730d", "1095d",
	}
}

// How many of the newest tags a cleanup policy keeps.
type PolicyKeepN uint64

// Keeps no tag for being among the newest.
// GitLab has no such value and holds null instead.
const PolicyKeepNone PolicyKeepN = 0

// Rejects a count that is neither [PolicyKeepNone] nor one GitLab accepts.
func (keep *PolicyKeepN) UnmarshalYAML(data []byte) error {
	// Not decoded into an integer: goccy/go-yaml truncates a fraction there, so 0.9 would read as 0.
	var value any
	if err := goyaml.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("decode %s: %w", fieldKeepN, err)
	}
	allowed := keep.allowedValues()
	count, isInteger := value.(uint64)
	if !isInteger || !slices.Contains(allowed, PolicyKeepN(count)) {
		names := make([]string, len(allowed))
		for index, count := range allowed {
			names[index] = fmt.Sprint(count)
		}
		return fmt.Errorf("%w: %s %v must be one of: %s",
			errInvalidValue, fieldKeepN, value, strings.Join(names, ", "))
	}
	*keep = PolicyKeepN(count)
	return nil
}

// Reports the counts to the schema generator, which cannot see through UnmarshalYAML.
func (keep PolicyKeepN) JSONSchema() *jsonschema.Schema {
	allowed := keep.allowedValues()
	values := make([]any, len(allowed))
	for index, count := range allowed {
		values[index] = count
	}
	return &jsonschema.Schema{Type: "integer", Enum: values}
}

func (*PolicyKeepN) allowedValues() []PolicyKeepN {
	return []PolicyKeepN{PolicyKeepNone, 1, 5, 10, 25, 50, 100}
}
