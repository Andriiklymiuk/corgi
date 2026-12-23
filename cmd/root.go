package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"andriiklymiuk/corgi/utils"

	"github.com/spf13/cobra"
)

var APP_VERSION = "2.79.0"

var rootCmd = &cobra.Command{
	Use:   "corgi",
	Short: "Corgi cli magic friend",
	Long: `
This cli is created to make life easier.
The goal is to create smth flexible and robust.

WOOF 🐶
	`,
	Example: `corgi init

corgi run`,
	Version: APP_VERSION,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		applyGlobalFlags(cmd)
	},
}

func applyGlobalFlags(cmd *cobra.Command) {
	if j, _ := cmd.Flags().GetBool("json"); j {
		utils.JSONOutput = true
	}
	if i, _ := cmd.Flags().GetBool("interactive"); i {
		utils.SetInteractive()
	}
}

func Execute() string {
	rootCmd.CompletionOptions.HiddenDefaultCmd = true

	registerCompletions()
	if err := mistypedSubcommand(rootCmd, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error: "+err.Error())
		exitProcess(1)
	}

	err := rootCmd.Execute()

	if err != nil {
		exitProcess(1)
	}

	return rootCmd.CalledAs()
}

func init() {
	rootCmd.PersistentFlags().BoolP(
		"silent",
		"",
		false,
		"Hide all welcome messages",
	)
	rootCmd.PersistentFlags().StringP(
		"filename",
		"f",
		"",
		"Custom filepath for for corgi-compose",
	)
	rootCmd.PersistentFlags().BoolP(
		"fromScratch",
		"",
		false,
		"Clean the .corgi/corgi_services folder before running",
	)
	rootCmd.PersistentFlags().BoolP(
		"describe",
		"",
		false,
		"Describe contents of corgi-compose file",
	)

	rootCmd.PersistentFlags().StringP(
		"dockerContext",
		"",
		"default",
		"Specify docker context to use, can be default,orbctl,colima",
	)
	rootCmd.PersistentFlags().StringP(
		"fromTemplate",
		"t",
		"",
		"Create corgi service from template url",
	)
	rootCmd.PersistentFlags().StringP(
		"fromTemplateName",
		"",
		"",
		"Create corgi service from template name and url",
	)
	rootCmd.PersistentFlags().BoolP(
		"exampleList",
		"l",
		false,
		"List examples to choose from. Click on any example to download it",
	)
	rootCmd.PersistentFlags().StringP(
		"privateToken",
		"",
		"",
		"Private token for private repositories to download files",
	)
	rootCmd.PersistentFlags().BoolP(
		"runOnce",
		"o",
		false,
		"Run corgi once and exit",
	)
	rootCmd.PersistentFlags().BoolP(
		"global",
		"g",
		false,
		"Use global path to one of the services",
	)
	rootCmd.PersistentFlags().Bool(
		"json",
		false,
		"Emit machine-readable JSON output",
	)
	rootCmd.PersistentFlags().Bool(
		"interactive",
		false,
		"Force interactive prompts even when no TTY/agent detected",
	)
	rootCmd.PersistentFlags().StringVar(
		&utils.IsolateLease,
		"isolate",
		"",
		"Run this workspace under a named lease: own port block, own database names, own containers",
	)
	rootCmd.SetVersionTemplate("corgi version {{.Version}}\nChangelog: https://github.com/Andriiklymiuk/corgi/releases/tag/v{{.Version}}\n")
}

func mistypedSubcommand(root *cobra.Command, args []string) error {
	group, rest, err := root.Find(args)
	if err != nil || group == nil || !group.HasSubCommands() || group.Runnable() {
		return nil
	}
	if group.ParseFlags(rest) != nil {
		return nil
	}
	words := group.Flags().Args()
	if len(words) == 0 || words[0] == "help" {
		return nil
	}
	message := fmt.Sprintf("unknown command %q for %q", words[0], group.CommandPath())
	group.SuggestionsMinimumDistance = 2
	if suggestions := group.SuggestionsFor(words[0]); len(suggestions) > 0 {
		message += "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t")
	}
	return errors.New(message + "\n\nRun '" + group.CommandPath() + " --help' for the commands it has.")
}
