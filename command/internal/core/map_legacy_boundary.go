package core

import (
	"bytes"
	"context"
	"errors"
	"sort"
)

// Legacy retains tagged ways only. Both indexed crops, including their
// actual PBF extents, must jointly cover every point of this chunk.
func verifyLegacyPair(a, b osmSource, bounds [4]float64) error {
	if a.ID == b.ID || a.Publication == nil || b.Publication == nil || a.URL == "" || b.URL == "" {
		return errors.New("missing independent regional publication evidence")
	}
	if _, err := matchingStreams([]regionalStream{*a.Publication, *b.Publication}); err != nil {
		return err
	}
	if !footprintsCoverAvailablePair(a.Footprint, b.Footprint, bounds, [2][4]float64{a.Bounds, b.Bounds}) {
		return errors.New("verified regional extracts leave a boundary gap")
	}
	return nil
}

func cachedLegacyPair(sources []osmSource, bounds [4]float64) (osmSource, bool) {
	for i, a := range sources {
		for _, b := range sources[i+1:] {
			if verifyLegacyPair(a, b, bounds) == nil {
				a.partner = &b
				return a, true
			}
		}
	}
	return osmSource{}, false
}

// Use one planner for estimates and acquisition. Prefer a pair of
// local extracts to a much wider parent, including when HEAD is unavailable.
// Actual source sizes and publication compatibility are checked on acquisition.
func legacyRegions(ctx context.Context, p *mapProvider, features []regionFeature, bounds [4]float64, catalog string) ([]regionFeature, error) {
	var single *regionFeature
	for _, f := range features {
		if _, ok := preparationRegionAddress(f.Properties.URLs["pbf"], catalog); ok && footprintCovers(f.Geometry, bounds) && (single == nil || areaOfRegion(f) < areaOfRegion(*single)) {
			single = &f
		}
	}
	if pair, ok := legacyBoundaryCandidates(features, bounds, catalog); ok && (single == nil || areaOfRegion(pair[0])+areaOfRegion(pair[1]) < areaOfRegion(*single)) {
		return pair[:], nil
	}
	if single == nil {
		return nil, errors.New("no verified regional source plan covers this area completely")
	}
	return []regionFeature{*single}, nil
}

func legacyBoundaryCandidates(features []regionFeature, bounds [4]float64, catalog string) ([2]regionFeature, bool) {
	var options []regionFeature
	for _, f := range features {
		if _, ok := preparationRegionAddress(f.Properties.URLs["pbf"], catalog); ok && footprintIntersects(f.Geometry, bounds) && !footprintCovers(f.Geometry, bounds) {
			options = append(options, f)
		}
	}
	sort.SliceStable(options, func(i, j int) bool { return areaOfRegion(options[i]) < areaOfRegion(options[j]) })
	options = options[:min(len(options), maxRegionalCandidates)]
	for i, a := range options {
		for _, b := range options[i+1:] {
			if a.Properties.URLs["pbf"] != b.Properties.URLs["pbf"] && footprintsCoverPair(a.Geometry, b.Geometry, bounds) {
				return [2]regionFeature{a, b}, true
			}
		}
	}
	return [2]regionFeature{}, false
}

func (s *Store) acquireLegacyPair(ctx context.Context, p *mapProvider, pair [2]regionFeature, bounds [4]float64, emit demObserver, desired ...[4]float64) (osmSource, error) {
	sources, err := s.osmSources()
	if err != nil {
		return osmSource{}, err
	}
	var picked [2]osmSource
	remaining, err := regionalFileSpace(s.path, "")
	if err != nil {
		return osmSource{}, err
	}
	slots := 8 - len(sources)
	for i, f := range pair {
		address := f.Properties.URLs["pbf"]
		for _, src := range sources {
			if final, err := regionalRedirect(address, src.URL); err == nil && final == src.URL && src.Publication != nil && bytes.Equal(src.Footprint, mustJSON(f.Geometry)) && sourceCovers(osmSource{Bounds: src.Bounds}, bounds) {
				picked[i] = src
				break
			}
		}
		if picked[i].ID != "" {
			continue
		}
		slots--
		size := preparationRegionSize(ctx, p, address)
		if size <= 0 || size > remaining || slots < 0 {
			return osmSource{}, errors.New("boundary requires two known regional sizes, sufficient disk space and available source slots")
		}
		remaining -= size
	}
	for i, f := range pair {
		if picked[i].ID != "" {
			continue
		}
		picked[i], err = s.indexLegacyRegion(ctx, p, f, bounds, emit, desired...)
		if err != nil {
			return osmSource{}, err
		}
	}
	if err := verifyLegacyPair(picked[0], picked[1], bounds); err != nil {
		return osmSource{}, err
	}
	picked[0].partner = &picked[1]
	return picked[0], nil
}
