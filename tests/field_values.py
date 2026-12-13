"""Change one setting per fresh copy and check the saved value through the public API."""

from math import isclose
from pathlib import Path
import zlib


def gmz(path):
    # Two tiny synthetic LUTs. CImg stores the color samples in channel planes.
    def chunk(planes, data):
        packed = zlib.compress(data)
        return f"1 {len(data)//planes} 1 {planes} #{len(packed)}\n".encode() + packed

    rgb = bytes(i // (3**c) % 3 * 127 for c in range(3) for i in range(27))
    inverse = bytes(255-v for v in rgb)
    mauve = bytes(int(v*.6) if 27 <= i < 54 else v for i, v in enumerate(rgb))
    path.write_bytes(b"3 uint8 little_endian\n" + chunk(6, rgb+inverse) + chunk(6, rgb+mauve)
                     + chunk(1, b"GMZ\0Inverse\0Mauve\0"))


def fixtures(p):
    jpg = p.work / "sibling.jpg"
    p.call("export", path=str(jpg), max_width=320, max_height=320, metadata="none")
    data = jpg.read_bytes()
    # Reuse the engine's exported, single-segment RGB profile.
    i = data.index(b"ICC_PROFILE\0")
    profile = p.work / "rgb.icc"
    profile.write_bytes(data[i+14:i-2+int.from_bytes(data[i-2:i], "big")])
    other = p.call("open", str(jpg))["imgid"]
    p.call("open", str(p.photo))
    cube = p.work / "blue.cube"
    cube.write_text("LUT_3D_SIZE 2\n" + "".join(f"{i%2} {i//2%2} {1-i//4}\n" for i in range(8)))
    lut = p.work / "test.gmz"
    gmz(lut)
    stocks = p.call("asset_list", operation="spektrafilm")
    return {
        ("temperature", "preset"): dict(preset=3),
        ("retouch", "merge_from_scale"): dict(num_scales=3, merge_from_scale=2),
        ("overlay", "imgid"): dict(imgid=other),
        ("lens", "camera"): dict(camera="Canon EOS R8", lens=""),
        ("lens", "lens"): dict(camera="Canon EOS R7", lens="Canon RF 50mm F1.8 STM"),
        ("watermark", "filename"): dict(filename="simple-text.svg"),
        ("watermark", "text"): dict(text="sample"),
        ("watermark", "font"): dict(font="Sans 11"),
        ("borders", "aspect"): dict(aspect=1.5),
        ("colormapping", "source_ihist"): dict(source_ihist=[100*i/2047 for i in range(2048)]),
        ("colorin", "filename"): dict(filename=str(profile)),
        ("colorin", "filename_work"): dict(filename_work=str(profile)),
        ("colorout", "filename"): dict(filename=str(profile)),
        ("lut3d", "filepath"): dict(filepath=str(cube)),
        ("lut3d", "lutname"): dict(filepath=str(lut), lutname="Mauve"),
        ("spektrafilm", "film_hash"): dict(film_hash=stocks["films"][0]["hash"]),
        ("spektrafilm", "paper_hash"): dict(paper_hash=stocks["papers"][0]["hash"]),
    }


def change(op, f, v):
    if isinstance(v, bool):
        return not v
    if f["type"] == "enum":
        return next((e["name"] for e in f["values"] if e["name"] != v and e.get("available", True)), None)
    if isinstance(v, list) and v:
        i = 0 if isinstance(v[0], list) or len(v) < 4 else 1
        item = change(op, f, v[i])
        return None if item is None else v[:i] + [item] + v[i+1:]
    if isinstance(v, (int, float)):
        low, high = f.get("min", -1e9), f.get("max", 1e9)
        if f["type"] == "integer":
            step = 2 if op == "rawprepare" else 1
        else:
            step = min(max(.008, abs(v)*.026), .07*(high-low))
        return next((x for x in (v+step, v-step) if low <= x <= high), None)


def same(a, b):
    if isinstance(a, list) and isinstance(b, list):
        return len(a) == len(b) and all(same(x, y) for x, y in zip(a, b))
    if isinstance(a, (int, float)) and isinstance(b, (int, float)):
        return isclose(a, b, abs_tol=1e-6, rel_tol=1e-6)
    if isinstance(a, str) and a.startswith("/") and isinstance(b, str):
        # Staged resources use private paths. LUTs store the basename.
        if Path(b).is_absolute():
            return Path(a).read_bytes() == Path(b).read_bytes()
        return Path(a).name == b
    return a == b


def check(p, modules):
    special = fixtures(p)
    saved = []
    errors = []
    for op, m in modules.items():
        if m["category"] == "internal":
            continue
        m["changes_verified"] = 0
        fields = p.call("module_get", operation=op, raw=True)["fields"]
        schema = {f["name"]: f for f in fields}
        for k in sorted(set(m["fields"]).difference(m["unavailable"], m["aliases"], m["derived"])):
            f = schema[k]
            values = special.get((op, k)) or {k: change(op, f, f["value"])}
            if values[k] is None or same(values[k], f["value"]):
                errors.append(f"{op}.{k} needs a different test value")
                continue
            n = p.duplicate()
            result = p.call("module_set", img=n, operation=op, values=values, allow_error=True)
            if "error" in result:
                errors.append(f"{op}.{k} {result['error']}")
            else:
                saved.append((op, k, n, values[k]))
    p.call("stop")
    for op, k, n, expected in saved:
        actual = p.call("module_get", img=n, operation=op, raw=True)["fields"]
        value = next((f["value"] for f in actual if f["name"] == k), None)
        if same(expected, value):
            modules[op]["changes_verified"] += 1
        else:
            errors.append(f"{op}.{k} changed on reload, expected {str(expected)[:60]}, got {str(value)[:60]}")
    return errors
