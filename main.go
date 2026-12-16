package main

import (
	"fileterm/internal/ui"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func main() {
	startDir := ""
	if len(os.Args) > 1 {
		startDir = os.Args[1]
	}

	m := ui.NewModel(startDir)
	p := tea.NewProgram(m)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Erreur FileTerm: %v\n", err)
		os.Exit(1)
	}
}
