package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/filelock"
	"github.com/vadim82/panora/internal/localfiles"
)

const (
	fitCacheMaxFiles = 20
	fitCacheMaxBytes = int64(512 << 20)
)

var fitCacheName = regexp.MustCompile(`^([0-9a-f]{64}-)?[0-9a-f]{64}\.png$`)
var fitTempName = regexp.MustCompile(`^\.fit-[0-9]+\.png$`)

type fitReader struct {
	ctx context.Context
	r   io.Reader
}

func (r fitReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func hashFitFile(ctx context.Context, f *os.File, limit int64) ([sha256.Size]byte, int64, error) {
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(fitReader{ctx, f}, limit+1))
	return [sha256.Size]byte(hash.Sum(nil)), size, err
}

func fitRenderKey(input [sha256.Size]byte, width, height int, upscale bool) string {
	// Change the version when the pixel or encoding policy changes.
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "fit-v1:%x:%dx%d:%t", input, width, height, upscale)))
}

func reuseFitRender(ctx context.Context, dir, key string) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read Fit cache: %w", err)
	}
	for _, entry := range entries {
		suffix, found := strings.CutPrefix(entry.Name(), key+"-")
		if !found || !fitCacheName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		f, err := localfiles.OpenRegular(path)
		if err != nil {
			continue
		}
		digest, size, err := hashFitFile(ctx, f, fitCacheMaxBytes)
		f.Close()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err != nil || size == 0 || size > fitCacheMaxBytes || suffix != fmt.Sprintf("%x.png", digest) {
			continue
		}
		now := time.Now()
		if err := os.Chtimes(path, now, now); err != nil {
			return "", fmt.Errorf("refresh Fit image age: %w", err)
		}
		return path, nil
	}
	return "", nil
}

func fitCacheDirectory() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find Fit cache: %w", err)
	}
	if !filepath.IsAbs(cache) {
		return "", fmt.Errorf("Fit cache must have an absolute path; check XDG_CACHE_HOME")
	}
	return filepath.Join(cache, "panora", "rendered"), nil
}

// The installed native setter uses this HOME-relative link, independently of
// XDG_STATE_HOME. A missing link is a fresh desktop; an unreadable or dangling
// existing link makes deletion unsafe, so cleanup must fail before application.
func currentOmarchyBackground(context.Context) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	link := filepath.Join(home, ".local", "state", "omarchy", "current", "background")
	if _, err := os.Lstat(link); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	path, err := filepath.EvalSymlinks(link)
	return []string{path}, err
}

type fitCacheEntry struct {
	path      string
	size      int64
	modified  time.Time
	temporary bool
}

// prepareLockedFit keeps the cache lock through the caller's desktop dispatch.
// Each desktop has its own directory and supplies its current backing paths.
func prepareLockedFit(ctx context.Context, dir, path string, width, height int, upscale bool, current func(context.Context) ([]string, error)) (string, func(), error) {
	release, err := filelock.Acquire(ctx, filepath.Join(dir, ".lock"))
	if err != nil {
		return "", nil, fmt.Errorf("lock Fit cache: %w", err)
	}
	if err := pruneFitCache(ctx, dir, fitCacheMaxFiles, fitCacheMaxBytes, current, path); err != nil {
		release()
		return "", nil, err
	}
	rendered, err := prepareContainedImage(ctx, dir, path, width, height, upscale)
	if err == nil {
		err = pruneFitCache(ctx, dir, fitCacheMaxFiles, fitCacheMaxBytes, current, path, rendered)
	}
	if err != nil {
		release()
		return "", nil, err
	}
	return rendered, release, nil
}

// Caller holds the cache process lock through preparation and application.
// Only regular Panora-named artifacts are eligible; originals, symlinks,
// directories, unknown files, and protected paths are never deleted.
func pruneFitCache(ctx context.Context, dir string, maxFiles int, maxBytes int64, current func(context.Context) ([]string, error), protected ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve Fit cache: %w", err)
	}
	keep := make(map[string]bool)
	protect := func(paths []string) error {
		for _, path := range paths {
			resolved, err := filepath.EvalSymlinks(path)
			if err == nil {
				keep[resolved] = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("protect Fit image: %w", err)
			}
		}
		return nil
	}
	if err := protect(protected); err != nil {
		return err
	}
	protectCurrent := func() error {
		paths, err := current(ctx)
		if err != nil {
			return fmt.Errorf("protect current wallpaper: %w", err)
		}
		return protect(paths)
	}
	if err := protectCurrent(); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read Fit cache: %w", err)
	}
	var owned []fitCacheEntry
	var bytes int64
	for _, entry := range entries {
		temporary := fitTempName.MatchString(entry.Name())
		if !temporary && !fitCacheName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		owned = append(owned, fitCacheEntry{filepath.Join(dir, entry.Name()), info.Size(), info.ModTime(), temporary})
		bytes += info.Size()
	}
	sort.Slice(owned, func(i, j int) bool {
		if owned[i].temporary != owned[j].temporary {
			return owned[i].temporary
		}
		if owned[i].modified.Equal(owned[j].modified) {
			return owned[i].path < owned[j].path
		}
		return owned[i].modified.Before(owned[j].modified)
	})
	count := len(owned)
	for _, entry := range owned {
		if !entry.temporary && count <= maxFiles && bytes <= maxBytes {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Native theme/background changes do not take Panora's lock. Refresh
		// the link before each removal and retain every observed current file.
		if err := protectCurrent(); err != nil {
			return err
		}
		if keep[entry.path] {
			continue
		}
		if err := os.Remove(entry.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove unused Fit image: %w", err)
		}
		count--
		bytes -= entry.size
	}
	if count > maxFiles || bytes > maxBytes {
		return fmt.Errorf("Fit cache cannot retain protected images within %d files and %d bytes", maxFiles, maxBytes)
	}
	return nil
}
