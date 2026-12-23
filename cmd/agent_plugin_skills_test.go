package cmd

import (
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestAPluginIsBehindOnlyWhenItsSkillsDifferFromTheBundledOnes(t *testing.T) {
	carried := BundledSkills
	t.Cleanup(func() { BundledSkills = carried })
	BundledSkills = fstest.MapFS{
		"plugins/corgi/skills/review/SKILL.md":              {Data: []byte("review")},
		"plugins/corgi/skills/review/references/address.md": {Data: []byte("address")},
		"plugins/corgi/skills/_shared/second-reviewer.md":   {Data: []byte("shared")},
	}
	install := t.TempDir()
	writeTestFile(t, filepath.Join(install, "skills", "review", "SKILL.md"), "review")
	writeTestFile(t, filepath.Join(install, "skills", "review", "references", "address.md"), "address")
	writeTestFile(t, filepath.Join(install, "skills", "_shared", "second-reviewer.md"), "shared")
	if pluginSkillsBehind(install) {
		t.Fatal("the same files on disk are not behind")
	}
	writeTestFile(t, filepath.Join(install, "skills", "review", "SKILL.md"), "an older review")
	if !pluginSkillsBehind(install) {
		t.Fatal("a changed skill must count as behind")
	}
	if pluginSkillsBehind("") || pluginSkillsBehind(filepath.Join(install, "missing")) {
		t.Fatal("nothing to compare with is not a finding")
	}
	BundledSkills = nil
	if pluginSkillsBehind(install) {
		t.Fatal("a build that carries no skills cannot call a plugin behind")
	}
}
