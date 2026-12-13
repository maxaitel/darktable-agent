#!/usr/bin/env python3
"""Headless edit outcomes. Run with DT_TEST_RAW=/path/to/a/Bayer.RAW python3 tests/parity.py -v."""

import os
from pathlib import Path
import runpy
import shlex
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
Probe = runpy.run_path(str(ROOT / "scripts/audit-darkroom"))["Probe"]
RAW = os.getenv("DT_TEST_RAW")
BIN = Path(os.getenv("DT_TEST_BIN", ROOT / "dt")).resolve()


@unittest.skipUnless(RAW, "set DT_TEST_RAW for real pipeline tests")
class Darkroom(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="dt-verify-", dir="/tmp")
        self.addCleanup(tmp.cleanup)
        self.work = Path(tmp.name)
        self.probe = Probe(BIN, self.work, Path(RAW))
        self.call = self.probe.call
        self.addCleanup(self.close_workspace)
        self.id = self.call("open", str(self.probe.photo))["imgid"]
        self.seq = 0

    def close_workspace(self):
        self.call("stop")
        self.assertEqual(list(self.work.glob("input*")), [self.probe.photo])
        self.assertTrue(self.probe.photo.read_bytes() == Path(RAW).read_bytes())

    def preview(self, size=480, img=None):
        self.seq += 1
        return self.probe.preview(img or self.id, f"check{self.seq}", size)

    def reject(self, action, /, **params):
        self.assertIn("error", self.call(action, allow_error=True, **params))

    def set_values(self, op, **values):
        return self.call("module_set", operation=op, values=values)

    def test_positions(self):
        self.set_values("exposure", exposure=1)
        op = dict(operation="exposure")
        # Cumulative transformations, including the EXIF orientation of the input.
        steps = [
            ("original", lambda: None),
            ("mirror", lambda: self.call("geometry_set", rotate=90, flip="horizontal")),
            ("crop", lambda: self.call("geometry_set", crop=dict(left=.156, top=.091, right=.859, bottom=.84))),
            ("straighten", lambda: self.call("geometry_set", angle=3.2)),
            ("perspective", lambda: self.set_values("ashift", lensshift_v=.056, lensshift_h=-.023, shear=.011)),
            ("lens", lambda: self.set_values("lens", scale=1.18)),
            ("frame", lambda: self.set_values("borders", size=.12, aspect=-1)),
        ]
        for name, transform in steps:
            with self.subTest(geometry=name):
                transform()
                frame = self.call("coords", points=[], to="pixels")
                x, y = frame["image_width"] * .282, frame["image_height"] * .316
                circle = dict(type="circle", x=x, y=y, r=31, border=13)
                added = self.call("mask_add", **op, shape=circle, opacity=.71, space="pixels")
                member = dict(**op, formid=added["formid"])
                view = dict(**member, width=210, height=210, zoom=1, center_x=.282, center_y=.316)
                pixels = self.call("mask_list", **op, space="pixels")
                native = self.call("mask_list", **op, space="raw")
                self.assertAlmostEqual(pixels["shapes"][0]["x"], x, delta=.01)
                self.assertAlmostEqual(pixels["shapes"][0]["y"], y, delta=.01)
                before = self.preview(620)
                plane = self.call("mask_render", **view)
                self.assertAlmostEqual(plane["alpha_max"], .71, places=5)
                for v, expected in zip(plane["centroid_pixels"], [x, y]):
                    self.assertAlmostEqual(v, expected, delta=.1)
                # Catch stale cached upstream ROIs when switching back to fit.
                self.assertEqual(self.preview(620), before)
                self.assertEqual(self.call("mask_list", **op, space="pixels"), pixels)
                result = self.call("mask_set", **member, shape=dict(x=x, y=y), space="pixels")
                self.assertEqual(result["history_end"], added["history_end"])
                self.assertEqual(self.call("mask_list", **op, space="raw"), native)
                self.assertEqual(self.preview(620), before)
                self.call("mask_transform", **member, dx=1, dy=-1)
                shifted = self.call("mask_render", **view)["centroid_pixels"]
                for v, expected in zip(shifted, [x+1, y-1]):
                    self.assertAlmostEqual(v, expected, delta=.1)
                self.call("undo")
                self.assertEqual(self.call("mask_list", **op, space="raw"), native)
                self.call("mask_remove", **member)

    def test_isolate(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=2)
        ids = []
        for x, opacity in ((.346, .63), (.36, .58)):
            ids.append(self.call("mask_add", **op, opacity=opacity,
                                 shape=dict(type="circle", x=x, y=.424, r=.012, border=.003))["formid"])
        self.call("blend_set", **op, values={"opacity": 43})
        view = dict(**op, zoom=1, width=460, height=460, center_x=.346, center_y=.424)
        before = self.preview(777)
        native = self.call("mask_list", **op)
        full = self.call("mask_render", **view)
        self.assertLess(full["alpha_max"], .43)
        self.assertEqual(self.preview(777), before)
        for formid, opacity in zip(ids, [.63, .58]):
            solo = self.call("mask_render", **view, formid=formid)
            self.assertAlmostEqual(solo["alpha_max"], opacity, places=5)
            self.assertAlmostEqual(self.call("mask_render", **view, formid=formid, geometry=True)["alpha_max"], 1)
        self.reject("mask_render", **view, formid=-1)
        self.assertEqual(full["alpha"], self.call("mask_render", **view)["alpha"])
        self.assertEqual(self.preview(777), before)
        self.assertEqual(self.call("mask_list", **op), native)

    def test_group_layouts(self):
        op = dict(operation="exposure")
        def layout(mode="list", name="nested", **extra):
            return self.call("mask_layout", **op, mode=mode, name=name, **extra)
        layout("apply", "drawn_parametric")
        def first():
            return self.call("mask_list", **op)["shapes"][0]
        group = first()["formid"]
        for x in (.32, .68):
            self.call("mask_add", **op, to=group, shape=dict(type="circle", x=x, y=.5, r=.12))
        self.call("mask_set", **op, formid=group, name="parts", opacity=.63, operator="sum")
        self.call("mask_attach", operation="colorbalancergb", formid=group)
        self.assertAlmostEqual(first()["opacity"], .63, places=5)
        self.assertEqual(first()["operator"], "sum")
        layout("save")
        layout("default")
        self.call("stop")
        self.assertEqual(layout()["default"], "nested")
        self.call("mask_add", operation="sigmoid", shape=dict(type="circle", x=.4, y=.5, r=.1))
        copy = self.call("mask_list", operation="sigmoid")["shapes"][0]
        self.assertEqual(copy["name"], "parts")
        self.assertFalse(copy["members"])
        layout("apply", policy="add", formid=group)
        layout("apply", policy="merge", formid=group)
        self.assertEqual(len(first()["members"]), 5)
        layout("apply", policy="replace", formid=group)
        self.assertEqual(len(first()["members"]), 2)
        layout("update", formid=group)
        layout("delete")
        self.assertEqual(layout()["default"], "drawn")

    def test_parametric_rows(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=.35)
        area = dict(box=dict(left=.447, top=.43, right=.49, bottom=.48))
        def pick(channel, **extra):
            return self.call("mask_pick", **op, channel=channel, **area, **extra)
        reading = pick("g_in", measure=True)
        result = pick("g_in")
        self.assertEqual(reading["range"], result["range"])
        row = dict(**op, formid=result["formid"])
        pick("g_out", formid=result["formid"], boost=1.3)
        def read():
            return self.call("mask_list", **op)["shapes"][0]
        start = read()
        self.assertEqual(set(start["parametric"]), {"g_in", "g_out"})
        self.call("mask_set", **row, shape={"parametric": {"g_out": {"inverted": True}}, "disabled_ranges": 1})
        edited = read()
        self.assertEqual(edited["parametric"]["g_in"], start["parametric"]["g_in"])
        self.assertTrue(edited["parametric"]["g_out"]["inverted"])
        self.assertEqual(edited["parametric"]["g_out"]["range"], start["parametric"]["g_out"]["range"])
        self.call("mask_set", **row, shape=dict(disabled_ranges=3))
        for bad in [{"invertd": True}, {"inverted": "true"}, {"range": [1, 2, "3", 4]}]:
            self.reject("mask_set", **row, shape={"parametric": {"g_in": bad}})
        self.assertEqual(read()["disabled_ranges"], 3)
        pick("g_out", formid=result["formid"])
        self.assertEqual(read()["disabled_ranges"], 1)
        self.call("mask_set", **row, shape={"parametric": {"g_out": None}})
        self.assertNotIn("g_out", read()["parametric"])
        self.reject("mask_pick", **op, **area, channel="g_in", point=[.5, .5])

    def test_detached_masks_and_nested_opacity(self):
        op = dict(operation="exposure")
        circle = dict(type="circle", x=.5, y=.5, r=.07, border=.02)
        inner = dict(type="group", members=[circle], opacity=.7)
        middle = dict(type="group", members=[inner], opacity=.3)
        self.call("mask_add", **op, shape=dict(type="group", members=[middle]), opacity=.9)
        self.call("stop")
        shape = self.call("mask_list", **op)["shapes"][0]
        for opacity in [.9, .3, .7]:
            self.assertAlmostEqual(shape["opacity"], opacity)
            shape = shape["members"][0]
        plane = self.call("mask_render", **op, width=400, height=400)
        self.assertAlmostEqual(plane["alpha_max"], .9 * .3 * .7, places=5)
        new = self.call("mask_add", **op, shape=dict(circle, x=.24))["formid"]
        self.reject("mask_forget", formid=new)
        self.call("mask_remove", **op, formid=new)
        def unused():
            return [m["formid"] for m in self.call("mask_library", unused=True)["forms"]]
        self.assertIn(new, unused())
        self.call("mask_forget", formid=new)
        self.call("stop")
        self.assertNotIn(new, unused())

    def test_sensor_capabilities(self):
        jpg = str(self.work / "small.jpg")
        self.call("preview", width=640, height=640, path=jpg)
        for op in ["hotpixels", "demosaic"]:
            self.call("preset_manage", operation=op, name="raw settings")
            self.call("preset_apply", operation=op, name="raw settings")
        for op, key, value in [("demosaic", "dng_gainmap", True), ("rawprepare", "flat_field", 1)]:
            module = self.call("module_get", operation=op)
            field = next(f for f in module["fields"] if f["name"] == key)
            if not field["available"]:
                self.reject("module_set", operation=op, values={key: value})
        jpg_id = self.call("open", jpg)["imgid"]
        before = self.call("history_list", img=jpg_id)
        for op in ["hotpixels", "demosaic", "rawdenoise"]:
            target = dict(operation=op, img=jpg_id)
            self.assertFalse(self.call("module_get", **target)["applicable"])
            self.reject("module_enable", **target, enabled=True)
            self.reject("blend_set", **target, values={"opacity": 10})
            self.reject("mask_add", **target, shape=dict(type="circle", x=.5, y=.5, r=.05))
            self.reject("preset_apply", **target, name="raw settings")
        self.assertEqual(before, self.call("history_list", img=jpg_id))

    def test_display_handles(self):
        def act(operation, action, **options):
            return self.call("module_action", operation=operation, action=action, options=options)
        self.call("geometry_set", rotate=90, crop=dict(left=.13, right=.86, top=.08, bottom=.84))
        self.set_values("borders", size=.08, aspect=-1)
        first = act("graduatednd", "line", start=[.25, .3], end=[.77, .55])
        self.assertTrue(first["applied"])
        same = act("graduatednd", "line", start=first["start"], end=first["end"])
        self.assertFalse(same["applied"])
        self.assertEqual(first["history_end"], same["history_end"])
        v = act("vignette", "center", point=[.6, .3])
        for expected, actual in zip([.6, .3], v["point"]):
            self.assertAlmostEqual(expected, actual, delta=1e-6)
        size = self.call("geometry_get")
        point = act("vignette", "center", space="pixels")["point"]
        self.assertAlmostEqual(point[0], .6 * size["width"], delta=.01)
        self.assertAlmostEqual(point[1], .3 * size["height"], delta=.01)
        self.assertFalse(act("vignette", "center", point=point, space="pixels")["applied"])

    def test_branch_restore(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=2)
        shape = dict(type="circle", x=.55, y=.31, r=.087)
        form = self.call("mask_add", **op, shape=shape)["formid"]
        self.call("blend_set", **op, values={"opacity": 75})
        matte = str(self.work / "matte.png")
        self.call("mask_render", **op, width=544, height=544, path=matte)
        self.call("mask_import", operation="colorbalancergb", path=matte)
        self.set_values("colorbalancergb", chroma_global=.17)
        self.call("geometry_set", rotate=90)
        self.set_values("exposure", exposure=1.2)
        self.call("undo")

        def state():
            return (self.call("history_list", details=True), self.preview(640),
                    self.call("mask_list", **op), self.call("raster_list"))

        saved = state()
        copy = self.call("image_duplicate", key="checkpoint")["imgid"]
        self.assertEqual(self.preview(640, copy), saved[1])
        self.call("mask_transform", **op, formid=form, dx=130, dy=21)
        self.call("blend_set", **op, values={"mask_lock": True})
        self.call("geometry_set", rotate=180)
        params = {"from": copy, "mode": "restore", "imgids": [self.id]}
        self.reject("history_paste", **params, modules=["exposure"])
        self.call("history_paste", **params)
        self.call("stop")
        self.assertEqual(state(), saved)
        redo = self.call("redo")
        self.assertEqual(redo["history_end"], saved[0]["history_end"] + 1)
        self.call("image_remove", imgids=[copy])
        self.assertFalse((self.work / f"catalog/data/{copy}.dtdata").exists())

    def second_catalog(self):
        folder = self.work / "second"
        folder.mkdir()
        other = Probe(BIN, folder, self.probe.photo)
        self.addCleanup(other.call, "stop")
        return other, other.call("open", str(other.photo))["imgid"]

    def test_overlay_cross_catalog(self):
        overlay = str(self.work / "overlay.jpg")
        self.call("preview", width=190, height=190, path=overlay)
        self.set_values("exposure", exposure=-1)
        self.set_values("overlay", filename=overlay, opacity=72)
        expected = self.preview(420)
        path = str(self.work / "edit.xmp")
        self.call("xmp_export", path=path)
        self.call("stop")
        other, dest = self.second_catalog()
        # The old id now belongs to a different image.
        other.duplicate()
        offline = other.call("xmp_import", path=path, img=dest)
        self.assertEqual(offline["missing"], 1)
        self.assertFalse(other.call("module_get", operation="overlay", img=offline["imgid"])["source_available"])
        link = other.call("open", overlay)["imgid"]
        imported = other.call("xmp_import", path=path, img=dest)
        self.assertEqual(imported["resources"][0]["source"], link)
        self.assertEqual(imported["missing"], 0)
        other.call("stop")
        self.assertEqual(other.preview(imported["imgid"], "restored", 420), expected)
        self.assertIn("error", other.call("image_remove", imgids=[link], allow_error=True))

    def test_resource_manifest(self):
        cube = self.work / "inverse.cube"
        cube.write_text("LUT_3D_SIZE 2\n" + "".join(
            f"{1-i%2} {1-i//2%2} {1-i//4}\n" for i in range(8)))
        self.set_values("lut3d", filepath=str(cube))
        self.set_values("watermark", filename="simple-text.svg", text="proof")
        op = dict(operation="exposure")
        self.call("mask_add", **op, shape=dict(type="circle", x=.41, y=.51, r=.07))
        matte = str(self.work / "soft.png")
        self.call("mask_render", **op, path=matte, width=540, height=540)
        for module in ["colorbalancergb", "rasterfile"]:
            self.call("mask_import", operation=module, path=matte)
        path = str(self.work / "with-assets.xmp")
        exported = self.call("xmp_export", path=path)
        self.assertEqual(self.call("asset_list")["resources"], exported["resources"])
        self.assertEqual(len(exported["resources"]), 4)
        self.assertEqual(exported["missing"], 0)
        self.reject("xmp_export", path=path)
        self.call("stop")
        other, dest = self.second_catalog()
        loaded = other.call("xmp_import", path=path, img=dest)
        self.assertEqual(loaded["missing"], 1)
        self.assertEqual([r["operation"] for r in loaded["resources"] if not r["available"]], ["lut3d"])
        Path(exported["data"]).rename(self.work / "offline.dtdata")
        missing = other.call("xmp_import", path=path, img=dest)
        self.assertEqual(missing["missing"], 3)

    def test_spot_coordinates(self):
        self.call("geometry_set", rotate=90, flip="horizontal",
                  crop=dict(left=.11, top=.08, right=.96, bottom=.9))
        self.set_values("ashift", lensshift_v=.18, lensshift_h=-.085, shear=.08)
        self.set_values("lens", scale=1.16)
        g = self.call("geometry_get")
        x, y = .46 * g["width"], .42 * g["height"]
        for op in ("retouch", "spots"):
            opts = dict(operation=op, space="pixels")

            def read(space="pixels"):
                return self.call("retouch_list", operation=op, space=space)["spots"]

            ellipse = dict(type="ellipse", x=x, y=y, ra=120, rb=55, rotation=23, border=15)
            spots = [dict(x=x-100, y=y+120, r=32, sx=x+50, sy=y+20),
                     dict(shape=ellipse, sx=x+73, sy=y-32)]
            circle_id, ellipse_id = self.call("retouch_add", **opts, spots=spots)["formids"]
            old = read("raw")
            one, two = read()
            self.call("retouch_set", **opts, formid=circle_id, x=one["x"], r=one["r"], sy=one["sy"])
            self.call("retouch_set", **opts, formid=ellipse_id, shape=dict(ra=two["ra"]), sx=two["sx"])
            self.assertEqual(old, read("raw"))
            self.call("retouch_set", **opts, formid=circle_id, x=one["x"]+1, sy=one["sy"]-1)
            self.call("retouch_set", **opts, formid=ellipse_id, shape=dict(ra=95), sx=two["sx"]+1)
            after, patch = read()
            for k, delta in dict(x=1, y=0, sx=0, sy=-1).items():
                self.assertAlmostEqual(after[k] - one[k], delta, delta=.01)
            for k, delta in dict(x=0, y=0, rb=0, sx=1, sy=0).items():
                self.assertAlmostEqual(patch[k] - two[k], delta, delta=.01)
            self.call("mask_transform", operation=op, formid=ellipse_id, dx=1, dy=-2,
                      scale=1.25, rotate=35, pivot=[x, y])
            changed = read()[1]
            for k, expected in dict(ra=118.75, rb=68.75, rotation=58, border=18.75, x=x+1, y=y-2,
                                    sx=patch["sx"], sy=patch["sy"]).items():
                self.assertAlmostEqual(changed[k], expected, delta=.01)
            self.call("stop")
            self.assertEqual(read(), [after, changed])

    def test_path_round_trip(self):
        self.call("geometry_set", rotate=90, flip="horizontal")
        self.set_values("ashift", lensshift_v=.11, lensshift_h=-.036, shear=.06)
        self.set_values("lens", scale=1.1)
        size = self.call("geometry_get")
        points = [[x * size["width"], y * size["height"]]
                  for x, y in [(.34, .28), (.56, .3), (.57, .56), (.29, .54)]]
        for op, kind in [("exposure", "path"), ("retouch", "brush"), ("spots", "path")]:
            spot = op != "exposure"
            shape = dict(type=kind, points=points)
            shape["width" if kind == "brush" else "border"] = 13.25
            if spot:
                row = dict(shape=shape, sx=points[0][0]-100, sy=points[0][1]+20, algorithm="clone")
                fid = self.call("retouch_add", operation=op, space="pixels", spots=[row])["formids"][0]
            else:
                fid = self.call("mask_add", operation=op, space="pixels", shape=shape)["formid"]
            kw = dict(operation=op, formid=fid)

            def read(space):
                listing = self.call("retouch_list" if spot else "mask_list", operation=op, space=space)
                return listing["spots" if spot else "shapes"][-1]["points"]

            old = read("raw")
            for node in read("pixels"):
                self.assertAlmostEqual(node["border"][0], 13.25, delta=.001)
            for space in ("image", "pixels"):
                nodes = read(space)
                self.call("mask_node", **kw, space=space, index=1, ctrl1=nodes[1]["ctrl1"])
                self.call("retouch_set" if spot else "mask_set", **kw, space=space, shape=dict(points=nodes))
                self.assertEqual(read("raw"), old)
            self.call("mask_node", **kw, index=1, edit="split", t=.46)
            before = read("pixels")[2]["corner"]
            self.call("mask_node", **kw, index=2, dx=-1, dy=1)
            after = read("pixels")[2]["corner"]
            self.assertAlmostEqual(after[0] - before[0], -1, delta=.01)
            self.assertAlmostEqual(after[1] - before[1], 1, delta=.01)
            self.call("mask_node", **kw, index=2, smooth=False)
            self.assertEqual(read("pixels")[2]["ctrl1"], after)
            self.call("mask_node", **kw, index=2, edit="delete")
            self.assertEqual(len(read("raw")), len(old))

    def test_interchange_versions(self):
        import xml.etree.ElementTree as ET

        op = dict(operation="exposure")
        self.set_values("exposure", exposure=1.73)
        self.call("mask_add", **op, shape=dict(type="circle", x=.45, y=.27, r=.13, border=.033))
        self.call("mask_add", **op, shape=dict(type="ellipse", x=.36, y=.29, ra=.12, rb=.09, rotation=57),
                  combine="difference")
        original = self.call("mask_list", **op, space="raw")["shapes"]
        before = self.preview()
        for target, mask, blend in [("5.6", "6", "14"), ("native", "7", "15")]:
            path = str(self.work / f"{target}.xmp")
            exported = self.call("xmp_export", target=target, path=path)
            self.assertEqual(exported["target"], target)
            rows = [{k.split("}")[-1]: v for k, v in node.attrib.items()} for node in ET.parse(path).iter()]
            self.assertEqual({r["mask_version"] for r in rows if "mask_version" in r}, {mask})
            self.assertEqual({r["blendop_version"] for r in rows if r.get("operation") == "exposure"}, {blend})
            copy = self.call("xmp_import", path=path)["imgid"]
            self.assertEqual(self.call("mask_list", **op, img=copy, space="raw")["shapes"], original)
            self.assertEqual(self.preview(), before)
            if target == "native":
                self.assertEqual(self.preview(img=copy), before)
        self.call("module_enable", operation="contrastntexture", enabled=True)
        unsafe = self.work / "incompatible.xmp"
        self.reject("xmp_export", target="5.6", path=str(unsafe))
        self.assertFalse(unsafe.exists())

    def test_slider_units_and_ranges(self):
        import math

        for op, key, user, value in [
            ("ashift", "rotation", "-1.25deg", 1.25), ("blurs", "angle", "16°", -16 * math.pi / 180),
            ("graduatednd", "hue", "144deg", .4), ("exposure", "exposure", "1.2EV", 1.2),
            ("colorbalancergb", "chroma_global", "15%", .15), ("borders", "size", "8%", .08),
            ("primaries", "red_purity", "-17%", .83), ("colorequal", "sat_red", "21%", 1.21),
            ("enlargecanvas", "percent_top", "16%", 16), ("crop", "cw", "12%", .88),
            ("agx", "red_rotation", "5deg", math.pi / 36), ("sigmoid", "purity", "30%", .3),
            ("retouch", "blur_radius", "3.2px", 3.2)
        ]:
            with self.subTest(op=op, key=key):
                self.set_values(op, **{key: user})
                got = self.call("module_get", operation=op)
                field = next(f for f in got["fields"] if f["name"] == key)
                self.assertAlmostEqual(field["value"], value, places=6)
                self.assertEqual(field["display"], user.replace("°", "deg"))
        for op, values in [
            ("colorchecker", {"num_patches": 50}), ("zonesystem", {"size": 25}),
            ("basecurve", {"exposure_fusion": 3}), ("watermark", {"alignment": 11}),
            ("exposure", {"mode": .5, "exposure": -2}), ("exposure", {"exposure": True}),
            ("colorbalancergb", {"chroma_global": "0.2 EV"}), ("toneequal", {"smoothing": 0}),
            ("retouch", {"num_scales": 2, "curr_scale": 8}), ("retouch", {"preview_levels": [1, 0, -1]})
        ]:
            before = self.call("module_get", operation=op, raw=True)
            self.reject("module_set", operation=op, values=values)
            self.assertEqual(self.call("module_get", operation=op, raw=True)["params_hex"], before["params_hex"])

    def test_scope_history(self):
        import struct

        opts = dict(width=471, height=468, bins=24, points=[[0, 0], [1, 1]],
                    boxes=[[0, 0, 1, 1], [.99999, .99999, 1, 1]])
        working = self.call("scope", **opts, profile="working")
        initial = self.call("scope", **opts, profile="module")
        step = self.call("history_list")["history_end"]
        self.set_values("colorout", type="DT_COLORSPACE_ADOBERGB", intent=1)
        edited = self.call("scope", **opts, profile="module")
        self.assertNotEqual(initial["profile_id"], edited["profile_id"])
        self.assertEqual(edited["intent"], "relative")
        before = self.preview()
        snapshot = self.call("history_list", details=True)
        earlier = self.call("scope", **opts, history_end=step, profile="module")
        for key in ("profile_id", "profile", "mean", "points", "histogram", "intent"):
            self.assertEqual(earlier[key], initial[key])
        self.reject("scope", **opts, history_end=step, range=[1, 0])
        self.reject("pixels", operation="colorin", history_end=step, stage="after")
        self.reject("sample", history_end=step, diagnostic=dict(operation="colorout", view="invalid"))
        self.assertEqual(self.call("scope", **opts, profile="module")["mean"], edited["mean"])
        self.assertEqual(self.call("history_list", details=True), snapshot)
        self.assertEqual(self.preview(), before)
        # A PFM starts on the bottom row, and points are relative to the buffer.
        out = self.work / "sample.pfm"
        rgb = self.call("pixels", **opts, operation="colorin", stage="output", path=str(out))
        self.assertEqual(rgb["profile_id"], working["profile_id"])
        self.assertNotIn("cfa", rgb)
        self.assertEqual(rgb["boxes"][1]["samples"], 1)
        w, h = rgb["width"], rgb["height"]
        for hist in rgb["histogram"]:
            self.assertEqual(sum(hist), w*h)
        with out.open("rb") as file:
            self.assertEqual(file.readline().strip(), b"PF")
            self.assertEqual(file.readline().strip(), f"{w} {h}".encode())
            order = "<" if float(file.readline()) < 0 else ">"
            offset = file.tell()
            self.assertEqual(out.stat().st_size, offset+12*w*h)
            for pixel, pos in zip(rgb["points"], [(h-1)*w, w-1]):
                file.seek(offset + pos*12)
                self.assertEqual(list(struct.unpack(order+"fff", file.read(12))), pixel)
        raw = self.call("pixels", **opts, operation="rawprepare", stage="input", zoom=1)
        if raw["source_format"] == "uint16":
            self.assertEqual(raw["range"], [0, 65535])
        if raw.get("sensor") == "bayer":
            self.assertEqual(len(raw["cfa_pattern"][0]), 2)
            self.assertEqual(raw["cfa_labels"], "RGBG")
        camera = self.call("pixels", operation="colorin", stage="input", width=350, height=350)
        demosaiced = self.call("pixels", operation="demosaic", stage="output", width=350, height=350)
        self.assertEqual(camera["profile_id"], demosaiced["profile_id"])
        self.assertNotIn("cfa", demosaiced)
        self.assertEqual(self.preview(), before)


    def test_controls(self):
        field = self.call("get", "exposure", "fields=deflicker_percentile")["fields"][0]
        self.assertIn("active_when", field)
        self.assertIn("active_when", self.set_values("blurs", angle="32deg"))
        self.assertNotIn("active_when", self.set_values("blurs", type="DT_BLUR_MOTION", angle="1deg"))
        a, b = self.call("module_get", operation="blurs", fields=["angle", "rotation"])["fields"]
        fields = {f["name"]: f for f in (a, b)}
        self.assertNotIn("active_when", fields["angle"])
        self.assertIn("active_when", fields["rotation"])
        self.reject("module_set", operation="channelmixerrgb", values={"illuminant": 8})
        self.reject("module_set", operation="colorout", values={"intent": 4})

        self.set_values("agx", curve_pivot_x="1.5EV", range_black_relative_ev="-8.5EV",
                        range_white_relative_ev="5.5EV")
        pivot = self.call("get", "agx", "fields=curve_pivot_x")["fields"][0]
        self.assertAlmostEqual(pivot["value"], 10 / 14, places=6)
        self.assertEqual(pivot["display"], "1.5EV")
        self.set_values("negadoctor", exposure="-0.4EV")
        neg = self.call("get", "negadoctor", "fields=exposure")["fields"][0]
        self.assertAlmostEqual(neg["print_ev"], -.4, places=6)


    def test_invalid_targets(self):
        origin = dict(operation="exposure")
        self.set_values("exposure", exposure=.72)
        spot = self.call("mask_add", **origin, shape=dict(type="circle", x=.42, y=.57, r=.04))
        item = dict(**origin, formid=spot["formid"])

        def snapshot():
            return self.call("history_list", details=True), self.call("mask_list", **origin), self.preview()
        before = snapshot()
        for bad in [-1, 2**32, .4, "zero", False, [], None]:
            self.reject("module_set", **origin, instance=bad, values=dict(exposure=-1))
            self.reject("module_move", **origin, after=dict(operation="filmicrgb", instance=bad))
        self.reject("module_enable", **origin, enabled="yes")
        self.reject("picker_apply", **origin, control="exposure", point=[.1,.2], measure="no")
        self.reject("mask_set", **item, opacity=.9, parent=None)
        self.reject("mask_add", **origin, inverted="no", shape=dict(type="circle", x=.4, y=.4, r=.1))
        self.reject("mask_set", **origin, formid=spot["formid"]+2**32, opacity=.8)
        self.reject("history_end", end="yes")
        self.reject("geometry_set", crop=dict(left=.12, top=.1, right=.91, bottom=.8, typo=.8))
        self.reject("sample", points=[["yes",.5]])
        self.reject("sample", boxes=[dict(left=.2, top=.3, right=.9, bottom=.4, typo="bad")])
        self.reject("sample", blend_of=dict(**origin, instance=False))
        self.assertEqual(before, snapshot())


    def test_raster_order(self):
        for tree in (False, True):
            with self.subTest(tree=tree):
                img = self.probe.duplicate()
                src = dict(operation="exposure", instance=1)
                dst = dict(operation="colorbalancergb")

                def mask():
                    result = self.call("mask_render", img=img, **dst, width=510, height=510)
                    return [result[k] for k in ("alpha", "alpha_min", "alpha_max", "centroid_pixels")]
                self.call("module_add", img=img, operation="exposure")
                self.call("module_set", img=img, **src, values=dict(exposure=.5))
                self.call("mask_add", img=img, **src, shape=dict(type="circle", x=.5, y=.5, r=.12))
                self.call("module_set", img=img, **dst, values=dict(chroma_global=.25))
                if tree:
                    self.call("mask_add", img=img, **dst, shape=dict(type="group",
                              members=[dict(type="raster", raster_source=src)]))
                else:
                    self.call("blend_set", img=img, **dst, values=dict(raster_source=src))
                before = mask()
                self.assertGreater(before[0], .01)
                order = self.call("order_get", img=img, moves=src)["modules"]
                self.assertFalse(next(x for x in order if x["operation"] == dst["operation"])["after"])
                self.reject("module_move", img=img, **src, after=dst)
                self.reject("module_move", img=img, **dst, before=src)
                self.reject("module_remove", img=img, **src)
                self.assertEqual(before, mask())
                self.call("order_set", img=img, name="v5-raw")
                self.call("module_remove", img=img, operation="exposure")
                self.assertEqual(before, mask())
                self.call("stop")
                self.assertEqual(before, mask())
                self.call("undo", img=img)
                self.call("redo", img=img)
                self.assertEqual(before, mask())


    def test_paste_links(self):
        src = dict(operation="exposure")
        dst = dict(operation="colorbalancergb")
        self.set_values("exposure", exposure=.76)
        fid = self.call("mask_add", **src, shape=dict(type="circle", x=.34, y=.56, r=.12))["formid"]
        self.set_values("colorbalancergb", chroma_global=.77)
        self.call("mask_add", **dst, shape=dict(type="raster", raster_source=src))
        modules = ["exposure", "colorbalancergb"]
        self.call("style_create", name="linked", modules=modules)

        def center(img, op, instance):
            return self.call("mask_render", img=img, **op, instance=instance,
                             width=380, height=380)["centroid_pixels"]
        origin = center(self.id, src, 0)
        for action, args in (("history_paste", {"from": self.id, "modules": modules}),
                             ("style_apply", dict(name="linked"))):
            with self.subTest(action):
                img = self.call("image_duplicate")["imgid"]
                self.call("mask_set", img=img, **src, formid=fid, shape=dict(x=.77))
                shifted = center(img, src, 0)
                self.assertGreater(abs(origin[0] - shifted[0]), 100)
                self.call(action, imgids=[img], instances="new", **args)
                self.call("stop")
                for role in (src, dst):
                    self.assertEqual(center(img, role, 0), shifted)
                    self.assertEqual(center(img, role, 1), origin)
                new_id = self.call("mask_list", img=img, **src, instance=1)["shapes"][0]["formid"]
                self.assertNotEqual(new_id, fid)
                self.call("mask_set", img=img, **src, instance=1, formid=new_id, shape=dict(x=.53))
                self.assertEqual(center(img, dst, 0), shifted)
                self.assertEqual(center(img, dst, 1), center(img, src, 1))
                self.assertEqual(center(self.id, dst, 0), origin)

    def test_paste_spots(self):
        for op in ("spots", "retouch"):
            with self.subTest(operation=op):
                spots = [dict(x=.32, y=.48, sx=.6, sy=.5, r=.07), dict(x=.37, y=.56, sx=.48, sy=.53, r=.023)]
                ids = self.call("retouch_add", operation=op, spots=spots)["formids"]
                img = self.call("image_duplicate")["imgid"]
                self.call("retouch_set", img=img, operation=op, formid=ids[0], x=.72)
                self.call("history_paste", imgids=[img], modules=[op], instances="new", masks="omit",
                          **{"from": self.id})
                for i in (0, 1):
                    rows = self.call("retouch_list", img=img, operation=op, instance=i)["spots"]
                    self.assertEqual(len(rows), 2)
                    self.assertAlmostEqual(rows[0]["x"], .72 if i == 0 else .32, places=5)
                    for j, row in enumerate(rows):
                        self.assertEqual(row["formid"] == ids[j], i == 0)
                        self.assertAlmostEqual(row["sx"], spots[j]["sx"], places=5)
                        self.assertAlmostEqual(row["sy"], spots[j]["sy"], places=5)

    def test_blend_cycles(self):
        src = dict(operation="exposure")
        dst = dict(operation="colorbalancergb")
        self.set_values("exposure", exposure=.76)
        self.call("mask_add", **src, shape=dict(type="circle", x=.34, y=.56, r=.12))
        self.set_values("colorbalancergb", chroma_global=.76)

        def alpha(op=dst):
            return self.call("mask_render", **op, width=420, height=420)["alpha"]

        def apply(**args):
            change = self.call("blend_set", **dst, values=args)
            if change["masks"] in ("raster", "parametric"):
                repeat = self.call("blend_set", **dst, values=args)
                self.assertEqual(repeat["history_end"], change["history_end"])
            result = alpha(), self.call("blend_get", **dst), self.call("mask_list", **dst)
            self.call("stop")
            self.assertEqual(result, (alpha(), self.call("blend_get", **dst), self.call("mask_list", **dst)))
            return result[0]
        def row():
            return self.call("mask_list", **dst)["shapes"][0]["formid"]

        area = alpha(src)
        self.assertAlmostEqual(apply(raster_source=src), area, places=6)
        fid = row()
        self.assertAlmostEqual(apply(raster_inverted=True), 1-area, places=6)
        self.assertEqual(row(), fid)
        self.assertEqual(apply(masks="off"), 1)
        self.call("blend_set", **dst, values={"masks": "raster"})
        self.assertEqual(row(), fid)
        self.assertAlmostEqual(alpha(), 1-area, places=6)
        self.assertEqual(apply(raster_source=None), 1)
        self.call("undo")
        self.assertAlmostEqual(alpha(), 1-area, places=6)
        self.call("redo")
        self.assertEqual(alpha(), 1)
        low = apply(parametric=dict(g_in={"range": [0,.02,5,15]}))
        fid = row()
        high = apply(parametric=dict(g_in={"range": [15,35,100,100]}))
        self.assertEqual(row(), fid)
        sidecar = self.work / "simple.xmp"
        self.call("xmp_export", path=str(sidecar), target="5.6")
        self.assertTrue(sidecar.is_file())
        self.assertNotEqual(low, high)
        self.assertEqual(apply(masks="off"), 1)
        self.call("blend_set", **dst, values={"masks": "on"})
        self.assertAlmostEqual(alpha(), high)
        self.assertEqual(row(), fid)
        self.assertAlmostEqual(alpha(src), area)
        self.assertEqual(apply(parametric=dict(g_in=None)), 1)
        self.call("undo")
        self.assertAlmostEqual(alpha(), high)
        self.call("redo")
        self.assertEqual(alpha(), 1)


    def test_history_steps(self):
        op = dict(operation="exposure")

        def step():
            state = self.call("get", "exposure", "fields=exposure")
            blend = self.call("blend_get", **op)
            return (self.call("history_list")["history_end"], state["name"], state["enabled"],
                    state["fields"][0]["value"], blend["opacity"], blend["mask_lock"])

        story = []
        for action, args in (("module_set", dict(values=dict(exposure=.63))),
                             ("module_set", dict(values=dict(exposure=.8))),
                             ("module_enable", dict(enabled=False)),
                             ("module_enable", dict(enabled=True)),
                             ("blend_set", dict(values=dict(opacity=66))),
                             ("blend_set", dict(values=dict(mask_lock=True))),
                             ("blend_set", dict(values=dict(opacity=29))),
                             ("module_rename", dict(name="above")),
                             ("module_rename", dict(name="below"))):
            self.call(action, **op, **args)
            story.append(step())
        for i, state in enumerate(story):
            self.assertEqual(state[0], story[0][0]+i)
        self.assertEqual(story[-1][1], "below")
        for expected in reversed(story[:-1]):
            self.call("undo")
            self.assertEqual(step(), expected)
        self.call("stop")
        for expected in story[1:]:
            self.call("redo")
            self.assertEqual(step(), expected)


    def test_variant_isolation(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=.4)
        self.call("mask_add", **op, shape=dict(type="circle", x=.5, y=.4, r=.09))
        self.set_values("exposure", exposure=.6)
        redo = self.preview(420)
        self.call("undo")

        def state():
            return (self.preview(420), self.call("history_list", details=True),
                    self.call("mask_list", **op), self.call("geometry_get"))

        def version(name, *steps):
            return dict(path=str(self.work / (name + ".jpg")), label=name, steps=[
                dict(method=method, params=fields) for method, fields in steps])

        def exposure(val):
            return "module_set", dict(**op, values=dict(exposure=val))

        initial = state()
        variants = [version("plain"), version("bright", exposure(1.2)), version("display", exposure("1.2EV")),
                    version("invalid", exposure(.7), ("module_set", dict(**op, values={"typo": 1}))),
                    version("rotate", ("geometry_set", dict(rotate=180))),
                    version("faint", ("blend_set", dict(**op, values=dict(opacity=18))))]
        rows = self.call("render_variants", variants=variants, width=420, height=420)["variants"]
        self.assertIn("step 1", rows[3]["error"])
        self.assertFalse((self.work / "invalid.jpg").exists())
        pixels = [Path(row["file"]).read_bytes() for row in rows if "file" in row]
        self.assertEqual(len(pixels), 5)
        self.assertEqual(pixels[1], pixels[2])
        self.assertEqual(len(set(pixels)), 4)
        self.assertEqual(initial, state())
        self.call("stop")
        self.assertEqual(initial, state())
        self.call("redo")
        self.assertEqual(self.preview(420), redo)


    def test_blend_activation(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=1.5)
        before = self.preview()
        self.assertEqual(self.call("blend_get", **op)["masks"], "off")
        self.call("blend_set", **op, values={"opacity": 20})
        partial = self.preview()
        self.assertNotEqual(before, partial)
        self.call("blend_set", **op, values={"masks": "off"})
        self.assertEqual(before, self.preview())
        self.call("blend_set", **op, values={"masks": "on"})
        self.assertEqual(partial, self.preview())
        for name, space, count in [("rawdenoise", "RAW", 16), ("tonecurve", "Lab", 25),
                                    ("exposure", "RGB (display)", 26), ("exposure", "RGB (scene)", 14)]:
            with self.subTest(module=name, space=space):
                self.call("blend_set", operation=name, values={"colorspace": space})
                menu = self.call("blend_get", operation=name, options=True)
                self.assertIn(space, menu["colorspaces"])
                self.assertEqual(len(set(menu["blend_modes"])), count)
                self.assertEqual(menu["limits"]["opacity"], [0, 100])
                bad = "overlay" if space == "RGB (scene)" else "harmonic mean"
                self.reject("blend_set", operation=name, values={"blend_mode": bad})
                self.call("blend_set", operation=name, values={"blend_mode": "multiply"})
                result = self.call("blend_get", operation=name, options=True)
                self.assertEqual(result["blend_parameter_active"], space == "RGB (scene)")


    def fixture_tool(self, name, *libs):
        tool = self.work / name
        flags = subprocess.check_output(["pkg-config", "--cflags", "--libs", "libtiff-4", *libs], text=True)
        subprocess.run(["cc", "-O2", ROOT / f"tests/{name}.c", *shlex.split(flags), "-o", tool], check=True)
        return tool

    def test_dng_sensor_menus(self):
        subprocess.run([self.fixture_tool("sensors"), self.work], check=True)
        fields = [("demosaic", "demosaicing_method"), ("highlights", "mode"), ("exposure", "mode")]
        for kind, counts in [("bayer", [9, 6, 2]), ("xtrans", [7, 5, 2]),
                             ("mono", [1, 0, 1]), ("rgb", [0, 2, 1])]:
            mid = self.call("open", str(self.work / f"{kind}.dng"))["imgid"]
            lens = dict(img=mid, operation="lens")
            embedded = kind in ("bayer", "rgb")
            self.assertEqual(self.call("asset_list", **lens)["embedded"], embedded)
            if embedded:
                self.call("module_set", **lens, values=dict(method="DT_IOP_LENS_METHOD_EMBEDDED_METADATA",
                                                             md_version="DT_IOP_LENS_EMBEDDED_METADATA_VERSION_1"))
                self.call("module_action", **lens, action="upgrade")
                version = self.call("module_get", **lens, fields=["md_version"])["fields"][0]["value"]
                self.assertEqual(version, "DT_IOP_LENS_EMBEDDED_METADATA_VERSION_2")
                self.assertTrue(self.call("asset_list", **lens)["vignetting"])
                self.call("module_action", **lens, action="autoscale")
                self.call("module_reset", **lens)
            else:
                self.reject("module_action", **lens, action="upgrade")
            for op, key, on, off, sensors in (
                    ("rawprepare", "flat_field", "FLAT_FIELD_EMBEDDED", "FLAT_FIELD_OFF", ("bayer", "rgb")),
                    ("demosaic", "dng_gainmap", True, False, ("bayer",))):
                with self.subTest(sensor=kind, field=key):
                    args = dict(operation=op, img=mid)
                    field = self.call("module_get", **args, fields=[key])["fields"][0]
                    self.assertEqual(field["available"], kind in sensors)
                    if kind not in sensors:
                        self.reject("module_set", **args, values={key: on})
                        continue
                    start = self.call("module_set", **args, values={key: on})["history_start"]
                    enabled = self.preview(size=392, img=mid)
                    self.call("module_set", **args, values={key: off})
                    disabled = self.preview(size=392, img=mid)
                    self.assertNotEqual(enabled, disabled)
                    self.call("stop")
                    self.assertEqual(self.call("module_get", **args, fields=[key])["fields"][0]["value"], off)
                    self.assertEqual(disabled, self.preview(size=392, img=mid))
                    self.call("undo", img=mid)
                    self.assertEqual(enabled, self.preview(size=392, img=mid))
                    self.call("history_end", img=mid, end=start)
            for (op, key), count in zip(fields, counts):
                with self.subTest(sensor=kind, module=op):
                    args = dict(operation=op, img=mid)
                    state = self.call("module_get", **args)
                    if op == "demosaic":
                        self.assertEqual(state["sensor"].replace("-", ""), kind)
                    choices = next(f["values"] for f in state["fields"] if f["name"] == key)
                    self.assertEqual(sum(v["available"] for v in choices), count)
                    for mode in choices:
                        values = {key: mode["name"]}
                        if not mode["available"]:
                            self.reject("module_set", **args, values=values)
                            continue
                        self.call("module_set", **args, values=values)
                        self.preview(size=392, img=mid)
                        check = self.call("module_get", **args, fields=[key])
                        self.assertEqual(check["fields"][0]["value"], mode["name"])
                    if state["applicable"]:
                        self.call("module_reset", **args)
            self.call("stop")

    def test_linked_overlay_refresh(self):
        # The host and source stay open in the same worker. An edit to
        # the source changes pixels without changing its ID in the host.
        source = str(self.work / "linked.jpg")
        self.call("preview", path=source, width=650, height=650)
        host = self.id
        link = self.call("open", source)["imgid"]
        self.call("module_set", img=host, operation="overlay", values=dict(imgid=link, scale=75))
        self.call("module_move", img=host, operation="overlay", after={"operation": "exposure"})
        original = self.preview()
        self.call("module_set", img=link, operation="exposure", values={"exposure": 2})
        exposed = self.preview()
        self.assertNotEqual(exposed, original)
        self.call("stop")
        self.assertEqual(self.preview(), exposed)
        self.call("undo", img=link)
        self.assertEqual(self.preview(), original)
        self.call("geometry_set", img=link, rotate=90)
        self.assertNotEqual(self.preview(), original)
        self.call("reset", img=link)
        self.assertEqual(self.preview(), original)
        self.reject("module_set", img=link, operation="overlay", values={"imgid": host})

    def test_watermark_refresh(self):
        def svg(color):
            return ('<svg xmlns="http://www.w3.org/2000/svg" width="96" height="64">'
                    f'<rect width="96" height="64" fill="{color}"/></svg>')
        source = self.work / "mark.svg"
        source.write_text(svg("red"))
        self.set_values("watermark", filename=str(source), scale=47)
        op = dict(operation="watermark", refresh=True, resolve=True)
        base = self.call("asset_list", **op)
        first = self.preview(400)
        copy = Path(base["asset"])
        self.assertNotEqual(source, copy)
        copy.write_text(svg("blue"))
        changed = self.call("asset_list", **op)
        self.assertNotEqual(base["sha256"], changed["sha256"])
        blue = self.preview(400)
        self.assertNotEqual(blue, first)
        self.call("stop")
        self.assertEqual(self.preview(400), blue)
        source.write_text(svg("yellow"))
        update = self.set_values("watermark", filename=str(source))
        self.assertNotEqual(update["asset"], base["asset"])
        self.assertEqual(copy.read_text(), svg("blue"))
        yellow = self.preview(400)
        self.assertNotEqual(yellow, blue)
        source.write_text("broken")
        self.reject("module_set", operation="watermark", values={"filename": str(source)})
        self.assertEqual(self.preview(400), yellow)
        self.assertEqual(self.call("asset_list", **op)["asset"], update["asset"])
    def test_picker_feedback(self):
        op = dict(operation="exposure")
        control = self.call("picker_list", **op)["controls"][0]
        self.assertTrue(control["available"])
        self.assertNotIn("active", control)
        self.set_values("exposure", exposure=.7)
        spot = dict(**op, control=control["name"], box=dict(left=.42, top=.38, right=.5, bottom=.46))
        correction = self.call("picker_apply", **spot, target=56)
        measure = self.call("picker_apply", **spot, measure=True)
        self.assertEqual(correction["history_end"], measure["history_end"])
        self.assertEqual(measure["history_start"], measure["history_end"])
        if "exposure" in correction["result"]["changed"]:
            self.assertEqual(correction["result"]["changed"]["exposure"], correction["slider_ev"])
        for key in ("slider_ev", "effective_ev", "input_lightness", "output_lightness"):
            self.assertAlmostEqual(correction[key], measure[key], delta=.001, msg=key)
        name = "Lift test v1"
        dup = self.call("image_duplicate", key=name)
        self.assertEqual(dup["image"]["version_name"], name)
        self.assertEqual(self.call("image_duplicate", key=name)["imgid"], dup["imgid"])
        self.call("stop")
        self.assertEqual(self.call("image_info", img=dup["imgid"])["image"]["version_name"], name)
        copies = self.call("images_list")["images"]
        self.assertEqual([x.get("version_name") for x in copies if x["id"] == dup["imgid"]], [name])

    def test_preview_dimensions_and_compound_undo(self):
        op = dict(operation="exposure")
        self.call("mask_add", **op, shape=dict(type="circle", x=.52, y=.46, r=.15))
        geo = self.call("geometry_set", angle=-4, crop=dict(left=.062, top=.05, right=.935, bottom=.96))
        for i, size in enumerate((dict(width=650), dict(height=533), dict(width=444, height=373))):
            fit = self.work / f"fit{i}.jpg"
            again = self.work / f"again{i}.jpg"
            initial = self.call("preview", path=str(fit), **size)
            same = dict(width=initial["width"], height=initial["height"])
            matte = self.call("mask_render", **op, **same)
            repeat = self.call("preview", path=str(again), **same)
            for key in ("width", "height", "full_width", "full_height", "scale"):
                self.assertEqual(initial[key], repeat[key])
                self.assertEqual(initial[key], matte[key])
            self.assertTrue(fit.read_bytes() == again.read_bytes())
        rotated = self.call("geometry_set", rotate=90)
        self.assertEqual(geo["history_end"], rotated["history_start"])
        self.assertGreater(rotated["history_end"], rotated["history_start"] + 1)
        self.call("undo")
        self.call("history_end", end=rotated["history_start"])
        current = self.call("geometry_get")
        for key in ("width", "height", "orientation", "angle", "crop"):
            self.assertEqual(current[key], geo[key])
        self.call("history_end", end=rotated["history_end"])
        self.assertEqual(self.call("geometry_get")["orientation"], rotated["orientation"])

    def test_view_to_sensor(self):
        # Test actual pixels, independent of the path's stored coordinates.
        self.call("geometry_set", rotate=90, flip="horizontal", angle=3)
        self.call("geometry_set", crop=dict(left=.061, top=.093, right=.871, bottom=.89))
        self.set_values("lens", scale=1.18)
        self.set_values("borders", size=.075, aspect=-1, pos_h=.33, pos_v=.42)
        self.set_values("enlargecanvas", percent_left=7.13, percent_right=5, percent_top=11.4, percent_bottom=6)
        g = self.call("geometry_get")
        before = dict(operation="exposure")
        after = dict(operation="colorbalancergb")
        x, y = .39*g["width"], .59*g["height"]
        src = dict(type="circle", x=x, y=y, r=135, border=50)
        for target in (before, after):
            self.call("mask_add", **target, space="pixels", shape=src)
        zoom = dict(width=551, height=523, zoom=1, center_x=.39, center_y=.59)
        full = self.call("mask_render", **before, **zoom)["centroid_pixels"]
        copy = dict(operation="exposure", instance=self.call("module_add", **before)["instance"])
        for i, view in enumerate((dict(width=480, height=480), dict(width=951, height=951),
                                  dict(width=1200, height=1200), zoom)):
            with self.subTest(view=view):
                file = str(self.work / f"matte{i}.png")
                rendered = self.call("mask_render", **before, path=file, **view)
                second = self.call("mask_render", **after, **view)
                location = rendered["centroid_view"]
                # A different intervening preview must not affect conversions.
                self.preview(373)
                pixel = self.call("coords", **{"from": "preview"}, to="pixels", points=[location], **view)["points"][0]
                screen = self.call("coords", **{"from": "pixels"}, to="preview", points=[pixel], **view)["points"][0]
                for a, b in zip(location, screen):
                    self.assertAlmostEqual(a, b, delta=.01)
                settings = {k: v for k, v in view.items() if k not in ("width", "height")}
                added = self.call("mask_import", **copy, path=file, space="preview", **settings)
                imported = self.call("mask_render", **copy, **zoom)
                for result in (pixel, rendered["centroid_pixels"], second["centroid_pixels"], imported["centroid_pixels"]):
                    for actual, expected in zip(result, full):
                        self.assertAlmostEqual(actual, expected, delta=.25)
                self.call("mask_remove", **copy, formid=added["formid"])

    def test_coverage_depth_alpha_and_entries(self):
        import struct
        import zlib

        def png(filename, depth, kind, channel, w=480, h=360):
            def chunk(tag, data):
                return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data))

            hdr = struct.pack(">2I5B", w, h, depth, kind, 0, 0, 0)
            body = b"".join(b"\0" + b"".join(channel(x, y) for x in range(w)) for y in range(h))
            f = self.work / filename
            f.write_bytes(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", hdr)
                          + chunk(b"IDAT", zlib.compress(body)) + chunk(b"IEND", b""))
            return str(f)

        def inside(x, y):
            return 61 <= x < 301 and 104 <= y < 284

        color = png("alpha.png", 8, 6, lambda x, y: bytes([255, 255, 255, 255 if inside(x, y) else 0]))
        linear = png("levels.png", 16, 0, lambda x, y: struct.pack(">H", 40000 if inside(x, y) else 20000))
        op = dict(operation="exposure")
        for mask, opts in [(color, {}), (color, dict(alpha="only")), (linear, dict(threshold=.5))]:
            result = self.call("mask_trace", **op, path=mask, space="raw", **opts)
            self.assertEqual(result["area"], .25)
            self.assertEqual(result["paths"], 1)
        self.reject("mask_trace", **op, path=linear, alpha="only", space="raw")
        self.reject("mask_trace", **op, path=color, mode=8)
        self.reject("mask_trace", **op, path=color, mode=1, alpha="only")
        # A stored PNG larger than a libarchive read block followed by
        # several small entries used to hide subsequent masks on reopen.
        import random
        rng = random.Random(5821)
        noisy = png("texture.png", 8, 0, lambda x, y: rng.randbytes(1))
        entries = []
        for path in (noisy, color, linear):
            item = self.call("mask_import", **op, path=path, space="raw")
            entries.append(item["entry"])
        self.assertEqual(item["bpp"], 16)
        self.call("stop")
        self.assertEqual(len(self.call("raster_list")["entries"]), 3)
        for i, entry in enumerate(entries):
            self.call("raster_export", entry=entry, path=str(self.work / f"stored{i}.png"))
            if i:
                result = self.call("mask_trace", **op, entry=entry)
                self.assertEqual(result["area"], .25)
                self.assertEqual(result["paths"], 1)
        self.reject("mask_trace", **op, entry=entries[-1], space="image")

    def test_panel_actions(self):
        actions = [
            ("colorbalance", "wheel", dict(band="lift"), dict(hue=90, saturation=40, factor=-17)),
            ("channelmixerrgb", "illuminant", {}, dict(hue=320, chroma=30)),
            ("satcurvergb", "protection", {}, dict(center=12, width=5)),
        ]
        for op, action, context, options in actions:
            with self.subTest(op=op):
                args = dict(operation=op, action=action)
                before = self.call("module_action", **args, options=context)
                self.assertFalse(before["applied"])
                result = self.call("module_action", **args, options=dict(**context, **options))
                self.assertTrue(result["applied"])
                self.assertEqual(result["history_start"], before["history_end"])
                self.call("stop")
                saved = self.call("module_action", **args, options=context)
                self.assertFalse(saved["applied"])
                for k, expected in options.items():
                    self.assertAlmostEqual(saved[k], expected, delta=.001)
                self.reject("module_action", **args, options=dict(context, **{next(iter(options)): 500}))

    def test_unit_switch(self):
        self.set_values("bilat", sigma_s="80%")
        change = self.set_values("bilat", mode="s_mode_bilateral", sigma_s="26px", sigma_r="14L*")
        self.assertEqual(change["values"]["sigma_s"], 26)
        self.assertEqual(change["values"]["sigma_r"], 14)
        self.reject("module_set", operation="bilat", values=dict(sigma_s="10%"))
        self.set_values("bilat", mode=1, sigma_s="94%", sigma_r="125%")
        fields = {f["name"]: f.get("display") for f in self.call("get", "bilat")["fields"]}
        self.assertEqual((fields["sigma_s"], fields["sigma_r"]), ("94%", "125%"))

    def test_presets_and_order(self):
        op = dict(operation="exposure")

        def shapes():
            return self.call("mask_list", **op)["shapes"]

        self.set_values("exposure", exposure=1.22)
        self.call("mask_add", **op, shape=dict(type="circle", x=.27, y=.5, r=.16))
        self.call("preset_manage", **op, name="Local", autoapply=True, filter=True,
                  match=dict(maker="%", iso=[0, 50000], formats=["raw", "color"]))
        self.assertEqual(self.call("preset_list", **op)["automatic"], "Local")
        self.call("preset_manage", **op, mode="update", name="Local", settings="keep", rename="New")
        self.call("module_reset", **op)
        self.assertFalse(shapes())
        self.call("preset_apply", **op, name="New")
        self.call("stop")
        self.assertEqual(shapes()[0]["type"], "circle")
        self.call("module_reset", **op)
        self.call("mask_add", **op, shape=dict(type="ellipse", x=.6, y=.6, ra=.2, rb=.14))
        self.call("blend_set", **op, values=dict(mask_lock=True))
        locked = shapes()
        self.assertEqual(self.call("preset_apply", **op, automatic=True)["name"], "New")
        self.assertEqual(shapes(), locked)
        self.assertTrue(self.call("module_reset", **op)["mask_locked"])
        self.assertEqual(shapes(), locked)
        self.call("preset_manage", **op, mode="delete", name="New")
        self.call("module_add", **op, key="second")

        def order():
            modules = self.call("order_get", moves=op)["modules"]
            self.assertTrue(any(m["before"] for m in modules))
            return [(m["operation"], m["instance"]) for m in modules]

        saved = order()
        self.call("preset_manage", operation="ioporder", name="Mixed")
        self.call("order_set", name="legacy")
        self.assertNotEqual(order(), saved)
        self.call("order_set", name="Mixed")
        self.call("stop")
        self.assertEqual(order(), saved)
        self.call("preset_manage", operation="ioporder", name="Mixed", mode="delete")

    def test_style_exchange(self):
        self.set_values("exposure", exposure=2)
        self.call("mask_add", operation="exposure", shape=dict(type="circle", x=.2, y=.4, r=.15))
        style = self.call("style_create", name="test|one", modules=["exposure"], module_order=True)
        self.set_values("exposure", exposure=1.65)
        self.set_values("colorbalancergb", chroma_global=.22)
        end = self.call("history_list")["history_end"]
        name = "test|two"
        self.call("style_update", name=style["name"], rename=name, description="Revised",
                  items=[dict(num=style["items"][0]["num"], step=end-2), dict(step=end-1)])
        path = str(self.work / "test.dtstyle")
        self.call("style_export", name=name, path=path)
        self.reject("style_export", name=name, path=path)
        self.call("style_delete", name=name)
        self.call("style_import", path=path)
        loaded = self.call("style_list", filter=name)["styles"][0]
        self.assertEqual(loaded["description"], "Revised")
        self.assertEqual({item["operation"] for item in loaded["items"]}, {"colorbalancergb", "exposure"})
        dest = self.probe.duplicate()
        self.call("style_apply", name=name, imgids=[dest])
        self.call("stop")
        self.assertEqual(len(self.call("mask_list", img=dest, operation="exposure")["shapes"]), 1)
        self.assertEqual(self.preview(540, dest), self.preview(540, self.id))

    def test_harmony_guide(self):
        def action(verb="guide", **options):
            return self.call("module_action", operation="colorharmonizer", action=verb, options=options)

        read = action("detect", apply=False, histogram=True)
        self.assertFalse(read["applied"])
        self.assertEqual(len(read["histogram"]), 360)
        detected = action("detect")
        self.assertEqual(detected["module_guide"]["type"], detected["rule"])
        self.assertEqual(action(sync="push")["guide"], detected["module_guide"])
        self.call("stop")
        self.assertEqual(action()["guide"], detected["module_guide"])
        action(sync="pull", type="triad", rotation=70, width="line")
        self.assertTrue(action(sync="on")["sync"])
        self.set_values("colorharmonizer", anchor_hue=.8, rule=4)
        self.assertEqual(action()["guide"]["type"], "split_complementary")
        custom = action(angles=[5, 80, 185, 215])
        self.call("stop")
        self.assertEqual(action()["guide"]["angles"], custom["module_guide"]["angles"])
        self.assertFalse(action(sync="off")["sync"])

    def test_export_plugins(self):
        self.call("mask_add", operation="exposure", shape=dict(type="circle", x=.3, y=.3, r=.1))
        tests = {
            "jpeg": ("jpg", dict(quality=91, codec=dict(subsample=444), metadata="none", profile="adobergb")),
            "tiff": ("tif", dict(bpp=16, masks=True, codec=dict(compress="predictor", compresslevel=4))),
            "png": ("png", dict(bpp=16, codec=dict(compression=2), metadata="none")),
            "j2k": ("jp2", dict(quality=98)),
            "webp": ("webp", dict(quality=88, codec=dict(comp_type="lossy", hint="photo"))),
            "avif": ("avif", dict(bpp=10, codec=dict(compression_type="lossy", subsample="444"))),
            "heif": ("heic", dict(bpp=10, codec=dict(compression_type="lossy", subsample="444"))),
            "jpegxl": ("jxl", dict(bpp=16, codec=dict(effort=3, tier=1, pixel_type=True))),
            "exr": ("exr", dict(bpp=16, masks=True, codec=dict(compression="zip"))),
            "xcf": ("xcf", dict(bpp=16, masks=True)),
            "pdf": ("pdf", dict(codec=dict(dpi=72, title="Example", orientation="landscape"))),
            "pfm": ("pfm", {}), "ppm": ("ppm", {}),
        }
        formats = {f["name"] for f in self.call("export_formats")["formats"]}
        self.assertTrue(formats.issuperset({"jpeg", "tiff", "png"}))
        for name in sorted(formats):
            with self.subTest(name=name):
                suffix, options = tests[name]
                dest = self.work / f"photo.{suffix}"
                saved = self.call("export", path=str(dest), max_width=420, max_height=420, **options)
                self.assertEqual(saved["format"], name)
                self.assertEqual(saved["masks"], options.get("masks", False))
                self.assertGreater(dest.stat().st_size, 100)
                if name == "png":
                    self.assertEqual(dest.read_bytes()[24], 16)
                if name == "jpeg":
                    data = dest.read_bytes()
                    self.assertEqual(saved["metadata_flags"], 0)
                    self.assertNotIn(b"Exif\0\0", data)
                    self.assertIn(b"ICC_PROFILE", data)
                    self.assertEqual(data[data.index(b"\xff\xc0")+11], 0x11)
        self.reject("export", path=str(self.work / "invalid.jpg"), masks=True)
        self.reject("export", path=str(self.work / "invalid.png"), codec={"compression": 11})

    @unittest.skipUnless(os.getenv("DT_TEST_MODELS"), "set DT_TEST_MODELS to a directory of downloaded models")
    def test_optional_models(self):
        self.call("stop")
        shutil.copytree(os.environ["DT_TEST_MODELS"], self.work / "catalog/data/darktable/models", dirs_exist_ok=True)
        self.call("open", str(self.probe.photo))
        tasks = {m["task"] for m in self.call("models")["models"] if m["active"]}
        self.assertTrue(tasks.issuperset({"mask", "denoise", "rawdenoise", "upscale"}))
        op = dict(operation="exposure")
        points = [dict(x=.454, y=.447, include=True)]
        mask = self.call("mask_ai", **op, points=points, key="portrait")
        self.assertTrue(mask["created"])
        self.assertFalse(self.call("mask_ai", **op, points=points, key="portrait")["created"])
        self.call("stop")
        self.assertGreater(self.call("mask_render", **op, width=600, height=600)["alpha_max"], 0)
        more = [dict(x=.519, y=.75, include=False)]
        edited = self.call("mask_ai", **op, formid=mask["formid"], points=more, append=True, passes=2)
        self.assertEqual(edited["prompt_count"], 2)
        self.assertEqual(edited["formid"], mask["formid"])
        saved = self.call("mask_list", **op)["shapes"][0]["prompts"]
        for a, b in zip(saved, points + more):
            self.assertEqual(a["include"], b["include"])
            for key in ("x", "y"):
                self.assertAlmostEqual(a[key], b[key], places=5)
        raw = self.call("restore", path=str(self.work / "noise.jpg"), task="rawdenoise",
                        preview="both", x=.45, y=.45, width=192, height=192)
        self.assertEqual((raw["width"], raw["height"]), (384, 192))
        small = self.call("export", path=str(self.work / "small.png"), max_width=400, max_height=400, bpp=16)
        ref = self.call("open", small["file"])["imgid"]
        for task, scale, opts in (("denoise", 1, dict(strength=47)), ("upscale", 2, dict(scale=2))):
            out = str(self.work / f"{task}.tiff")
            self.call("restore", img=ref, path=out, task=task, bpp=16, **opts)
            opened = self.call("open", out)
            self.assertEqual(opened["render_width"], scale * small["width"])
            self.assertEqual(opened["render_height"], scale * small["height"])


    def test_cropped_preview_mapping(self):
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=.75)
        bounds = self.call("mask_render", **op, width=480, height=480)["bounds"]
        self.assertEqual(bounds, dict(left=0, top=0, right=1, bottom=1))
        self.assertEqual(self.call("geometry_set", autocrop=False)["autocrop"], "ASHIFT_CROP_OFF")
        self.call("geometry_set", rotate=90, angle=-2.7, autocrop=True,
                  crop=dict(left=.08, top=.09, right=.86, bottom=.92))
        self.set_values("borders", size=.081, aspect=-1, pos_h=.2)
        self.set_values("enlargecanvas", percent_left=15, percent_top=7.5)
        self.set_values("lens", scale=1.15)
        geo = self.call("geometry_get")
        self.assertEqual(geo["autocrop"], "ASHIFT_CROP_LARGEST")
        x, y = geo["width"]*.525, geo["height"]*.493
        self.call("mask_add", **op, space="pixels", shape=dict(type="circle", x=x, y=y, r=88, border=16))
        dest = dict(**op, instance=self.call("module_add", **op, key="copy")["instance"])
        ref = self.preview(345)
        view = dict(width=690, height=392, zoom=.27, uncropped=True, center_x=.5, center_y=.5)
        path = str(self.work / "uncropped.png")
        pixels = self.call("mask_render", **view, **op, path=path)
        point = pixels["centroid_view"]
        coords = self.call("coords", **view, **{"from": "preview"}, to="pixels", points=[point])
        self.assertTrue(coords["uncropped"])
        for value, expected in zip(coords["points"][0], (x, y)):
            self.assertAlmostEqual(value, expected, delta=.3)
        box = dict(left=4, top=6, right=9, bottom=12)
        data = self.call("sample", **view, points=[point], boxes=[{}, box], blend_of=op, space="preview", radius=0)
        self.assertAlmostEqual(data["points"][0]["blend"]["alpha"], 1)
        self.assertAlmostEqual(data["boxes"][0]["blend"]["alpha"], pixels["alpha"])
        self.assertEqual(data["boxes"][1]["pixels"], 30)
        self.reject("mask_import", **dest, path=path, uncropped=True, space="image")
        for action in ("mask_import", "mask_trace"):
            by = {k: v for k, v in view.items() if k not in ("width", "height")}
            form = self.call(action, **dest, path=path, space="preview", **by)
            if action == "mask_import":
                self.assertTrue(form["resampled"])
            rendered = self.call("mask_render", **dest, width=320, height=320, zoom=1, center_x=.525, center_y=.493)
            for value, expected in zip(rendered["centroid_pixels"], (x, y)):
                self.assertAlmostEqual(value, expected, delta=.35 if action == "mask_import" else 2)
            self.call("mask_remove", **dest, formid=form["formid"])
        self.assertEqual(self.preview(345), ref)
        self.assertEqual(self.call("geometry_get")["width"], geo["width"])

    def test_manual_settings(self):
        def fields(op):
            return {f["name"]: f for f in self.call("module_get", operation=op)["fields"]}

        default = fields("filmicrgb")["output_power"]["value"]
        self.set_values("filmicrgb", output_power=default)
        self.assertTrue(fields("filmicrgb")["auto_hardness"]["value"])
        manual = 4.4 if abs(default - 4.4) > .1 else 3.7
        self.reject("module_set", operation="filmicrgb", values=dict(output_power=manual, auto_hardness=True))
        self.set_values("filmicrgb", output_power=manual)
        self.assertFalse(fields("filmicrgb")["auto_hardness"]["value"])
        self.set_values("retouch", num_scales=6, merge_from_scale=3)
        self.assertEqual(fields("retouch")["merge_from_scale"]["max"], 6)
        for op, name, menu in (("colorin", "type", "input"), ("colorin", "type_work", "working"),
                               ("colorout", "type", "output")):
            choices = {e["name"] for e in fields(op)[name]["values"] if e.get("available")}
            profiles = self.call("asset_list", operation=op)[menu]
            self.assertEqual(choices, {e["type"] for e in profiles if e["type"] != "DT_COLORSPACE_FILE"})
        self.reject("module_set", operation="temperature", values=dict(preset=1))
        presets = self.call("asset_list", operation="temperature")["presets"]
        if presets:
            selected = self.set_values("temperature", preset=presets[0]["preset"])
            self.assertEqual(selected["selected"], presets[0]["name"])
            self.assertEqual(selected["coefficients"][:3],
                             [fields("temperature")[k]["value"] for k in ("red", "green", "blue")])
        self.set_values("temperature", preset=3)
        self.call("stop")
        self.assertAlmostEqual(fields("filmicrgb")["output_power"]["value"], manual, places=5)
        wb = fields("temperature")
        self.assertEqual(wb["preset"]["value"], 3)
        self.assertIsNotNone(wb["various"]["value"])

    def test_lens_lookup(self):
        # Some model names in the camera menu are parsed differently when
        # used as renderer queries. Always check the actual reopened record.
        model = "AF 56/1.4 XF"
        matches = self.call("asset_list", operation="lens", camera="Canon EOS R7", limit=500)
        names = [entry["model"] for entry in matches["lenses"]]
        if model not in names:
            model = names[0]
        result = self.set_values("lens", camera="Canon EOS R7", lens=model)
        self.assertEqual(result["matched_lens"], model)
        self.call("stop")
        actual = self.call("asset_list", operation="lens", lens=model, limit=500)
        self.assertEqual(actual["matched_lens"], model)
        self.assertIn(model, [entry["model"] for entry in actual["lenses"]])
        self.assertEqual(actual["distortion"], result["distortion"])
        self.assertEqual(actual["vignetting"], result["vignetting"])
        self.assertEqual(actual["tca"], result["tca"])

    def test_diagnostic_views(self):
        # Ask the public schema for every advertised view. A display change
        # must not enter history or stay active for the next normal preview.
        setup = {
            "highlights": dict(mode=4),
            "demosaic": dict(demosaicing_method="DT_IOP_DEMOSAIC_RCD_DUAL", cs_enabled=True, cs_boost=.15),
            "filmicrgb": dict(enable_highlight_reconstruction=True),
            "colorequal": dict(sat_red=1.4, hue_red=8, bright_red=1.25),
        }
        count = 0
        for module in self.call("module_list", all=True)["modules"]:
            if module["instance"]:
                continue
            op = module["operation"]
            diag = self.call("module_get", operation=op).get("diagnostic")
            if not diag:
                continue
            n = self.probe.duplicate()
            if op in setup:
                self.call("module_set", img=n, operation=op, values=setup[op])
            if op == "retouch":
                self.call("retouch_scales", img=n, num_scales=4, curr_scale=2)
                spot = dict(algorithm="clone", x=.4, y=.6, r=.06, sx=.3, sy=.35, scale=2)
                self.call("retouch_add", img=n, spots=[spot])
            if op == "rasterfile":
                plane = str(self.work / "sample.png")
                self.call("mask_add", img=n, operation="exposure", shape=dict(type="circle", x=.5, y=.4, r=.15))
                self.call("mask_render", img=n, operation="exposure", path=plane, width=480, height=480)
                self.call("mask_import", img=n, operation=op, path=plane, space="image")
            initial = self.preview(img=n)
            history = self.call("history_list", img=n, details=True)
            for view in diag["views"].split():
                with self.subTest(module=op, view=view):
                    opts = dict(operation=op, view=view)
                    if op == "zonesystem":
                        opts.update(zone=3)
                    if op == "retouch" and view in ("scale", "mask"):
                        opts.update(scale=2)
                        if view == "scale":
                            opts.update(levels="auto")
                    if op == "overexposed":
                        opts.update(lower=-6, upper=68, color="purplegreen", profile="working")
                    if op == "rawoverexposed":
                        opts.update(threshold=.25, color="black")
                    path = self.work / f"diag-{op}-{view}.jpg"
                    response = self.call("preview", str(path), diagnostic=opts, img=n, width=480, height=480)
                    self.assertEqual(response["diagnostic"]["operation"], op)
                    self.assertEqual(response["diagnostic"]["view"], view)
                    self.assertGreater(path.stat().st_size, 100)
                    if view == "variance":
                        self.assertEqual(len(response["diagnostic"]["variance"]), 3)
                    count += 1
            self.assertEqual(self.call("history_list", img=n, details=True), history, op)
            self.assertEqual(self.preview(img=n), initial, op)
        self.assertGreaterEqual(count, 43)

    def test_auto_levels_and_exposure(self):
        for op in ("rgblevels", "basicadj", "levels"):
            with self.subTest(module=op):
                n = self.probe.duplicate()
                args = dict(operation=op, img=n, action="auto")
                full = self.call("module_action", **args)
                self.assertEqual(full["input_box"], [0, 0, 1, 1])
                box = [.38, .42, .6, .69]
                region = self.call("module_action", **args, options=dict(box=box))
                for v, expected in zip(region["input_box"], box):
                    self.assertAlmostEqual(v, expected, delta=.001)
                self.assertNotEqual(full["changed"], region["changed"])
                if op == "rgblevels":
                    self.call("module_set", img=n, operation=op, values=dict(autoscale=1))
                    result = self.call("module_action", **args, options=dict(channel="blue", box=box))
                    self.assertNotEqual(result["changed"]["levels"][2], [0, .5, 1])
        for values in (dict(exposure=2.1, compensate_exposure_bias=False),
                       dict(mode=1, deflicker_percentile=45., deflicker_target_level=-3.)):
            self.set_values("exposure", **values)
            actual = self.call("module_action", operation="exposure", action="effective")
            agx = self.call("module_action", operation="agx", action="read_exposure")
            self.assertAlmostEqual(agx["effective_ev"], actual["effective_ev"], places=5)
        for name in ("smooth", "blender", "unmodified", "from_pre"):
            self.call("module_action", operation="agx", action="primaries", options=dict(name=name))
        for op in ("agx", "filmicrgb"):
            curve = self.call("module_action", operation=op, action="curve")
            self.assertFalse(curve["applied"])
            self.assertEqual(len(curve["curve"]), 257)
        self.set_values("filmic", black_point_source=-2, white_point_source=2, latitude_stops=12)
        self.set_values("filmic", security_factor=-50)
        value = self.call("module_get", operation="filmic", fields=["latitude_stops"])["fields"][0]["value"]
        self.assertAlmostEqual(value, 1.98, places=5)

    def test_native_adjustments(self):
        def action(module, verb, **opts):
            return self.call("module_action", operation=module, action=verb, options=opts)

        highlights = action("highlights", "auto_disable")
        self.assertEqual(highlights["clipped"], self.call("module_get", operation="highlights")["enabled"])
        for command in ("auto_exposure", "auto_contrast"):
            result = action("toneequal", command)
            self.assertLess(result["low_ev"], result["high_ev"])
        start = action("toneequal", "curve")["curve_ev"]
        self.assertEqual(len(start), 65)
        action("toneequal", "adjust", point=[.33, .25], delta=.3)
        self.assertNotEqual(start, action("toneequal", "curve")["curve_ev"])
        action("toneequal", "adjust", ev=-2, delta=-.1)
        histogram = action("satcurvergb", "histogram")
        self.assertEqual(sum(histogram["bins"]), histogram["width"] * histogram["height"])
        self.assertEqual(len(histogram["bins"]), 256)
        eq = action("colorequal", "adjust", point=[.45, .45], delta=15)
        self.assertNotEqual(eq["before"], eq["after"])
        before = self.call("curve_get", operation="colorzones")
        action("colorzones", "adjust", channel="chroma", x=.55, y=.67, radius=.25)
        self.assertNotEqual(before, self.call("curve_get", operation="colorzones"))
        target = [60, 23, 207]
        action("colorchecker", "patch", index=0, lch=target)
        source = self.probe.duplicate()
        self.call("module_set", img=source, operation="exposure", values=dict(exposure=-1.6))
        action("colormapping", "source", source=source)
        self.assertTrue(action("colormapping", "target")["ready"])
        palette = action("colormapping", "stats", histogram=True)
        for key in ("inverse_source", "target_cdf"):
            self.assertEqual(len(palette[key]), 2048)
        self.call("stop")
        self.assertEqual(action("colormapping", "stats", histogram=True), palette)
        patch = action("colorchecker", "patch", index=0)
        for v, expected in zip(patch["target_lch"], target):
            self.assertAlmostEqual(v, expected, places=3)

    def test_camera_actions(self):
        def action(module, command, **options):
            return self.call("module_action", operation=module, action=command, options=options)

        wb = action("temperature", "temperature", kelvin=5300, tint=1.12)
        self.assertAlmostEqual(wb["kelvin"], 5300, delta=5)
        self.assertAlmostEqual(wb["tint"], 1.12, delta=.01)
        action("temperature", "preset", name="as_shot")
        choices = self.call("asset_list", operation="temperature")["presets"]
        if choices:
            preset = choices[0]
            tuning = preset["tunings"][0]
            action("temperature", "preset", name=preset["name"], tuning=tuning)
            self.call("stop")
            actual = self.call("asset_list", operation="temperature")
            self.assertEqual((actual["selected"], actual["tuning"]), (preset["name"], tuning))
        noise = self.call("asset_list", operation="denoiseprofile")
        name = noise["profiles"][-1]["name"] if noise["profiles"] else "generic"
        action("denoiseprofile", "profile", name=name)
        self.assertEqual(self.call("asset_list", operation="denoiseprofile")["selected"], name)
        action("denoiseprofile", "profile", name="auto")
        self.assertEqual(self.call("asset_list", operation="denoiseprofile")["selected"], "auto")

    def test_ashift_detection(self):
        def detect(**options):
            return self.call("module_action", operation="ashift", action="detect", options=options)

        initial = self.call("history_list", details=True)
        lines = detect(limit=3)
        self.assertEqual(len(lines["lines"]), 3)
        self.assertFalse(lines["applied"])
        all_ids = detect(ransac=False, limit=0)["selected"]
        part = detect(select=all_ids[:3], exclude=all_ids[1:2])
        self.assertEqual(set(part["selected"]), {all_ids[0], all_ids[2]})
        self.reject("module_action", operation="ashift", action="detect", options=dict(select=[-1]))
        self.assertEqual(self.call("history_list", details=True), initial)
        result = detect(fit="auto", select=lines["selected"], lens_shift=False)
        self.assertTrue(result["applied"])
        self.assertIn("rotation", result["changed"])
        saved = self.preview()
        self.call("stop")
        self.assertEqual(saved, self.preview())

    @unittest.skipUnless(os.getenv("DT_TEST_FILM_PACK"), "set DT_TEST_FILM_PACK for local film stocks")
    def test_film_stocks(self):
        self.call("stop")
        shutil.copytree(os.environ["DT_TEST_FILM_PACK"], self.work / "catalog/data/darktable/spektrafilm",
                        dirs_exist_ok=True)
        op = dict(operation="spektrafilm")

        def action(command, **options):
            return self.call("module_action", **op, action=command, options=options)

        assets = self.call("asset_list", **op)
        self.assertTrue(assets["loaded"])
        action("select", film="kodak_doublex", paper="auto", format="6x6", table="hanatos2025")
        first = self.preview()
        self.set_values("spektrafilm", grain_on=True, grain_amount=1.6, exposure_ev=.65)
        for section in assets["sections"]:
            action("reset", section=section)
        settings = {f["name"]: f["value"] for f in self.call("module_get", **op)["fields"]}
        self.assertTrue(settings["grain_on"])
        self.assertEqual(settings["exposure_ev"], 0)
        self.assertEqual(action("select", film="Fujifilm Provia 100F")["paper"], "scan")
        self.assertEqual(action("select", film="kodak_gold_200", paper="kodak_2383")["paper"], "kodak_2383")
        final = self.preview()
        self.assertNotEqual(first, final)
        self.call("stop")
        self.assertEqual(final, self.preview())

    def test_restart_while_undone(self):
        # Redo must keep the actual mask, even when the current position
        # predates the very first mask on this image.
        op = dict(operation="exposure")
        self.set_values("exposure", exposure=.83)
        before = self.preview()
        shape = dict(type="circle", x=.42, y=.48, r=.19, border=.05)
        added = self.call("mask_add", **op, shape=shape, key="face")
        masked = self.preview()
        self.assertNotEqual(masked, before)
        plane = self.call("mask_render", **op, width=360, height=540)
        self.assertTrue(0 < plane["alpha"] < .25)
        self.call("undo")
        self.call("stop")
        fork = self.call("image_duplicate", key="undone")["imgid"]
        path = str(self.work / "undone.xmp")
        self.call("xmp_export", path=path)
        sidecar = self.call("xmp_import", path=path)["imgid"]
        for n in (self.id, fork, sidecar):
            with self.subTest(copy=n):
                self.assertEqual(self.preview(img=n), before)
                self.assertEqual(self.call("mask_list", img=n, **op)["shapes"], [])
                self.call("redo", img=n)
                result = self.call("mask_render", img=n, **op, width=360, height=540)
                self.assertEqual(plane["alpha"], result["alpha"])
                self.assertEqual(masked, self.preview(img=n))
                self.assertEqual(self.call("mask_list", img=n, **op)["shapes"][0]["formid"], added["formid"])
        self.call("undo", img=fork)
        self.call("stop")
        self.call("module_set", img=fork, **op, values=dict(exposure=.32))
        self.reject("redo", img=fork)
        self.assertEqual(self.call("mask_list", img=fork, **op)["shapes"], [])
        self.assertEqual(self.preview(img=self.id), masked)

    def test_restore_mask_steps(self):
        n = self.id
        op = dict(operation="exposure", instance=self.call("module_add", operation="exposure", key="fill")["instance"])
        self.call("module_set", **op, values=dict(exposure=.52))

        def state():
            return (self.call("mask_list", **op, space="raw")["shapes"],
                    self.call("mask_render", **op, width=480, height=480)["alpha"],
                    self.call("retouch_list", space="raw")["spots"], self.preview(img=n))

        def ranges(outer):
            return dict(parametric=dict(g_in=dict(range=[2, 7, 13, outer])))

        first = self.call("mask_add", **op, shape=dict(type="parametric", **ranges(32)), key="cheek")
        narrow = state()
        second = self.call("mask_set", **op, formid=first["formid"], shape=ranges(48))
        wide = state()
        self.assertNotEqual(narrow[1], wide[1])
        self.call("undo")
        self.call("stop")
        self.assertEqual(narrow, state())
        self.assertEqual(self.call("redo")["history_end"], second["history_end"])
        self.assertEqual(wide, state())
        ellipse = dict(type="ellipse", x=.42, y=.51, ra=.25, rb=.17, rotation=18, border=.04)
        self.call("mask_add", **op, shape=ellipse, combine="intersection")
        end = self.call("retouch_add", spots=[dict(algorithm="clone", x=.5, y=.45, r=.03, sx=.6, sy=.43)])
        final = state()
        self.call("history_end", end=first["history_end"])
        self.call("stop")
        self.assertEqual(narrow, state())
        self.call("history_end", end=end["history_end"])
        self.assertEqual(final, state())
        self.call("stop")
        self.assertEqual(final, state())

    def test_empty_mask_library(self):
        op = dict(operation="exposure")
        circle = dict(type="circle", x=.42, y=.48, r=.19, border=.05)

        def library(img):
            return [f["formid"] for f in self.call("mask_library", img=img)["forms"]]

        start = self.call("mask_add", **op, shape=circle)["formid"]
        self.call("mask_remove", **op, formid=start)
        self.call("module_reset", **op)
        unused = [f["formid"] for f in self.call("mask_library", unused=True)["forms"]]
        self.assertIn(start, unused)
        for form in unused:
            self.call("mask_forget", formid=form)
        self.assertEqual(library(self.id), [])
        self.call("undo")
        self.call("stop")
        self.assertEqual(library(self.id), [unused[-1]])
        self.call("redo")
        self.call("stop")
        self.assertEqual(library(self.id), [])
        path = str(self.work / "empty.xmp")
        self.call("xmp_export", path=path)
        sidecar = self.call("xmp_import", path=path)["imgid"]
        self.assertEqual(library(sidecar), [])
        self.call("history_compress", img=self.id)
        self.call("stop")
        self.assertEqual(library(self.id), [])

        # Compression discards future snapshots, and keeps a live one intact.
        m = self.probe.duplicate()
        self.call("mask_add", img=m, **op, shape=circle)
        self.call("undo", img=m)
        self.call("history_compress", img=m)
        self.reject("redo", img=m)
        self.call("mask_add", img=self.id, **op, shape=circle)
        view = dict(img=self.id, **op, width=480, height=480)
        alpha = self.call("mask_render", **view)["alpha"]
        self.assertTrue(0 < alpha < 1)
        self.call("history_compress", img=self.id)
        self.call("stop")
        self.assertEqual(library(m), [])
        self.assertEqual(self.call("mask_render", **view)["alpha"], alpha)

    def test_new_mask_ids_after_restart(self):
        # Creating groups consumes ids faster than loading them. When the
        # worker reopens, fresh candidates can coincide with saved ids.
        op = dict(operation="exposure")
        circle = dict(type="circle", x=.41, y=.4, r=.08)
        inner = dict(type="group", members=[circle])
        pair = dict(type="group", members=[inner])
        root = self.call("mask_add", **op, shape=dict(type="group", members=[pair] * 5))["formid"]

        def ids():
            values = [f["formid"] for f in self.call("mask_library")["forms"]]
            self.assertEqual(len(values), len(set(values)))
            return set(values)

        known = ids()
        self.call("stop")
        self.assertEqual(known, ids())
        new = []
        for i in range(16):
            cid = self.call("mask_add", **op, to=root, shape=dict(circle, x=.1+.04*i))["formid"]
            self.assertNotIn(cid, known)
            known.add(cid)
            new.append(cid)
        self.reject("mask_attach", **op, to=root, formid=new[0])
        self.call("stop")
        self.assertEqual(ids(), known)
        children = self.call("mask_list", **op)["shapes"][0]["members"]
        self.assertEqual([f["formid"] for f in children[5:]], new)
        self.assertTrue(all(f["parent"] == root for f in children))

    def test_unviewed_targets(self):
        op = dict(operation="exposure", instance=self.call("module_add", operation="exposure", key="face")["instance"])
        self.call("module_set", **op, values=dict(exposure=.52))
        self.call("mask_add", **op, shape=dict(type="circle", x=.41, y=.44, r=.15))
        self.call("style_create", name="face only", modules=[op])
        expected = self.preview()

        def instances(img):
            return [(m["instance"], m["name"]) for m in self.call("module_list", img=img)["modules"]
                    if m["operation"] == "exposure"]

        source = instances(self.id)
        for mode in ["match", "new", "style"]:
            with self.subTest(mode=mode):
                targets = [self.probe.duplicate(), self.probe.duplicate()]
                self.preview(img=targets[1])
                if mode == "style":
                    self.call("style_apply", name="face only", imgids=targets)
                else:
                    self.call("history_paste", imgids=targets, instances=mode, modules=[op], **{"from": self.id})
                for img in targets:
                    self.assertEqual(instances(img), source)
                    self.assertEqual(self.preview(img=img), expected)

    def test_pixel_mask_styles(self):
        op = dict(operation="exposure", instance=self.call("module_add", operation="exposure", key="face")["instance"])
        self.call("module_set", **op, values=dict(exposure=.52))
        old = self.call("style_create", name="old", modules=[op])
        self.call("mask_add", operation="colorbalancergb", shape=dict(type="circle", x=.41, y=.44, r=.15))
        path = str(self.work / "selection.png")
        self.call("mask_render", operation="colorbalancergb", width=640, height=640, path=path)
        last = self.call("mask_import", **op, path=path, space="preview")["history_end"] - 1
        update = dict(name="old", items=[dict(num=old["items"][0]["num"], step=last)])
        for method, args in [("style_create", dict(name="test", modules=[op])), ("style_update", update),
                             ("preset_manage", dict(name="local", **op))]:
            with self.subTest(method=method):
                issue = self.call(method, **args, allow_error=True)
                self.assertIn("history_paste", issue["error"])
                self.assertIn("omit_pixels", issue["error"])
                result = self.call(method, **args, omit_pixels=True)
                self.assertIn("exposure", result["omitted_pixel_masks"])
        # Regular steps in the same photo can still travel as a style.
        self.call("style_create", name="circle", modules=["colorbalancergb"])
        self.call("stop")
        marked = self.probe.duplicate()
        for name in ("old", "test"):
            result = self.call("style_apply", name=name, imgids=[marked], masks="copy")
            self.assertIn("empty saved mask", str(result["messages"]))
        result = self.call("preset_apply", operation="exposure", img=marked, name="local")
        self.assertIn("empty saved mask", str(result["messages"]))

        # Selective history paste carries actual pixels to a different original.
        other = self.work / ("second" + self.probe.photo.suffix)
        shutil.copyfile(self.probe.photo, other)
        target = self.call("open", str(other))["imgid"]
        self.call("history_paste", imgids=[target], masks="copy", modules=[op], **{"from": self.id})
        self.call("stop")
        view = dict(**op, width=640, height=640)
        source = self.call("mask_render", img=self.id, **view)
        clone = self.call("mask_render", img=target, **view)
        self.assertTrue(0 < source["alpha"] < 1)
        self.assertEqual(source["alpha"], clone["alpha"])
        self.assertEqual(source["centroid_pixels"], clone["centroid_pixels"])

    def transformed_frame(self):
        self.call("geometry_set", rotate=90, flip="horizontal", angle=3.2,
                  crop=dict(left=.08, right=.93, top=.12, bottom=.90))
        self.set_values("ashift", lensshift_v=.093, lensshift_h=-.04, shear=.027, rotation=4.5)
        self.set_values("lens", scale=1.11)
        frame = self.call("geometry_get")
        return frame["width"], frame["height"]

    def test_layered_mask(self):
        compare = self.fixture_tool("mask_layer", "libpng")
        self.set_values("exposure", exposure=.84)
        w, h = self.transformed_frame()
        op = dict(operation="exposure")
        shape = dict(type="ellipse", x=w*.2, y=h*.31, ra=120, rb=55, rotation=47, border=18)
        selected = self.call("mask_add", **op, space="pixels", shape=shape, opacity=.81)
        self.call("mask_transform", **op, formid=selected["formid"], dx=1, dy=-1)
        self.call("stop")
        for size in (1200, max(w, h)):
            with self.subTest(size=size):
                mask = str(self.work / f"mask-{size}.png")
                photo = str(self.work / f"photo-{size}.tiff")
                plane = self.call("mask_render", **op, width=size, height=size, path=mask)
                self.assertAlmostEqual(plane["alpha_max"], .81, places=5)
                self.assertGreater(plane["alpha"], 0)
                self.call("export", path=photo, max_width=size, max_height=size, bpp=16, masks=True,
                          metadata="none", codec=dict(compress="predictor", compresslevel=3))
                changed, peak = map(int, subprocess.check_output([compare, mask, photo], text=True).split())
                self.assertLessEqual(peak, 1, f"{changed} different pixels, maximum 16-bit error {peak}")

    def test_repeated_nudges(self):
        import math

        w, h = self.transformed_frame()
        grid = [[i*w/20, j*h/20] for i in range(1, 20) for j in range(1, 20)]

        def coords(pts, src, dest):
            return self.call("coords", points=pts, to=dest, **{"from": src})["points"]

        for via in ("raw", "image"):
            back = coords(coords(grid, "pixels", via), via, "pixels")
            self.assertEqual(len(grid), len(back))
            self.assertLess(max(map(math.dist, grid, back)), .005)
        op = dict(operation="exposure")
        ellipse = dict(type="ellipse", x=w*.2, y=h*.31, ra=120, rb=55, rotation=47, border=18)
        key = self.call("mask_add", **op, space="pixels", shape=ellipse)["formid"]

        def check(shift):
            state = self.call("mask_list", **op, space="pixels")["shapes"][0]
            for axis, offset in (("x", shift), ("y", -shift)):
                self.assertAlmostEqual(state[axis], ellipse[axis]+offset, delta=.01)
            for attr in ("ra", "rb", "rotation", "border"):
                self.assertAlmostEqual(state[attr], ellipse[attr], delta=.01)

        for i in range(20):
            self.call("mask_transform", **op, formid=key, dx=1, dy=-1)
            if i == 0:
                check(1)
            self.call("mask_transform", **op, formid=key, dx=-1, dy=1)
        self.call("stop")
        check(0)

    def test_soft_proof(self):
        import hashlib

        self.set_values("colorbalancergb", chroma_global=.85)
        history = self.call("history_list", details=True)
        plain = self.preview(600)

        def render(key, profile, intent, bpc, gamut=False):
            proof = dict(profile=profile, intent=intent, bpc=bpc, gamut=gamut)
            path = self.work / (key + ".jpg")
            self.call("preview", str(path), width=600, height=600, quality=95, proof=proof)
            sampled = self.call("sample", width=600, height=600, points=[[.3, .3]], proof=proof)
            self.assertEqual(sampled["proof_intent"], intent)
            self.assertEqual(sampled["proof_bpc"], bpc)
            self.assertEqual(sampled["gamut"], gamut)
            self.assertTrue(sampled["proof"])
            self.assertEqual(len(sampled["points"][0]["lab"]), 3)
            self.assertEqual(self.preview(600), plain)
            return path.read_bytes()

        render("adobe", "adobergb", "absolute", False)
        render("p3", "Display_P3", "perceptual", True)
        gamut = render("gamut", "srgb", "relative", True, True)
        self.assertNotEqual(hashlib.sha256(gamut).hexdigest(), plain)
        profile = Path("/System/Library/ColorSync/Profiles/Generic CMYK Profile.icc")
        if profile.is_file():
            cmyk = render("press", str(profile), "relative", True)
            self.assertNotEqual(hashlib.sha256(cmyk).hexdigest(), plain)
        self.reject("sample", points=[[.3, .3]], proof=dict(profile="unknown"))
        self.assertEqual(self.call("history_list", details=True), history)
        self.call("stop")
        self.assertEqual(self.preview(600), plain)


if __name__ == "__main__":
    unittest.main()
