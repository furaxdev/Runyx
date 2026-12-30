package downloader

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var releaseTagPattern = regexp.MustCompile(`^v?[0-9A-Za-z][0-9A-Za-z._-]*$`)

// ValidateReleaseTag rejects release tags that could alter a URL or a
// filesystem path they are interpolated into.
func ValidateReleaseTag(tag string) error {
	if !releaseTagPattern.MatchString(tag) || strings.Contains(tag, "..") {
		return fmt.Errorf("invalid release tag %q", tag)
	}
	return nil
}

// CheckArchivePath rejects an archive entry name that is absolute or
// climbs out of the extraction directory.
func CheckArchivePath(name string) error {
	if !filepath.IsLocal(filepath.FromSlash(name)) || strings.Contains(name, `\`) {
		return fmt.Errorf("unsafe archive entry %q", name)
	}
	return nil
}

// CheckSymlinkTarget rejects symlink targets that are absolute or contain
// any ".." element; without "..", no chain of such links can resolve
// outside the directory they are extracted into.
func CheckSymlinkTarget(target string) error {
	if !filepath.IsLocal(filepath.FromSlash(target)) || strings.Contains(target, `\`) {
		return fmt.Errorf("unsafe symlink target %q", target)
	}
	for _, el := range strings.Split(filepath.ToSlash(target), "/") {
		if el == ".." {
			return fmt.Errorf("unsafe symlink target %q", target)
		}
	}
	return nil
}

// WriteFileNoFollow writes src to dest as a new regular file, replacing an
// existing regular file but refusing to write through a symlink.
func WriteFileNoFollow(dest string, src io.Reader) error {
	if fi, err := os.Lstat(dest); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing to overwrite non-regular file %s", dest)
		}
		if err := os.Remove(dest); err != nil {
			return err
		}
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
