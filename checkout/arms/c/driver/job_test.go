package driver

import (
	"strings"
	"testing"
)

func TestFillJobNamesEverySlotAndTheBody(t *testing.T) {
	job := FillJob([]Slot{{Name: "Validate"}, {Name: "Authorize"}})
	for _, want := range []string{"functions.Validate", "functions.Authorize", "its body", "or an empty string"} {
		if !strings.Contains(job, want) {
			t.Errorf("the fill job lacks %q: %s", want, job)
		}
	}
	for _, want := range []string{"In types", "In helpers", "Never write prose"} {
		if !strings.Contains(DeclareJob, want) {
			t.Errorf("the declare job lacks %q: %s", want, DeclareJob)
		}
	}
}
