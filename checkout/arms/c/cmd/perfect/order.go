package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/c/driver"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

// These boundaries are the generator's fixed text grammar, not a classifier of prose.
var numberedItem = regexp.MustCompile(`(?m)^\d+\. `)
var bulletItem = regexp.MustCompile(`(?m)^- `)

func section(text, title string) string {
	_, rest, found := strings.Cut(text, "\n## "+title+"\n\n")
	if !found {
		return ""
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return strings.TrimSpace(body)
}

func paragraph(text, prefix string) string {
	start := strings.Index(text, prefix)
	if start < 0 {
		return ""
	}
	body, _, _ := strings.Cut(text[start:], "\n\n")
	return strings.TrimSpace(body)
}

func items(text string, pattern *regexp.Regexp) []string {
	indices := pattern.FindAllStringIndex(text, -1)
	var result []string
	for i, index := range indices {
		end := len(text)
		if i+1 < len(indices) {
			end = indices[i+1][0]
		}
		result = append(result, strings.TrimSpace(text[index[0]:end]))
	}
	return result
}

type assignment struct {
	section driver.Section
	empty   map[string]string
	err     error
}

func (a *assignment) put(slot string, quotes ...string) {
	if _, exists := a.section.Slots[slot]; !exists {
		a.err = fmt.Errorf("destination %s is absent from the manifest", slot)
		return
	}
	for _, quote := range quotes {
		if quote == "" {
			a.err = fmt.Errorf("generator text is missing a quote for %s", slot)
			continue
		}
		a.section.Slots[slot] = append(a.section.Slots[slot], quote)
	}
	delete(a.empty, slot)
}

func (a *assignment) declarations(quotes ...string) {
	for _, quote := range quotes {
		if quote != "" {
			a.section.Declarations = append(a.section.Declarations, quote)
		}
	}
}

func (a *assignment) none(slot, reason string) { a.empty[slot] = reason }

func makeOrder(task tasks.Task, folders []driver.Folder) (driver.Order, map[string]map[string]string, error) {
	order := driver.Order{Version: 1, Folders: map[string]driver.Section{}}
	empty := map[string]map[string]string{}
	paths := make([]string, len(folders))
	for i, folder := range folders {
		paths[i] = folder.Folder
	}
	if !samePaths(paths, taskPaths(task)) {
		return order, empty, fmt.Errorf("manifest folders differ from task %s", task.ID)
	}
	for _, folder := range folders {
		if len(folder.Feature) == 0 || string(folder.Feature) == "null" {
			order.Folders[folder.Folder] = driver.Section{Outcome: "request", Need: []string{task.Text},
				Why:        "This folder has no feature.json, so the build has no contracts for the requested work.",
				Decision:   "Add the missing build contract before implementing this feature.",
				Signature:  "The new contract must express the work quoted in need.",
				Guarantees: "The build must preserve the tenant, delivery, transaction and tracing rules that apply to this work."}
			continue
		}
		a := assignment{section: driver.Section{Outcome: "ready", Slots: map[string][]string{}}, empty: map[string]string{}}
		for _, slot := range folder.Slots {
			a.section.Slots[slot.Name] = []string{}
		}
		if err := assign(task, folder, &a); err != nil {
			return order, empty, err
		}
		if a.err != nil {
			return order, empty, fmt.Errorf("%s: %w", folder.Folder, a.err)
		}
		for _, slot := range folder.Slots {
			if len(a.section.Slots[slot.Name]) == 0 && a.empty[slot.Name] == "" {
				return order, empty, fmt.Errorf("%s: no quote or explanation for %s", folder.Folder, slot.Name)
			}
		}
		order.Folders[folder.Folder], empty[folder.Folder] = a.section, a.empty
	}
	return order, empty, nil
}

func assign(task tasks.Task, folder driver.Folder, a *assignment) error {
	text := task.Text
	data, request, work := section(text, "The data"), section(text, "The request"), section(text, "What it does")
	steps := items(work, numberedItem)
	event := section(text, "The event")
	where := section(text, "Where it goes")
	if folder.Kind == "http" {
		a.declarations(paragraph(text, "**Route:**"), data, request)
		if len(steps) > 0 {
			a.declarations(steps[len(steps)-1])
		}
		if request != "" {
			a.put("Validate", request)
		} else {
			a.none("Validate", "The task specifies no field constraints; the build binds the path and rejects malformed JSON.")
		}
		if task.Family != "authorization" && task.Family != "views" {
			a.put("Authorize", paragraph(text, "**Who may call:**"))
		}
		a.none("Transient", "The task gives no service retry classification; keep the build's default.")
	}
	switch task.Family {
	case "idempotency":
		params := tasks.Decode[tasks.Money](task)
		a.put("Same", paragraph(request, "- The header Idempotency-Key"), section(text, "Repeated requests"))
		a.put("Steps", work)
		a.put("Transient", section(text, "The "+params.Policy.Service))
	case "optimistic", "pessimistic":
		work := task.Feature["work"].(string)
		a.put(strings.ToUpper(work[:1])+work[1:], section(text, "What it does"))
	case "limits":
		a.put("Steps", work, section(text, "The rate limit"))
	case "backpressure":
		a.put("Process", steps[1])
	case "atomicity":
		a.put("Steps", work)
	case "authorization":
		a.put("Authorize", section(text, "Who may do it"))
		a.put("Steps", work)
	case "breaker":
		params := tasks.Decode[tasks.Breaker](task)
		a.put("Steps", work)
		a.put("Transient", section(text, "The "+params.Service))
	case "degradation":
		params := tasks.Decode[tasks.Degrade](task)
		optional := 1
		a.put("Steps", steps[0], steps[len(steps)-1])
		if params.Required != "" {
			optional++
			a.put("Steps", steps[1])
		}
		a.put("Optional", steps[optional], steps[len(steps)-1])
		a.put("Transient", section(text, "The services"))
	case "delivery":
		a.declarations(event, steps[0])
		a.put("Identify", items(event, bulletItem)[0])
		a.put("Handle", steps[0], steps[1])
		a.put("Poison", event, where)
		a.put("Transient", steps[2])
	case "dead-letters":
		a.declarations(event, steps[0])
		a.put("Identify", items(event, bulletItem)[0])
		a.put("Handle", steps[0], steps[3])
		a.put("Poison", event, steps[1], steps[2], where)
		a.put("Transient", steps[2])
	case "views":
		params := tasks.Decode[tasks.Projected](task)
		events, view, route := section(text, "The events"), section(text, "The view"), section(text, "The route")
		a.declarations(events, view)
		if filepath.Base(folder.Folder) == params.Read {
			a.declarations(route)
			a.put("Authorize", paragraph(route, "**Who may call:**"))
			for _, step := range items(route, numberedItem) {
				a.put("Steps", step)
			}
		} else if filepath.Base(folder.Folder) == task.Name {
			a.put("Order", events)
			a.put("Project", view)
			a.put("Poison", events, where)
		} else {
			return fmt.Errorf("unknown view folder %s", folder.Folder)
		}
	case "tracing":
		params := tasks.Decode[tasks.Trace](task)
		switch params.Variant {
		case "quote", "pickup":
			if params.Variant == "quote" {
				a.declarations(steps[2])
			}
			a.put("Steps", work, section(text, "Traces"))
		case "fulfil", "refund":
			a.declarations(event, steps[1])
			a.put("Identify", items(event, bulletItem)[0])
			a.put("Handle", steps[0], steps[1], section(text, "Traces"))
			a.put("Poison", event, where)
			a.put("Transient", steps[2])
		default:
			return fmt.Errorf("unknown tracing variant %s", params.Variant)
		}
	case "sagas":
		params := tasks.Decode[tasks.Flow](task)
		graph := section(text, "The steps")
		lines := items(strings.Split(graph, "\n\nA step starts")[0], bulletItem)
		if len(lines) != len(params.Steps) {
			return fmt.Errorf("saga step text differs from its data")
		}
		key := paragraph(graph, "Each step has a key:")
		failure, deadline := section(text, "When a step fails"), section(text, "The deadline")
		services := section(text, "The services")
		a.declarations(request, graph, section(text, "When every step succeeded"), section(text, "Crashes"))
		a.put("Validate", request)
		a.put("Authorize", paragraph(text, "**Who may call:**"))
		a.put("Same", paragraph(request, "- The header Idempotency-Key"))
		a.put("Begin", request)
		for i, step := range params.Steps {
			name := strings.ToUpper(step.Name[:1]) + step.Name[1:]
			do, undo, hasUndo := strings.Cut(lines[i], " Its undo: ")
			a.put("Step"+name, do, key, failure, deadline, services)
			if tasks.Undoes(step.Name) {
				if !hasUndo {
					return fmt.Errorf("missing undo text for %s", step.Name)
				}
				a.put("Undo"+name, undo, key, failure, deadline, services)
			}
		}
		a.put("Finish", section(text, "When every step succeeded"))
		a.put("Transient", services)
	case "growth":
		params := tasks.Decode[tasks.Growth](task)
		if params.Variant != "webhook" {
			return fmt.Errorf("no ready contracts for growth variant %s", params.Variant)
		}
		delivery := section(text, "Delivery")
		a.declarations(event, section(text, "The request to the partner"), delivery)
		a.put("Identify", items(event, bulletItem)[0])
		a.put("Handle", section(text, "The request to the partner"), section(text, "Signing"), delivery)
		a.put("Poison", event, section(text, "Signing"), delivery, where)
		a.put("Transient", delivery)
	default:
		return fmt.Errorf("unknown task family %s", task.Family)
	}
	return nil
}
