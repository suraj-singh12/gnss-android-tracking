"""Independently decode only the public TIFF tiles needed for issue 113."""

import hashlib
import io
import json
import math
import os
from pathlib import Path
import re
import sys
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET

import tifffile
from pypdf import PdfReader


PUBLISHER = "https://copernicus-dem-30m.s3.amazonaws.com/"
BLOCK = 256 * 1024
LIMIT = 24 * 1024 * 1024
remaining = LIMIT


class SameOrigin(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ValueError(f"unexpected publisher redirect for {req.full_url}")


client = urllib.request.build_opener(SameOrigin())


def request(url, method, headers=None):
    if not url.startswith(PUBLISHER):
        raise ValueError("unexpected GLO-30 origin")
    return client.open(urllib.request.Request(url, method=method, headers=headers or {}), timeout=25)


def read_body(response, limit):
    global remaining
    if limit > remaining:
        raise ValueError("GLO-30 qualification exceeded its body-byte allowance")
    data = response.read(limit)
    remaining -= len(data)
    return data


class RangeFile(io.RawIOBase):
    def __init__(self, url, expected_etag=None):
        super().__init__()
        self.url = url
        self.name = url.rsplit("/", 1)[-1]
        self.position = 0
        self.cache = {}
        self.received = 0
        with request(url, "HEAD") as res:
            self.size = int(res.headers["Content-Length"])
            self.etag = res.headers["ETag"]
        if not (0 < self.size <= 300 << 20) or re.fullmatch(r'"[^"\r\n]+"', self.etag or "") is None:
            raise ValueError(f"unsupported object identity for {url}")
        if expected_etag and self.etag != expected_etag:
            raise ValueError(f"object changed since native qualification: {url}")

    def readable(self):
        return True

    def seekable(self):
        return True

    def tell(self):
        return self.position

    def seek(self, offset, whence=io.SEEK_SET):
        self.position = {io.SEEK_SET: 0, io.SEEK_CUR: self.position, io.SEEK_END: self.size}[whence] + offset
        if self.position < 0:
            raise ValueError("negative TIFF seek")
        return self.position

    def read(self, size=-1):
        end = min(self.size, self.position + size) if size >= 0 else self.size
        if end - self.position > 4 * 1024 * 1024:
            raise ValueError("unbounded TIFF read")
        data = bytearray()
        while self.position < end:
            begin = self.position // BLOCK * BLOCK
            if begin not in self.cache:
                last = min(self.size, begin + BLOCK) - 1
                length = last - begin + 1
                headers = {"Range": f"bytes={begin}-{last}", "If-Match": self.etag, "Accept-Encoding": "identity"}
                with request(self.url, "GET", headers) as res:
                    if (res.status != 206 or res.headers.get("ETag") != self.etag
                            or res.headers.get("Content-Range") != f"bytes {begin}-{last}/{self.size}"
                            or int(res.headers.get("Content-Length", 0)) != length):
                        raise ValueError("GLO-30 publisher did not return the identified byte range")
                    block = read_body(res, length)
                if len(block) != length:
                    raise ValueError("incomplete TIFF range")
                self.received += length
                self.cache[begin] = block
            offset = self.position - begin
            chunk = self.cache[begin][offset:offset + end - self.position]
            data.extend(chunk)
            self.position += len(chunk)
        return bytes(data)

    def readinto(self, target):
        data = self.read(len(target))
        target[:len(data)] = data
        return len(data)


class Raster:
    def __init__(self, source, page):
        self.source, self.page = source, page
        i, j, _, x, y, _ = page.tags[33922].value
        self.dx, self.dy, _ = page.tags[33550].value
        keys = page.tags[34735].value
        raster_type = next(keys[k + 3] for k in range(4, len(keys), 4) if keys[k] == 1025)
        if raster_type not in (1, 2):
            raise ValueError("unknown GeoTIFF raster type")
        shift = 0.5 if raster_type == 1 else 0
        self.x, self.y = x + (shift - i) * self.dx, y - (shift - j) * self.dy
        self.segments = {}

    def sample(self, col, row):
        p = self.page
        if not (0 <= col < p.imagewidth and 0 <= row < p.imagelength):
            raise ValueError(f"sample outside {self.source.name}")
        if not p.is_tiled or p.samplesperpixel != 1:
            raise ValueError("unexpected TIFF segment layout")
        tile_count_x = (p.imagewidth + p.tilewidth - 1) // p.tilewidth
        index = row // p.tilelength * tile_count_x + col // p.tilewidth
        if index not in self.segments:
            self.source.seek(p.dataoffsets[index])
            segment, _, _ = p.decode(self.source.read(p.databytecounts[index]), index, jpegtables=p.jpegtables)
            if segment is None:
                raise ValueError("unallocated TIFF tile")
            self.segments[index] = segment
        return self.segments[index][0, row % p.tilelength, col % p.tilewidth, 0].item()

    def coordinate(self, lon, lat):
        return round((lon - self.x) / self.dx), round((self.y - lat) / self.dy)

    def centre(self, col, row):
        return self.x + col * self.dx, self.y - row * self.dy


def emit(group, evidence):
    print(f"independent {group} {json.dumps(evidence, ensure_ascii=True)}", flush=True)


def compare(reference):
    with RangeFile(reference["url"], reference["etag"]) as source, tifffile.TiffFile(source) as tif:
        r = Raster(source, tif.pages[0])
        if [r.page.imagewidth, r.page.imagelength] != reference["dimensions"] or source.size != reference["size"]:
            raise ValueError("source geometry changed")
        for lon, lat, expected in reference["samples"]:
            col, row = r.coordinate(lon, lat)
            x, y = r.centre(col, row)
            if abs(lon - x) > 1e-10 or abs(lat - y) > 1e-10 or r.sample(col, row) != expected:
                raise ValueError(f"independent TIFF decode differs at {lon},{lat}")
        evidence = {"name": reference["name"], "etag": source.etag, "matches": len(reference["samples"]),
                    "nodata_tag": 42113 in r.page.tags, "bytes": source.received}
        if "meridian" in reference["name"]:
            west = "west" in reference["name"]
            col, row = (r.page.imagewidth - 1 if west else 0), r.coordinate(0, 50.77)[1]
            evidence["last_west_or_first_east_sample"] = [*r.centre(col, row), r.sample(col, row)]
        emit("numeric", evidence)
        return evidence.get("last_west_or_first_east_sample"), r.dx


def inspect_mask(reference, mask):
    stem = reference["url"].rsplit("/", 1)[-1]
    url = reference["url"].rsplit("/", 1)[0] + "/AUXFILES/" + stem.replace("_DEM.tif", f"_{mask}.tif")
    with RangeFile(url) as source, tifffile.TiffFile(source) as tif:
        r = Raster(source, tif.pages[0])
        values = []
        for lon, lat, _ in reference["samples"]:
            col, row = r.coordinate(lon, lat)
            x, y = r.centre(col, row)
            if abs(lon - x) > 1e-10 or abs(lat - y) > 1e-10:
                raise ValueError(f"mask {mask} differs from DEM grid")
            values.append(r.sample(col, row))
        nodata = r.page.tags.get(42113)
        emit("mask", {"case": reference["name"], "mask": mask, "url": url, "etag": source.etag,
                       "nodata_tag": nodata.value if nodata is not None else None,
                       "values": sorted(set(values)), "bytes": source.received})


def read_document(url, cap):
    with request(url, "GET") as res:
        size = int(res.headers["Content-Length"])
        if size > cap:
            raise ValueError(f"publisher document exceeds the qualification limit: {url}")
        data = read_body(res, size)
        if len(data) != size:
            raise ValueError(f"incomplete publisher document: {url}")
        return data


def inspect_provenance(reference):
    prefix = reference["url"].rsplit("/", 1)[0]
    stem = reference["url"].rsplit("/", 1)[-1].replace("_COG_", "_").removesuffix("_DEM.tif")
    url = f"{prefix}/{stem}.xml"
    data = read_document(url, 256 * 1024)
    strings = [el.text.strip() for el in ET.fromstring(data).iter() if el.text and el.text.strip()]
    selected = [s[:800] for s in strings if re.search(r"EGM|3855|EPSG|2021|201[0-9]|[Ll]icen[cs]|Airbus|DLR|meter|metre", s)]
    emit("metadata", {"url": url, "sha256": hashlib.sha256(data).hexdigest(), "selected_fields": selected[:45]})
    url = f"{prefix}/INFO/eula_F.pdf"
    license_pdf = read_document(url, 1024 * 1024)
    content = "\n".join(page.extract_text() for page in PdfReader(io.BytesIO(license_pdf)).pages)
    matches = [line.strip() for line in content.splitlines() if re.search(r"DLR|Airbus|rights reserved|[Aa]ttribution|[Cc]opyright", line)]
    emit("license", {"url": url, "sha256": hashlib.sha256(license_pdf).hexdigest(), "excerpt": matches[:30]})


def main():
    doc = json.loads(Path(sys.argv[1]).read_text())
    references = doc["records"]
    results = [compare(r) for r in references]
    west, delta = results[-2]
    east, _ = results[-1]
    if not math.isclose(west[0] + delta, east[0], abs_tol=1e-10) or abs(west[1] - east[1]) > 1e-10 or west[2] != east[2]:
        raise ValueError("unexpected edge along the sampled Greenwich meridian")
    emit("seam", {"west": west, "east": east, "step_degrees": delta})
    for mask in ("EDM", "FLM", "HEM", "WBM"):
        inspect_mask(references[0], mask)
    inspect_mask(references[-1], "WBM")
    absent = "Copernicus_DSM_COG_10_N00_00_W030_00_DEM"
    url = f"{PUBLISHER}{absent}/{absent}.tif"
    try:
        with request(url, "HEAD"):
            raise ValueError("expected an omitted open-ocean tile")
    except urllib.error.HTTPError as error:
        if error.code != 404:
            raise
        emit("missing", {"url": url, "status": error.code, "height": None})
    inspect_provenance(references[0])
    emit("result", {"native_reference_revision": doc["revision"], "revision": os.getenv("SOURCE_REVISION"),
                    "tifffile": tifffile.__version__, "body_bytes": LIMIT - remaining})


if __name__ == "__main__":
    main()
