// The examples of both arms must pass every hidden test: that checks the hidden tests against a correct answer.
package selfcheck

import (
	"testing"

	a "github.com/fernandocamargo/contracts-experiment/arms/a/service"
	b "github.com/fernandocamargo/contracts-experiment/arms/b/service"
	"github.com/fernandocamargo/contracts-experiment/hidden"
	"github.com/fernandocamargo/contracts-experiment/spec"
)

func TestExamplesPassTheHiddenTests(test *testing.T) {
	for _, task := range spec.All()[:spec.Examples] {
		test.Run("a/"+task.Name, func(test *testing.T) { hidden.Run(test, a.New, task) })
		test.Run("b/"+task.Name, func(test *testing.T) { hidden.Run(test, b.New, task) })
	}
}
