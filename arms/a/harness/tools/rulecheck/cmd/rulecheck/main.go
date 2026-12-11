package main

import (
	"fmt"
	"os"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/tools/rulecheck"
)

func main() {
	root := "."
	if len(os.Args) > 1 && os.Args[1] != "./..." {
		root = os.Args[1]
	}
	findings, err := rulecheck.CheckDir(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "rulecheck error: %v\n", err)
		os.Exit(2)
	}
	if len(findings) == 0 {
		fmt.Println("rulecheck: 0 findings")
		return
	}
	for _, f := range findings {
		fmt.Println(f.String())
	}
	fmt.Fprintf(os.Stderr, "rulecheck: %d violation(s) found\n", len(findings))
	os.Exit(1)
}
