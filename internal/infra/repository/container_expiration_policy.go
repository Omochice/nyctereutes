package repository

import "github.com/Omochice/nyctereutes/internal/infra/manifest"

type liveExpirationPolicy struct {
	Enabled       bool                  `json:"enabled"`
	Cadence       reported              `json:"cadence"`
	KeepN         *manifest.PolicyKeepN `json:"keep_n"`
	OlderThan     *manifest.PolicyAge   `json:"older_than"`
	NameRegex     reported              `json:"name_regex"`
	NameRegexKeep reported              `json:"name_regex_keep"`
}

func toManifestExpirationPolicy(live *liveExpirationPolicy) *manifest.ContainerExpirationPolicy {
	if live == nil || live.lacksNameRegex() {
		return nil
	}
	if !live.Enabled {
		return &manifest.ContainerExpirationPolicy{Enabled: new(false)}
	}
	return &manifest.ContainerExpirationPolicy{
		Enabled:       new(true),
		Cadence:       optional[manifest.PolicyCadence](live.Cadence),
		KeepN:         new(live.keepN()),
		OlderThan:     new(live.olderThan()),
		NameRegex:     optional[string](live.NameRegex),
		NameRegexKeep: optional[string](live.NameRegexKeep),
	}
}

// Reports whether the live policy is one no valid manifest can declare, which [ToManifest] leaves out.
func (state *CurrentState) ExpirationPolicyLacksNameRegex() bool {
	return state.ContainerExpirationPolicy != nil && state.ContainerExpirationPolicy.lacksNameRegex()
}

func (live *liveExpirationPolicy) lacksNameRegex() bool {
	return live.Enabled && live.NameRegex == ""
}

func (live *liveExpirationPolicy) keepN() manifest.PolicyKeepN {
	if live.KeepN == nil {
		return manifest.PolicyKeepNone
	}
	return *live.KeepN
}

func (live *liveExpirationPolicy) olderThan() manifest.PolicyAge {
	if live.OlderThan == nil {
		return manifest.PolicyAnyAge
	}
	return *live.OlderThan
}
