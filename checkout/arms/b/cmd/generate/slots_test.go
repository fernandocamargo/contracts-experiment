package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestManifestIncludesOptionalSlotsWithoutReadingContracts(t *testing.T) {
	root := t.TempDir()
	feature(t, root, "consume", `{"kind":"consumer","topic":"events"}`, "invalid Go")
	dir := filepath.Join(root, "features")
	if err := os.Mkdir(filepath.Clean(filepath.Join(dir, "request")), 0o750); err != nil {
		t.Fatal(err)
	}
	got, err := slotsManifest([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(got[0].Slots))
	bodies := make([]string, 0, len(got[0].Slots))
	for _, slot := range got[0].Slots {
		names = append(names, slot.Name)
		bodies = append(bodies, slot.Stub)
	}
	if !reflect.DeepEqual(names, []string{"Identify", "Handle", "Poison", "Transient"}) || !got[0].Slots[2].Optional || got[0].Slots[0].Optional {
		t.Fatalf("slots: %+v", got[0].Slots)
	}
	if want := []string{`return ""`, `return errors.New("not decided yet")`,
		`return errors.Is(err, platform.ErrRejected)`,
		`return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)`}; !reflect.DeepEqual(bodies, want) {
		t.Fatalf("stub bodies: %q, want %q", bodies, want)
	}
	if string(got[0].Feature) != `{"kind":"consumer","topic":"events"}` || got[1].Feature != nil {
		t.Fatalf("features: %+v", got)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	if _, statError := os.Stat(filepath.Clean(filepath.Join(dir, "consume", "zz_generated.go"))); !errors.Is(statError, os.ErrNotExist) {
		t.Fatal("manifest generated a file")
	}
}

func TestManifestSagaGroupAndProjectionOrder(t *testing.T) {
	root := t.TempDir()
	feature(t, root, "a-route", `{"route":"GET /x/{id}","resource":{"view":"v","param":"id"},"idempotent":true}`, "")
	feature(t, root, "z-view", `{"kind":"projection","topic":"events","view":"v"}`, "")
	feature(t, root, "saga", `{"kind":"saga","route":"POST /o","deadline":"5s","steps":[{"name":"reserve","undo":true}]}`, "")
	got, err := slotsManifest([]string{filepath.Join(root, "features")})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Kind != "projection" {
		t.Fatalf("order: %+v", got)
	}
	if got[1].Slots[1].Name != "Authorize" || !reflect.DeepEqual(got[1].Groups, [][]string{{"Validate"}, {"Same"}, {"Authorize"}, {"Steps"}, {"Transient"}}) {
		t.Fatalf("HTTP vocabulary or pipeline order: %+v", got[1])
	}
	want := [][]string{{"Validate"}, {"Authorize"}, {"Same"}, {"Begin", "StepReserve", "UndoReserve", "Finish"}, {"Transient"}}
	if !reflect.DeepEqual(got[2].Groups, want) {
		t.Fatalf("groups: %v", got[2].Groups)
	}
}

func TestSelectedFolderCanBeNamedFeatures(t *testing.T) {
	root := t.TempDir()
	feature(t, root, "features", `{"route":"GET /features"}`, "")
	path := filepath.Join(root, "features", "features")
	got, err := slotsManifest([]string{path + string(filepath.Separator)})
	if err != nil || len(got) != 1 || got[0].Kind != "http" {
		t.Fatalf("%+v: %v", got, err)
	}
	if removalError := os.Remove(filepath.Clean(filepath.Join(path, "feature.json"))); removalError != nil {
		t.Fatal(removalError)
	}
	got, err = slotsManifest([]string{path})
	if err != nil || len(got) != 1 || got[0].Feature != nil {
		t.Fatalf("request: %+v: %v", got, err)
	}
}
