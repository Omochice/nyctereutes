package repository

import (
	"fmt"

	"github.com/Omochice/nyctereutes/internal/infra/manifest"
)

const fieldContainerExpirationPolicy = "container_expiration_policy"

// The policy keys one [Change] moves, held together because GitLab validates a policy as a whole.
type ExpirationPolicyChange struct {
	attributes []policyAttribute
}

type policyAttribute struct {
	key       string
	old, next any
}

func diffExpirationPolicy(
	name string, desired *manifest.ContainerExpirationPolicy, live *liveExpirationPolicy,
) []Change {
	if desired == nil {
		return nil
	}
	current := manifest.ContainerExpirationPolicy{Enabled: new(false)}
	if live != nil {
		current = manifest.ContainerExpirationPolicy{
			Enabled:       new(live.Enabled),
			Cadence:       new(manifest.PolicyCadence(live.Cadence)),
			KeepN:         new(live.keepN()),
			OlderThan:     new(live.olderThan()),
			NameRegex:     new(string(live.NameRegex)),
			NameRegexKeep: new(string(live.NameRegexKeep)),
		}
	}
	var attributes []policyAttribute
	appendPolicyAttribute(&attributes, "enabled", desired.Enabled, current.Enabled)
	appendPolicyAttribute(&attributes, "cadence", desired.Cadence, current.Cadence)
	appendPolicyAttribute(&attributes, "keep_n", desired.KeepN, current.KeepN)
	appendPolicyAttribute(&attributes, "older_than", desired.OlderThan, current.OlderThan)
	appendPolicyAttribute(&attributes, "name_regex", desired.NameRegex, current.NameRegex)
	appendPolicyAttribute(&attributes, "name_regex_keep", desired.NameRegexKeep, current.NameRegexKeep)
	if len(attributes) == 0 {
		return nil
	}
	return []Change{{
		Type: ChangeUpdate, Name: name, Field: fieldContainerExpirationPolicy,
		ExpirationPolicy: &ExpirationPolicyChange{attributes: attributes},
	}}
}

// A nil live value was not reported, so it differs from everything a manifest declares, zero included.
func appendPolicyAttribute[Value comparable](
	attributes *[]policyAttribute, key string, desired, live *Value,
) {
	if desired == nil || (live != nil && *desired == *live) {
		return
	}
	attribute := policyAttribute{key: key, old: "", next: *desired}
	if live != nil {
		attribute.old = *live
	}
	*attributes = append(*attributes, attribute)
}

func (p *ExpirationPolicyChange) lines() []Line {
	lines := make([]Line, len(p.attributes))
	for index, attribute := range p.attributes {
		lines[index] = Line{
			Lead: fmt.Sprintf("~ %s.%s:", fieldContainerExpirationPolicy, attribute.key),
			Transition: &Transition{
				Old: stated(fmt.Sprint(attribute.old)),
				New: stated(fmt.Sprint(attribute.next)),
			},
		}
	}
	return lines
}

func (p *ExpirationPolicyChange) body() map[string]any {
	body := make(map[string]any, len(p.attributes))
	for _, attribute := range p.attributes {
		switch attribute.next {
		case manifest.PolicyKeepNone, manifest.PolicyAnyAge:
			body[attribute.key] = nil
		default:
			body[attribute.key] = attribute.next
		}
	}
	return body
}
