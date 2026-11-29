package wallhaven

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/vadim82/panora/internal/source"
)

// Check samples the first search page without resolving originals.
func (p *Provider) Check(ctx context.Context, settings Config, filter *source.FilterHints, matches func(source.Dimensions) bool) ([]source.SearchSample, error) {
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	settings.MaxPages = 1
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	page, err := p.Discover(ctx, source.DiscoverParams{Config: raw, Limit: wallhavenPageSize, Filter: filter})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(page.Candidates))
	samples := make([]source.SearchSample, 0, len(page.Candidates))
	for _, item := range page.Candidates {
		if item.Dimensions == nil || !matches(*item.Dimensions) {
			continue
		}
		ids = append(ids, item.ID)
		samples = append(samples, source.SearchSample{Title: "Wallhaven " + item.ID, Width: item.Dimensions.Width, Height: item.Dimensions.Height})
	}
	var pending sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range samples {
		// Discover validated each ID before it was used in the sample.
		id := ids[i]
		location := "https://th.wallhaven.cc/small/" + id[:2] + "/" + id + ".jpg"
		pending.Go(func() {
			select {
			case <-ctx.Done():
				return
			case slots <- struct{}{}:
				defer func() { <-slots }()
			}
			samples[i].Thumbnail, _ = source.FetchPreviewThumbnail(ctx, p.client, location)
		})
	}
	pending.Wait()
	return samples, nil
}
