package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"unicode/utf8"

	pb "github.com/qedus/osmpbf/OSMPBF"
)

// The native area crop keeps one dense bitmap per object class over the whole
// OpenStreetMap ID space. With present-day node IDs that is 1.2–3.3 GB of
// resident memory for any regional archive, however small the requested area,
// which is at or above the preparation memory budget. This streaming crop
// keeps only the identifiers that belong to the request, so its memory follows
// the requested area and stays far inside the budget.

const maxClipIDs = 16 << 20 // 128 MiB of identifiers across all sets

var (
	errClipUnsupported = errors.New("regional source is not a sorted snapshot the streaming crop supports")
	errClipBudget      = errors.New("requested area holds more geographical objects than the bounded crop supports")
)

type clipSets struct {
	inside, need   []int64 // nodes inside the box; nodes completing kept ways
	ways, extra    []int64 // ways touching the box; multipolygon member ways
	relations      []int64
	parents        map[int64][]int64 // relation -> relations that list it as a member
	total          int
	needSorted     bool
	relationsFinal bool
}

func (c *clipSets) add(set *[]int64, id int64) error {
	if c.total++; c.total > maxClipIDs {
		return errClipBudget
	}
	*set = append(*set, id)
	return nil
}

func hasID(set []int64, id int64) bool {
	_, ok := slices.BinarySearch(set, id)
	return ok
}

func sortIDs(set []int64) []int64 {
	slices.Sort(set)
	return slices.Compact(set)
}

type clipOrder struct {
	kind int
	id   int64
}

// advance enforces the node, way, relation order with ascending identifiers
// that every pass relies on.
func (o *clipOrder) advance(kind int, id int64) error {
	if kind < o.kind || (kind == o.kind && id <= o.id) || id <= 0 {
		return errClipUnsupported
	}
	o.kind, o.id = kind, id
	return nil
}

type clipNode struct {
	id       int64
	lon, lat int64 // nanodegrees
	version  int32
	visible  bool
	tags     []uint32 // alternating key and value string indexes
}

// clipVersion returns 0 for absent metadata; the schema default is -1.
func clipVersion(info *pb.Info) int32 {
	if info == nil || info.Version == nil {
		return 0
	}
	return info.GetVersion()
}

func clipNodes(p *pb.PrimitiveBlock, g *pb.PrimitiveGroup, visit func(clipNode) error) error {
	gran, lonOff, latOff := int64(p.GetGranularity()), p.GetLonOffset(), p.GetLatOffset()
	for _, n := range g.Nodes {
		node := clipNode{id: n.GetId(), lon: lonOff + gran*n.GetLon(), lat: latOff + gran*n.GetLat(), version: clipVersion(n.GetInfo()), visible: n.GetInfo() == nil || n.GetInfo().Visible == nil || n.GetInfo().GetVisible()}
		if len(n.Keys) != len(n.Vals) {
			return errors.New("invalid PBF node tags")
		}
		for i := range n.Keys {
			node.tags = append(node.tags, n.Keys[i], n.Vals[i])
		}
		if err := visit(node); err != nil {
			return err
		}
	}
	d := g.Dense
	if d == nil {
		return nil
	}
	if len(d.Lat) != len(d.Id) || len(d.Lon) != len(d.Id) {
		return errors.New("invalid PBF dense nodes")
	}
	info := d.Denseinfo
	if info != nil && ((len(info.Version) != 0 && len(info.Version) != len(d.Id)) || (len(info.Visible) != 0 && len(info.Visible) != len(d.Id))) {
		return errors.New("invalid PBF dense node metadata")
	}
	var id, lat, lon int64
	kv := 0
	for i := range d.Id {
		id += d.Id[i]
		lat += d.Lat[i]
		lon += d.Lon[i]
		node := clipNode{id: id, lon: lonOff + gran*lon, lat: latOff + gran*lat, visible: true}
		if info != nil && len(info.Version) != 0 {
			node.version = info.Version[i]
		}
		if info != nil && len(info.Visible) != 0 {
			node.visible = info.Visible[i]
		}
		if len(d.KeysVals) != 0 {
			start := kv
			for kv < len(d.KeysVals) && d.KeysVals[kv] != 0 {
				kv += 2
			}
			if kv > len(d.KeysVals) {
				return errors.New("invalid PBF dense node tags")
			}
			for _, v := range d.KeysVals[start:kv] {
				node.tags = append(node.tags, uint32(v))
			}
			kv++
		}
		if err := visit(node); err != nil {
			return err
		}
	}
	return nil
}

func (c *clipSets) keepsNode(id int64) bool { return hasID(c.inside, id) || hasID(c.need, id) }
func (c *clipSets) keepsWay(id int64) bool  { return hasID(c.ways, id) || hasID(c.extra, id) }

// collect is the first pass: it selects nodes inside the box, every way with
// such a node, and every relation with a selected node or way member. Member
// ways of selected multipolygon relations are queued so their areas stay whole.
func (c *clipSets) collect(ctx context.Context, path string, box [4]float64) error {
	west, south, east, north := int64(box[0]*1e9), int64(box[1]*1e9), int64(box[2]*1e9), int64(box[3]*1e9)
	var order clipOrder
	c.parents = map[int64][]int64{}
	return scanPBF(ctx, path, func(p *pb.PrimitiveBlock) error {
		for _, g := range p.Primitivegroup {
			if err := clipNodes(p, g, func(n clipNode) error {
				if err := order.advance(1, n.id); err != nil {
					return err
				}
				if n.lon >= west && n.lon <= east && n.lat >= south && n.lat <= north {
					return c.add(&c.inside, n.id)
				}
				return nil
			}); err != nil {
				return err
			}
			for _, w := range g.Ways {
				if err := order.advance(2, w.GetId()); err != nil {
					return err
				}
				var ref int64
				touches := false
				for _, d := range w.Refs {
					if ref += d; hasID(c.inside, ref) {
						touches = true
						break
					}
				}
				if !touches {
					continue
				}
				if err := c.add(&c.ways, w.GetId()); err != nil {
					return err
				}
				ref = 0
				for _, d := range w.Refs {
					if ref += d; !hasID(c.inside, ref) {
						if err := c.add(&c.need, ref); err != nil {
							return err
						}
					}
				}
			}
			for _, r := range g.Relations {
				if err := order.advance(3, r.GetId()); err != nil {
					return err
				}
				if len(r.Types) != len(r.Memids) || len(r.RolesSid) != len(r.Memids) || len(r.Keys) != len(r.Vals) {
					return errors.New("invalid PBF relation")
				}
				var member int64
				selected := false
				for i, d := range r.Memids {
					member += d
					switch r.Types[i] {
					case pb.Relation_NODE:
						selected = selected || hasID(c.inside, member)
					case pb.Relation_WAY:
						selected = selected || hasID(c.ways, member)
					case pb.Relation_RELATION:
						if c.total++; c.total > maxClipIDs {
							return errClipBudget
						}
						c.parents[member] = append(c.parents[member], r.GetId())
					}
				}
				if !selected {
					continue
				}
				if err := c.add(&c.relations, r.GetId()); err != nil {
					return err
				}
				multipolygon := false
				for i, k := range r.Keys {
					if int(k) < len(p.Stringtable.S) && int(r.Vals[i]) < len(p.Stringtable.S) && string(p.Stringtable.S[k]) == "type" && string(p.Stringtable.S[r.Vals[i]]) == "multipolygon" {
						multipolygon = true
					}
				}
				if !multipolygon {
					continue
				}
				member = 0
				for i, d := range r.Memids {
					if member += d; r.Types[i] == pb.Relation_WAY && !hasID(c.ways, member) {
						if err := c.add(&c.extra, member); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	})
}

// finish adds parent relations of selected relations and, in a second pass,
// the nodes of queued multipolygon member ways.
func (c *clipSets) finish(ctx context.Context, path string) error {
	pending := slices.Clone(c.relations)
	seen := map[int64]bool{}
	for _, id := range c.relations {
		seen[id] = true
	}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, parent := range c.parents[id] {
			if !seen[parent] {
				seen[parent] = true
				if err := c.add(&c.relations, parent); err != nil {
					return err
				}
				pending = append(pending, parent)
			}
		}
	}
	c.parents = nil
	c.relations = sortIDs(c.relations)
	c.extra = sortIDs(c.extra)
	if len(c.extra) > 0 {
		if err := scanPBF(ctx, path, func(p *pb.PrimitiveBlock) error {
			for _, g := range p.Primitivegroup {
				for _, w := range g.Ways {
					if !hasID(c.extra, w.GetId()) {
						continue
					}
					var ref int64
					for _, d := range w.Refs {
						if ref += d; !hasID(c.inside, ref) {
							if err := c.add(&c.need, ref); err != nil {
								return err
							}
						}
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	c.need = sortIDs(c.need)
	return nil
}

type oplWriter struct {
	w     *bufio.Writer
	limit int64
	n     int64
	buf   []byte
}

func (o *oplWriter) flushLine() error {
	o.buf = append(o.buf, '\n')
	if o.n += int64(len(o.buf)); o.n > o.limit {
		return errRegionalOPLBudget
	}
	_, err := o.w.Write(o.buf)
	o.buf = o.buf[:0]
	return err
}

// oplText appends a string in the escaped form osmium reads and writes.
func oplText(dst []byte, s string) []byte {
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && size <= 1 {
			r = '\uFFFD'
			size = max(size, 1)
		}
		s = s[size:]
		if (r >= 0x21 && r <= 0x24) || (r >= 0x26 && r <= 0x2b) || (r >= 0x2d && r <= 0x3c) || (r >= 0x3e && r <= 0x3f) || (r >= 0x41 && r <= 0x7e) || (r >= 0xa1 && r <= 0xac) || (r >= 0xae && r <= 0x05ff) {
			dst = utf8.AppendRune(dst, r)
			continue
		}
		dst = append(dst, '%')
		dst = strconv.AppendInt(dst, int64(r), 16)
		dst = append(dst, '%')
	}
	return dst
}

func oplCoordinate(dst []byte, nano int64) []byte {
	v := nano / 100 // 1e-7 degrees, the resolution of the published data
	if v < 0 {
		dst = append(dst, '-')
		v = -v
	}
	dst = strconv.AppendInt(dst, v/1e7, 10)
	if frac := v % 1e7; frac != 0 {
		digits := strconv.AppendInt(nil, frac+1e7, 10)[1:]
		for digits[len(digits)-1] == '0' {
			digits = digits[:len(digits)-1]
		}
		dst = append(append(dst, '.'), digits...)
	}
	return dst
}

func (o *oplWriter) head(kind byte, id int64, version int32, visible bool) {
	o.buf = append(o.buf, kind)
	o.buf = strconv.AppendInt(o.buf, id, 10)
	o.buf = append(o.buf, " v"...)
	o.buf = strconv.AppendInt(o.buf, int64(version), 10)
	if visible {
		o.buf = append(o.buf, " dV"...)
	} else {
		o.buf = append(o.buf, " dD"...)
	}
}

func (o *oplWriter) tags(table []string, pairs []uint32) error {
	o.buf = append(o.buf, " T"...)
	for i := 0; i+1 < len(pairs); i += 2 {
		if int(pairs[i]) >= len(table) || int(pairs[i+1]) >= len(table) {
			return errors.New("invalid PBF string reference")
		}
		if i > 0 {
			o.buf = append(o.buf, ',')
		}
		o.buf = oplText(o.buf, table[pairs[i]])
		o.buf = append(o.buf, '=')
		o.buf = oplText(o.buf, table[pairs[i+1]])
	}
	return nil
}

// clipRegionalPBF writes every object of a sorted regional snapshot that the
// box needs as OPL: nodes inside it, ways with such a node complete with all
// their nodes, relations referring to either, and whole multipolygon members.
// This is the selection of osmium's "smart" strategy.
func clipRegionalPBF(ctx context.Context, path string, box [4]float64, out string, limit int64) error {
	var c clipSets
	if err := c.collect(ctx, path, box); err != nil {
		return err
	}
	if err := c.finish(ctx, path); err != nil {
		return err
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	o := &oplWriter{w: bufio.NewWriterSize(f, 1<<20), limit: limit}
	err = scanPBF(ctx, path, func(p *pb.PrimitiveBlock) error {
		table := p.Stringtable.S
		for _, g := range p.Primitivegroup {
			if err := clipNodes(p, g, func(n clipNode) error {
				if !c.keepsNode(n.id) {
					return nil
				}
				o.head('n', n.id, n.version, n.visible)
				if err := o.tags(table, n.tags); err != nil {
					return err
				}
				o.buf = append(o.buf, " x"...)
				o.buf = oplCoordinate(o.buf, n.lon)
				o.buf = append(o.buf, " y"...)
				o.buf = oplCoordinate(o.buf, n.lat)
				return o.flushLine()
			}); err != nil {
				return err
			}
			for _, w := range g.Ways {
				if !c.keepsWay(w.GetId()) {
					continue
				}
				if len(w.Keys) != len(w.Vals) {
					return errors.New("invalid PBF way tags")
				}
				visible := w.GetInfo() == nil || w.GetInfo().Visible == nil || w.GetInfo().GetVisible()
				o.head('w', w.GetId(), clipVersion(w.GetInfo()), visible)
				pairs := make([]uint32, 0, 2*len(w.Keys))
				for i := range w.Keys {
					pairs = append(pairs, w.Keys[i], w.Vals[i])
				}
				if err := o.tags(table, pairs); err != nil {
					return err
				}
				o.buf = append(o.buf, " N"...)
				var ref int64
				for i, d := range w.Refs {
					ref += d
					if i > 0 {
						o.buf = append(o.buf, ',')
					}
					o.buf = append(o.buf, 'n')
					o.buf = strconv.AppendInt(o.buf, ref, 10)
				}
				if err := o.flushLine(); err != nil {
					return err
				}
			}
			for _, r := range g.Relations {
				if !hasID(c.relations, r.GetId()) {
					continue
				}
				visible := r.GetInfo() == nil || r.GetInfo().Visible == nil || r.GetInfo().GetVisible()
				o.head('r', r.GetId(), clipVersion(r.GetInfo()), visible)
				pairs := make([]uint32, 0, 2*len(r.Keys))
				for i := range r.Keys {
					pairs = append(pairs, r.Keys[i], r.Vals[i])
				}
				if err := o.tags(table, pairs); err != nil {
					return err
				}
				o.buf = append(o.buf, " M"...)
				var member int64
				for i, d := range r.Memids {
					member += d
					if i > 0 {
						o.buf = append(o.buf, ',')
					}
					role := r.RolesSid[i]
					if int(role) >= len(table) || role < 0 || r.Types[i] < 0 || r.Types[i] > pb.Relation_RELATION {
						return errors.New("invalid PBF string reference")
					}
					o.buf = append(o.buf, "nwr"[r.Types[i]])
					o.buf = strconv.AppendInt(o.buf, member, 10)
					o.buf = append(o.buf, '@')
					o.buf = oplText(o.buf, table[role])
				}
				if err := o.flushLine(); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		err = o.w.Flush()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// renumberOPL rewrites a sorted crop with small consecutive identifiers. The
// native tools size their working memory by the largest identifier they see,
// so the published 64-bit identifiers cost them gigabytes even for a village.
// Prepared products never carry OpenStreetMap identifiers; order, references
// and content are unchanged. Members that the crop does not contain receive
// fresh identifiers above the renumbered range and stay absent.
func renumberOPL(ctx context.Context, in, out string) error {
	src, err := os.Open(in)
	if err != nil {
		return err
	}
	defer src.Close()
	scanner := func() *bufio.Scanner {
		s := bufio.NewScanner(src)
		s.Buffer(make([]byte, 1<<16), 16<<20)
		return s
	}
	parse := func(field []byte) (int, int64, int, bool) {
		kind := bytes.IndexByte([]byte("nwr"), field[0])
		end := 1
		for end < len(field) && field[end] >= '0' && field[end] <= '9' {
			end++
		}
		id, err := strconv.ParseInt(string(field[1:end]), 10, 64)
		return kind, id, end, kind >= 0 && err == nil
	}
	var ids [3][]int64
	scan := scanner()
	for line := 0; scan.Scan(); line++ {
		if line&0xfff == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		row := scan.Bytes()
		if len(row) < 2 {
			return errClipUnsupported
		}
		kind, id, _, ok := parse(row)
		if !ok || (len(ids[kind]) > 0 && ids[kind][len(ids[kind])-1] >= id) {
			return errClipUnsupported
		}
		ids[kind] = append(ids[kind], id)
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	absent := [3]map[int64]int64{{}, {}, {}}
	renumber := func(kind int, id int64) int64 {
		if i, ok := slices.BinarySearch(ids[kind], id); ok {
			return int64(i + 1)
		}
		n, ok := absent[kind][id]
		if !ok {
			n = int64(len(ids[kind]) + len(absent[kind]) + 1)
			absent[kind][id] = n
		}
		return n
	}
	dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(dst, 1<<20)
	fail := func(err error) error {
		dst.Close()
		return err
	}
	scan = scanner()
	var buf []byte
	for line := 0; scan.Scan(); line++ {
		if line&0xfff == 0 && ctx.Err() != nil {
			return fail(ctx.Err())
		}
		buf = buf[:0]
		for i, field := range bytes.Split(scan.Bytes(), []byte{' '}) {
			if i > 0 {
				buf = append(buf, ' ')
			}
			switch {
			case i == 0:
				kind, id, end, _ := parse(field)
				buf = append(buf, field[0])
				buf = strconv.AppendInt(buf, renumber(kind, id), 10)
				buf = append(buf, field[end:]...)
			case len(field) > 1 && (field[0] == 'N' || field[0] == 'M'):
				buf = append(buf, field[0])
				for j, member := range bytes.Split(field[1:], []byte{','}) {
					if j > 0 {
						buf = append(buf, ',')
					}
					if len(member) < 2 {
						return fail(errClipUnsupported)
					}
					kind, id, end, ok := parse(member)
					if !ok {
						return fail(errClipUnsupported)
					}
					buf = append(buf, member[0])
					buf = strconv.AppendInt(buf, renumber(kind, id), 10)
					buf = append(buf, member[end:]...)
				}
			default:
				buf = append(buf, field...)
			}
		}
		buf = append(buf, '\n')
		if _, err := w.Write(buf); err != nil {
			return fail(err)
		}
	}
	if err := scan.Err(); err != nil {
		return fail(err)
	}
	if err := w.Flush(); err != nil {
		return fail(err)
	}
	return dst.Close()
}
