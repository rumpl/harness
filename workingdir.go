package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type workingDirKey struct{}

// WithWorkingDir makes [Run] and [Resume] start the agent CLI in dir, an absolute
// path, instead of the current process's directory. A third-party provider with
// its own transport has to honor [WorkingDir] itself.
func WithWorkingDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, workingDirKey{}, dir)
}

// WorkingDir returns the directory set with [WithWorkingDir], or "" for the
// current process's directory.
func WorkingDir(ctx context.Context) string {
	dir, _ := ctx.Value(workingDirKey{}).(string)
	return dir
}

// resolveWorkingDir checks the directory before a process is started in it: the
// error would blame the executable instead. It also resolves links, as cleaning
// a path like "link/.." later could change the directory.
func resolveWorkingDir(ctx context.Context) (context.Context, error) {
	dir := WorkingDir(ctx)
	if dir == "" {
		return ctx, nil
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("working directory: %s is not an absolute path", dir)
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("working directory: %w", err)
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("working directory: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("working directory: %s is not a directory", dir)
	}
	return WithWorkingDir(ctx, dir), nil
}
