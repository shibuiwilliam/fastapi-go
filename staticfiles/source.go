package staticfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// Source says where the files come from. Build one with Dir, FS or Union; the
// zero Source is invalid.
type Source struct {
	parts []part
}

// part is one directory or file system of a Source.
type part struct {
	fsys fs.FS  // set for FS sources
	dir  string // set for Dir sources
}

// Dir serves the files below the operating-system directory dir (Starlette:
// StaticFiles(directory=...)). A relative dir is resolved against the working
// directory at each request, so it follows a chdir; the directory itself may be
// replaced between requests (once a request has found it, a gap in which it is
// missing gives 404, see CheckDir).
//
// Everything below dir is served, dotfiles included: ".env", ".git/", editor
// backups ("x.go~", ".x.swp") and the like are public if they are in the
// directory. Point Dir at a directory that holds only what may be published.
//
// Symlinks. By default a symlink is followed only while it stays inside dir
// (os.Root); a link that leads out of dir is treated as missing (404).
// This is stricter than Starlette's os.path.realpath check in one case: os.Root
// refuses a link with an absolute target even if the target is inside dir, so
// use relative link targets. FollowSymlinks(true) follows every link, like
// Starlette's follow_symlink=True (and, as there, makes every file the process
// can read reachable by a link: see FollowSymlinks). In both modes a request
// can not name a file above dir by its path.
//
// Each request opens dir (one file descriptor, released when the request has
// been answered) and then the file (a second one); see the benchmark in the
// tests for the cost.
func Dir(dir string) Source { return Source{parts: []part{{dir: dir}}} }

// FS serves the files of fsys, for example an embed.FS (possibly narrowed with
// fs.Sub). Names never leave fsys. The FileInfo of the files supplies the
// validators (ETag, Last-Modified); an fsys without modification times, like
// embed.FS, gets the time the handler was created, or the time given with
// ModTime (see Handler).
func FS(fsys fs.FS) Source {
	return Source{parts: []part{{fsys: fsys}}}
}

// Union searches the sources in order and serves the first match, like the
// list of directories built from `directory=` and `packages=` in Starlette.
func Union(sources ...Source) Source {
	var u Source
	for _, s := range sources {
		u.parts = append(u.parts, s.parts...)
	}
	return u
}

// configError marks a Dir whose directory does not exist or is not a directory
// when a request arrives (Starlette: check_config's RuntimeError). It is raised
// as a server error instead of a 404 so that a misconfiguration is loud.
type configError struct{ msg string }

func (e *configError) Error() string { return e.msg }

// check reports whether every part can be served (Starlette: the check_dir
// argument of __init__): a Dir must be an existing directory and an FS must
// have a root directory.
func (s Source) check() error {
	if len(s.parts) == 0 {
		return errors.New("staticfiles: no source (use Dir, FS or Union)")
	}
	for _, p := range s.parts {
		switch {
		case p.fsys != nil:
			fi, err := fs.Stat(p.fsys, ".")
			if err != nil {
				return fmt.Errorf("staticfiles: file system root: %w", err)
			}
			if !fi.IsDir() {
				return errors.New("staticfiles: file system root is not a directory")
			}
		case p.dir != "":
			if err := checkDir(p.dir); err != nil {
				return err
			}
		default:
			return errors.New("staticfiles: empty source (nil FS or empty directory name)")
		}
	}
	return nil
}

func checkDir(dir string) error {
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &configError{fmt.Sprintf("staticfiles: directory %q does not exist", dir)}
	case err != nil && !errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("staticfiles: directory %q: %w", dir, err)
	case err == nil && !fi.IsDir():
		return &configError{fmt.Sprintf("staticfiles: path %q is not a directory", dir)}
	}
	return nil
}

// acquire returns the file systems of the parts for one request, and the
// function that releases them. A Dir is opened as an os.Root for the duration
// of the request (unless follow is set). If a directory can not be opened the
// error says whether the request is forbidden (fs.ErrPermission) or the
// configuration is broken (*configError). With skipMissing (the handler has
// served a request before) a directory that is missing or not a directory is
// left out, so that it is a plain 404 instead of an error.
func (s Source) acquire(follow, skipMissing bool) ([]fs.FS, func(), error) {
	fsyses := make([]fs.FS, 0, len(s.parts))
	var roots []*os.Root
	release := func() {
		for _, r := range roots {
			r.Close()
		}
	}
	for _, p := range s.parts {
		if p.fsys != nil {
			fsyses = append(fsyses, p.fsys)
			continue
		}
		if follow {
			if err := checkDir(p.dir); err != nil {
				var ce *configError
				if skipMissing && errors.As(err, &ce) {
					continue
				}
				release()
				return nil, nil, err
			}
			fsyses = append(fsyses, os.DirFS(p.dir))
			continue
		}
		root, err := os.OpenRoot(p.dir)
		if err != nil {
			// os.OpenRoot reports "not a directory" differently on each
			// platform, so ask the file system what is wrong.
			cerr := checkDir(p.dir)
			var ce *configError
			if skipMissing && errors.As(cerr, &ce) {
				continue
			}
			release()
			if cerr != nil {
				return nil, nil, cerr
			}
			return nil, nil, err
		}
		roots = append(roots, root)
		fsyses = append(fsyses, root.FS())
	}
	return fsyses, release, nil
}
