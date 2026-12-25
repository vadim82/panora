//go:build ultrawide

package cli

import (
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/ultrawide"
)

// Keep the experimental collection out of distribution builds pending upstream review.
func init() {
	registerUltrawide = func(r *playback.Request) {
		r.Providers[source.UltrawideID] = ultrawide.New()
		r.ProviderEditors = append(r.ProviderEditors, playback.ProviderEditor{ID: source.UltrawideID, Name: "Ultrawide Wallpapers", Editor: &source.EditorManifest{Version: 1, Groups: []source.EditorGroup{}}})
	}
}
