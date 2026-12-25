package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vadim82/panora/internal/source"
)

func BenchmarkSelectionPool(b *testing.B) {
	for _, size := range []int{724, 3284, 10000, 100000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			ctx := b.Context()
			store, err := Open(ctx, filepath.Join(b.TempDir(), "bench.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer store.Close()
			_, err = store.db.ExecContext(ctx, `WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n<?)
 INSERT INTO images SELECT n,'sample','',printf('img%d',n),'{}',1,1 FROM ids`, size)
			if err != nil {
				b.Fatal(err)
			}
			_, err = store.db.ExecContext(ctx, `INSERT INTO input_images(provider_id,input_id,settings_revision,image_id,candidate_json,first_seen_ms,last_seen_ms)
 SELECT 'sample','a','1',id,json_object('id',provider_image_id,'media_kind','image','ref',provider_image_id,'dimensions',json_object('width',1920,'height',1080)),1,1 FROM images`)
			if err != nil {
				b.Fatal(err)
			}
			for _, read := range []struct {
				name string
				fn   func() ([]Candidate, error)
			}{
				{"full", func() ([]Candidate, error) { return store.Candidates(ctx, "sample", "a", "1", 100000) }},
				{"selection", func() ([]Candidate, error) { return store.SelectionPool(ctx, "sample", "a", "1", 100000) }},
			} {
				b.Run(read.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						rows, err := read.fn()
						if err != nil || len(rows) != size {
							b.Fatal(len(rows), err)
						}
					}
				})
			}
			b.Run("refresh-page", func(b *testing.B) {
				// Rediscover the last page so a prefix scan cannot hide behind a small offset.
				page := source.Page{NextCursor: json.RawMessage("null")}
				for i := size - source.MaxPageSize + 1; i <= size; i++ {
					page.Candidates = append(page.Candidates, candidate(fmt.Sprintf("img%d", i)))
				}
				b.ReportAllocs()
				for b.Loop() {
					scan, err := store.StartScan(ctx, "sample", "a", "1", true)
					if err != nil {
						b.Fatal(err)
					}
					ids, err := store.CommitPage(ctx, scan, "", page)
					if err != nil || len(ids) != source.MaxPageSize || ids[len(ids)-1].ImageID != int64(size) {
						b.Fatalf("unexpected refresh page: %v, %v", ids, err)
					}
				}
			})
		})
	}
}
