// Package level loads a level from its public YAML file and its tuning file into one
// sim.Level (spec 0003 items 1–3). Real levels keep the tuning file encrypted (day 9); the
// sample levels in levels/samples/ keep it readable, with the same fields.
//
// The loader is strict: an unknown field, a missing field or an out-of-range number is an
// error naming the file and the field, so a typo can't silently change a level.
package level

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/vschetko/ship-it/server/internal/pipeline"
	"github.com/vschetko/ship-it/server/internal/sim"
)

type publicFile struct {
	Name            *string                    `yaml:"name"`
	Seed            *uint64                    `yaml:"seed"`
	Brief           *string                    `yaml:"brief"`
	RunMinutes      *int                       `yaml:"run_minutes"`
	Runners         *int                       `yaml:"runners"`
	AvailableBlocks []string                   `yaml:"available_blocks"`
	RequiredBlocks  []string                   `yaml:"required_blocks"`
	Blocks          map[string]publicBlockSpec `yaml:"blocks"`
}

type publicBlockSpec struct {
	Minutes *int `yaml:"minutes"`
	Runners *int `yaml:"runners"`
}

type tuningFile struct {
	CommitIntervalMinutes    *interval                  `yaml:"commit_interval_minutes"`
	BugMix                   map[string]int             `yaml:"bug_mix"`
	Blocks                   map[string]tuningBlockSpec `yaml:"blocks"`
	FlakyTimeoutMinutes      *int                       `yaml:"flaky_timeout_minutes"`
	IncidentDelayMinutes     map[string]int             `yaml:"incident_delay_minutes"`
	DeployPoints             *int                       `yaml:"deploy_points"`
	BugPenalty               map[string]int             `yaml:"bug_penalty"`
	DowntimePenaltyPerMinute *int                       `yaml:"downtime_penalty_per_minute"`
	StarThresholds           []int                      `yaml:"star_thresholds"`
	BalancePipelines         map[string]pipelineSpec    `yaml:"balance_pipelines"`
}

type pipelineSpec struct {
	Blocks []string   `yaml:"blocks"`
	Edges  [][]string `yaml:"edges"`
}

type interval struct {
	Min *int `yaml:"min"`
	Max *int `yaml:"max"`
}

type tuningBlockSpec struct {
	Catch map[string]int `yaml:"catch"`
	Flaky *int           `yaml:"flaky"`
}

// File is a loaded level and the pipelines cmd/balance compares on it (spec 0004 item 9).
// The engine never sees the pipelines: they are the level designer's reference answers, kept
// in the tuning file so that real levels hide them by the same encryption.
type File struct {
	Level     sim.Level
	Seed      uint64     // the seed every live run of the level uses (spec 0005 item 3)
	Pipelines []Pipeline // sorted by Name
}

// Pipeline is a named balance pipeline.
type Pipeline struct {
	Name string
	sim.Pipeline
}

// Pipeline returns the balance pipeline called name.
func (f File) Pipeline(name string) (Pipeline, bool) {
	for _, p := range f.Pipelines {
		if p.Name == name {
			return p, true
		}
	}
	return Pipeline{}, false
}

// Balance pipeline names every level must have (spec 0004 item 8).
const (
	Minimum    = "minimum"
	Reasonable = "reasonable"
)

// Load reads path (the public file, e.g. levels/samples/sample-linear.yaml) and its sibling
// tuning file (sample-linear.tuning.yaml) into one sim.Level and its balance pipelines.
func Load(path string) (File, error) {
	tuningPath := strings.TrimSuffix(path, ".yaml") + ".tuning.yaml"
	var pub publicFile
	if err := decode(path, &pub); err != nil {
		return File{}, err
	}
	var tun tuningFile
	if err := decode(tuningPath, &tun); err != nil {
		return File{}, err
	}
	lvl, err := fromPublic(path, pub)
	if err != nil {
		return File{}, err
	}
	seed, err := required(path, "seed", pub.Seed)
	if err != nil {
		return File{}, err
	}
	if err := addTuning(tuningPath, tun, &lvl); err != nil {
		return File{}, err
	}
	pipes, err := balancePipelines(tuningPath, tun.BalancePipelines, lvl)
	if err != nil {
		return File{}, err
	}
	return File{Level: lvl, Seed: seed, Pipelines: pipes}, nil
}

func balancePipelines(file string, in map[string]pipelineSpec, lvl sim.Level) ([]Pipeline, error) {
	const field = "balance_pipelines"
	if in == nil {
		return nil, fieldError(file, field, "missing")
	}
	for _, name := range []string{Minimum, Reasonable} {
		if _, ok := in[name]; !ok {
			return nil, fieldError(file, field, "pipeline %q missing", name)
		}
	}
	out := make([]Pipeline, 0, len(in))
	for _, name := range sortedKeys(in) {
		spec, f := in[name], field+"."+name
		p := Pipeline{Name: name}
		if spec.Blocks == nil {
			return nil, fieldError(file, f+".blocks", "missing")
		}
		if spec.Edges == nil {
			return nil, fieldError(file, f+".edges", "missing")
		}
		for i, b := range spec.Blocks {
			k, err := blockKind(file, fmt.Sprintf("%s.blocks[%d]", f, i), b)
			if err != nil {
				return nil, err
			}
			if name == Minimum && !slices.Contains(lvl.Required, k) {
				return nil, fieldError(file, f+".blocks", "%q is not a required block; minimum uses only the required blocks", b)
			}
			p.Blocks = append(p.Blocks, k)
		}
		for i, e := range spec.Edges {
			ef := fmt.Sprintf("%s.edges[%d]", f, i)
			if len(e) != 2 {
				return nil, fieldError(file, ef, "has %d names, want a pair [from, to]", len(e))
			}
			for _, node := range e {
				if node != sim.Start {
					if _, err := blockKind(file, ef, node); err != nil {
						return nil, err
					}
				}
			}
			p.Edges = append(p.Edges, sim.Edge{From: e[0], To: e[1]})
		}
		// The balance check must compare pipelines a player could build (spec 0006 item 11).
		if problems := pipeline.Validate(lvl, p.Pipeline); len(problems) > 0 {
			return nil, fieldError(file, f, "breaks a rule (%s): %s", problems[0].Code, problems[0].Message)
		}
		if _, err := sim.New(lvl, p.Pipeline, 1); err != nil {
			return nil, fieldError(file, f, "the engine can't run it: %v", err)
		}
		out = append(out, p)
	}
	return out, nil
}

func decode(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("level: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("level: %s: %w", path, err)
	}
	return nil
}

// fieldError names the file and the field.
func fieldError(file, field, format string, args ...any) error {
	return fmt.Errorf("level: %s: %s: %s", file, field, fmt.Sprintf(format, args...))
}

func required[T any](file, field string, v *T) (T, error) {
	if v == nil {
		var zero T
		return zero, fieldError(file, field, "missing")
	}
	return *v, nil
}

func nonNegative(file, field string, v *int) (int, error) {
	n, err := required(file, field, v)
	if err == nil && n < 0 {
		err = fieldError(file, field, "is %d, must not be negative", n)
	}
	return n, err
}

// positive is for block numbers: the API promises at least 1 (spec 0006 item 12).
func positive(file, field string, v *int) (int, error) {
	n, err := required(file, field, v)
	if err == nil && n < 1 {
		err = fieldError(file, field, "is %d, must be at least 1", n)
	}
	return n, err
}

func rate(file, field string, n int) error {
	if n < 0 || n > 1000 {
		return fieldError(file, field, "is %d, must be a rate in thousandths (0–1000)", n)
	}
	return nil
}

func blockKind(file, field, name string) (sim.BlockKind, error) {
	if slices.Contains(sim.BlockOrder(), sim.BlockKind(name)) {
		return sim.BlockKind(name), nil
	}
	return "", fieldError(file, field, "unknown block %q", name)
}

func bugType(file, field, name string) (sim.BugType, error) {
	if slices.Contains(sim.BugTypes(), sim.BugType(name)) {
		return sim.BugType(name), nil
	}
	return "", fieldError(file, field, "unknown bug type %q", name)
}

func fromPublic(file string, pub publicFile) (sim.Level, error) {
	var lvl sim.Level
	var err error
	if lvl.Name, err = required(file, "name", pub.Name); err != nil {
		return lvl, err
	}
	if lvl.Brief, err = required(file, "brief", pub.Brief); err != nil {
		return lvl, err
	}
	if lvl.RunMinutes, err = nonNegative(file, "run_minutes", pub.RunMinutes); err != nil {
		return lvl, err
	}
	if lvl.Runners, err = nonNegative(file, "runners", pub.Runners); err != nil {
		return lvl, err
	}
	if pub.AvailableBlocks == nil {
		return lvl, fieldError(file, "available_blocks", "missing")
	}
	if pub.RequiredBlocks == nil {
		return lvl, fieldError(file, "required_blocks", "missing")
	}
	if pub.Blocks == nil {
		return lvl, fieldError(file, "blocks", "missing")
	}
	for _, name := range pub.AvailableBlocks {
		b, err := blockKind(file, "available_blocks", name)
		if err != nil {
			return lvl, err
		}
		lvl.Available = append(lvl.Available, b)
	}
	for _, name := range pub.RequiredBlocks {
		b, err := blockKind(file, "required_blocks", name)
		if err != nil {
			return lvl, err
		}
		if !slices.Contains(lvl.Available, b) {
			return lvl, fieldError(file, "required_blocks", "%q is not in available_blocks", name)
		}
		lvl.Required = append(lvl.Required, b)
	}
	lvl.Blocks = map[sim.BlockKind]sim.BlockSpec{}
	for _, name := range sortedKeys(pub.Blocks) {
		b, err := blockKind(file, "blocks", name)
		if err != nil {
			return lvl, err
		}
		if !slices.Contains(lvl.Available, b) {
			return lvl, fieldError(file, "blocks", "%q is not in available_blocks", name)
		}
		spec := pub.Blocks[name]
		field := "blocks." + name
		var s sim.BlockSpec
		if s.Minutes, err = positive(file, field+".minutes", spec.Minutes); err != nil {
			return lvl, err
		}
		if s.Runners, err = positive(file, field+".runners", spec.Runners); err != nil {
			return lvl, err
		}
		lvl.Blocks[b] = s
	}
	for _, b := range lvl.Available {
		if _, ok := lvl.Blocks[b]; !ok {
			return lvl, fieldError(file, "blocks."+string(b), "missing for an available block")
		}
	}
	return lvl, nil
}

func addTuning(file string, tun tuningFile, lvl *sim.Level) error {
	var err error
	iv, err := required(file, "commit_interval_minutes", tun.CommitIntervalMinutes)
	if err != nil {
		return err
	}
	if lvl.CommitIntervalMin, err = nonNegative(file, "commit_interval_minutes.min", iv.Min); err != nil {
		return err
	}
	if lvl.CommitIntervalMax, err = nonNegative(file, "commit_interval_minutes.max", iv.Max); err != nil {
		return err
	}
	if lvl.CommitIntervalMin > lvl.CommitIntervalMax {
		return fieldError(file, "commit_interval_minutes", "min %d is above max %d", lvl.CommitIntervalMin, lvl.CommitIntervalMax)
	}
	if lvl.BugMix, err = bugRates(file, "bug_mix", tun.BugMix); err != nil {
		return err
	}
	total := 0
	for _, bt := range sim.BugTypes() {
		total += lvl.BugMix[bt]
	}
	if total > 1000 {
		return fieldError(file, "bug_mix", "sums to %d, above 1000", total)
	}
	if tun.Blocks == nil {
		return fieldError(file, "blocks", "missing")
	}
	for _, name := range sortedKeys(tun.Blocks) {
		b, err := blockKind(file, "blocks", name)
		if err != nil {
			return err
		}
		spec, ok := lvl.Blocks[b]
		if !ok {
			return fieldError(file, "blocks", "%q is not in available_blocks", name)
		}
		t := tun.Blocks[name]
		field := "blocks." + name
		if spec.Catch, err = bugRates(file, field+".catch", t.Catch); err != nil {
			return err
		}
		if spec.Flaky, err = required(file, field+".flaky", t.Flaky); err != nil {
			return err
		}
		if err := rate(file, field+".flaky", spec.Flaky); err != nil {
			return err
		}
		lvl.Blocks[b] = spec
	}
	for _, b := range lvl.Available {
		if _, ok := tun.Blocks[string(b)]; !ok {
			return fieldError(file, "blocks."+string(b), "missing for an available block")
		}
	}
	if lvl.FlakyTimeoutMinutes, err = nonNegative(file, "flaky_timeout_minutes", tun.FlakyTimeoutMinutes); err != nil {
		return err
	}
	if lvl.IncidentDelayMinutes, err = bugNumbers(file, "incident_delay_minutes", tun.IncidentDelayMinutes); err != nil {
		return err
	}
	if lvl.DeployPoints, err = nonNegative(file, "deploy_points", tun.DeployPoints); err != nil {
		return err
	}
	if lvl.BugPenalty, err = bugNumbers(file, "bug_penalty", tun.BugPenalty); err != nil {
		return err
	}
	if lvl.DowntimePenaltyPerMinute, err = nonNegative(file, "downtime_penalty_per_minute", tun.DowntimePenaltyPerMinute); err != nil {
		return err
	}
	if len(tun.StarThresholds) != 3 {
		return fieldError(file, "star_thresholds", "needs exactly 3 scores, got %d", len(tun.StarThresholds))
	}
	copy(lvl.StarThresholds[:], tun.StarThresholds)
	if lvl.StarThresholds[0] > lvl.StarThresholds[1] || lvl.StarThresholds[1] > lvl.StarThresholds[2] {
		return fieldError(file, "star_thresholds", "%v is not ascending", lvl.StarThresholds)
	}
	return nil
}

// bugRates reads a map of bug type to thousandths. Types may be omitted (0).
func bugRates(file, field string, in map[string]int) (map[sim.BugType]int, error) {
	out := map[sim.BugType]int{}
	for _, name := range sortedKeys(in) {
		bt, err := bugType(file, field, name)
		if err != nil {
			return nil, err
		}
		if err := rate(file, field+"."+name, in[name]); err != nil {
			return nil, err
		}
		out[bt] = in[name]
	}
	return out, nil
}

// bugNumbers reads a map that must name every bug type with a non-negative number.
func bugNumbers(file, field string, in map[string]int) (map[sim.BugType]int, error) {
	if in == nil {
		return nil, fieldError(file, field, "missing")
	}
	out := map[sim.BugType]int{}
	for _, name := range sortedKeys(in) {
		bt, err := bugType(file, field, name)
		if err != nil {
			return nil, err
		}
		if in[name] < 0 {
			return nil, fieldError(file, field+"."+name, "is %d, must not be negative", in[name])
		}
		out[bt] = in[name]
	}
	for _, bt := range sim.BugTypes() {
		if _, ok := out[bt]; !ok {
			return nil, fieldError(file, field+"."+string(bt), "missing")
		}
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
