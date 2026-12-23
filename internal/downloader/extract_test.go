package downloader

import "testing"

func TestValidateReleaseTag(t *testing.T) {
	for _, tag := range []string{"v2.1.0", "b11836", "1.0.0-rc1", "v0.7.0_x"} {
		if err := ValidateReleaseTag(tag); err != nil {
			t.Errorf("ValidateReleaseTag(%q): %v", tag, err)
		}
	}
	for _, tag := range []string{"", ".", "..", "../x", "v1/../../x", "a/b", `a\b`, "v1..2", "v1?x", "v1#x", "v1%2f", ".hidden", "-x"} {
		if err := ValidateReleaseTag(tag); err == nil {
			t.Errorf("ValidateReleaseTag(%q) = nil, want error", tag)
		}
	}
}

func TestCheckSymlinkTarget(t *testing.T) {
	for _, target := range []string{"libfoo.so.0", "sub/libfoo.so", "."} {
		if err := CheckSymlinkTarget(target); err != nil {
			t.Errorf("CheckSymlinkTarget(%q): %v", target, err)
		}
	}
	for _, target := range []string{"/etc/passwd", "..", "../x", "a/../b", "a/..", `..\x`, ""} {
		if err := CheckSymlinkTarget(target); err == nil {
			t.Errorf("CheckSymlinkTarget(%q) = nil, want error", target)
		}
	}
}
