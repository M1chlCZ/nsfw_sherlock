package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltinPolicies(t *testing.T) {
	policies := builtinPolicies()
	if len(policies) != 3 {
		t.Fatalf("policies = %d, want 3", len(policies))
	}
	balanced := policies[PolicyBalanced]
	if balanced.PornExplicit != ThresholdPornExplicit ||
		balanced.DetectionSuggestive != ThresholdDetectionSuggestive {
		t.Errorf("balanced thresholds = %+v", balanced.Thresholds)
	}
	if policies[PolicyStrict].PornExplicit >= balanced.PornExplicit {
		t.Error("strict porn threshold is not lower than balanced")
	}
	if policies[PolicyLenient].PornExplicit <= balanced.PornExplicit {
		t.Error("lenient porn threshold is not higher than balanced")
	}
}

func TestLoadPoliciesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policies.json")
	content := `{
	  "version": 1,
	  "policies": {
	    "fashion": {
	      "porn_explicit": 0.75,
	      "sexy_suggestive": 0.9,
	      "ignored_classes": ["BELLY_EXPOSED"]
	    },
	    "strict-custom": {
	      "explicit_classes": ["A"],
	      "suggestive_classes": [],
	      "ignored_classes": []
	    }
	  }
	}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	policies, err := loadPolicies(path)
	if err != nil {
		t.Fatalf("loadPolicies: %v", err)
	}
	fashion := policies["fashion"]
	if fashion.PornExplicit != 0.75 || fashion.SexySuggestive != 0.9 {
		t.Errorf("fashion thresholds = %+v", fashion.Thresholds)
	}
	if fashion.HentaiExplicit != ThresholdHentaiExplicit {
		t.Errorf("fashion inherited hentai = %v, want %v", fashion.HentaiExplicit, ThresholdHentaiExplicit)
	}
	if len(fashion.IgnoredClasses) != 1 || fashion.IgnoredClasses[0] != "BELLY_EXPOSED" {
		t.Errorf("fashion ignored = %v", fashion.IgnoredClasses)
	}
	strictCustom := policies["strict-custom"]
	if strictCustom.ExplicitClasses == nil || len(strictCustom.ExplicitClasses) != 1 {
		t.Errorf("strict-custom explicit = %v", strictCustom.ExplicitClasses)
	}
	if strictCustom.SuggestiveClasses == nil || len(strictCustom.SuggestiveClasses) != 0 {
		t.Errorf("strict-custom suggestive = %v, want an explicit empty list", strictCustom.SuggestiveClasses)
	}
}

func TestLoadPoliciesRejectsInvalidFiles(t *testing.T) {
	cases := map[string]string{
		"empty":            `{}`,
		"unknown field":    `{"policies":{"x":{"porn":0.5}}}`,
		"threshold zero":   `{"policies":{"x":{"porn_explicit":0}}}`,
		"threshold high":   `{"policies":{"x":{"porn_explicit":1.1}}}`,
		"bad name":         `{"policies":{" ":{}}}`,
		"duplicate class":  `{"policies":{"x":{"explicit_classes":["A"],"suggestive_classes":["A"]}}}`,
		"empty class name": `{"policies":{"x":{"ignored_classes":[""]}}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policies.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadPolicies(path); err == nil {
				t.Fatalf("loadPolicies accepted %s", content)
			}
		})
	}
}

func TestCombineWithPolicy(t *testing.T) {
	photo := classifierOutput("photo", RolePhoto, map[string]float32{"high": 0.6, "neutral": 0.1})
	balanced := Combine("balanced", []ModelOutput{photo}, nil, combineRules)
	strictPolicy := builtinPolicies()[PolicyStrict]
	strict := combineWithPolicy(strictPolicy, "balanced", []ModelOutput{photo}, nil, combineRules, 1)
	lenientPolicy := builtinPolicies()[PolicyLenient]
	lenient := combineWithPolicy(lenientPolicy, "balanced", []ModelOutput{photo}, nil, combineRules, 1)

	if balanced.Verdict != VerdictExplicit || balanced.Policy != PolicyBalanced {
		t.Fatalf("balanced = %+v", balanced)
	}
	if strict.Policy != PolicyStrict || strict.Verdict != VerdictExplicit {
		t.Fatalf("strict = %+v", strict)
	}
	if lenient.Verdict != VerdictSFW {
		t.Fatalf("lenient verdict = %q, want sfw for porn 0.6 below 0.7", lenient.Verdict)
	}
	if len(strict.Reasons) == 0 || strict.Reasons[0].Threshold != strictPolicy.PornExplicit {
		t.Errorf("strict reasons = %+v, want threshold %v", strict.Reasons, strictPolicy.PornExplicit)
	}
}

func TestPolicyClassRules(t *testing.T) {
	safe := classifierOutput("photo", RolePhoto, map[string]float32{"neutral": 0.99})
	base := DetectionRules{Explicit: []string{"A"}, Suggestive: []string{"B"}}
	policy := builtinPolicies()[PolicyBalanced]
	policy.ExplicitClasses = []string{"B"}
	policy.SuggestiveClasses = []string{}
	policy.IgnoredClasses = []string{"A"}

	withB := combineWithPolicy(policy, "balanced", []ModelOutput{safe},
		[]Detection{{Label: "B", Score: 0.9}}, base, 1)
	if withB.Verdict != VerdictExplicit {
		t.Errorf("B verdict = %q, want explicit from the override", withB.Verdict)
	}
	withA := combineWithPolicy(policy, "balanced", []ModelOutput{safe},
		[]Detection{{Label: "A", Score: 0.9}}, base, 1)
	if withA.Verdict != VerdictSFW {
		t.Errorf("A verdict = %q, want sfw because A is ignored", withA.Verdict)
	}
}

func TestPolicyThresholdsAndLegacy(t *testing.T) {
	photo := classifierOutput("photo", RolePhoto, map[string]float32{"high": 0.4, "neutral": 0.5})
	strict := builtinPolicies()[PolicyStrict]
	analysis := combineWithPolicy(strict, "balanced", []ModelOutput{photo}, nil, combineRules, 1)
	if analysis.Verdict != VerdictExplicit {
		t.Fatalf("verdict = %q, want explicit", analysis.Verdict)
	}
	if !analysis.LegacyNSFW() {
		t.Error("LegacyNSFW = false, want true for the strict policy")
	}
}

func TestUnknownPolicy(t *testing.T) {
	eng := newEngineFromEntries(nil, "balanced", Options{})
	_, err := eng.AnalyzeWith(context.Background(), nil, AnalyzeOptions{Policy: "missing"})
	if !errors.Is(err, ErrUnknownPolicy) {
		t.Fatalf("error = %v, want ErrUnknownPolicy", err)
	}
	if _, err := eng.resolvePolicy(""); err != nil {
		t.Fatalf("default policy: %v", err)
	}
}

func TestLoadPolicySetValidatesClasses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policies.json")
	content := `{"policies":{"custom":{"explicit_classes":["UNKNOWN"]}}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := &Manifest{Models: []Model{{
		ID:       "detector",
		Detector: &DetectorSpec{Classes: []string{"KNOWN"}},
	}}}
	eng := newEngineFromEntries(nil, "balanced", Options{})
	if err := eng.loadPolicySet(path, manifest); err == nil {
		t.Fatal("loadPolicySet accepted an unknown detector class")
	}
}
