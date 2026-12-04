package engine

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"sync"
	"time"
)

const maxEngineWarnings = 64

type classifierRunner interface {
	run(ctx context.Context, img image.Image) (map[string]float32, error)
}

type detectorRunner interface {
	run(ctx context.Context, img image.Image) ([]Detection, error)
}

type modelEntry struct {
	model      Model
	classifier classifierRunner
	detector   detectorRunner
}

// Engine owns the model sessions for one manifest profile and combines their outputs into an Analysis.
type Engine struct {
	entries       []modelEntry
	profile       string
	opts          Options
	rules         DetectionRules
	policies      map[string]Policy
	defaultPolicy string

	mu              sync.Mutex
	warnings        []string
	warnedModels    map[string]struct{}
	droppedWarnings int
	closers         []func() error
	metrics         ModelMetrics
}

var buildEntryFn = buildEntry

// NewEngine verifies and loads every model in the resolved profile, creating one session pool per model.
func NewEngine(m *Manifest, opts Options) (*Engine, error) {
	if m == nil {
		return nil, errors.New("engine: nil manifest")
	}
	opts = opts.withDefaults()
	ids, err := m.Profile(opts.Profile)
	if err != nil {
		return nil, err
	}

	type pendingWarning struct{ model, message string }
	var (
		entries  []modelEntry
		closers  []func() error
		warnings []pendingWarning
	)
	closeCreated := func() error {
		var errs []error
		for _, closer := range closers {
			if err := closer(); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}

	for _, id := range ids {
		model, err := m.Model(id)
		if err != nil {
			if closeErr := closeCreated(); closeErr != nil {
				return nil, errors.Join(err, closeErr)
			}
			return nil, err
		}
		entry, closeFn, err := buildEntryFn(model, opts)
		if err != nil {
			if model.Required && !opts.AllowDegraded {
				err = fmt.Errorf("engine: model %q: %w", id, err)
				if closeErr := closeCreated(); closeErr != nil {
					return nil, errors.Join(err, closeErr)
				}
				return nil, err
			}
			warnings = append(
				warnings,
				pendingWarning{model: id, message: fmt.Sprintf("engine: model %q: %v", id, err)},
			)
			continue
		}
		entries = append(entries, entry)
		if closeFn != nil {
			closers = append(closers, closeFn)
		}
	}

	if len(entries) == 0 {
		reasons := make([]error, 0, len(warnings))
		for _, warning := range warnings {
			if opts.Log != nil {
				opts.Log.Warn(warning.message, "model", warning.model)
			}
			reasons = append(reasons, errors.New(warning.message))
		}
		var noModels error
		if joined := errors.Join(reasons...); joined != nil {
			noModels = fmt.Errorf("engine: profile %q: no models loaded: %w", opts.Profile, joined)
		} else {
			noModels = fmt.Errorf("engine: profile %q: no models loaded", opts.Profile)
		}
		if closeErr := closeCreated(); closeErr != nil {
			return nil, errors.Join(noModels, closeErr)
		}
		return nil, noModels
	}

	e := newEngineFromEntries(entries, opts.Profile, opts)
	e.closers = closers
	if err := e.loadPolicySet(opts.PoliciesFile, m); err != nil {
		if closeErr := closeCreated(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	for _, warning := range warnings {
		e.addWarning(warning.model, warning.message)
	}
	return e, nil
}

func newEngineFromEntries(entries []modelEntry, profile string, opts Options) *Engine {
	opts = opts.withDefaults()
	return &Engine{
		entries:       entries,
		profile:       profile,
		opts:          opts,
		rules:         deriveRules(entries),
		policies:      builtinPolicies(),
		defaultPolicy: opts.DefaultPolicy,
		warnedModels:  make(map[string]struct{}),
	}
}

// SetModelMetrics installs the model inference observer. Call it before the
// engine starts serving requests.
func (e *Engine) SetModelMetrics(metrics ModelMetrics) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.metrics = metrics
}

func (e *Engine) observeModel(entry modelEntry, duration time.Duration, err error) {
	e.mu.Lock()
	metrics := e.metrics
	e.mu.Unlock()
	if metrics != nil {
		metrics.ObserveModelRun(entry.model.ID, entry.model.Kind, duration, err)
	}
}

func (e *Engine) loadPolicySet(path string, manifest *Manifest) error {
	policies, err := loadPolicies(path)
	if err != nil {
		return err
	}
	known := detectorClassSet(manifest)
	for name, policy := range policies {
		if err := validatePolicyClasses(policy, known); err != nil {
			return fmt.Errorf("engine: policy %q: %w", name, err)
		}
	}
	if _, ok := policies[e.defaultPolicy]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownPolicy, e.defaultPolicy)
	}
	e.policies = policies
	return nil
}

func detectorClassSet(manifest *Manifest) map[string]struct{} {
	known := make(map[string]struct{})
	for _, model := range manifest.Models {
		if model.Detector == nil {
			continue
		}
		for _, class := range model.Detector.Classes {
			known[class] = struct{}{}
		}
	}
	return known
}

func (e *Engine) resolvePolicy(name string) (Policy, error) {
	if name == "" {
		name = e.defaultPolicy
	}
	policy, ok := e.policies[name]
	if !ok {
		return Policy{}, fmt.Errorf("%w: %q", ErrUnknownPolicy, name)
	}
	return policy, nil
}

func buildEntry(model Model, opts Options) (modelEntry, func() error, error) {
	path := filepath.Join(opts.ModelsDir, model.File)
	if opts.verifySHA() {
		if err := VerifyFile(path, model.SHA256); err != nil {
			return modelEntry{}, nil, err
		}
	}
	pool, err := newModelPool(path, model.InputNames, model.OutputNames, opts)
	if err != nil {
		return modelEntry{}, nil, err
	}
	closeFn := func() error {
		pool.close()
		return nil
	}

	entry := modelEntry{model: model}
	switch model.Kind {
	case KindClassifier:
		c, err := newClassifier(model, pool)
		if err != nil {
			pool.close()
			return modelEntry{}, nil, err
		}
		entry.classifier = c
	case KindDetector:
		d, err := newDetector(model, pool)
		if err != nil {
			pool.close()
			return modelEntry{}, nil, err
		}
		entry.detector = d
	default:
		pool.close()
		return modelEntry{}, nil, fmt.Errorf("unknown model kind %q", model.Kind)
	}
	return entry, closeFn, nil
}

func deriveRules(entries []modelEntry) DetectionRules {
	var rules DetectionRules
	explicit := make(map[string]struct{})
	suggestive := make(map[string]struct{})
	for _, entry := range entries {
		if entry.model.Kind != KindDetector || entry.model.Detector == nil {
			continue
		}
		for _, class := range entry.model.Detector.ExplicitClasses {
			if _, ok := explicit[class]; ok {
				continue
			}
			explicit[class] = struct{}{}
			rules.Explicit = append(rules.Explicit, class)
		}
		for _, class := range entry.model.Detector.SuggestiveClasses {
			if _, ok := suggestive[class]; ok {
				continue
			}
			suggestive[class] = struct{}{}
			rules.Suggestive = append(rules.Suggestive, class)
		}
	}
	return rules
}

func (e *Engine) runError(parent, gctx context.Context, entry modelEntry, err error) error {
	if entry.model.Required || parent.Err() != nil {
		return fmt.Errorf("engine: model %q: %w", entry.model.ID, err)
	}
	if gctx.Err() == nil {
		e.addWarning(entry.model.ID, fmt.Sprintf("engine: model %q: %v", entry.model.ID, err))
	}
	return nil
}

// Close closes every model pool, aggregating any close errors.
func (e *Engine) Close() error {
	errs := make([]error, 0, len(e.closers))
	for _, closer := range e.closers {
		if err := closer(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Warnings returns a copy of the warnings recorded during loading and analysis.
func (e *Engine) Warnings() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := append([]string(nil), e.warnings...)
	if e.droppedWarnings > 0 {
		out = append(out, fmt.Sprintf("engine: %d warnings dropped", e.droppedWarnings))
	}
	return out
}

// Profile returns the name of the manifest profile the Engine loaded.
func (e *Engine) Profile() string {
	return e.profile
}

func (e *Engine) addWarning(modelID, message string) {
	e.mu.Lock()
	if modelID != "" {
		if _, seen := e.warnedModels[modelID]; seen {
			e.mu.Unlock()
			return
		}
		e.warnedModels[modelID] = struct{}{}
	}
	if len(e.warnings) < maxEngineWarnings {
		e.warnings = append(e.warnings, message)
	} else {
		e.droppedWarnings++
	}
	e.mu.Unlock()

	if e.opts.Log != nil {
		e.opts.Log.Warn(message, "model", modelID)
	}
}
