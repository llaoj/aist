package ui

import (
	"github.com/fatih/color"
	"github.com/llaoj/aist/internal/i18n"
	"github.com/llaoj/aist/internal/tools"
)

// ShellCommandLabel returns the localized label and color for a shell command.
func ShellCommandLabel(readOnly bool, translator *i18n.I18n) (string, *color.Color) {
	if readOnly {
		return translator.T("executor.readonly_command"), color.New(color.FgGreen)
	}
	return translator.T("executor.readwrite_command"), color.New(color.FgRed)
}

// PrintShellCommand prints the command classification, step, and command line.
func PrintShellCommand(stepLabel string, cmd tools.ShellCommand, translator *i18n.I18n) {
	label, colorFn := ShellCommandLabel(cmd.ReadOnly, translator)
	target := cmd.Target
	if target == "" {
		target = "local"
	}
	colorFn.Printf("%s\n", label)
	colorFn.Printf("%s. %s\n", stepLabel, cmd.Reason)
	colorFn.Printf("[%s] $ %s\n", target, cmd.CommandLine)
	PrintRegionEnd()
}
