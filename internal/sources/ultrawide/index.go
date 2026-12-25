// Package ultrawide indexes the published Ultrawide Wallpapers manifest.
package ultrawide

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/vadim82/panora/internal/source"
)

const Gallery = "https://markpendlebury.github.io/ultrawide-wallpapers/"
const rawBase = "https://raw.githubusercontent.com/markpendlebury/Ultrawide-Wallpapers/main/"

type Entry = source.UltrawideEntry
type item struct {
	Entry
	full, thumb, text string
	size              source.Dimensions
}

type index struct {
	revision string
	items    map[string]*item
	orders   map[string][]*item
}

type settings struct {
	Query string   `json:"query"`
	Tags  []string `json:"tags"`
	Match string   `json:"match"`
	AI    string   `json:"ai"`
	Sort  string   `json:"sort"`
}

func parse(raw json.RawMessage) (settings, error) {
	var s settings
	if source.Decode(raw, &s) != nil || source.IsNull(raw) || len(s.Query) > 512 || len(s.Tags) > 32 ||
		!slices.Contains([]string{"", "all", "any"}, s.Match) || !slices.Contains([]string{"", "hide", "all", "strict"}, s.AI) || !slices.Contains([]string{"", "title", "resolution", "shuffle"}, s.Sort) {
		return s, source.Failure("invalid_settings", "Check search terms and filters")
	}
	for n, v := range s.Tags {
		if strings.TrimSpace(v) == "" || len(v) > 128 {
			return s, source.Failure("invalid_settings", "Check tags")
		}
		s.Tags[n] = strings.ToLower(strings.TrimSpace(v))
	}
	return s, nil
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func asset(p, folder, res string) string {
	if !strings.HasPrefix(p, folder+"/"+res+"/") || strings.Count(p, "/") != 2 || len(p) > 512 || path.Clean(p) != p || strings.ContainsAny(p, "%?#\\\x00\r\n") {
		return ""
	}
	return rawBase + (&url.URL{Path: p}).EscapedPath()
}

func build(ctx context.Context, data []byte) (*index, error) {
	var rows []struct {
		Entry
		Full  string `json:"full"`
		Thumb string `json:"thumb"`
	}
	invalid := source.Failure("unavailable", "Invalid Ultrawide Wallpapers catalog")
	if json.Unmarshal(data, &rows) != nil || len(rows) > 30000 {
		return nil, invalid
	}
	idx := &index{revision: digest(data), items: map[string]*item{}, orders: map[string][]*item{}}
	var list []*item
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.EqualFold(path.Ext(row.Full), ".gif") {
			continue
		}
		a, b, _ := strings.Cut(row.Resolution, "x")
		w, e1 := strconv.Atoi(a)
		h, e2 := strconv.Atoi(b)
		full := asset(row.Full, "images", row.Resolution)
		thumb := asset(row.Thumb, "thumbs", row.Resolution)
		if e1 != nil || e2 != nil || w <= 0 || h <= 0 || w > 100000 || h > 100000 || full == "" || thumb == "" || !strings.HasSuffix(thumb, ".webp") ||
			!slices.Contains([]string{".jpg", ".jpeg", ".png", ".webp"}, strings.ToLower(path.Ext(row.Full))) ||
			len(row.Title) > 512 || len(row.Description) > 2048 || len(row.Author) > 256 || len(row.Keywords) > 64 {
			return nil, invalid
		}
		for n, k := range row.Keywords {
			if len(k) > 128 {
				return nil, invalid
			}
			row.Keywords[n] = strings.ToLower(strings.TrimSpace(k))
		}
		slices.Sort(row.Keywords)
		row.Keywords = slices.Compact(row.Keywords)
		row.ID = digest([]byte(row.Full))
		if idx.items[row.ID] != nil {
			continue
		}
		if row.Author == "Unknown" {
			row.Author = ""
		}
		x := &item{Entry: row.Entry, full: full, thumb: thumb, size: source.Dimensions{Width: w, Height: h},
			text: strings.ToLower(row.Title + " " + row.Author + " " + row.Description + " " + strings.Join(row.Keywords, " "))}
		idx.items[x.ID] = x
		list = append(list, x)
	}
	if len(list) == 0 {
		return nil, invalid
	}
	slices.SortFunc(list, func(a, b *item) int { return strings.Compare(a.ID, b.ID) })
	idx.orders["shuffle"] = list
	title := slices.Clone(list)
	slices.SortStableFunc(title, func(a, b *item) int { return strings.Compare(a.Title, b.Title) })
	idx.orders["title"] = title
	sizes := slices.Clone(list)
	slices.SortStableFunc(sizes, func(a, b *item) int { return b.size.Width*b.size.Height - a.size.Width*a.size.Height })
	idx.orders["resolution"] = sizes
	return idx, nil
}

type Results = source.UltrawideResults
type Tag = source.UltrawideTag

func (s settings) matches(x *item, terms []string, ignoreTags bool) bool {
	if (s.AI != "all" && x.AI) || (s.AI == "strict" && x.Probable) {
		return false
	}
	for _, term := range terms {
		if !strings.Contains(x.text, term) {
			return false
		}
	}
	if ignoreTags || len(s.Tags) == 0 {
		return true
	}
	for _, tag := range s.Tags {
		found := slices.Contains(x.Keywords, tag)
		if s.Match == "all" && !found {
			return false
		}
		if s.Match != "all" && found {
			return true
		}
	}
	return s.Match == "all"
}

func (idx *index) search(ctx context.Context, s settings, start, limit int, prefix *string, allow func(source.Dimensions) bool, all bool) (Results, error) {
	r := Results{Snapshot: idx.revision}
	counts := map[string]int{}
	terms := strings.Fields(strings.ToLower(s.Query))
	order := s.Sort
	if order == "" {
		order = "shuffle"
	}
	for _, x := range idx.orders[order] {
		if err := ctx.Err(); err != nil {
			return Results{}, err
		}
		if !allow(x.size) || !s.matches(x, terms, prefix != nil) {
			continue
		}
		if prefix != nil {
			for _, k := range x.Keywords {
				if k != "" && strings.HasPrefix(k, *prefix) {
					counts[k]++
				}
			}
			continue
		}
		if r.Total >= start && len(r.Entries) < limit {
			r.Entries = append(r.Entries, x.Entry)
		}
		r.Total++
		if !all && r.Total > start+limit {
			break
		}
	}
	for k, n := range counts {
		r.Tags = append(r.Tags, Tag{Name: k, Count: n})
	}
	slices.SortFunc(r.Tags, func(a, b Tag) int {
		if a.Count == b.Count {
			return strings.Compare(a.Name, b.Name)
		}
		return b.Count - a.Count
	})
	r.Tags = r.Tags[:min(10, len(r.Tags))]
	return r, nil
}
