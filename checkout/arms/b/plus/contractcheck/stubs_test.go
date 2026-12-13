package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnfinishedContracts(t *testing.T) {
	cases := []struct {
		name, spec, code, want string
	}{
		{"unchanged", `{"route":"POST /x"}`, `func Steps() { return Output{}, errors.New("not decided yet") }`, "B07"},
		{"message changed", `{"route":"POST /x"}`, `func Steps() { return Output{}, errors.New("implement this") }`, "B07"},
		{"format and comments changed", `{"route":"POST /x"}`, "func Steps() {\n// decision pending\nreturn Output { /* empty */ },\nerrors.New(\n`different text`,\n) // later\n}", "B07"},
		{"consumer", `{"kind":"consumer","topic":"events"}`, `func Handle() { return errors.New("TODO") }`, "B07"},
		{"consumer identity stub", `{"kind":"consumer","topic":"events"}`, `func Identify() { return "" }`, "B07"},
		{"projection order stub", `{"kind":"projection","topic":"events","view":"orders"}`, `func Order() { return "", 0 }`, "B07"},
		{"projection update stub", `{"kind":"projection","topic":"events","view":"orders"}`, `func Project() { return view, nil }`, "B07"},
		{"saga initial state stub", `{"kind":"saga","route":"POST /x","deadline":"5s","steps":[{"name":"reserve"}]}`, `func Begin() { return State{} }`, "B07"},
		{"apply", `{"route":"PATCH /x/{id}","work":"apply","resource":{"table":"x","param":"id"}}`, `func Apply() { return resource, Output{}, errors.New("TODO") }`, "B07"},
		{"claim", `{"route":"POST /x/{id}","work":"claim","resource":{"table":"x","param":"id"}}`, `func Claim() { return resource, Output{}, errors.New("TODO") }`, "B07"},
		{"process", `{"route":"POST /x","work":"process","capacity":{"waiting":1,"workers":1}}`, `func Process() { return errors.New("TODO") }`, "B07"},
		{"saga step undo and finish", `{"kind":"saga","route":"POST /x","deadline":"5s","steps":[{"name":"reserve-items","undo":true}]}`,
			`func StepReserveItems() { return errors.New("TODO") }
func UndoReserveItems() { return errors.New("TODO") }
func Finish() { return Output{}, errors.New("TODO") }`, "B07,B07,B07"},
		{"finished", `{"route":"POST /x"}`, `func Steps() { return Output{}, nil }`, ""},
		{"comment mentions old message", `{"route":"POST /x"}`, `// not decided yet
func Steps() { return Output{}, nil }`, ""},
		{"helper is not a contract", `{"route":"POST /x"}`, `func Steps() { return Output{}, nil }
func helper() error { return errors.New("not decided yet") }`, ""},
		{"different contract set", `{"kind":"consumer","topic":"events"}`, `func Steps() { return Output{}, errors.New("not decided yet") }`, ""},
		{"method is not a contract", `{"route":"POST /x"}`, `func (x T) Steps() { return Output{}, errors.New("not decided yet") }`, ""},
		{"real decision returns an error", `{"route":"POST /x"}`, `func Steps() { return Output{Status: "rejected"}, errors.New("not decided yet") }`, ""},
		{"no-op and identity decisions", `{"route":"POST /x","idempotent":true}`, `func Validate() { return nil }
func Authorize() { return nil }
func Same() { return input }
func Steps() { return Output{}, nil }`, ""},
		{"optional defaults retained", `{"kind":"consumer","topic":"events"}`, `func Handle() { return nil }
func Transient(err error) bool { return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout) }
func Poison(err error) bool { return errors.Is(err, platform.ErrRejected) }`, ""},
		{"optional defaults omitted", `{"kind":"consumer","topic":"events"}`, `func Handle() { return nil }`, ""},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			if got := rules(t, folder(t, each.spec, "package x\n"+each.code)); got != each.want {
				t.Errorf("got %q, want %q", got, each.want)
			}
		})
	}
}

func TestStubFindingKeepsTheMessage(t *testing.T) {
	root := folder(t, `{"route":"POST /x"}`, "package x\nfunc Steps() { return Output{}, errors.New(\"changed\") }")
	findings, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings: %v", findings)
	}
	want := filepath.Join(root, "feature", "contracts.go") + ":2:1: [B07] a contract is still a stub ('not decided yet') | FIX: write its decision (REFERENCE.md)."
	if got := findings[0].String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStubInAnotherSourceFileIsFound(t *testing.T) {
	root := folder(t, `{"route":"POST /x"}`, "package x\n")
	dir := filepath.Join(root, "feature")
	code := []byte("package x\nfunc Steps() { return Output{}, errors.New(\"changed\") }\n")
	if err := os.WriteFile(filepath.Join(dir, "decision.go"), code, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := rules(t, root); got != "B07" {
		t.Fatalf("got %q, want B07", got)
	}
}

func TestStubCheckSkipsRequestsAndTests(t *testing.T) {
	root := folder(t, `{"route":"POST /x"}`, "package x\nfunc Steps() { return Output{}, nil }")
	dir := filepath.Join(root, "feature")
	code := []byte("package x\nfunc Steps() { return Output{}, errors.New(\"changed\") }\n")
	for _, name := range []string{"decision_test.go", "zz_generated.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), code, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := rules(t, root); got != "" {
		t.Fatalf("excluded sources got %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "contracts.go"), code, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "REQUEST.md"), []byte("Needs a new contract.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := rules(t, root); got != "" {
		t.Fatalf("request got %q", got)
	}
}

func TestStubManifestFailureIsReported(t *testing.T) {
	root := folder(t, `{"route":"invalid"}`, "package x\n")
	_, err := Check(root)
	if err == nil || !strings.Contains(err.Error(), "generator stub manifest:") || !strings.Contains(err.Error(), "route must be") {
		t.Fatalf("got %v, want the generator error", err)
	}
}
