package engine

import (
	"context"
	"errors"
	"image"
	"math"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"
)

// AnalyzeOptions controls one analysis.
type AnalyzeOptions struct {
	Sensitivity float64
	// Policy selects a decision policy. Empty uses the engine default.
	Policy string
}

// ErrInvalidSensitivity reports a sensitivity outside 0.1..10.
var ErrInvalidSensitivity = errors.New("engine: sensitivity must be between 0.1 and 10")

// Analyze decodes data, runs every loaded model concurrently, and combines their outputs with the default policy.
func (e *Engine) Analyze(ctx context.Context, data []byte) (Analysis, error) {
	return e.AnalyzeWith(ctx, data, AnalyzeOptions{})
}

// AnalyzeWith is Analyze with explicit options.
func (e *Engine) AnalyzeWith(ctx context.Context, data []byte, opts AnalyzeOptions) (Analysis, error) {
	if err := validateSensitivity(opts.Sensitivity); err != nil {
		return Analysis{}, err
	}
	policy, err := e.resolvePolicy(opts.Policy)
	if err != nil {
		return Analysis{}, err
	}
	results, err := e.analyzePolicies(ctx, data, []Policy{policy}, opts.Sensitivity)
	if err != nil {
		return Analysis{}, err
	}
	return results[policy.Name], nil
}

// AnalyzePolicies runs the models once and combines the same outputs under
// each named policy. It is used by the scan comparison report.
func (e *Engine) AnalyzePolicies(
	ctx context.Context,
	data []byte,
	policies []string,
	opts AnalyzeOptions,
) (map[string]Analysis, error) {
	resolved, err := e.resolvePolicies(policies)
	if err != nil {
		return nil, err
	}
	return e.analyzePolicies(ctx, data, resolved, opts.Sensitivity)
}

func (e *Engine) resolvePolicies(names []string) ([]Policy, error) {
	if len(names) == 0 {
		policy, err := e.resolvePolicy("")
		if err != nil {
			return nil, err
		}
		return []Policy{policy}, nil
	}
	seen := make(map[string]struct{}, len(names))
	policies := make([]Policy, 0, len(names))
	for _, name := range names {
		policy, err := e.resolvePolicy(name)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[policy.Name]; ok {
			continue
		}
		seen[policy.Name] = struct{}{}
		policies = append(policies, policy)
	}
	return policies, nil
}

func (e *Engine) analyzePolicies(
	ctx context.Context,
	data []byte,
	policies []Policy,
	sensitivity float64,
) (map[string]Analysis, error) {
	if err := validateSensitivity(sensitivity); err != nil {
		return nil, err
	}
	if sensitivity == 0 {
		sensitivity = 1
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start := time.Now()
	frames, total, err := decodeFrames(data, e.opts.Limits)
	if err != nil {
		return nil, err
	}
	results := make(map[string]Analysis, len(policies))
	for _, frame := range frames {
		outputs, detections, err := e.runModels(ctx, frame.image)
		if err != nil {
			return nil, err
		}
		for _, policy := range policies {
			analysis := combineWithPolicy(policy, e.profile, outputs, detections, e.rules, sensitivity)
			if total > 1 {
				analysis.Frames = total
				analysis.Frame = frame.index
			}
			analysis.Models = e.modelInfos()
			current, ok := results[policy.Name]
			if !ok || worseAnalysis(analysis, current) {
				results[policy.Name] = analysis
			}
		}
		if allExplicit(results, len(policies)) {
			break
		}
	}
	elapsed := time.Since(start).Milliseconds()
	for name, analysis := range results {
		analysis.ElapsedMs = elapsed
		results[name] = analysis
	}
	return results, nil
}

func (e *Engine) runModels(ctx context.Context, img image.Image) ([]ModelOutput, []Detection, error) {
	type runResult struct {
		ok     bool
		scores map[string]float32
		dets   []Detection
	}
	results := make([]runResult, len(e.entries))
	group, groupCtx := errgroup.WithContext(ctx)
	for i, entry := range e.entries {
		group.Go(func() error {
			started := time.Now()
			if entry.classifier != nil {
				scores, err := entry.classifier.run(groupCtx, img)
				e.observeModel(entry, time.Since(started), err)
				if err != nil {
					return e.runError(ctx, groupCtx, entry, err)
				}
				results[i].scores = scores
				results[i].ok = true
				return nil
			}
			if entry.detector != nil {
				found, err := entry.detector.run(groupCtx, img)
				e.observeModel(entry, time.Since(started), err)
				if err != nil {
					return e.runError(ctx, groupCtx, entry, err)
				}
				results[i].dets = found
				results[i].ok = true
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var outputs []ModelOutput
	for i, entry := range slices.Backward(e.entries) {
		if entry.classifier == nil || !results[i].ok {
			continue
		}
		outputs = append(outputs, ModelOutput{
			ID:     entry.model.ID,
			Kind:   entry.model.Kind,
			Role:   entry.model.Role,
			Scores: results[i].scores,
		})
	}
	var detections []Detection
	for i := range e.entries {
		if !results[i].ok {
			continue
		}
		detections = append(detections, results[i].dets...)
	}
	return outputs, detections, nil
}

func (e *Engine) modelInfos() []ModelInfo {
	models := make([]ModelInfo, 0, len(e.entries))
	for _, entry := range e.entries {
		models = append(models, ModelInfo{
			ID:     entry.model.ID,
			Kind:   entry.model.Kind,
			SHA256: entry.model.SHA256,
		})
	}
	return models
}

func validateSensitivity(sensitivity float64) error {
	if math.IsNaN(sensitivity) || math.IsInf(sensitivity, 0) {
		return ErrInvalidSensitivity
	}
	if sensitivity != 0 && (sensitivity < 0.1 || sensitivity > 10) {
		return ErrInvalidSensitivity
	}
	return nil
}

func allExplicit(results map[string]Analysis, policies int) bool {
	if len(results) < policies {
		return false
	}
	for _, analysis := range results {
		if analysis.Verdict != VerdictExplicit {
			return false
		}
	}
	return true
}

func worseAnalysis(candidate, current Analysis) bool {
	candidateRank := verdictRank(candidate.Verdict)
	currentRank := verdictRank(current.Verdict)
	if candidateRank != currentRank {
		return candidateRank > currentRank
	}
	return analysisScore(candidate) > analysisScore(current)
}

func verdictRank(verdict string) int {
	switch verdict {
	case VerdictExplicit:
		return 2
	case VerdictSuggestive:
		return 1
	default:
		return 0
	}
}

func analysisScore(analysis Analysis) float32 {
	if len(analysis.Reasons) > 0 {
		return analysis.Reasons[0].Score
	}
	return analysis.NSFW
}
