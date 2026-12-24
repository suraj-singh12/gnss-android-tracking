package core

// The native acceptance workflow opts in to these public-provider probes.
// Keep network observations and native outputs separate from fixture gates.
import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// This live verification budget is independent of dashboard approvals.
const livePairBudget int64 = 1_000_000_000

const copernicusPublic = "https://copernicus-dem-30m.s3.amazonaws.com/"

func liveQualification(t *testing.T, limit int64, timeout time.Duration) (context.Context, *Store, *mapProvider, string, string) {
	t.Helper()
	if os.Getenv("GNSS_ISSUE113_LIVE") == "" {
		t.Skip("live provider qualification is opt-in")
	}
	pack := issue113Pack(t)
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "command.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 27.3389, Lon: 88.6065, RadiusM: 1000, ApprovedBytes: limit})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	return ctx, s, newMapProvider(), pack, id
}

func logLive(t *testing.T, group string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("qualification %s %s", group, data)
}

func liveCoverReader(ctx context.Context, p *mapProvider, address, cache string) (*coverWindowReader, error) {
	client := mapHTTPClient(ctx, p.client)
	client.Timeout = 90 * time.Second
	object, err := identifyCoverObject(ctx, client, address)
	if err != nil {
		return nil, err
	}
	if object.etag == "" {
		return nil, fmt.Errorf("%s has no strong validator", address)
	}
	return &coverWindowReader{ctx: ctx, client: client, object: object, cache: cache, blocks: map[int64]bool{}}, nil
}

func TestPreparationLiveGLO30(t *testing.T) {
	ctx, _, p, pack, _ := liveQualification(t, 96<<20, 3*time.Minute)
	if runtime.GOOS == "linux" {
		client := mapHTTPClient(ctx, p.client)
		for _, relative := range []string{"readme.html", "?list-type=2&max-keys=40&prefix=Copernicus_DSM_COG_10_N27_00_E088_00_DEM/"} {
			resp, err := coverRequest(ctx, client, http.MethodGet, coverObject{address: copernicusPublic + relative}, "")
			if err != nil {
				t.Log(err)
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, 65001))
			resp.Body.Close()
			if readErr != nil || len(data) > 65000 {
				t.Logf("distribution document not admitted: %s %v", relative, readErr)
				continue
			}
			logLive(t, "glo30-distribution", map[string]any{"url": copernicusPublic + relative, "status": resp.StatusCode, "text": string(data)})
		}
	}
	for _, tc := range []struct {
		name, tile string
		lat, lon   float64
	}{
		{"Gangtok", "N27_00_E088_00", 27.3389, 88.6065},
		{"Delhi", "N28_00_E077_00", 28.6139, 77.2090},
		{"Andorra", "N42_00_E001_00", 42.5063, 1.5218},
		{"Dead Sea", "N31_00_E035_00", 31.525, 35.42},
		{"English Channel, west of zero meridian", "N50_00_W001_00", 50.77, -0.001},
		{"English Channel, east of zero meridian", "N50_00_E000_00", 50.77, 0.001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			stem := "Copernicus_DSM_COG_10_" + tc.tile + "_DEM"
			address := copernicusPublic + stem + "/" + stem + ".tif"
			r, err := liveCoverReader(ctx, p, address, dir)
			if err != nil {
				t.Fatal(err)
			}
			var info struct {
				Size         [2]int
				GeoTransform [6]float64
				Bands        []struct {
					Type        string
					Unit        string
					NoDataValue *float64
					Mask        json.RawMessage
				}
				CoordinateSystem struct{ WKT string }
				Metadata         json.RawMessage
			}
			type xyz struct{ X, Y, Z float64 }
			var samples []xyz
			err = r.withSource(func(src string) error {
				b, err := runPackOutput(ctx, pack, "gdalinfo", "-json", "-noct", "-if", "GTiff", src)
				if err != nil {
					return err
				}
				if err := json.Unmarshal(b, &info); err != nil {
					return err
				}
				g := info.GeoTransform
				if info.Size[0] < 4 || info.Size[1] < 4 || g[1] <= 0 || g[5] >= 0 || g[2] != 0 || g[4] != 0 || len(info.Bands) != 1 || info.Bands[0].Type != "Float32" {
					return fmt.Errorf("unexpected GLO-30 geometry or storage: %s", b)
				}
				x := int(math.Floor((tc.lon - g[0]) / g[1]))
				y := int(math.Floor((tc.lat - g[3]) / g[5]))
				if x < 0 || y < 0 || x >= info.Size[0] || y >= info.Size[1] {
					return fmt.Errorf("requested coordinate outside object %s", address)
				}
				x = max(0, min(x-1, info.Size[0]-4))
				y = max(0, min(y-1, info.Size[1]-4))
				western, northern := g[0]+float64(x)*g[1], g[3]+float64(y)*g[5]
				// Use both pixel-index and georeferenced reads. The projected
				// rectangle uses source cell centres, which avoid edge rounding.
				indexed := filepath.Join(dir, "indexed.xyz")
				geographic := filepath.Join(dir, "geographic.xyz")
				if err := runPack(ctx, pack, "gdal_translate", "-if", "GTiff", "-ovr", "NONE", "-of", "XYZ", "-srcwin", fmt.Sprint(x), fmt.Sprint(y), "4", "4", src, indexed); err != nil {
					return err
				}
				if err := runPack(ctx, pack, "gdal_translate", "-if", "GTiff", "-ovr", "NONE", "-of", "XYZ", "-projwin", fmt.Sprint(western+0.1*g[1]), fmt.Sprint(northern+0.1*g[5]), fmt.Sprint(western+3.9*g[1]), fmt.Sprint(northern+3.9*g[5]), src, geographic); err != nil {
					return err
				}
				parse := func(path string) ([]xyz, error) {
					f, err := os.Open(path)
					if err != nil {
						return nil, err
					}
					defer f.Close()
					var values []xyz
					scanner := bufio.NewScanner(f)
					for scanner.Scan() {
						var v xyz
						if _, err := fmt.Sscan(scanner.Text(), &v.X, &v.Y, &v.Z); err != nil {
							return nil, err
						}
						values = append(values, v)
					}
					return values, scanner.Err()
				}
				a, err := parse(indexed)
				if err != nil {
					return err
				}
				b2, err := parse(geographic)
				if err != nil {
					return err
				}
				if len(a) != 16 || len(b2) != 16 {
					return fmt.Errorf("unexpected GLO-30 sample counts %d/%d", len(a), len(b2))
				}
				for i, v := range a {
					if v != b2[i] || math.Abs(v.X-(western+(float64(i%4)+.5)*g[1])) > 1e-9 || math.Abs(v.Y-(northern+(float64(i/4)+.5)*g[5])) > 1e-9 {
						return fmt.Errorf("sample %d disagrees with native coordinates or second read: %v / %v", i, v, b2[i])
					}
				}
				samples = a
				return nil
			})
			logLive(t, "glo30", map[string]any{"case": tc.name, "url": address, "etag": r.object.etag, "size": r.object.size, "range_bytes": r.bytes, "metadata": info, "samples": samples, "platform": runtime.GOOS + "/" + runtime.GOARCH, "outcome": fmt.Sprint(err)})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPreparationLiveWorldCover(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("one full ESA reference is sufficient to verify the shared raster path")
	}
	ctx, s, p, pack, id := liveQualification(t, worldCoverObjectLimit+worldCoverWindowLimit, 5*time.Minute)
	dir := t.TempDir()
	tile := [2]int{27, 87}
	c := worldCoverCache(dir, tile)
	bounds := [4]float64{88.597, 27.330, 88.616, 27.347}
	r, err := liveCoverReader(ctx, p, c.address(), dir)
	if err != nil {
		t.Fatal(err)
	}
	window := filepath.Join(dir, "range.tif")
	if err := r.crop(pack, window, worldCoverEnvelope(bounds), tile); err != nil {
		t.Fatal(err)
	}
	cold, err := s.transferState(id)
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(dir, "reference.tif")
	if err := downloadFullWorldCover(ctx, r.client, r.object, full); err != nil {
		t.Fatal(err)
	}
	both, err := s.transferState(id)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(dir, "full-crop.tif")
	if err := cropWorldCover(ctx, pack, full, local, worldCoverEnvelope(bounds), tile); err != nil {
		t.Fatal(err)
	}
	a, err := hashFile(window)
	if err != nil {
		t.Fatal(err)
	}
	b, err := hashFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if a != b || cold.Received <= 0 || cold.Received >= r.object.size || both.Received-cold.Received != r.object.size {
		t.Fatalf("window %s full %s, ranged bytes %d full body bytes %d of %d", a, b, cold.Received, both.Received-cold.Received, r.object.size)
	}
	path := filepath.Join(dir, "classes.bin")
	if err := runPack(ctx, pack, "gdal_translate", "-of", "ENVI", "-ot", "Byte", window, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	classes := map[int]int{}
	for _, v := range data {
		if _, ok := worldCoverSoft[int(v)]; !ok && v != 0 {
			t.Fatalf("unexpected ESA class %d", v)
		}
		classes[int(v)]++
	}
	metadata, err := runPackOutput(ctx, pack, "gdalinfo", "-json", "-nomd", "-noct", full)
	if err != nil {
		t.Fatal(err)
	}
	cropInfo, err := runPackOutput(ctx, pack, "gdalinfo", "-json", "-nomd", "-noct", window)
	if err != nil {
		t.Fatal(err)
	}
	products := []string{}
	for i, in := range []string{window, local} {
		work := filepath.Join(dir, fmt.Sprint(i))
		if err := os.Mkdir(work, 0700); err != nil {
			t.Fatal(err)
		}
		prod, err := landcoverProduct(ctx, pack, work, []string{in}, bounds, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		products = append(products, prod.setHash)
	}
	if products[0] != products[1] {
		t.Fatalf("ranged and full raster tiles differ: %v", products)
	}
	warmPath := filepath.Join(dir, "warm.tif")
	cached := coverWindowReader{ctx: ctx, object: r.object, cache: dir, blocks: map[int64]bool{}}
	if err := cached.crop(pack, warmPath, worldCoverEnvelope(bounds), tile); err != nil {
		t.Fatal(err)
	}
	warmHash, err := hashFile(warmPath)
	if err != nil || warmHash != a {
		t.Fatal("offline range cache differs from source window", err)
	}
	fullHash, err := hashFile(full)
	if err != nil {
		t.Fatal(err)
	}
	logLive(t, "worldcover", map[string]any{"url": c.address(), "etag": r.object.etag, "full_bytes": r.object.size, "cold_body_bytes": cold.Received, "cached_body_bytes": 0, "window_sha256": a, "full_sha256": fullHash, "tiles_sha256": products[0], "pixel_counts": classes, "bounds": bounds, "source_metadata": json.RawMessage(metadata), "window_metadata": json.RawMessage(cropInfo)})
}

func TestPreparationLiveRegions(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("one live OSM qualification run is sufficient")
	}
	ctx, s, p, pack, id := liveQualification(t, 168<<20, 8*time.Minute)
	catalog, err := loadRegionCatalog(ctx, p, s.path+".map-cache", p.catalog)
	if err != nil {
		t.Fatal(err)
	}
	var listing struct{ Features []regionFeature }
	if err := json.Unmarshal(catalog, &listing); err != nil {
		t.Fatal(err)
	}
	client := mapHTTPClient(ctx, p.client)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 2 {
			return http.ErrUseLastResponse
		}
		if _, err := regionalRedirect(via[len(via)-1].URL.String(), req.URL.String()); err != nil {
			return err
		}
		return nil
	}
	var usedPair bool
	for _, group := range []struct {
		label  string
		a, b   string
		centre [2]float64
	}{
		{"Guyana–Suriname", "guyana", "suriname", [2]float64{-57.146, 5.907}},
		{"Suriname–French Guiana", "suriname", "guyane", [2]float64{-54.041, 5.498}},
		{"Rwanda–Burundi", "rwanda", "burundi", [2]float64{30.316, -2.35}},
		{"Djibouti–Somalia", "djibouti", "somalia", [2]float64{43.251, 11.461}},
		{"Andorra–Catalonia", "andorra", "cataluna", [2]float64{1.448, 42.429}},
	} {
		t.Run(group.label, func(t *testing.T) {
			var pair []preparedRegion
			for _, id := range []string{group.a, group.b} {
				var f regionFeature
				for _, item := range listing.Features {
					if strings.EqualFold(item.Properties.ID, id) || strings.HasSuffix(strings.ToLower(item.Properties.ID), "/"+id) {
						f = item
						break
					}
				}
				address := f.Properties.URLs["pbf"]
				if _, ok := preparationRegionAddress(address, p.catalog); !ok {
					t.Logf("catalogue has no approved PBF for %s", id)
					continue
				}
				info := map[string]any{"id": f.Properties.ID, "url": address, "header_bytes_limit": 65536}
				// Inspect a publisher header before spending allowance on full
				// extracts. Range refusal is recorded without reading its body.
				resp, err := coverRequest(ctx, client, http.MethodGet, coverObject{address: address}, "bytes=0-65535")
				if err != nil {
					info["error"] = err.Error()
					logLive(t, "geofabrik-header", info)
					continue
				}
				var start, end, size int64
				_, scanErr := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &size)
				info["status"], info["url"], info["size"] = resp.StatusCode, resp.Request.URL.String(), size
				if resp.StatusCode != 206 || scanErr != nil || start != 0 || end >= 65536 || resp.ContentLength != end+1 || end >= size {
					resp.Body.Close()
					info["error"] = "publisher did not return an initial bounded PBF range"
					logLive(t, "geofabrik-header", info)
					continue
				}
				data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
				resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "header.osm.pbf")
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				header, err := readPBFHeader(path)
				if err != nil {
					info["error"] = err.Error()
					logLive(t, "geofabrik-header", info)
					continue
				}
				info["base"], info["sequence"], info["timestamp"] = header.GetOsmosisReplicationBaseUrl(), header.GetOsmosisReplicationSequenceNumber(), header.GetOsmosisReplicationTimestamp()
				logLive(t, "geofabrik-header", info)
				pair = append(pair, preparedRegion{feature: f, address: address, bytes: size, file: path})
			}
			if len(pair) != 2 {
				return
			}
			const spread = .008
			b := [4]float64{group.centre[0] - spread, group.centre[1] - spread, group.centre[0] + spread, group.centre[1] + spread}
			_, snapshotErr := checkRegionalSnapshot(pair)
			logLive(t, "geofabrik-pair", map[string]any{"case": group.label, "bounds": b, "within_pair_bytes": pair[0].bytes+pair[1].bytes <= livePairBudget, "snapshot": fmt.Sprint(snapshotErr), "union_covers_halo": footprintsCoverPair(pair[0].feature.Geometry, pair[1].feature.Geometry, regionalEnvelope(b))})
			if usedPair || snapshotErr != nil || pair[0].bytes+pair[1].bytes > livePairBudget || !footprintsCoverPair(pair[0].feature.Geometry, pair[1].feature.Geometry, regionalEnvelope(b)) {
				return
			}
			selected, err := s.planPreparationRegions(ctx, p, b)
			if err != nil {
				t.Logf("production planner: %v", err)
				return
			}
			if len(selected) != 2 {
				t.Logf("production planner chose one coherent extract")
				return
			}
			for _, r := range selected {
				if r.address != pair[0].address && r.address != pair[1].address {
					t.Logf("production planner selected a pair outside the header audit")
					return
				}
			}
			qualifyLiveRegionProduct(t, ctx, s, p, pack, id, selected, b, livePairBudget, "geofabrik-paired-boundary")
			usedPair = true
		})
	}
	if usedPair {
		return
	}
	// This is a separate real bordered area with a publisher-supplied single
	// extract. It establishes the bounded alternative without merging streams.
	bounds := [4]float64{-15.630, 13.560, -15.583, 13.615}
	regions, err := s.planPreparationRegions(ctx, p, bounds)
	if err != nil {
		t.Fatal(err)
	}
	if len(regions) != 1 || regions[0].bytes <= 0 || regions[0].bytes > 160<<20 {
		t.Fatalf("coherent boundary alternative exceeds qualification allowance or is unknown: %v", regions)
	}
	qualifyLiveRegionProduct(t, ctx, s, p, pack, id, regions, bounds, 160<<20, "geofabrik-single-boundary")
}

func qualifyLiveRegionProduct(t *testing.T, ctx context.Context, s *Store, p *mapProvider, pack, id string, regions []preparedRegion, bounds [4]float64, limit int64, group string) {
	t.Helper()
	job := &prepJob{state: prepJobState{ID: id}}
	var entries []pbfCacheEntry
	var available [2][4]float64
	for i, r := range regions {
		entry, err := s.acquirePreparationRegion(ctx, p, job, r, limit)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
		regions[i].cached = &entry
		limit -= entry.Bytes
		material, err := pbfHeader(regions[i].sourcePath())
		if err != nil {
			t.Fatal(err)
		}
		available[i] = material.Bounds
	}
	work := t.TempDir()
	if len(regions) == 2 {
		if !footprintsCoverAvailablePair(regions[0].feature.Geometry, regions[1].feature.Geometry, regionalEnvelope(bounds), available) {
			t.Fatal("pair PBF bounds leave a gap in the requested envelope")
		}
		if err := prepareRegionalPair(ctx, pack, regions, bounds, work, func(string) {}); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := osmiumToGeoJSONSeq(ctx, pack, regions[0].sourcePath(), bounds, work, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(work, "all.geojsonseq"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"highway"`)) {
		t.Fatal("boundary geometry contains no road")
	}
	bands, err := classifyBands(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	mvt, err := tileVector(ctx, pack, work, bands, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	product, err := ingestVectorDir(mvt)
	if err != nil {
		t.Fatal(err)
	}
	logLive(t, group, map[string]any{"bounds": bounds, "sources": entries, "tiles": len(product.tiles), "tiles_sha256": product.setHash, "bands": bands})
}
