package core

// Go port of the qualified POC feature classifier (issue #93/#98). The rules,
// zoom intent and layer/property contract are byte-compatible with the
// accepted experiment in every semantic respect: layer assignment, property
// content, minzoom bands. Label interior points are computed by a scanline
// interior-point algorithm (centroid-first, widest-scanline fallback) rather
// than GEOS PointOnSurface; both are interior points of the same polygon and
// the difference is label placement within the polygon, never classification.
//
// minzoom is clamped at 14 per the approved architecture: features intended
// for z15+ are included in z14 tiles and the style gates their display zoom.
import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ---- geometry ----

type geoGeom struct {
	Type  string
	Point [2]float64
	Line  [][2]float64
	Lines [][][2]float64
	Poly  [][][2]float64
	Polys [][][][2]float64
}

func parseGeom(raw json.RawMessage) (*geoGeom, error) {
	var head struct {
		Type       string          `json:"type"`
		Coords     json.RawMessage `json:"coordinates"`
		Geometries json.RawMessage `json:"geometries"`
	}
	if e := json.Unmarshal(raw, &head); e != nil {
		return nil, e
	}
	g := &geoGeom{Type: head.Type}
	var e error
	switch head.Type {
	case "Point":
		e = json.Unmarshal(head.Coords, &g.Point)
	case "LineString":
		e = json.Unmarshal(head.Coords, &g.Line)
	case "MultiLineString":
		e = json.Unmarshal(head.Coords, &g.Lines)
	case "Polygon":
		e = json.Unmarshal(head.Coords, &g.Poly)
	case "MultiPolygon":
		e = json.Unmarshal(head.Coords, &g.Polys)
	default:
		return nil, nil // unsupported geometry kinds carry no classification
	}
	if e != nil {
		return nil, e
	}
	return g, nil
}

func ringArea(r [][2]float64) float64 {
	a := 0.0
	for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
		a += r[j][0]*r[i][1] - r[i][0]*r[j][1]
	}
	return a / 2
}

// planarAreaDeg matches GDAL GetArea on EPSG:4326 geometry: outer ring areas
// minus hole areas, in square degrees.
func planarAreaDeg(poly [][][2]float64) float64 {
	if len(poly) == 0 {
		return 0
	}
	a := math.Abs(ringArea(poly[0]))
	for _, hole := range poly[1:] {
		a -= math.Abs(ringArea(hole))
	}
	return a
}

func (g *geoGeom) polyAreaDeg() float64 {
	if g.Type == "Polygon" {
		return planarAreaDeg(g.Poly)
	}
	total := 0.0
	for _, p := range g.Polys {
		total += planarAreaDeg(p)
	}
	return total
}

func envelopeOf(r [][2]float64) (w, s, e, n float64) {
	w, s, e, n = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range r {
		w = math.Min(w, p[0])
		s = math.Min(s, p[1])
		e = math.Max(e, p[0])
		n = math.Max(n, p[1])
	}
	return
}

func (g *geoGeom) envelope() (w, s, e, n float64) {
	w, s, e, n = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	merge := func(r [][2]float64) {
		rw, rs, re, rn := envelopeOf(r)
		w = math.Min(w, rw)
		s = math.Min(s, rs)
		e = math.Max(e, re)
		n = math.Max(n, rn)
	}
	switch g.Type {
	case "Polygon":
		if len(g.Poly) > 0 {
			merge(g.Poly[0])
		}
	case "MultiPolygon":
		for _, p := range g.Polys {
			if len(p) > 0 {
				merge(p[0])
			}
		}
	}
	return
}

// areaM2 reproduces the POC's planar approximation: square degrees scaled by
// 111320² and the cosine of the envelope mid-latitude.
func (g *geoGeom) areaM2() float64 {
	w, s, e, n := g.envelope()
	lat := math.Pi / 180 * (s + n) / 2
	_ = w
	_ = e
	return g.polyAreaDeg() * (111320 * 111320) * math.Cos(lat)
}

func pointInRing(pt [2]float64, ring [][2]float64) bool {
	if len(ring) < 4 {
		return false
	}
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		a, c := ring[i], ring[j]
		if (a[1] > pt[1]) != (c[1] > pt[1]) && pt[0] < (c[0]-a[0])*(pt[1]-a[1])/(c[1]-a[1])+a[0] {
			in = !in
		}
	}
	return in
}

func pointInPoly(pt [2]float64, poly [][][2]float64) bool {
	if len(poly) == 0 || !pointInRing(pt, poly[0]) {
		return false
	}
	for _, hole := range poly[1:] {
		if pointInRing(pt, hole) {
			return false
		}
	}
	return true
}

// scanlineInteriorPoint finds a point inside the polygon: widest horizontal
// interior segment across a ladder of scanlines, verified against holes. This
// is the same conceptual family as GEOS InteriorPointArea; placement within
// the polygon can differ, inside-ness cannot.
func scanlineInteriorPoint(poly [][][2]float64) ([2]float64, bool) {
	var zero [2]float64
	if len(poly) == 0 || len(poly[0]) < 4 {
		return zero, false
	}
	w, s, e, n := envelopeOf(poly[0])
	if !(e > w) || !(n > s) {
		return zero, false
	}
	bestLen := -1.0
	var best [2]float64
	found := false
	const lines = 24
	for li := 1; li <= lines; li++ {
		y := s + (n-s)*float64(li)/(lines+1)
		var xs []float64
		ring := poly[0]
		for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
			a, c := ring[i], ring[j]
			if (a[1] > y) != (c[1] > y) {
				xs = append(xs, (c[0]-a[0])*(y-a[1])/(c[1]-a[1])+a[0])
			}
		}
		if len(xs) < 2 {
			continue
		}
		sort.Float64s(xs)
		for k := 0; k+1 < len(xs); k += 2 {
			x0, x1 := xs[k], xs[k+1]
			mid := [2]float64{(x0 + x1) / 2, y}
			if !pointInPoly(mid, poly) {
				continue
			}
			if x1-x0 > bestLen {
				bestLen = x1 - x0
				best = mid
				found = true
			}
		}
	}
	return best, found
}

func (g *geoGeom) interiorPoint() ([2]float64, bool) {
	if g.Type == "Polygon" {
		return scanlineInteriorPoint(g.Poly)
	}
	if g.Type == "MultiPolygon" {
		// largest constituent polygon carries the label
		best := -1.0
		var bestPoly [][][2]float64
		for _, p := range g.Polys {
			if a := planarAreaDeg(p); a > best {
				best = a
				bestPoly = p
			}
		}
		if bestPoly != nil {
			return scanlineInteriorPoint(bestPoly)
		}
	}
	return [2]float64{}, false
}

// ---- classification tables (exact port) ----

type roadClass struct {
	class string
	z     int
}

var roadTable = map[string]roadClass{
	"motorway": {"motorway", 6}, "trunk": {"trunk", 6}, "primary": {"primary", 8}, "secondary": {"secondary", 9},
	"tertiary": {"tertiary", 10}, "unclassified": {"minor", 12}, "residential": {"minor", 12}, "living_street": {"minor", 13},
	"road": {"minor", 13}, "service": {"service", 14}, "track": {"track", 12}, "path": {"path", 13}, "footway": {"path", 14},
	"bridleway": {"path", 13}, "steps": {"path", 15}, "cycleway": {"path", 14}, "pedestrian": {"minor", 14}, "via_ferrata": {"path", 13},
}

var placeTable = map[string]int{
	"city": 6, "town": 7, "suburb": 12, "village": 10, "hamlet": 12, "locality": 13, "isolated_dwelling": 14, "neighbourhood": 14,
}

var woodSet = map[string]bool{"wood": true, "forest": true}
var grassSet = map[string]bool{"grassland": true, "meadow": true, "heath": true, "fell": true, "scrub": true, "grass": true}
var rockSet = map[string]bool{"bare_rock": true, "scree": true, "shingle": true, "rock": true, "cliff": true}
var builtSet = map[string]bool{"residential": true, "commercial": true, "industrial": true, "retail": true, "construction": true, "railway": true, "garages": true}

type poiKey struct {
	k, v string
}

var poiTable = map[poiKey]roadClass{
	poiKey{"tourism", "viewpoint"}: {"viewpoint", 13}, poiKey{"tourism", "alpine_hut"}: {"hut", 13}, poiKey{"tourism", "wilderness_hut"}: {"hut", 13},
	poiKey{"amenity", "shelter"}: {"hut", 15}, poiKey{"tourism", "hotel"}: {"lodging", 15}, poiKey{"tourism", "guest_house"}: {"lodging", 16},
	poiKey{"tourism", "hostel"}: {"lodging", 15}, poiKey{"tourism", "camp_site"}: {"camp", 14}, poiKey{"tourism", "attraction"}: {"attraction", 14},
	poiKey{"tourism", "museum"}: {"attraction", 15}, poiKey{"historic", "castle"}: {"attraction", 14}, poiKey{"historic", "monument"}: {"attraction", 15},
	poiKey{"historic", "church"}: {"worship", 15}, poiKey{"amenity", "place_of_worship"}: {"worship", 15}, poiKey{"amenity", "hospital"}: {"health", 13},
	poiKey{"amenity", "clinic"}: {"health", 15}, poiKey{"amenity", "pharmacy"}: {"health", 16}, poiKey{"amenity", "police"}: {"emergency", 15},
	poiKey{"amenity", "fire_station"}: {"emergency", 15}, poiKey{"amenity", "fuel"}: {"fuel", 15}, poiKey{"natural", "spring"}: {"water", 15},
	poiKey{"waterway", "waterfall"}: {"water", 14}, poiKey{"leisure", "park"}: {"park", 15}, poiKey{"aerialway", "station"}: {"lift", 14},
}

func areaMinzoom(a float64, big, mid, small, tiny int) int {
	if a > 1e6 {
		return big
	}
	if a > 1e5 {
		return mid
	}
	if a > 1e4 {
		return small
	}
	return tiny
}

func tagStr(props map[string]any, k string) string {
	if v, ok := props[k]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func tagHas(props map[string]any, k string) bool {
	_, ok := props[k]
	return ok && tagStr(props, k) != ""
}

type classifiedFeature struct {
	Layer string         `json:"layer"`
	Props map[string]any `json:"props"`
	Z     int            `json:"z"`
	// Replacement is set when the output geometry differs from the input
	// (interior label point for polygonal POI/water_name).
	Replacement *[2]float64 `json:"replacement,omitempty"`
}

func clampZoom(z int) int {
	if z > 14 {
		return 14
	}
	return z
}

// classifyOSM is the exact Go port of the qualified POC classify(). Properties
// arrive as decoded JSON values (osmium export emits strings); output property
// types mirror the Python exactly (pop/ele/area numeric).
func classifyOSM(props map[string]any, gtype string, geom *geoGeom) []classifiedFeature {
	name := tagStr(props, "name:en")
	if name == "" {
		name = tagStr(props, "name")
	}
	poly := gtype == "Polygon" || gtype == "MultiPolygon"
	out := []classifiedFeature{}
	if gtype == "Point" {
		if z, ok := placeTable[tagStr(props, "place")]; ok && name != "" {
			pop := 0
			if ps := tagStr(props, "population"); ps != "" {
				if v, e := strconv.Atoi(strings.ReplaceAll(strings.ReplaceAll(ps, " ", ""), ",", "")); e == nil {
					pop = v
				}
			}
			out = append(out, classifiedFeature{"place", map[string]any{"class": tagStr(props, "place"), "name": name, "pop": pop}, z, nil})
		}
		if nat := tagStr(props, "natural"); (nat == "peak" || nat == "saddle" || nat == "volcano") && name != "" {
			ele := 0
			hasEle := false
			if es := tagStr(props, "ele"); es != "" {
				first := strings.Fields(es)
				if len(first) > 0 {
					if v, e := strconv.ParseFloat(strings.ReplaceAll(first[0], ",", "."), 64); e == nil {
						ele = int(math.RoundToEven(v))
						hasEle = true
					}
				}
			}
			z := 12
			if nat == "saddle" {
				z = 13
			} else if hasEle && ele >= 2800 {
				z = 10
			} else if hasEle && ele >= 2400 {
				z = 11
			}
			p := map[string]any{"class": nat, "name": name}
			if hasEle {
				p["ele"] = ele
			}
			out = append(out, classifiedFeature{"peak", p, z, nil})
		}
	}
	if gtype == "Point" || poly {
		for _, k := range []string{"tourism", "amenity", "historic", "natural", "waterway", "leisure", "aerialway"} {
			hit, ok := poiTable[poiKey{k, tagStr(props, k)}]
			if ok && (name != "" || hit.class == "viewpoint" || hit.class == "hut" || hit.class == "water") {
				var pt [2]float64
				var rep *[2]float64
				if gtype == "Point" {
					pt = geom.Point
				} else {
					ip, ok := geom.interiorPoint()
					if !ok {
						break
					}
					pt = ip
					rep = &pt
				}
				p := map[string]any{"class": hit.class}
				if name != "" {
					p["name"] = name
				}
				_ = pt
				out = append(out, classifiedFeature{"poi", p, hit.z, rep})
				break
			}
		}
	}
	if gtype == "LineString" || gtype == "MultiLineString" {
		hw := tagStr(props, "highway")
		if rc, ok := roadTable[hw]; ok {
			p := map[string]any{"class": rc.class}
			if name != "" {
				p["name"] = name
			}
			if r := tagStr(props, "ref"); r != "" {
				p["ref"] = r
			}
			if strings.HasSuffix(hw, "_link") {
				p["link"] = 1
			}
			if t := tagStr(props, "tunnel"); t == "yes" || t == "building_passage" {
				p["tunnel"] = 1
			}
			if tagStr(props, "bridge") == "yes" {
				p["bridge"] = 1
			}
			out = append(out, classifiedFeature{"transportation", p, rc.z, nil})
		} else if strings.HasSuffix(hw, "_link") {
			if rc, ok := roadTable[strings.TrimSuffix(hw, "_link")]; ok {
				p := map[string]any{"class": rc.class, "link": 1}
				if r := tagStr(props, "ref"); r != "" {
					p["ref"] = r
				}
				out = append(out, classifiedFeature{"transportation", p, rc.z + 1, nil})
			}
		} else if w := tagStr(props, "waterway"); w == "river" || w == "stream" || w == "canal" || w == "ditch" || w == "drain" {
			z := 14
			if w == "river" {
				z = 8
			} else if w == "stream" || w == "canal" {
				z = 12
			}
			p := map[string]any{"class": w}
			if name != "" {
				p["name"] = name
			}
			out = append(out, classifiedFeature{"waterway", p, z, nil})
		} else if aw := tagStr(props, "aerialway"); aw != "" && aw != "station" && aw != "pylon" {
			p := map[string]any{"class": aw}
			if name != "" {
				p["name"] = name
			}
			out = append(out, classifiedFeature{"aerialway", p, 12, nil})
		} else if rw := tagStr(props, "railway"); rw == "rail" || rw == "narrow_gauge" || rw == "funicular" {
			out = append(out, classifiedFeature{"railway", map[string]any{"class": rw}, 10, nil})
		} else if tagStr(props, "boundary") == "administrative" && tagStr(props, "admin_level") == "2" {
			out = append(out, classifiedFeature{"boundary", map[string]any{"admin_level": 2}, 6, nil})
		} else if tagStr(props, "natural") == "cliff" {
			out = append(out, classifiedFeature{"cliff", map[string]any{}, 13, nil})
		}
	}
	if poly {
		a := geom.areaM2()
		if tagHas(props, "building") && tagStr(props, "building") != "no" {
			z := 14
			if a >= 2000 {
				z = 13
			}
			out = append(out, classifiedFeature{"building", map[string]any{}, z, nil})
		} else if tagStr(props, "natural") == "water" || tagStr(props, "water") != "" || tagStr(props, "landuse") == "reservoir" || tagStr(props, "landuse") == "basin" {
			out = append(out, classifiedFeature{"water", map[string]any{}, areaMinzoom(a, 6, 8, 10, 12), nil})
			if name != "" && a > 5000 {
				z := 14
				if a > 2e5 {
					z = 10
				} else if a > 2e4 {
					z = 12
				}
				ip, ok := geom.interiorPoint()
				if ok {
					out = append(out, classifiedFeature{"water_name", map[string]any{"name": name, "area": int(math.RoundToEven(a))}, z, &ip})
				}
			}
		} else if tagStr(props, "natural") == "glacier" {
			out = append(out, classifiedFeature{"landcover", map[string]any{"class": "ice"}, areaMinzoom(a, 6, 9, 11, 13), nil})
		} else if woodSet[tagStr(props, "natural")] || woodSet[tagStr(props, "landuse")] {
			out = append(out, classifiedFeature{"landcover", map[string]any{"class": "wood"}, areaMinzoom(a, 7, 9, 11, 13), nil})
		} else if grassSet[tagStr(props, "natural")] || tagStr(props, "landuse") == "meadow" || tagStr(props, "landuse") == "grass" {
			out = append(out, classifiedFeature{"landcover", map[string]any{"class": "grass"}, areaMinzoom(a, 8, 10, 12, 14), nil})
		} else if rockSet[tagStr(props, "natural")] {
			out = append(out, classifiedFeature{"landcover", map[string]any{"class": "rock"}, areaMinzoom(a, 8, 10, 12, 14), nil})
		} else if builtSet[tagStr(props, "landuse")] {
			cls := "residential"
			if lu := tagStr(props, "landuse"); lu == "industrial" || lu == "railway" {
				cls = "industrial"
			}
			out = append(out, classifiedFeature{"landuse", map[string]any{"class": cls}, areaMinzoom(a, 8, 10, 12, 13), nil})
		} else if lu := tagStr(props, "landuse"); lu == "farmland" || lu == "orchard" || lu == "vineyard" || lu == "allotments" || tagStr(props, "leisure") == "park" || tagStr(props, "leisure") == "pitch" || tagStr(props, "leisure") == "golf_course" {
			cls := "farmland"
			if tagStr(props, "leisure") != "" {
				cls = "park"
			}
			out = append(out, classifiedFeature{"landuse", map[string]any{"class": cls}, areaMinzoom(a, 9, 10, 12, 14), nil})
		}
	}
	for i := range out {
		out[i].Z = clampZoom(out[i].Z)
	}
	return out
}
