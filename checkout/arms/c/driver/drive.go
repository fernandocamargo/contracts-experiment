package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Root      string
	Task      string
	Folders   []string
	RecordDir string
	Model     string
	Calls     int
	Timeout   time.Duration
	Variant   string
	OrderPath string
}

type Summary struct {
	Variant         string         `json:"variant"`
	Status          string         `json:"status"`
	Calls           int            `json:"calls"`
	FailedAnswers   map[string]int `json:"failed_answers"`
	UnassignedShare float64        `json:"unassigned_share"`
	EditErrors      int            `json:"edit_errors"`
	// RepeatedHelpers counts the helper declarations that the driver dropped, because types or functions own the name.
	RepeatedHelpers int `json:"repeated_helpers"`
	// DroppedQuotes counts the quotes of the work order that were absent from the task. The driver dropped them (#1520).
	DroppedQuotes int       `json:"dropped_quotes"`
	Findings      []Finding `json:"findings"`
}

type Attempt struct {
	Answer      string    `json:"answer"`
	Findings    []Finding `json:"findings"`
	FailureKind string    `json:"failure_kind,omitempty"`
	Error       string    `json:"error,omitempty"`
}

type run struct {
	config   Config
	model    *Model
	folders  []Folder
	order    Order
	attempts map[string][]Attempt
	marks    map[string]DeclarationChange
	initial  map[string]Attempt
	pending  map[string]Finding
	repeated *int
	task     string
	apis     map[string]string
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

// DeclareJob tells the model what goes in each field of a declarations answer.
const DeclareJob = "In types, write each manifest type as data: its fields, or its underlying type. " +
	"In helpers, write the Go source of the other types, functions, constants and variables that the contracts need, or an empty string. " +
	"Never write prose, a manifest type or a slot function in helpers."

// RepairJob starts the job of a repair.
const RepairJob = "Repair the answer with the findings and the earlier attempts. "

// FillJob tells the model what goes in each field of a fill answer, with the slots' names.
func FillJob(slots []Slot) string {
	names := make([]string, 0, len(slots))
	for _, slot := range slots {
		names = append(names, "functions."+slot.Name)
	}
	return "For each slot, write the Go source of the whole function, with its doc comment, its name, its signature and its body, in " +
		strings.Join(names, ", ") + ". An optional slot can be null: the build keeps its default. " +
		"In helpers, write the Go source of new helper functions, constants and variables, or an empty string. " +
		"Never write prose, a manifest type or a slot function in helpers."
}

func (r *run) input(folder Folder, slots []Slot, declare bool) (Document, error) {
	fields := map[string]any{"feature": folder.Feature, "slots": slots, "example": example(folder)}
	if r.config.Variant == "C-repaired" && !declare {
		fields["task"], fields["unassigned"] = r.task, r.order.Unassigned
	}
	if r.config.Variant != "C-bare" {
		fields["reference"] = reference(folder, slots)
	}
	if r.config.Variant == "C-prose" {
		if text := skill(folder); text != "" {
			fields["skill"] = text
		}
	}
	job := FillJob(slots)
	if declare {
		job = DeclareJob
		fields["types"], fields["quotes"], fields["unassigned"] = folder.Types, r.order.Folders[folder.Folder], r.order.Unassigned
		views := map[string]string{}
		for _, earlier := range r.folders {
			if earlier.Folder == folder.Folder {
				break
			}
			raw, err := os.ReadFile(filepath.Join(r.config.Root, earlier.Folder, "contracts.go"))
			if err != nil {
				return Document{}, err
			}
			views[earlier.Folder] = declarations(string(raw), earlier)
		}
		fields["views"] = views
	} else {
		raw, err := os.ReadFile(filepath.Join(r.config.Root, folder.Folder, "contracts.go"))
		if err != nil {
			return Document{}, err
		}
		fields["file"] = string(raw)
		quotes := map[string][]string{}
		for _, slot := range slots {
			quotes[slot.Name] = r.order.Folders[folder.Folder].Slots[slot.Name]
		}
		fields["quotes"] = quotes
	}
	if r.config.Variant == "C-text" {
		if declare {
			job = "Write Go source declaring every manifest type and package helper, without contracts."
		} else {
			job = "Write Go source with the supplied contract signatures and bodies plus any new package helpers; omit optional contracts to keep the default."
		}
	}
	return Document{job, fields}, nil
}

func (r *run) change(ctx context.Context, folder Folder, slots []Slot, declare bool, findings []Finding) (string, error) {
	path := filepath.Join(r.config.Root, folder.Folder, "contracts.go")
	before, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	input, err := r.input(folder, slots, declare)
	if err != nil {
		return "", err
	}
	if r.config.Variant == "C-repaired" {
		if len(findings) > 0 {
			input.Fields["task"], input.Fields["unassigned"] = r.task, r.order.Unassigned
		}
		api, err := r.platformAPI(ctx, folder)
		if err != nil {
			return "", err
		}
		input.Fields["api"] = api
	}
	stage, key := "fill", owner(folder, slots[0].Name)
	doc := FillSchema(slots)
	if declare {
		stage, key, doc = "declare", owner(folder, ""), DeclarationsSchema(folder.Types)
	}
	if len(findings) > 0 {
		stage = "repair"
		input.Job = RepairJob + FillJob(slots)
		if declare {
			input.Job = RepairJob + DeclareJob
		}
		if r.config.Variant == "C-text" {
			input.Job = "Repair this owner's Go source using its findings and earlier attempts, returning only Go source for the owner's declarations or supplied contracts and preserving contract signatures."
		}
		input.Fields["file"], input.Fields["findings"], input.Fields["attempts"] = string(before), findings, r.attempts[key]
		changes := map[string]DeclarationChange{}
		for _, slot := range slots {
			if change, ok := r.marks[folder.Folder+"#"+slot.Name]; ok {
				changes[slot.Name] = change
			}
		}
		if len(changes) > 0 {
			input.Fields["declaration_changes"] = changes
		}
	}
	var candidate string
	var parsed Answer
	answer, err := r.model.call(ctx, stage, key, input, doc, r.config.Variant == "C-text", func(raw []byte) error {
		var answer Answer
		var err error
		if r.config.Variant == "C-text" {
			answer, err = textAnswer(string(raw), folder, slots, declare)
		} else {
			err = json.Unmarshal(raw, &answer)
		}
		if err != nil {
			return err
		}
		candidate, err = splice(path, string(before), folder, answer, declare)
		parsed = answer
		return err
	})
	if stageError(err) != nil {
		return "", err
	}
	r.answerFinding(folder, key, err)
	if len(findings) == 0 && r.initial != nil {
		r.initial[key] = attempt(string(answer), err)
	}
	if err != nil {
		return string(answer), err
	}
	if err := os.WriteFile(path, []byte(candidate), 0o644); err != nil {
		return "", err
	}
	if r.repeated != nil && r.config.Variant != "C-text" {
		*r.repeated += len(RepeatedHelpers(parsed.Helpers, folder))
	}
	if declare {
		for slot, change := range changedUsers(string(before), candidate, folder) {
			r.marks[folder.Folder+"#"+slot] = change
		}
	}
	if _, err := Generate(ctx, r.config.Root); ctx.Err() != nil {
		return "", err
	}
	return string(answer), nil
}

// A rejected answer leaves the source in place for the six checks and the next repair round.
func stageError(err error) error {
	var rejected *failure
	if errors.As(err, &rejected) {
		return nil
	}
	return err
}

func attempt(answer string, err error) Attempt {
	result := Attempt{Answer: answer}
	var rejected *failure
	if errors.As(err, &rejected) {
		result.FailureKind, result.Error = rejected.kind, rejected.Error()
	}
	return result
}

func (r *run) answerFinding(folder Folder, key string, err error) {
	if r.pending == nil {
		r.pending = map[string]Finding{}
	}
	var rejected *failure
	if errors.As(err, &rejected) {
		code := rejected.kind
		r.pending[key] = Finding{Check: "answer", Folder: folder.Folder, Code: &code, Message: rejected.Error(), Owner: key}
	} else {
		delete(r.pending, key)
	}
}

func (r *run) check(ctx context.Context) ([]Finding, error) {
	findings, err := Check(ctx, r.config.Root, r.folders)
	if r.config.Variant == "C-repaired" {
		for i := range findings {
			if key := sharedTypeOwner(r.config.Root, findings[i], r.folders); key != "" {
				findings[i].Owner = key
				findings[i].Folder = strings.SplitN(key, "#", 2)[0]
			}
		}
	}
	for _, key := range sortedKeys(r.pending) {
		findings = append(findings, r.pending[key])
	}
	return findings, err
}

func (r *run) whole(ctx context.Context) error {
	properties, required := map[string]any{}, []string{}
	inputs := map[string]any{}
	for _, folder := range r.folders {
		if r.order.Folders[folder.Folder].Outcome != "ready" {
			continue
		}
		folderSchema := FillSchema(folder.Slots)
		folderSchema["properties"].(map[string]any)["types"] = DeclarationsSchema(folder.Types)["properties"].(map[string]any)["types"]
		folderSchema["required"] = []string{"types", "helpers", "functions"}
		delete(folderSchema, "$id")
		delete(folderSchema, "$schema")
		properties[folder.Folder] = folderSchema
		required = append(required, folder.Folder)
		input, err := r.input(folder, folder.Slots, true)
		if err != nil {
			return err
		}
		input.Fields["file"] = ""
		inputs[folder.Folder] = input.Fields
	}
	if len(required) == 0 {
		return nil
	}
	doc := closed(map[string]any{"folders": closed(properties, required)}, []string{"folders"})
	doc["$defs"] = schema("declarations")["$defs"]
	input := Document{"Return types, helpers and one whole function per slot in functions with its name and signature, excluding manifest types and slot names from helpers.", map[string]any{"folders": inputs}}
	candidates := map[string]string{}
	rawAnswer, err := r.model.call(ctx, "whole", "all", input, doc, false, func(raw []byte) error {
		var answer struct {
			Folders map[string]Answer `json:"folders"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			return err
		}
		for _, folder := range r.folders {
			each, ok := answer.Folders[folder.Folder]
			if !ok {
				continue
			}
			path := filepath.Join(r.config.Root, folder.Folder, "contracts.go")
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			initial, err := splice(path, string(raw), folder, Answer{Types: each.Types, Helpers: each.Helpers}, true)
			if err != nil {
				return err
			}
			final, err := splice(path, initial, folder, Answer{Functions: each.Functions}, false)
			if err != nil {
				return err
			}
			candidates[path] = final
		}
		return nil
	})
	if stageError(err) != nil {
		return err
	}
	if r.initial != nil {
		for _, folder := range r.folders {
			if r.order.Folders[folder.Folder].Outcome != "ready" {
				continue
			}
			r.initial[owner(folder, "")] = attempt(string(rawAnswer), err)
			r.answerFinding(folder, owner(folder, ""), err)
			for _, group := range folder.Groups {
				r.initial[owner(folder, group[0])] = attempt(string(rawAnswer), err)
				r.answerFinding(folder, owner(folder, group[0]), err)
			}
		}
	}
	if err != nil {
		return err
	}
	for _, path := range sortedKeys(candidates) {
		if err := os.WriteFile(path, []byte(candidates[path]), 0o644); err != nil {
			return err
		}
		if _, err := Generate(ctx, r.config.Root); ctx.Err() != nil {
			return err
		}
	}
	return nil
}

func byOwner(findings []Finding) map[string][]Finding {
	owners := map[string][]Finding{}
	for _, finding := range findings {
		owners[finding.Owner] = append(owners[finding.Owner], finding)
	}
	return owners
}

func sameFinding(before, after []Finding) bool {
	for _, a := range before {
		for _, b := range after {
			ac, bc := "", ""
			if a.Code != nil {
				ac = *a.Code
			}
			if b.Code != nil {
				bc = *b.Code
			}
			if a.Check == b.Check && ac == bc && a.Message == b.Message {
				return true
			}
		}
	}
	return false
}

func sameFindings(before, after []Finding) bool {
	type identity struct {
		check, code, message, file string
		line                       int
	}
	set := func(findings []Finding) map[identity]bool {
		result := map[identity]bool{}
		for _, finding := range findings {
			code := ""
			if finding.Code != nil {
				code = *finding.Code
			}
			file, line := "", 0
			if finding.File != nil {
				file = *finding.File
			}
			if finding.Line != nil {
				line = *finding.Line
			}
			result[identity{finding.Check, code, finding.Message, file, line}] = true
		}
		return result
	}
	a, b := set(before), set(after)
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for finding := range a {
		if !b[finding] {
			return false
		}
	}
	return true
}

func (r *run) repair(ctx context.Context) ([]Finding, error) {
	findings, err := r.check(ctx)
	if err != nil {
		return findings, err
	}
	for key, answer := range r.initial {
		answer.Findings = byOwner(findings)[key]
		r.attempts[key] = append(r.attempts[key], answer)
	}
	stalls := map[string]int{}
	for len(findings) > 0 {
		before := byOwner(findings)
		answered := map[string]Attempt{}
		comparison := map[string][]Finding{}
		// All declarations precede all groups, even across folders.
		for _, declare := range []bool{true, false} {
			for _, folder := range r.folders {
				groups := folder.Groups
				if declare {
					groups = [][]string{{}}
				}
				for _, group := range groups {
					key := owner(folder, "")
					if !declare {
						key = owner(folder, group[0])
					}
					if len(before[key]) == 0 {
						continue
					}
					comparison[key] = before[key]
					slots := groupSlots(folder, group)
					if declare {
						slots = folder.Slots
					}
					answer, err := r.change(ctx, folder, slots, declare, before[key])
					if stageError(err) != nil {
						return findings, err
					}
					answered[key] = attempt(answer, err)
					if declare {
						// Refresh failures before deciding which marked slots still need repair.
						findings, err = r.check(ctx)
						if err != nil {
							return findings, err
						}
						before = byOwner(findings)
					}
				}
			}
		}
		if len(answered) == 0 {
			return findings, fmt.Errorf("no owned repair destination")
		}
		next, err := r.check(ctx)
		if err != nil {
			return next, err
		}
		after := byOwner(next)
		for _, key := range sortedKeys(answered) {
			answer := answered[key]
			answer.Findings = after[key]
			r.attempts[key] = append(r.attempts[key], answer)
			same := sameFinding(comparison[key], after[key])
			if r.config.Variant == "C-repaired" {
				same = sameFindings(comparison[key], after[key])
			}
			if same {
				stalls[key]++
			} else {
				stalls[key] = 0
			}
			if stalls[key] >= 2 {
				if r.config.Variant == "C-repaired" {
					return next, fmt.Errorf("stalled: two repairs left the same findings for %s", key)
				}
				return next, fmt.Errorf("stalled: two repairs left the same finding for %s", key)
			}
		}
		findings = next
	}
	return findings, nil
}

func Drive(ctx context.Context, config Config) (summary Summary, err error) {
	if config.Variant != "" && config.Variant != "C-repaired" && config.Variant != "C-bare" && config.Variant != "C-prose" && config.Variant != "C-text" && config.Variant != "C-whole" && config.Variant != "null" && config.Variant != "perfect" {
		return summary, fmt.Errorf("unknown VARIANT %q", config.Variant)
	}
	if config.Variant == "perfect" {
		started := time.Now()
		perfectCtx, cancel := context.WithTimeout(ctx, config.Timeout)
		defer cancel()
		root, e := filepath.Abs(config.Root)
		if e != nil {
			return summary, e
		}
		task, e := filepath.Abs(config.Task)
		if e != nil {
			return summary, e
		}
		executable, e := os.Executable()
		if e != nil {
			return summary, e
		}
		args := []string{filepath.Join(filepath.Dir(executable), "perfect"), "-root", root, "-task", task}
		args = append(args, config.Folders...)
		raw, e := command(perfectCtx, root, args...)
		if e != nil {
			return summary, fmt.Errorf("perfect order: %w: %s", e, raw)
		}
		if e := os.MkdirAll(config.RecordDir, 0o755); e != nil {
			return summary, e
		}
		config.OrderPath = filepath.Join(config.RecordDir, "perfect-order.json")
		if e := os.WriteFile(config.OrderPath, raw, 0o644); e != nil {
			return summary, e
		}
		config.Timeout -= time.Since(started)
	}
	root, err := filepath.Abs(config.Root)
	if err != nil {
		return summary, err
	}
	config.Root = root
	ctx, cancel := context.WithTimeout(ctx, config.Timeout)
	defer cancel()
	record, err := OpenRecord(config.RecordDir)
	if err != nil {
		return summary, err
	}
	defer record.Close()
	model, err := NewModel(config.Model, config.Calls, record)
	if err != nil {
		return summary, err
	}
	summary.FailedAnswers = map[string]int{}
	summary.Variant = config.Variant
	repeatedHelpers := 0
	defer func() {
		summary.Calls = model.Calls
		summary.RepeatedHelpers = repeatedHelpers
		summary.Status = "passed"
		if err != nil {
			summary.Status = err.Error()
		}
		if raw, e := os.ReadFile(filepath.Join(config.RecordDir, "calls.jsonl")); e == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				var call Call
				if json.Unmarshal([]byte(line), &call) == nil && call.FailureKind != "" {
					summary.FailedAnswers[call.FailureKind]++
				}
			}
		}
		if e := writeJSON(filepath.Join(config.RecordDir, "summary.json"), summary); e != nil && err == nil {
			err = e
		}
	}()
	folders, err := Manifest(ctx, root, config.Folders)
	if err != nil {
		return summary, err
	}
	if len(folders) == 0 {
		return summary, errors.New("no folders")
	}
	if err = writeJSON(filepath.Join(config.RecordDir, "manifest.json"), folders); err != nil {
		return summary, err
	}
	task, err := os.ReadFile(config.Task)
	if err != nil {
		return summary, err
	}
	var order Order
	switch {
	case config.OrderPath != "":
		raw, e := os.ReadFile(config.OrderPath)
		if e != nil {
			return summary, e
		}
		var value any
		if e = json.Unmarshal(raw, &value); e != nil {
			return summary, e
		}
		if e = validate(OrderSchema(folders), value); e != nil {
			return summary, e
		}
		if e = json.Unmarshal(raw, &order); e != nil {
			return summary, e
		}
	case config.Variant == "null":
		order = NullOrder(string(task), folders)
	default:
		order, err = model.Interpret(ctx, string(task), folders)
	}
	if err != nil {
		return summary, err
	}
	auditOrder(string(task), &order)
	summary.DroppedQuotes = len(order.Dropped)
	if len(task) > 0 {
		for _, quote := range order.Unassigned {
			summary.UnassignedShare += float64(len(quote)) / float64(len(task))
		}
	}
	if err = writeJSON(filepath.Join(config.RecordDir, "order.json"), order); err != nil {
		return summary, err
	}
	for _, folder := range folders {
		section := order.Folders[folder.Folder]
		if section.Outcome != "request" {
			continue
		}
		text := fmt.Sprintf("# Request for a contract\n\n## The need\n%s\n\n## Why no contract fits\n%s\n\n## The decision the contract asks for\n%s\n\n## The proposed signature\n%s\n\n## What the build must guarantee around it\n%s\n", strings.Join(section.Need, "\n"), section.Why, section.Decision, section.Signature, section.Guarantees)
		if err = os.WriteFile(filepath.Join(root, folder.Folder, "REQUEST.md"), []byte(text), 0o644); err != nil {
			return summary, err
		}
	}
	if _, err = Generate(ctx, root); ctx.Err() != nil {
		return summary, err
	}
	r := run{config: config, model: model, folders: folders, order: order, attempts: map[string][]Attempt{}, marks: map[string]DeclarationChange{}, initial: map[string]Attempt{}, repeated: &repeatedHelpers}
	if config.Variant == "C-repaired" {
		r.task = string(task)
	}
	if config.Variant == "C-whole" {
		err = stageError(r.whole(ctx))
	} else {
		for _, folder := range folders {
			if order.Folders[folder.Folder].Outcome != "ready" {
				continue
			}
			_, changeErr := r.change(ctx, folder, folder.Slots, true, nil)
			if err = stageError(changeErr); err != nil {
				break
			}
		}
		for _, folder := range folders {
			if err != nil {
				break
			}
			if order.Folders[folder.Folder].Outcome != "ready" {
				continue
			}
			for _, group := range folder.Groups {
				_, changeErr := r.change(ctx, folder, groupSlots(folder, group), false, nil)
				if err = stageError(changeErr); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
	}
	if err == nil {
		summary.Findings, err = r.repair(ctx)
	}
	// Finish regenerates within the same wall-clock budget, including unsuccessful runs.
	if raw, e := Generate(ctx, root); e != nil && err == nil {
		err = fmt.Errorf("finish: %w: %s", e, raw)
	}
	return summary, err
}
