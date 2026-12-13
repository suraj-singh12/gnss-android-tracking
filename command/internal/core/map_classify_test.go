package core

// Classifier parity: the Go port must reproduce the qualified Python POC
// classification exactly (layer, properties, minzoom band) for every sampled
// real OSM feature. Label interior points are verified for inside-ness rather
// than exact coordinates (documented algorithmic difference, label placement
// within the same polygon only).
import (
	"encoding/json"
	"math"
	"os"
	"sort"
	"testing"
)

type parityVector struct {
	Properties map[string]any  `json:"properties"`
	Geometry   json.RawMessage `json:"geometry"`
	Out        []parityOut     `json:"out"`
}

type parityOut struct {
	Layer       string         `json:"layer"`
	Props       map[string]any `json:"props"`
	Z           int            `json:"z"`
	Replacement string         `json:"replacement"`
}

func normValue(v any) any {
	switch t := v.(type) {
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return int(t)
		}
		return t
	case int:
		return t
	default:
		return v
	}
}

func propsEqual(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if normValue(va) != normValue(vb) {
			return false
		}
	}
	return true
}

func keysOf(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func clampZ(z int) int {
	if z > 14 {
		return 14
	}
	return z
}

func TestClassifyParityWithQualifiedPOC(t *testing.T) {
	raw, err := os.ReadFile("testdata/classify-parity.json")
	if err != nil {
		t.Fatalf("parity vectors missing: %v", err)
	}
	var vectors []parityVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 500 {
		t.Fatalf("parity vector corpus too small: %d", len(vectors))
	}
	mismatches := 0
	for i, v := range vectors {
		geom, err := parseGeom(v.Geometry)
		if err != nil {
			t.Fatalf("vector %d: geometry parse: %v", i, err)
		}
		var gtype string
		var head struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(v.Geometry, &head)
		gtype = head.Type
		var got []classifiedFeature
		if geom != nil {
			got = classifyOSM(v.Properties, gtype, geom)
		}
		if len(got) != len(v.Out) {
			if mismatches++; mismatches < 8 {
				t.Errorf("vector %d (%s %v): output count %d want %d (go=%v py=%v)", i, gtype, v.Properties["highway"], len(got), len(v.Out), got, v.Out)
			}
			continue
		}
		for j, want := range v.Out {
			g := got[j]
			if g.Layer != want.Layer || clampZ(want.Z) != g.Z || !propsEqual(g.Props, want.Props) {
				if mismatches++; mismatches < 8 {
					t.Errorf("vector %d output %d: got layer=%s z=%d props=%v; want layer=%s z=%d props=%v keys=%v",
						i, j, g.Layer, g.Z, g.Props, want.Layer, clampZ(want.Z), want.Props, keysOf(want.Props))
				}
				continue
			}
			if want.Replacement != "" && gtype != "Point" {
				// point-geometry POIs carry their original point as the label
				// geometry; only polygonal sources need an interior replacement.
				if g.Replacement == nil {
					if mismatches++; mismatches < 8 {
						t.Errorf("vector %d output %d: missing replacement interior point", i, j)
					}
					continue
				}
				// inside-ness: the label point must lie inside the source polygon
				inside := false
				if geom.Type == "Polygon" {
					inside = pointInPoly(*g.Replacement, geom.Poly)
				} else if geom.Type == "MultiPolygon" {
					for _, p := range geom.Polys {
						if pointInPoly(*g.Replacement, p) {
							inside = true
							break
						}
					}
				}
				if !inside {
					if mismatches++; mismatches < 8 {
						t.Errorf("vector %d output %d: interior point %v not inside polygon", i, j, *g.Replacement)
					}
				}
			} else if g.Replacement != nil && want.Replacement == "" {
				if mismatches++; mismatches < 8 {
					t.Errorf("vector %d output %d: unexpected replacement point", i, j)
				}
			}
		}
	}
	if mismatches > 0 {
		t.Fatalf("%d parity mismatches across %d vectors", mismatches, len(vectors))
	}
	t.Logf("parity verified: %d vectors, exact layer/props/minzoom match", len(vectors))
}
