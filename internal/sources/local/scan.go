package local

import (
	"context"
	"io/fs"
	"iter"

	"github.com/vadim82/panora/internal/localfiles"
)

// Scan keeps a single WalkDir suspended between consecutive pages of a
// refresh. A new process or nonconsecutive cursor replays and checks the
// anchor. Directory changes during a scan settle on the next refresh.
type Scan struct {
	next     func() (string, error, bool)
	stop     func()
	position cursor
	pending  string
}

func (s *Scan) Close() {
	if s.stop != nil {
		s.stop()
	}
	*s = Scan{}
}

func (s *Scan) walk(ctx context.Context, root string, depth int, position cursor, visit func(string) error) error {
	if s.next == nil || s.position != position || position.Offset == 0 {
		s.Close()
		s.next, s.stop = iter.Pull2(func(yield func(string, error) bool) {
			err := localfiles.WalkWallpapers(ctx, root, depth, func(path string) error {
				if !yield(path, nil) {
					return fs.SkipAll
				}
				return nil
			})
			if err != nil {
				yield("", err)
			}
		})
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.pending == "" {
			path, err, ok := s.next()
			if !ok || err != nil {
				s.Close()
				return err
			}
			s.pending = path
		}
		if err := visit(s.pending); err != nil {
			if err == fs.SkipAll {
				return nil
			}
			return err
		}
		s.pending = ""
	}
}
