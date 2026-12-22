package core

import (
	"encoding/json"
	"math"
	"sort"
)

// Read GeoJSON rings in their declared order. Exterior and interior rings
// alternate coverage at the scan line, independently for each polygon.
func preparationFootprint(raw json.RawMessage) ([][][][2]float64, bool) {
	var g struct {
		Type        string
		Coordinates json.RawMessage
	}
	if json.Unmarshal(raw, &g) != nil {
		return nil, false
	}
	var polygons [][][][2]float64
	switch g.Type {
	case "Polygon":
		var p [][][2]float64
		if json.Unmarshal(g.Coordinates, &p) != nil {
			return nil, false
		}
		polygons = append(polygons, p)
	case "MultiPolygon":
		if json.Unmarshal(g.Coordinates, &polygons) != nil {
			return nil, false
		}
	default:
		return nil, false
	}
	for _, polygon := range polygons {
		if len(polygon) == 0 {
			return nil, false
		}
		for _, ring := range polygon {
			if len(ring) < 4 || ring[0] != ring[len(ring)-1] {
				return nil, false
			}
			for i, p := range ring {
				if math.Abs(p[0]) > 180 || math.Abs(p[1]) > 90 || (i > 0 && math.Abs(p[0]-ring[i-1][0]) > 180) {
					return nil, false
				}
			}
		}
	}
	return polygons, len(polygons) != 0
}

func footprintIntersects(raw json.RawMessage, b [4]float64) bool {
	polygons, ok := preparationFootprint(raw)
	if !ok {
		return false
	}
	for _, rings := range polygons {
		extent := [4]float64{180, 90, -180, -90}
		for _, p := range rings[0] {
			extent = [4]float64{min(extent[0], p[0]), min(extent[1], p[1]), max(extent[2], p[0]), max(extent[3], p[1])}
		}
		if extent[0] < b[2] && extent[2] > b[0] && extent[1] < b[3] && extent[3] > b[1] {
			return true
		}
	}
	return false
}

type footprintEdge struct{ a, b [2]float64 }

func (e footprintEdge) y(x float64) float64 {
	return e.a[1] + (e.b[1]-e.a[1])*((x-e.a[0])/(e.b[0]-e.a[0]))
}

// Each open slab between edge endpoints and intersections has a fixed order
// of edge crossings. Test the union of actual polygon interiors in each slab.
// Taking the closure covers a shared edge, while every positive-area gap or
// hole intersects the interior of a slab. Reject excessive geometry rather
// than approximating it with bounds or handing it an unbounded arrangement.
func footprintsCoverPair(first, second json.RawMessage, b [4]float64) bool {
	return footprintsCoverAvailablePair(first, second, b, [2][4]float64{b, b})
}

func footprintsCoverAvailablePair(first, second json.RawMessage, b [4]float64, available [2][4]float64) bool {
	return footprintsCoverAvailable([]json.RawMessage{first, second}, b, available[:])
}

func footprintsCoverAvailable(geometries []json.RawMessage, b [4]float64, available [][4]float64) bool {
	if len(geometries) != len(available) || len(geometries) < 2 || len(geometries) > 3 {
		return false
	}
	levels := []float64{b[1], b[3]}
	for _, v := range available {
		levels = append(levels, v[1], v[3])
	}
	type clippedPolygon struct {
		edges  []footprintEdge
		bounds [4]float64
	}
	var all []clippedPolygon
	var local []footprintEdge
	xs := []float64{b[0], b[2]}
	addX := func(x float64) {
		if x > b[0] && x < b[2] {
			xs = append(xs, x)
		}
	}
	for i, raw := range geometries {
		valid := available[i]
		addX(valid[0])
		addX(valid[2])
		polygons, ok := preparationFootprint(raw)
		if !ok {
			return false
		}
		for _, rings := range polygons {
			var edges []footprintEdge
			for _, ring := range rings {
				for i := 1; i < len(ring); i++ {
					a, c := ring[i-1], ring[i]
					if a[0] > c[0] {
						a, c = c, a
					}
					if c[0] <= b[0] || a[0] >= b[2] {
						continue
					}
					addX(a[0])
					addX(c[0])
					if a[0] == c[0] {
						continue
					}
					edge := footprintEdge{a, c}
					edges = append(edges, edge)
					if segmentIntersectsBox(a, c, b) {
						local = append(local, edge)
						for _, y := range levels {
							if min(a[1], c[1]) < y && y < max(a[1], c[1]) {
								addX(a[0] + (c[0]-a[0])*((y-a[1])/(c[1]-a[1])))
							}
						}
					}
				}
			}
			all = append(all, clippedPolygon{edges, valid})
		}
	}
	edgeCount := 0
	for _, edges := range all {
		edgeCount += len(edges.edges)
	}
	if edgeCount > 1024 || len(local) > 128 || len(xs) > 2048 {
		return false
	}
	for i, a := range local {
		for _, c := range local[i+1:] {
			lo := max(b[0], a.a[0], c.a[0])
			hi := min(b[2], a.b[0], c.b[0])
			if lo >= hi {
				continue
			}
			d0, d1 := a.y(lo)-c.y(lo), a.y(hi)-c.y(hi)
			if (d0 < 0 && d1 > 0) || (d0 > 0 && d1 < 0) {
				addX(lo + (hi-lo)*(d0/(d0-d1)))
			}
		}
	}
	if len(xs) > 2048 {
		return false
	}
	sort.Float64s(xs)
	for i, lo := range xs[:len(xs)-1] {
		hi := xs[i+1]
		if lo == hi {
			continue
		}
		x := lo + (hi-lo)/2
		if x <= lo || x >= hi {
			return false // insufficient numeric precision to certify this interval
		}
		var intervals [][2]float64
		for _, poly := range all {
			if x < poly.bounds[0] || x > poly.bounds[2] {
				continue
			}
			var ys []float64
			for _, edge := range poly.edges {
				if x > edge.a[0] && x < edge.b[0] {
					ys = append(ys, edge.y(x))
				}
			}
			if len(ys)%2 != 0 {
				return false
			}
			sort.Float64s(ys)
			for j := 0; j < len(ys); j += 2 {
				lo, hi := max(ys[j], poly.bounds[1]), min(ys[j+1], poly.bounds[3])
				if lo < hi {
					intervals = append(intervals, [2]float64{lo, hi})
				}
			}
		}
		sort.Slice(intervals, func(i, j int) bool { return intervals[i][0] < intervals[j][0] })
		covered := b[1]
		for _, interval := range intervals {
			if interval[0] > covered {
				break
			}
			covered = max(covered, interval[1])
		}
		if covered < b[3] {
			return false
		}
	}
	return true
}
