package agent

import "testing"

func TestIsReadOnly(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		args []string
		want bool
	}{
		{"ls", []string{"-la"}, true},
		{"/usr/bin/cat", []string{"notes.txt"}, true},
		{"grep", []string{"-rn", "TODO", "."}, true},
		{"git", []string{"status"}, false},
		{"find", []string{".", "-delete"}, false},
		{"go", []string{"test", "./..."}, false},
		{"sh", []string{"-c", "ls"}, false},
		{"python3", []string{"-c", "print(1)"}, false},
		{"rm", []string{"-rf", "x"}, false},
		{"tree", []string{"-o", "out"}, false},
		{"cat", []string{"a\nb"}, false},
	} {
		if got := IsReadOnly(c.cmd, c.args); got != c.want {
			t.Errorf("IsReadOnly(%q, %q) = %v, want %v", c.cmd, c.args, got, c.want)
		}
	}
}
