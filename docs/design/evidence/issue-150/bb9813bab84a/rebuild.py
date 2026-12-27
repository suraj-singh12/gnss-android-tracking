"""Recreate the original, self-contained HTML without network access or extra packages."""
from pathlib import Path
import json, hashlib, base64, sys
here = Path(__file__).resolve().parent
for name, expected in [
    ('highlights','cfa92c8cbc2fa4b7c5db2ad4bb1ed8930f52f0d69140cdf930e5e4541cce1d83'),
    ('comparison','578fa34d2695a4d50766c547d5652b31dd5d4da1ec58e68c805be43d057b54c8')
]:
    page = here / (name+'.html')
    if not page.exists():
        continue
    text = page.read_text(encoding='utf-8')
    prefix, rest = text.split(', images=',1)
    manifest, suffix = rest.split(', el=id=>',1)
    encoded = {}
    for key, relative in json.loads(manifest).items():
        path = (here / relative).resolve()
        if not path.is_relative_to((here/'screenshots').resolve()):
            sys.exit('Invalid path')
        data = path.read_bytes()
        if not hashlib.sha256(data).hexdigest().startswith(key):
            sys.exit('Image check failed for '+relative)
        encoded[key] = base64.b64encode(data).decode('ascii')
    suffix = suffix.replace('img.src=images[key]',"img.src='data:image/png;base64,'+images[key]")
    result = (prefix+', images='+json.dumps(encoded)+', el=id=>'+suffix).encode('utf-8')
    if hashlib.sha256(result).hexdigest() != expected:
        sys.exit('Original gallery checksum mismatch')
    dest = here / ('GNSS-Android-'+name+'.html')
    if dest.exists() and dest.read_bytes() != result:
        sys.exit('Refusing to overwrite an unrelated file')
    if not dest.exists():
        dest.write_bytes(result)
    print(expected, dest.name)
