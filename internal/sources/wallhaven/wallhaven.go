// Package wallhaven discovers public image metadata. It never downloads
// originals, chooses wallpapers, or writes playback state.
package wallhaven

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/source"
)

const (
	maxBodyBytes      = 1 << 20
	wallhavenPageSize = 24
)

var imageID = regexp.MustCompile(`^[a-z0-9]{6}$`)
var randomSeed = regexp.MustCompile(`^[a-zA-Z0-9]{6}$`)

type Config = source.WallhavenConfig

type Provider struct {
	client  *http.Client
	baseURL string
}

func New() *Provider {
	return &Provider{baseURL: "https://wallhaven.cc/api/v1", client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (*Provider) Describe(context.Context) (source.Description, error) {
	return source.Description{Protocol: source.Protocol, ID: "wallhaven", Name: "Wallhaven", MediaKinds: []string{"image"}, ContentKinds: []string{"https"}, Operations: []string{"describe", "validate", "discover", "resolve"}, FilterHints: []string{"min_width", "min_height", "ratio", "ratios", "exact_resolutions"}, Fields: []source.Field{{Key: "query", Type: "text", Label: "Search"}, {Key: "categories", Type: "text", Label: "Category mask"}, {Key: "tags", Type: "text[]", Label: "Tags"}, {Key: "tag_match", Type: "text", Label: "Tag match"}, {Key: "colors", Type: "text[]", Label: "Colors"}, {Key: "sorting", Type: "text", Label: "Sort order"}, {Key: "order", Type: "text", Label: "Direction"}, {Key: "max_pages", Type: "integer", Label: "Page limit"}, {Key: "top_range", Type: "text", Label: "Toplist period"}}}, nil
}

func parseConfig(ctx context.Context, raw json.RawMessage) (Config, error) {
	c := source.DefaultWallhavenConfig()
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if len(raw) == 0 || source.IsNull(raw) || source.Decode(raw, &c) != nil {
		return c, source.Failure("invalid_config", "expected Wallhaven search settings")
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}
func (p *Provider) Validate(ctx context.Context, raw json.RawMessage) error {
	_, err := parseConfig(ctx, raw)
	return err
}

type cursor struct {
	Config string `json:"config"`
	Page   int    `json:"page"`
	Offset int    `json:"offset"`
	Seed   string `json:"seed,omitempty"`
}
type reference struct {
	ID string `json:"id"`
}
type wallpaper struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Purity   string `json:"purity"`
	Path     string `json:"path"`
	MIME     string `json:"file_type"`
	Width    int    `json:"dimension_x"`
	Height   int    `json:"dimension_y"`
	Source   string `json:"source"`
	Uploader *struct {
		Username string `json:"username"`
		URL      string `json:"url"`
	} `json:"uploader"`
}
type listing struct {
	Data []wallpaper `json:"data"`
	Meta struct {
		Current int    `json:"current_page"`
		Last    int    `json:"last_page"`
		PerPage int    `json:"per_page"`
		Seed    string `json:"seed"`
	} `json:"meta"`
}

func safeURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && len(value) <= 4096 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.ContainsAny(value, "\r\n\t ")
}
func candidate(w wallpaper) (source.Candidate, error) {
	var c source.Candidate
	if !imageID.MatchString(w.ID) || w.URL != "https://wallhaven.cc/w/"+w.ID || !safeURL(w.Path) {
		return c, source.Failure("unavailable", "Wallhaven returned invalid image metadata")
	}
	original, _ := url.Parse(w.Path)
	if original.Hostname() != "w.wallhaven.cc" {
		return c, source.Failure("unavailable", "Wallhaven returned an unsupported original location")
	}
	c = source.Candidate{ID: w.ID, MediaKind: "image", Content: &source.Content{MediaKind: "image", Kind: "https", URL: w.Path, MIMEType: w.MIME}, Attribution: &source.Attribution{PageURL: w.URL}}
	c.Ref, _ = json.Marshal(reference{w.ID})
	if w.Width != 0 || w.Height != 0 {
		c.Dimensions = &source.Dimensions{Width: w.Width, Height: w.Height}
	}
	if w.Uploader != nil {
		c.Attribution.Author = w.Uploader.Username
		if safeURL(w.Uploader.URL) {
			c.Attribution.AuthorURL = w.Uploader.URL
		}
	}
	if safeURL(w.Source) {
		c.Attribution.SourceURL = w.Source
	}
	if c.Validate() != nil {
		return source.Candidate{}, source.Failure("unavailable", "Wallhaven returned invalid image metadata")
	}
	return c, nil
}

func (p *Provider) Discover(ctx context.Context, params source.DiscoverParams) (source.Page, error) {
	result := source.Page{Candidates: []source.Candidate{}, NextCursor: json.RawMessage("null")}
	c, err := parseConfig(ctx, params.Config)
	if err != nil {
		return result, err
	}
	if params.Limit < 1 || params.Limit > source.MaxPageSize {
		return result, source.Failure("invalid_config", "limit must be between 1 and 100")
	}
	f := params.Filter
	if !validFilters(f) {
		return result, source.Failure("invalid_config", "invalid image filter hints")
	}
	settings, _ := json.Marshal(struct {
		Version int
		Config  Config
		Filter  *source.FilterHints
	}{2, c, f})
	hash := sha256.Sum256(settings)
	fingerprint := hex.EncodeToString(hash[:])
	position := cursor{Config: fingerprint, Page: 1}
	if len(params.Cursor) > source.MaxCursorBytes {
		return result, source.Failure("invalid_cursor", "cursor is too large")
	}
	if len(params.Cursor) != 0 && !source.IsNull(params.Cursor) {
		if source.Decode(params.Cursor, &position) != nil || !position.valid(fingerprint, c.MaxPages, c.Sorting == "random") {
			return result, source.Failure("invalid_cursor", "cursor does not match Wallhaven settings")
		}
	}

	q := searchValues(c, f)
	q.Set("page", strconv.Itoa(position.Page))
	if position.Seed != "" {
		q.Set("seed", position.Seed)
	}
	operation, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var page listing
	if err := p.get(operation, "/search", q, &page); err != nil {
		if ctx.Err() == nil && operation.Err() != nil {
			return result, source.Failure("unavailable", "Wallhaven search timed out")
		}
		return result, err
	}
	if page.Data == nil || len(page.Data) > wallhavenPageSize || page.Meta.Current != position.Page || page.Meta.Last < position.Page || page.Meta.PerPage != wallhavenPageSize {
		return result, source.Failure("unavailable", "Wallhaven returned invalid pagination metadata")
	}
	if c.Sorting == "random" {
		if !randomSeed.MatchString(page.Meta.Seed) || position.Seed != "" && page.Meta.Seed != position.Seed {
			return result, source.Failure("invalid_cursor", "Wallhaven random seed changed; restart discovery")
		}
		position.Seed = page.Meta.Seed
	}

	candidates := make([]source.Candidate, 0, len(page.Data))
	seen := make(map[string]bool, len(page.Data))
	for _, w := range page.Data {
		if w.Purity != "sfw" && w.Purity != "sketchy" && w.Purity != "nsfw" || w.MIME == "" {
			return result, source.Failure("unavailable", "Wallhaven returned incomplete image metadata")
		}
		if !c.AllowsPurity(w.Purity) || w.MIME != "image/jpeg" && w.MIME != "image/png" {
			continue
		}
		item, err := candidate(w)
		if err != nil {
			return result, err
		}
		if seen[item.ID] {
			return result, source.Failure("unavailable", "Wallhaven repeated an image ID")
		}
		seen[item.ID] = true
		candidates = append(candidates, item)
	}
	if position.Offset > len(candidates) {
		return result, source.Failure("unavailable", "Wallhaven changed the current page during discovery")
	}
	end := min(position.Offset+params.Limit, len(candidates))
	result.Candidates = append(result.Candidates, candidates[position.Offset:end]...)
	switch {
	case end < len(candidates):
		position.Offset = end
	case position.Page < min(page.Meta.Last, c.MaxPages):
		position.Page++
		position.Offset = 0
	default:
		return result, nil
	}
	result.NextCursor, _ = json.Marshal(position)
	return result, nil
}

func (p cursor) valid(fingerprint string, maxPages int, random bool) bool {
	return p.Config == fingerprint &&
		p.Page >= 1 && p.Page <= maxPages &&
		p.Offset >= 0 && p.Offset < wallhavenPageSize &&
		(random && randomSeed.MatchString(p.Seed) || !random && p.Seed == "")
}

// BrowserSearchURL renders the public search page for the provider's query.
func (*Provider) BrowserSearchURL(c Config, filter *source.FilterHints) string {
	page := url.URL{Scheme: "https", Host: "wallhaven.cc", Path: "/search", RawQuery: searchValues(c, filter).Encode()}
	return page.String()
}

func searchValues(c Config, filter *source.FilterHints) url.Values {
	categories := c.Categories
	if categories == "" || categories == "000" {
		categories = "111"
	}
	q := url.Values{
		"q": {searchQuery(c)}, "categories": {categories}, "purity": {c.EffectivePurity()},
		"sorting": {c.Sorting}, "order": {c.Order},
	}
	if c.Sorting == "toplist" {
		q.Set("topRange", c.TopRange)
	}
	if colors := searchColors(c.Colors); len(colors) > 0 {
		q.Set("colors", strings.Join(colors, ","))
	}
	setGeometryQuery(q, filter)
	return q
}

func searchQuery(c Config) string {
	query := strings.TrimSpace(c.Query)
	if len(c.Tags) == 0 {
		return query
	}
	terms := make([]string, 0, len(c.Tags))
	for _, tag := range c.Tags {
		if strings.ContainsAny(tag, " |()") {
			tag = `"` + tag + `"`
		}
		terms = append(terms, "+"+tag)
	}
	matchAny := len(terms) > 1 && c.EffectiveTagMatch() == source.WallhavenTagMatchAny
	separator := " "
	if matchAny {
		separator = " | "
	}
	tags := strings.Join(terms, separator)
	if query == "" {
		return tags
	}
	// Keep the structured tags and free-text expression as separate conditions.
	if matchAny {
		tags = "(" + tags + ")"
	}
	if strings.Contains(query, "|") {
		query = "(" + query + ")"
	}
	return tags + " " + query
}

var upstreamColors = strings.Fields("660000 990000 cc0000 cc3333 ea4c88 993399 663399 333399 0066cc 0099cc 66cccc 77cc33 669900 336600 666600 999900 cccc33 ffff00 ffcc33 ff9900 ff6600 cc6633 996633 663300 000000 999999 cccccc ffffff 424153")

func searchColors(selected []string) []string {
	var colors []string
	for _, color := range selected {
		closest := ""
		minimum := 3*255*255 + 1
		rgb, _ := strconv.ParseUint(color[1:], 16, 24)
		for _, option := range upstreamColors {
			target, _ := strconv.ParseUint(option, 16, 24)
			distance := 0
			for _, shift := range []int{16, 8, 0} {
				delta := int((rgb>>shift)&255) - int((target>>shift)&255)
				distance += delta * delta
			}
			if distance < minimum {
				closest, minimum = option, distance
			}
		}
		if !slices.Contains(colors, closest) {
			colors = append(colors, closest)
		}
	}
	return colors
}

func validFilters(f *source.FilterHints) bool {
	if f == nil {
		return true
	}
	if f.MinWidth < 0 || f.MinHeight < 0 || len(f.ExactResolutions) > source.MaxExactResolutions || len(f.Ratios) > 14 {
		return false
	}
	if f.Ratio != nil && (f.Ratio.Width < 1 || f.Ratio.Height < 1 || len(f.Ratios) > 0) {
		return false
	}
	for _, ratio := range f.Ratios {
		if ratio.Width < 1 || ratio.Height < 1 {
			return false
		}
	}
	for _, resolution := range f.ExactResolutions {
		if _, valid := source.ParseExactResolution(resolution); !valid {
			return false
		}
	}
	return true
}

func setGeometryQuery(q url.Values, f *source.FilterHints) {
	if f == nil {
		return
	}
	if len(f.ExactResolutions) > 0 {
		q.Set("resolutions", strings.Join(f.ExactResolutions, ","))
	} else if f.MinWidth > 0 && f.MinHeight > 0 && (f.MinWidth > 1 || f.MinHeight > 1) {
		q.Set("atleast", fmt.Sprintf("%dx%d", f.MinWidth, f.MinHeight))
	}
	ratios := f.Ratios
	if f.Ratio != nil {
		ratios = []source.Dimensions{*f.Ratio}
	}
	if len(ratios) > 0 {
		values := make([]string, 0, len(ratios))
		for _, ratio := range ratios {
			values = append(values, fmt.Sprintf("%dx%d", ratio.Width, ratio.Height))
		}
		q.Set("ratios", strings.Join(values, ","))
	}
}

func (p *Provider) Resolve(ctx context.Context, params source.ResolveParams) (source.Resolved, error) {
	var result source.Resolved
	settings, err := parseConfig(ctx, params.Config)
	if err != nil {
		return result, err
	}
	var ref reference
	if !imageID.MatchString(params.ID) || source.Decode(params.Ref, &ref) != nil || ref.ID != params.ID {
		return result, source.Failure("invalid_config", "candidate ID does not match its Wallhaven reference")
	}
	var reply struct {
		Data wallpaper `json:"data"`
	}
	if err := p.get(ctx, "/w/"+params.ID, nil, &reply); err != nil {
		return result, err
	}
	if reply.Data.ID != params.ID {
		return result, source.Failure("unavailable", "Wallhaven resolved a different image")
	}
	if !settings.AllowsPurity(reply.Data.Purity) || reply.Data.MIME != "image/jpeg" && reply.Data.MIME != "image/png" {
		return result, source.Failure("unsupported", "Wallhaven image does not meet the format or content filter")
	}
	c, err := candidate(reply.Data)
	if err != nil {
		return result, err
	}
	return source.Resolved{Content: *c.Content, Dimensions: c.Dimensions, Attribution: c.Attribution}, nil
}

func retryHint(value string) *int64 { return source.RetryAfter(value, time.Now()) }
func (p *Provider) get(ctx context.Context, path string, query url.Values, target any) error {
	endpoint := p.baseURL + path
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return source.Failure("internal", "could not create Wallhaven metadata request")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Panora/0.1 (wallpaper metadata)")
	response, err := p.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return source.Failure("unavailable", "Wallhaven metadata request failed")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case 200:
	case 401:
		return source.Failure("auth_required", "Wallhaven requires authentication; credentials are not supported yet")
	case 403:
		return source.Failure("auth_rejected", "Wallhaven denied this metadata request")
	case 404:
		return source.Failure("not_found", "Wallhaven image or page is unavailable")
	case 429:
		return &source.Error{Code: "rate_limited", Message: "Wallhaven request limit reached", RetryAfterSeconds: retryHint(response.Header.Get("Retry-After"))}
	default:
		if response.StatusCode >= 500 {
			return &source.Error{Code: "unavailable", Message: "Wallhaven is temporarily unavailable", RetryAfterSeconds: retryHint(response.Header.Get("Retry-After"))}
		}
		return source.Failure("unavailable", "Wallhaven rejected the metadata request")
	}
	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return source.Failure("unavailable", "Wallhaven returned non-JSON metadata")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBodyBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return source.Failure("unavailable", "could not read Wallhaven metadata")
	}
	if len(data) > maxBodyBytes {
		return source.Failure("unavailable", "Wallhaven metadata exceeds the size limit")
	}
	if json.Unmarshal(data, target) != nil {
		return source.Failure("unavailable", "Wallhaven returned malformed metadata")
	}
	return nil
}
