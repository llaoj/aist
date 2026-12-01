package ui

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/fatih/color"
)

func PrintWelcome(welcome, version, exitHint string) {
	titleLine := fmt.Sprintf("%s %s", welcome, version)
	sep := SeparatorLineWidth(max(lipgloss.Width(titleLine), lipgloss.Width(exitHint)))
	fmt.Println(sep)
	color.New(color.Bold).Println(titleLine)
	keyHintStyle.Println(exitHint)
	fmt.Println(sep)
	PrintRegionEnd()
}
