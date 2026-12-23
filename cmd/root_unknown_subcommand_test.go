package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAMistypedSubcommandIsAnErrorWithASuggestion(t *testing.T) {
	root := &cobra.Command{Use: "corgi"}
	root.PersistentFlags().String("filename", "", "")
	agent := &cobra.Command{Use: "agent"}
	group := &cobra.Command{Use: "skills"}
	group.AddCommand(&cobra.Command{Use: "install", Run: func(*cobra.Command, []string) {}}, &cobra.Command{Use: "status", Run: func(*cobra.Command, []string) {}})
	takesWords := &cobra.Command{Use: "say", Run: func(*cobra.Command, []string) {}}
	takesWords.AddCommand(&cobra.Command{Use: "loud", Run: func(*cobra.Command, []string) {}})
	agent.AddCommand(group)
	root.AddCommand(agent, takesWords)

	err := mistypedSubcommand(root, []string{"agent", "skills", "install."})
	if err == nil || !strings.Contains(err.Error(), `unknown command "install." for "corgi agent skills"`) || !strings.Contains(err.Error(), "\tinstall") {
		t.Fatalf("a typo must be named with the command it is close to, got %v", err)
	}
	if err := mistypedSubcommand(root, []string{"agent", "skills", "--filename", "x.yml", "bogus"}); err == nil || !strings.Contains(err.Error(), `"bogus"`) {
		t.Fatalf("a flag value is not the mistyped word, got %v", err)
	}
	for _, fine := range [][]string{
		{"agent", "skills"},
		{"agent", "skills", "install"},
		{"agent", "skills", "--filename", "x.yml"},
		{"agent", "skills", "help"},
		{"agent", "skills", "--no-such-flag"},
		{"say", "hello"},
		{},
	} {
		if err := mistypedSubcommand(root, fine); err != nil {
			t.Fatalf("%v must pass, got %v", fine, err)
		}
	}
}
