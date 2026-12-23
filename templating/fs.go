package templating

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
)

// Dirs returns a file system that searches the directories in order and serves
// the first match (Starlette: Jinja2Templates(directory=[a, b]), jinja2's
// FileSystemLoader with a search path).
//
// Each directory is opened with os.OpenRoot, so a symbolic link that leads out
// of the directory is refused (reported as "not found"), while a link that stays
// inside it is followed. The roots are kept open for the life of the process. A
// directory that cannot be opened behaves like an empty one.
func Dirs(dirs ...string) fs.FS {
	u := make(unionFS, len(dirs))
	for i, d := range dirs {
		u[i] = openDir(d)
	}
	return u
}

// openDir returns the contents of dir, confined to dir (os.Root).
func openDir(dir string) fs.FS {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errFS{err}
	}
	return root.FS()
}

// errFS is a directory that could not be opened; every Open fails with err.
type errFS struct{ err error }

func (e errFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: e.err}
}

// isNotFound reports whether err from opening a template means "there is no such
// template": the file does not exist, a path element is not a directory
// ("ok.html/x"), or a symbolic link leads out of the root (os.Root has no
// exported error for it, so its message is matched).
func isNotFound(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) ||
		strings.Contains(err.Error(), "path escapes from parent")
}

// unionFS is a search path of file systems.
type unionFS []fs.FS

// Open implements fs.FS. The first file system that can open name wins. If none
// can, the first error that is not a "not found" error (see isNotFound) is
// returned, such as a permission error; otherwise the result is a "not exist"
// error.
func (u unionFS) Open(name string) (fs.File, error) {
	var first error
	for _, fsys := range u {
		f, err := fsys.Open(name)
		if err == nil {
			return f, nil
		}
		if !isNotFound(err) && first == nil {
			first = err
		}
	}
	if first != nil {
		return nil, first
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// ReadDir implements fs.ReadDirFS: the merged, sorted entries of the directory
// in every file system that has it (earlier file systems shadow later ones).
func (u unionFS) ReadDir(name string) ([]fs.DirEntry, error) {
	var out []fs.DirEntry
	seen := map[string]bool{}
	found := false
	for _, fsys := range u {
		ents, err := fs.ReadDir(fsys, name)
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, err
		}
		found = true
		for _, e := range ents {
			if !seen[e.Name()] {
				seen[e.Name()] = true
				out = append(out, e)
			}
		}
	}
	if !found {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	slices.SortFunc(out, func(a, b fs.DirEntry) int {
		switch {
		case a.Name() < b.Name():
			return -1
		case a.Name() > b.Name():
			return 1
		}
		return 0
	})
	return out, nil
}
