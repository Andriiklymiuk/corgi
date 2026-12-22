package utils

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

func TestCheckForFlagAndExecuteMakeFlagOff(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.Flags().Bool("flagX", false, "")
	CheckForFlagAndExecuteMake(cmd, "flagX", "stop")
}

func TestCheckForFlagAndExecuteMakeMissingFlag(t *testing.T) {
	cmd := &cobra.Command{}
	CheckForFlagAndExecuteMake(cmd, "noSuchFlag", "stop")
}

func TestExecuteForEachServiceNoCorgiDir(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = "/nonexistent-zzz"
	t.Cleanup(func() { CorgiComposePathDir = prev })
	ExecuteForEachService("up")
}

func TestCheckForFlagAndExecuteMakeFlagOn(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = t.TempDir()
	t.Cleanup(func() { CorgiComposePathDir = prev })

	dir := filepath.Join(CorgiComposePathDir, DbServicesRel(), "mydb")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("stop:\n\t@echo noop\n"), 0644); err != nil {
		t.Fatal(err)
	}

	root := &cobra.Command{Use: "root"}
	c := &cobra.Command{Use: "sub"}
	root.AddCommand(c)
	root.Flags().Bool("runOnce", false, "")
	c.Flags().Bool("flagX", false, "")
	c.Flags().Set("flagX", "true")

	CheckForFlagAndExecuteMake(c, "flagX", "stop")
}

func TestExecuteForEachServiceWithDir(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = t.TempDir()
	t.Cleanup(func() { CorgiComposePathDir = prev })

	dir := filepath.Join(CorgiComposePathDir, DbServicesRel(), "db1")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("stop:\n\t@echo ok\n"), 0644); err != nil {
		t.Fatal(err)
	}

	ExecuteForEachService("stop")
}

func TestExecuteForNamedServicesSkipsFoldersNotNamed(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = t.TempDir()
	t.Cleanup(func() { CorgiComposePathDir = prev })

	for _, name := range []string{"kept", "leftover"} {
		dir := filepath.Join(CorgiComposePathDir, DbServicesRel(), name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		makefile := "up:\n\t@touch ran\n"
		if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0644); err != nil {
			t.Fatal(err)
		}
	}

	ExecuteForNamedServices("up", []string{"kept", "not-created-yet"})

	ran := func(name string) bool {
		_, err := os.Stat(filepath.Join(CorgiComposePathDir, DbServicesRel(), name, "ran"))
		return err == nil
	}
	if !ran("kept") {
		t.Fatal("the service named in the compose file was not started")
	}
	if ran("leftover") {
		t.Fatal("a leftover folder that the compose file no longer names was started")
	}
}

func TestExecuteForNamedServicesGoesOnAfterOneFails(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = t.TempDir()
	t.Cleanup(func() { CorgiComposePathDir = prev })

	makefiles := map[string]string{
		"a-broken": "up:\n\t@exit 1\n",
		"b-fine":   "up:\n\t@touch ran\n",
	}
	for name, makefile := range makefiles {
		dir := filepath.Join(CorgiComposePathDir, DbServicesRel(), name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0644); err != nil {
			t.Fatal(err)
		}
	}

	ExecuteForNamedServices("up", []string{"a-broken", "b-fine"})

	if _, err := os.Stat(filepath.Join(CorgiComposePathDir, DbServicesRel(), "b-fine", "ran")); err != nil {
		t.Fatal("the service after a failed one was not started")
	}
}

func TestExecuteForNamedServicesNoCorgiDir(t *testing.T) {
	prev := CorgiComposePathDir
	CorgiComposePathDir = t.TempDir()
	t.Cleanup(func() { CorgiComposePathDir = prev })

	ExecuteForNamedServices("up", []string{"db1"})
}
