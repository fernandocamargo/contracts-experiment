package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type manifestType struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
}

type manifestSlot struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Comment   string `json:"comment"`
	Optional  bool   `json:"optional"`
	Stub      string `json:"stub"`
}

type manifestFolder struct {
	Folder  string          `json:"folder"`
	Kind    string          `json:"kind"`
	Feature json.RawMessage `json:"feature"`
	Types   []manifestType  `json:"types"`
	Slots   []manifestSlot  `json:"slots"`
	Groups  [][]string      `json:"groups"`
}

// slotsManifest reads only feature.json, so it also works before stubs exist.
func slotsManifest(paths []string) ([]manifestFolder, error) {
	var dirs []string
	for _, path := range paths {
		path = filepath.Clean(path)
		if filepath.Base(path) != "features" || filepath.Base(filepath.Dir(path)) == "features" {
			dirs = append(dirs, path)
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() && entry.Name() != "check" {
				dirs = append(dirs, filepath.Join(path, entry.Name()))
			}
		}
	}
	sort.Strings(dirs)
	manifest := make([]manifestFolder, 0, len(dirs))
	for _, dir := range dirs {
		entry := manifestFolder{Folder: filepath.ToSlash(filepath.Clean(dir)), Types: []manifestType{}, Slots: []manifestSlot{}, Groups: [][]string{}}
		path := filepath.Join(dir, "feature.json")
		raw, err := os.ReadFile(filepath.Clean(path))
		if errors.Is(err, os.ErrNotExist) {
			if _, directoryError := os.Stat(filepath.Clean(dir)); directoryError != nil {
				return nil, directoryError
			}
			manifest = append(manifest, entry)
			continue
		}
		if err != nil {
			return nil, err
		}
		feature, err := read(path)
		if err != nil {
			return nil, err
		}
		entry.Kind, entry.Feature = feature.Kind, json.RawMessage(raw)
		types, slots := feature.contracts()
		for _, each := range types {
			entry.Types = append(entry.Types, manifestType{each.name, each.doc})
		}
		var saga []string
		for _, each := range slots {
			entry.Slots = append(entry.Slots, manifestSlot{each.name, each.signature(), each.doc, !each.required, each.stub})
			if feature.Kind == "saga" && (each.name == "Begin" || each.name == "Finish" || strings.HasPrefix(each.name, "Step") || strings.HasPrefix(each.name, "Undo")) {
				saga = append(saga, each.name)
				if each.name == "Finish" {
					entry.Groups = append(entry.Groups, saga)
				}
			} else {
				entry.Groups = append(entry.Groups, []string{each.name})
			}
		}
		if feature.Kind == "http" && feature.Idempotent && feature.Resource != nil {
			entry.Groups[1], entry.Groups[2] = entry.Groups[2], entry.Groups[1]
		}
		manifest = append(manifest, entry)
	}
	// The view must be declared before the route that reads it.
	sort.SliceStable(manifest, func(i, j int) bool { return manifest[i].Kind == "projection" && manifest[j].Kind != "projection" })
	return manifest, nil
}
