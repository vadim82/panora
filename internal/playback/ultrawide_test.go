package playback

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/catalog"
	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/ultrawide"
)

func TestUltrawideDraftAndDiscovery(t *testing.T) {
	ctx := t.Context()
	s, _, _ := configurationFixture(t, localTOML(t.TempDir())+"[filters]\nratio='32:9'\n")
	data := fmt.Sprintf(`{"checked":%d,"Data":[{"title":"Sky","keywords":["sky"],"resolution":"5120x1440","full":"images/5120x1440/test.jpg","thumb":"thumbs/5120x1440/test.webp"},{"title":"Sky","keywords":["sky"],"resolution":"1920x1080","full":"images/1920x1080/test.jpg","thumb":"thumbs/1920x1080/test.webp"}]}`, time.Now().Unix())
	if err := s.store.SaveUltrawide(ctx, []byte(data)); err != nil {
		t.Fatal(err)
	}
	p := ultrawide.New()
	if err := p.Restore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	s.request.Providers = map[string]source.Provider{source.UltrawideID: p}
	s.request.ProviderEditors = []ProviderEditor{{ID: source.UltrawideID, Name: "Ultrawide Wallpapers", Editor: &source.EditorManifest{Version: 1, Groups: []source.EditorGroup{}}}}
	q := UltrawideRequest{Action: "check", Revision: settings(t, s).Revision, Settings: json.RawMessage(`{"tags":["sky"]}`)}
	result, err := s.Ultrawide(ctx, q)
	if err != nil || result.Check.Total != 1 || len(settings(t, s).Inputs) != 0 || s.Status().HistoryLength != 0 {
		t.Fatalf("draft: %+v %v", result, err)
	}
	saved, err := s.AddProviderInput(ctx, ProviderInputEdit{ProviderID: source.UltrawideID, Name: configValue("Sky"), Revision: q.Revision, Values: q.Settings, InheritRules: configValue(true)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Ultrawide(ctx, q); err == nil {
		t.Fatal("stale revision accepted")
	}
	cfg, _, err := LoadConfig(s.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	id := saved.Inputs[0].ID
	s.StartDiscovery()
	awaitCondition(t, func() bool {
		rows, e := s.store.Candidates(ctx, source.UltrawideID, id, cfg.InputRevision(source.UltrawideID, id), 10)
		return e == nil && len(rows) == 2
	})
	if s.Status().HistoryLength != 0 {
		t.Fatal("discovery changed history")
	}
}

func BenchmarkUltrawideScan(b *testing.B) {
	ctx := b.Context()
	store, err := catalog.Open(ctx, filepath.Join(b.TempDir(), "state.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	var rows []string
	for n := range 7000 {
		rows = append(rows, fmt.Sprintf(`{"title":"Sky %d","keywords":["sky"],"resolution":"5120x1440","full":"images/5120x1440/%d.jpg","thumb":"thumbs/5120x1440/%d.webp"}`, n, n, n))
	}
	if err := store.SaveUltrawide(ctx, []byte(`{"Data":[`+strings.Join(rows, ",")+`]}`)); err != nil {
		b.Fatal(err)
	}
	p := ultrawide.New()
	if err := p.Restore(ctx, store); err != nil {
		b.Fatal(err)
	}
	commit := func(ctx context.Context, scan catalog.Scan, scope string, page source.Page) error {
		_, err := store.CommitPage(ctx, scan, scope, page)
		return err
	}
	for b.Loop() {
		if err := discoverMetadataWithCommit(ctx, store, p, source.UltrawideID, "all", "rev", "", json.RawMessage("{}"), commit, 1000); err != nil {
			b.Fatal(err)
		}
	}
}
