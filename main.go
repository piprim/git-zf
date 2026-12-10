package main

import (
	"fmt"
	"os"

	"github.com/piprim/git-zf/cmd"
	"github.com/piprim/git-zf/tui"
)

func main() {
	// A screen may have split the terminal: give it back whole.
	defer tui.CloseScreen()

	rootCmd, err := cmd.GetRootCmd()
	if err != nil {
		fatalError(err)
	}

	err = cmd.Execute(rootCmd)
	if err != nil {
		fatalError(err)
	}
}

func fatalError(err error) {
	tui.CloseScreen() // os.Exit runs no defer
	fmt.Fprintln(os.Stderr, "error:", err)

	//nolint:revive // It's call by main only.
	os.Exit(1)
}
