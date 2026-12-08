package workspace

import "testing"

// A path is relative to the workspace unless it is absolute; an absolute one
// elsewhere is never turned into a workspace path.
func TestAnywhere(t *testing.T) {
	for in, want := range map[string]string{
		"notes.md": "notes.md", "/workspace/notes.md": "notes.md", "workspace/a/b": "a/b", " /workspace ": "",
		"/opt/silo/skills/pdf/SKILL.md": "/opt/silo/skills/pdf/SKILL.md", "/etc/../etc/hosts": "/etc/hosts", "/workspacex/a": "/workspacex/a",
	} {
		if got := Anywhere(in); got != want {
			t.Errorf("Anywhere(%q) = %q, want %q", in, got, want)
		}
	}
	if Outside("/workspace/a") || Outside("a") || !Outside("/opt/a") {
		t.Fatal("Outside")
	}
}
