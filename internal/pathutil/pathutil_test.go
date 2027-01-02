package pathutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsEqualOrDescendant(t *testing.T) {
	tests := []struct {
		name string
		path string
		root string
		want bool
	}{
		{"equal paths", "/foo", "/foo", true},
		{"child path", "/foo/bar", "/foo", true},
		{"deep child", "/foo/bar/baz", "/foo", true},
		{"not descendant prefix overlap", "/foobar", "/foo", false},
		{"sibling", "/bar", "/foo", false},
		{"root descendant", "/foo", "/", true},
		{"root equal", "/", "/", true},
		{"trailing slash root", "/foo/bar", "/foo/", true},
		{"uncleaned path", "/foo//bar", "/foo", true},
		{"uncleaned root", "/foo/bar", "/foo//", true},
		{"dot segments", "/foo/bar/../bar", "/foo", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsEqualOrDescendant(tt.path, tt.root)
			if got != tt.want {
				t.Errorf("IsEqualOrDescendant(%q, %q) = %v, want %v", tt.path, tt.root, got, tt.want)
			}
		})
	}
}

func TestCanonicalizeKeepFinalSymlinkResolvesParentButNotLeaf(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(realBase, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(realBase, "target")
	if err := os.WriteFile(target, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	leafLink := filepath.Join(realDir, "leaf_symlink")
	if err := os.Symlink(target, leafLink); err != nil {
		t.Fatal(err)
	}
	parentLink := filepath.Join(realBase, "link_to_real")
	if err := os.Symlink(realDir, parentLink); err != nil {
		t.Fatal(err)
	}

	got, err := CanonicalizeKeepFinalSymlink(filepath.Join(parentLink, "leaf_symlink"))
	if err != nil {
		t.Fatalf("CanonicalizeKeepFinalSymlink() error = %v", err)
	}
	want := filepath.Join(realDir, "leaf_symlink")
	if got != want {
		t.Fatalf("CanonicalizeKeepFinalSymlink() = %q, want %q", got, want)
	}

	gotMissing, err := CanonicalizeKeepFinalSymlink(filepath.Join(parentLink, "missing", "deep", "leaf"))
	if err != nil {
		t.Fatalf("CanonicalizeKeepFinalSymlink(missing) error = %v", err)
	}
	wantMissing := filepath.Join(realDir, "missing", "deep", "leaf")
	if gotMissing != wantMissing {
		t.Fatalf("CanonicalizeKeepFinalSymlink(missing) = %q, want %q", gotMissing, wantMissing)
	}

	gotRoot, err := CanonicalizeKeepFinalSymlink("/")
	if err != nil {
		t.Fatalf("CanonicalizeKeepFinalSymlink(/) error = %v", err)
	}
	if gotRoot != "/" {
		t.Fatalf("CanonicalizeKeepFinalSymlink(/) = %q, want /", gotRoot)
	}

	if _, err := CanonicalizeKeepFinalSymlink("relative/path"); err == nil {
		t.Fatal("CanonicalizeKeepFinalSymlink(relative) error = nil, want non-nil")
	}
}
