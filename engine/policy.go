package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Thresholds are the six decision thresholds of a policy. A score at or above
// its threshold produces the matching verdict. Sensitivity divides each
// threshold, so higher sensitivity flags more images.
type Thresholds struct {
	PornExplicit        float32 `json:"porn_explicit"`
	HentaiExplicit      float32 `json:"hentai_explicit"`
	SexySuggestive      float32 `json:"sexy_suggestive"`
	AnimeR15Suggestive  float32 `json:"anime_r15_suggestive"`
	DetectionExplicit   float32 `json:"detection_explicit"`
	DetectionSuggestive float32 `json:"detection_suggestive"`
}

func defaultThresholds() Thresholds {
	return Thresholds{
		PornExplicit:        ThresholdPornExplicit,
		HentaiExplicit:      ThresholdHentaiExplicit,
		SexySuggestive:      ThresholdSexySuggestive,
		AnimeR15Suggestive:  ThresholdAnimeR15Suggestive,
		DetectionExplicit:   ThresholdDetectionExplicit,
		DetectionSuggestive: ThresholdDetectionSuggestive,
	}
}

func (t Thresholds) validate() error {
	values := []struct {
		name  string
		value float32
	}{
		{"porn_explicit", t.PornExplicit},
		{"hentai_explicit", t.HentaiExplicit},
		{"sexy_suggestive", t.SexySuggestive},
		{"anime_r15_suggestive", t.AnimeR15Suggestive},
		{"detection_explicit", t.DetectionExplicit},
		{"detection_suggestive", t.DetectionSuggestive},
	}
	for _, entry := range values {
		if entry.value <= 0 || entry.value > 1 {
			return fmt.Errorf("%s must be greater than 0 and at most 1, got %v", entry.name, entry.value)
		}
	}
	return nil
}

// Policy is a named set of thresholds and detector class rules.
//
// A nil class list uses the rules from the model manifest. An empty list
// disables that class group. Ignored classes are removed from both groups.
type Policy struct {
	Thresholds

	Name string `json:"-"`

	ExplicitClasses   []string `json:"explicit_classes,omitempty"`
	SuggestiveClasses []string `json:"suggestive_classes,omitempty"`
	IgnoredClasses    []string `json:"ignored_classes,omitempty"`
}

// Builtin policy names.
const (
	PolicyStrict   = "strict"
	PolicyBalanced = "balanced"
	PolicyLenient  = "lenient"
)

// ErrUnknownPolicy reports a policy name absent from the engine.
var ErrUnknownPolicy = errors.New("engine: unknown policy")

func builtinPolicies() map[string]Policy {
	balanced := Policy{Name: PolicyBalanced, Thresholds: defaultThresholds()}
	strict := Policy{
		Name:                PolicyStrict,
		PornExplicit:        0.35,
		HentaiExplicit:      0.35,
		SexySuggestive:      0.35,
		AnimeR15Suggestive:  0.35,
		DetectionExplicit:   0.2,
		DetectionSuggestive: 0.25,
	}
	lenient := Policy{
		Name:                PolicyLenient,
		PornExplicit:        0.7,
		HentaiExplicit:      0.7,
		SexySuggestive:      0.7,
		AnimeR15Suggestive:  0.7,
		DetectionExplicit:   0.5,
		DetectionSuggestive: 0.55,
	}
	return map[string]Policy{
		PolicyStrict:   strict,
		PolicyBalanced: balanced,
		PolicyLenient:  lenient,
	}
}

func defaultPolicy() Policy {
	return builtinPolicies()[PolicyBalanced]
}

type policyFile struct {
	Version  int                     `json:"version"`
	Policies map[string]policyConfig `json:"policies"`
}

type policyConfig struct {
	PornExplicit        *float32 `json:"porn_explicit"`
	HentaiExplicit      *float32 `json:"hentai_explicit"`
	SexySuggestive      *float32 `json:"sexy_suggestive"`
	AnimeR15Suggestive  *float32 `json:"anime_r15_suggestive"`
	DetectionExplicit   *float32 `json:"detection_explicit"`
	DetectionSuggestive *float32 `json:"detection_suggestive"`
	ExplicitClasses     []string `json:"explicit_classes"`
	SuggestiveClasses   []string `json:"suggestive_classes"`
	IgnoredClasses      []string `json:"ignored_classes"`
}

// loadPolicies returns the built-in policies with the optional file applied.
// Partial entries inherit the balanced thresholds.
func loadPolicies(path string) (map[string]Policy, error) {
	policies := builtinPolicies()
	if path == "" {
		return policies, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("engine: read policies: %w", err)
	}
	var file policyFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("engine: parse policies: %w", err)
	}
	if len(file.Policies) == 0 {
		return nil, errors.New("engine: policies file has no policies")
	}
	base := policies[PolicyBalanced]
	for name, config := range file.Policies {
		policy, err := buildPolicy(name, base, config)
		if err != nil {
			return nil, fmt.Errorf("engine: policy %q: %w", name, err)
		}
		policies[name] = policy
	}
	return policies, nil
}

func buildPolicy(name string, base Policy, config policyConfig) (Policy, error) {
	if err := validatePolicyName(name); err != nil {
		return Policy{}, err
	}
	policy := Policy{Name: name, Thresholds: base.Thresholds}
	applyFloat := func(target *float32, value *float32) {
		if value != nil {
			*target = *value
		}
	}
	applyFloat(&policy.PornExplicit, config.PornExplicit)
	applyFloat(&policy.HentaiExplicit, config.HentaiExplicit)
	applyFloat(&policy.SexySuggestive, config.SexySuggestive)
	applyFloat(&policy.AnimeR15Suggestive, config.AnimeR15Suggestive)
	applyFloat(&policy.DetectionExplicit, config.DetectionExplicit)
	applyFloat(&policy.DetectionSuggestive, config.DetectionSuggestive)
	if config.ExplicitClasses != nil {
		policy.ExplicitClasses = config.ExplicitClasses
	}
	if config.SuggestiveClasses != nil {
		policy.SuggestiveClasses = config.SuggestiveClasses
	}
	if config.IgnoredClasses != nil {
		policy.IgnoredClasses = config.IgnoredClasses
	}
	if err := policy.Thresholds.validate(); err != nil {
		return Policy{}, err
	}
	if err := validateClassLists(policy); err != nil {
		return Policy{}, err
	}
	return policy, nil
}

func validatePolicyName(name string) error {
	if name == "" || strings.TrimSpace(name) != name || len(name) > 64 {
		return errors.New("policy name must be 1 to 64 visible characters")
	}
	for _, character := range name {
		if character < 0x20 || character == 0x7f {
			return errors.New("policy name must be 1 to 64 visible characters")
		}
	}
	return nil
}

func validateClassLists(policy Policy) error {
	explicit := make(map[string]struct{}, len(policy.ExplicitClasses))
	for _, class := range policy.ExplicitClasses {
		if class == "" {
			return errors.New("class names must not be empty")
		}
		explicit[class] = struct{}{}
	}
	for _, class := range policy.SuggestiveClasses {
		if class == "" {
			return errors.New("class names must not be empty")
		}
		if _, ok := explicit[class]; ok {
			return fmt.Errorf("class %q is both explicit and suggestive", class)
		}
	}
	if slices.Contains(policy.IgnoredClasses, "") {
		return errors.New("class names must not be empty")
	}
	return nil
}

func validatePolicyClasses(policy Policy, known map[string]struct{}) error {
	for _, list := range [][]string{policy.ExplicitClasses, policy.SuggestiveClasses} {
		for _, class := range list {
			if _, ok := known[class]; !ok {
				return fmt.Errorf("unknown detector class %q", class)
			}
		}
	}
	return nil
}

// rules returns the effective detector rules for the policy.
func (p Policy) rules(base DetectionRules) DetectionRules {
	explicit := base.Explicit
	if p.ExplicitClasses != nil {
		explicit = p.ExplicitClasses
	}
	suggestive := base.Suggestive
	if p.SuggestiveClasses != nil {
		suggestive = p.SuggestiveClasses
	}
	ignored := stringSet(p.IgnoredClasses)
	return DetectionRules{
		Explicit:   filterClasses(explicit, ignored),
		Suggestive: filterClasses(suggestive, ignored),
	}
}

func filterClasses(classes []string, ignored map[string]struct{}) []string {
	out := make([]string, 0, len(classes))
	for _, class := range classes {
		if _, skip := ignored[class]; skip {
			continue
		}
		out = append(out, class)
	}
	return out
}
