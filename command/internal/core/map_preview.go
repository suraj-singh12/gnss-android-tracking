package core

import (
	"errors"
	"net/url"
	"strings"
)

// Get a Map geographic preview (#111, decision D1). The browser shows the
// area being acquired on top of OpenStreetMap Standard raster tiles fetched
// directly from the tile server while the operator looks at the preview: only
// the visible tiles, once per selection, cached by the browser according to
// the server's headers, with visible attribution. The preview is never stored
// in a map and never prefetched (OSMF Tile Usage Policy). The URL is a launch
// option, as the policy recommends; an empty value disables the preview tiles
// and the area is drawn on the plain grid with an explanation.

// DefaultPreviewTiles is the approved preview source.
const DefaultPreviewTiles = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

const previewAttribution = "© OpenStreetMap contributors"

// SetPreviewTiles validates and records the preview tile template.
func (s *Store) SetPreviewTiles(template string) error {
	template = strings.TrimSpace(template)
	if template != "" {
		u, err := url.Parse(strings.NewReplacer("{z}", "0", "{x}", "0", "{y}", "0").Replace(template))
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) ||
			!strings.Contains(template, "{z}") || !strings.Contains(template, "{x}") || !strings.Contains(template, "{y}") {
			return errors.New("map preview tiles must be an https URL template with {z}, {x} and {y}")
		}
	}
	s.previewTiles.Store(template)
	return nil
}

func (s *Store) previewTileTemplate() string {
	t, _ := s.previewTiles.Load().(string)
	return t
}

// previewTileOrigin is the only extra image origin the dashboard allows.
func (s *Store) previewTileOrigin() string {
	t := s.previewTileTemplate()
	if t == "" {
		return ""
	}
	u, err := url.Parse(strings.NewReplacer("{z}", "0", "{x}", "0", "{y}", "0").Replace(t))
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *Store) dashboardCSP() string {
	img := "img-src 'self'"
	if o := s.previewTileOrigin(); o != "" {
		img += " " + o
	}
	return "default-src 'self'; " + img + "; style-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'"
}

func (s *Store) previewConfig() map[string]any {
	return map[string]any{"tile_url": s.previewTileTemplate(), "attribution": previewAttribution, "max_zoom": 17}
}
