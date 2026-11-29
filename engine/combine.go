package engine

import "sort"

// Rule values for [Reason.Rule].
const (
	RuleLabel     = "label"
	RuleAnime     = "anime"
	RuleDetection = "detection"
)

// ModelOutput is one model's scores tagged with its manifest role.
type ModelOutput struct {
	ID     string
	Kind   string
	Role   string
	Scores map[string]float32
}

// ClassifierOutput is one classifier's raw scores as included in an Analysis.
type ClassifierOutput struct {
	Model  string             `json:"model"`
	Scores map[string]float32 `json:"scores"`
}

type ModelInfo struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
}

// DetectionRules names the detector classes that force an explicit or suggestive verdict.
type DetectionRules struct {
	Explicit   []string
	Suggestive []string
}

// Verdicts returned in Analysis.Verdict.
const (
	VerdictSFW        = "sfw"
	VerdictSuggestive = "suggestive"
	VerdictExplicit   = "explicit"
)

const (
	// ThresholdPornExplicit is the Porn label score at or above which the image is explicit.
	ThresholdPornExplicit = 0.5
	// ThresholdHentaiExplicit is the Hentai label score at or above which the image is explicit.
	ThresholdHentaiExplicit = 0.5
	// ThresholdSexySuggestive is the Sexy label score at or above which the image is suggestive.
	ThresholdSexySuggestive = 0.5
	// ThresholdAnimeR15Suggestive is the anime R15 score at or above which the image is suggestive.
	ThresholdAnimeR15Suggestive = 0.5
	// ThresholdDetectionExplicit is the detection score at or above which a detection of an explicit class makes the image explicit.
	ThresholdDetectionExplicit = 0.3
	// ThresholdDetectionSuggestive is the detection score at or above which a detection of a suggestive class makes the image suggestive.
	ThresholdDetectionSuggestive = 0.35
	// SexyLowWeight scales a photo classifier's low-severity score when deriving Labels.Sexy.
	SexyLowWeight = 0.5
)

// Reason explains one rule that produced the verdict.
type Reason struct {
	// Rule is the source of the score: "label", "anime" or "detection".
	Rule string `json:"rule"`
	// Label is the classifier label or detector class.
	Label string `json:"label"`
	// Score is the model score that crossed the threshold.
	Score float32 `json:"score"`
	// Threshold is the effective threshold after the sensitivity scale.
	Threshold float32 `json:"threshold"`
	// Verdict is the verdict this rule supports: "explicit" or "suggestive".
	Verdict string `json:"verdict"`
}

// Analysis is the combined result for one image.
type Analysis struct {
	Verdict    string            `json:"verdict"`
	NSFW       float32           `json:"nsfw"`
	Labels     Labels            `json:"labels"`
	Photo      *ClassifierOutput `json:"photo,omitempty"`
	Anime      *ClassifierOutput `json:"anime,omitempty"`
	Detections []Detection       `json:"detections"`
	Reasons    []Reason          `json:"reasons,omitempty"`
	Policy     string            `json:"policy,omitempty"`
	Frames     int               `json:"frames,omitempty"`
	Frame      int               `json:"frame,omitempty"`
	Models     []ModelInfo       `json:"models,omitempty"`
	ElapsedMs  int64             `json:"elapsedMs"`

	explicitDetection bool
	sensitivity       float64
	thresholds        Thresholds
}

// Combine reduces per-model scores and detector boxes to the legacy five-label
// set, a verdict, and the scalar /pic/analyze fields. It uses the balanced policy.
func Combine(profile string, outputs []ModelOutput, dets []Detection, rules DetectionRules) Analysis {
	return CombineWith(profile, outputs, dets, rules, 1)
}

// CombineWith is Combine with a sensitivity override and the balanced policy.
func CombineWith(
	profile string,
	outputs []ModelOutput,
	dets []Detection,
	rules DetectionRules,
	sensitivity float64,
) Analysis {
	return combineWithPolicy(defaultPolicy(), profile, outputs, dets, rules, sensitivity)
}

func combineWithPolicy(
	policy Policy,
	profile string,
	outputs []ModelOutput,
	dets []Detection,
	rules DetectionRules,
	sensitivity float64,
) Analysis {
	if sensitivity <= 0 {
		sensitivity = 1
	}
	scale := float32(sensitivity)
	thresholds := policy.Thresholds
	rules = policy.rules(rules)
	labels, photo, anime, animeR15 := labelsForProfile(profile, outputs)

	explicit := stringSet(rules.Explicit)
	suggestive := stringSet(rules.Suggestive)
	detections := make([]Detection, len(dets))
	var detExplicit, detSuggestive float32
	for i := range dets {
		d := dets[i]
		d.Score = finiteOrZero(d.Score)
		d.Box = Box{
			X: finiteOrZero(d.Box.X),
			Y: finiteOrZero(d.Box.Y),
			W: finiteOrZero(d.Box.W),
			H: finiteOrZero(d.Box.H),
		}
		detections[i] = d
		if _, ok := explicit[d.Label]; ok && d.Score > detExplicit {
			detExplicit = d.Score
		}
		if _, ok := suggestive[d.Label]; ok && d.Score > detSuggestive {
			detSuggestive = d.Score
		}
	}

	verdict := VerdictSFW
	switch {
	case labels.Porn >= thresholds.PornExplicit/scale ||
		labels.Hentai >= thresholds.HentaiExplicit/scale ||
		detExplicit >= thresholds.DetectionExplicit/scale:
		verdict = VerdictExplicit
	case labels.Sexy >= thresholds.SexySuggestive/scale ||
		animeR15 >= thresholds.AnimeR15Suggestive/scale ||
		detSuggestive >= thresholds.DetectionSuggestive/scale:
		verdict = VerdictSuggestive
	}

	nsfw := max(labels.Porn, labels.Hentai, detExplicit)

	return Analysis{
		Verdict:    verdict,
		NSFW:       nsfw,
		Labels:     labels,
		Photo:      photo,
		Anime:      anime,
		Detections: detections,
		Reasons: verdictReasons(
			verdict,
			labels,
			animeR15,
			detections,
			explicit,
			suggestive,
			scale,
			thresholds,
		),
		Policy:            policy.Name,
		explicitDetection: detExplicit >= thresholds.DetectionExplicit/scale,
		sensitivity:       sensitivity,
		thresholds:        thresholds,
	}
}

func labelsForProfile(
	profile string,
	outputs []ModelOutput,
) (Labels, *ClassifierOutput, *ClassifierOutput, float32) {
	var labels Labels
	var photo, anime *ClassifierOutput
	var animeR15 float32
	if profile == "compat" {
		for i := range outputs {
			out := &outputs[i]
			if out.Role != RoleCompat {
				continue
			}
			scores := copyScores(out.Scores)
			labels = Labels{
				Drawings: scores["drawings"],
				Hentai:   scores["hentai"],
				Neutral:  scores["neutral"],
				Porn:     scores["porn"],
				Sexy:     scores["sexy"],
			}
		}
		return labels, nil, nil, 0
	}
	for i := range outputs {
		out := &outputs[i]
		switch out.Role {
		case RolePhoto:
			scores := copyScores(out.Scores)
			labels.Neutral = firstScore(scores, "neutral", "sfw", "normal")
			labels.Porn = firstScore(scores, "high", "nsfw", "porn")
			labels.Sexy = sexyFromPhoto(scores)
			photo = &ClassifierOutput{Model: out.ID, Scores: scores}
		case RoleAnime:
			scores := copyScores(out.Scores)
			labels.Drawings = scores["safe"]
			labels.Hentai = scores["r18"]
			animeR15 = scores["r15"]
			anime = &ClassifierOutput{Model: out.ID, Scores: scores}
		}
	}
	return labels, photo, anime, animeR15
}

const maxReasons = 8

func verdictReasons(
	verdict string,
	labels Labels,
	animeR15 float32,
	detections []Detection,
	explicit, suggestive map[string]struct{},
	scale float32,
	thresholds Thresholds,
) []Reason {
	if verdict == VerdictSFW {
		return nil
	}
	var reasons []Reason
	if verdict == VerdictExplicit {
		reasons = appendLabelReason(reasons, RuleLabel, "porn", labels.Porn, thresholds.PornExplicit/scale, verdict)
		reasons = appendLabelReason(
			reasons,
			RuleLabel,
			"hentai",
			labels.Hentai,
			thresholds.HentaiExplicit/scale,
			verdict,
		)
		reasons = appendDetectionReasons(reasons, detections, explicit, thresholds.DetectionExplicit/scale, verdict)
	} else {
		reasons = appendLabelReason(reasons, RuleLabel, "sexy", labels.Sexy, thresholds.SexySuggestive/scale, verdict)
		reasons = appendLabelReason(reasons, RuleAnime, "r15", animeR15, thresholds.AnimeR15Suggestive/scale, verdict)
		reasons = appendDetectionReasons(reasons, detections, suggestive, thresholds.DetectionSuggestive/scale, verdict)
	}
	sort.SliceStable(reasons, func(i, j int) bool {
		if reasons[i].Score != reasons[j].Score {
			return reasons[i].Score > reasons[j].Score
		}
		return reasons[i].Label < reasons[j].Label
	})
	if len(reasons) > maxReasons {
		reasons = reasons[:maxReasons]
	}
	return reasons
}

func appendLabelReason(
	reasons []Reason,
	rule, label string,
	score, threshold float32,
	verdict string,
) []Reason {
	if score < threshold {
		return reasons
	}
	return append(reasons, Reason{
		Rule:      rule,
		Label:     label,
		Score:     score,
		Threshold: threshold,
		Verdict:   verdict,
	})
}

func appendDetectionReasons(
	reasons []Reason,
	detections []Detection,
	classes map[string]struct{},
	threshold float32,
	verdict string,
) []Reason {
	top := make(map[string]float32, len(detections))
	for _, detection := range detections {
		if _, ok := classes[detection.Label]; !ok || detection.Score < threshold {
			continue
		}
		if detection.Score > top[detection.Label] {
			top[detection.Label] = detection.Score
		}
	}
	labels := make([]string, 0, len(top))
	for label := range top {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		reasons = append(reasons, Reason{
			Rule:      RuleDetection,
			Label:     label,
			Score:     top[label],
			Threshold: threshold,
			Verdict:   verdict,
		})
	}
	return reasons
}

// LegacyNSFW reproduces the legacy /pic/check boolean: the original Labels.NSFW thresholds, an explicit hentai label, or an explicit-class detection at the explicit threshold.
func (a Analysis) LegacyNSFW() bool {
	scale := float32(a.sensitivityOrOne())
	thresholds := a.thresholds
	if thresholds == (Thresholds{}) {
		thresholds = defaultThresholds()
	}
	return a.Labels.nsfwScaled(scale) ||
		a.Labels.Hentai >= thresholds.HentaiExplicit/scale ||
		a.explicitDetection
}

func (a Analysis) sensitivityOrOne() float64 {
	if a.sensitivity <= 0 {
		return 1
	}
	return a.sensitivity
}

func firstScore(scores map[string]float32, keys ...string) float32 {
	for _, key := range keys {
		if score, ok := scores[key]; ok {
			return score
		}
	}
	return 0
}

func sexyFromPhoto(scores map[string]float32) float32 {
	medium, hasMedium := scores["medium"]
	low, hasLow := scores["low"]
	var sexy float32
	if hasMedium || hasLow {
		sexy = max(medium, SexyLowWeight*low)
	} else {
		sexy = scores["sexy"]
	}
	return min(sexy, 1)
}

func copyScores(scores map[string]float32) map[string]float32 {
	out := make(map[string]float32, len(scores))
	for label, score := range scores {
		out[label] = finiteOrZero(score)
	}
	return out
}

func finiteOrZero(f float32) float32 {
	if !isFinite(f) {
		return 0
	}
	return f
}

func stringSet(labels []string) map[string]struct{} {
	out := make(map[string]struct{}, len(labels))
	for _, label := range labels {
		out[label] = struct{}{}
	}
	return out
}
