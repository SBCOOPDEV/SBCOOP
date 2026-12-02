"""
Builds rsrc_windows_amd64.syso (COFF object with a .rsrc section) holding the
application icon, so that `go build` puts it into the Windows executable.
No external tool: same idea as akavel/rsrc.

Usage: python make_syso.py <square PNG image> <output .syso>

Resources made (language 0x0409):
  RT_ICON 1..N   : one image per size (16 to 48 as 32-bit BMP, 64 to 256 as PNG)
  RT_GROUP_ICON 1: the group that lists them (icon of the exe and of the window)
"""
import io
import struct
import sys

from PIL import Image

RT_ICON, RT_GROUP_ICON = 3, 14
LANG = 0x0409
SIZES = [16, 24, 32, 48, 64, 128, 256]


def dib(img):
    """Icon image as a 32-bit BMP (BITMAPINFOHEADER + BGRA pixels + AND mask)."""
    w, h = img.size
    px = img.convert("RGBA").tobytes()
    rows = []
    for y in range(h - 1, -1, -1):  # bottom to top
        row = px[y * w * 4:(y + 1) * w * 4]
        rows.append(b"".join(row[i + 2:i + 3] + row[i + 1:i + 2] + row[i:i + 1] + row[i + 3:i + 4]
                             for i in range(0, len(row), 4)))
    mask_row = ((w + 31) // 32) * 4
    mask = b"\x00" * (mask_row * h)  # transparency carried by the alpha
    hdr = struct.pack("<IiiHHIIiiII", 40, w, h * 2, 1, 32, 0, w * h * 4 + len(mask), 0, 0, 0, 0)
    return hdr + b"".join(rows) + mask


def png(img):
    b = io.BytesIO()
    img.save(b, "PNG", optimize=True)
    return b.getvalue()


def build(src):
    base = Image.open(src).convert("RGBA")
    images = []
    for s in SIZES:
        im = base.resize((s, s), Image.LANCZOS)
        images.append((s, png(im) if s >= 64 else dib(im)))
    group = struct.pack("<HHH", 0, 1, len(images))
    for i, (s, data) in enumerate(images, start=1):
        b = 0 if s >= 256 else s
        group += struct.pack("<BBBBHHIH", b, b, 0, 0, 1, 32, len(data), i)
    # resources: list of (type, id, data), sorted by type then id
    res = [(RT_ICON, i, d) for i, (_, d) in enumerate(images, start=1)] + [(RT_GROUP_ICON, 1, group)]
    return res


def rsrc_section(res):
    """Tree of resource directories + data entries + data.
    Returns (bytes, offsets of the OffsetToData fields to relocate)."""
    types = {}
    for t, i, d in res:
        types.setdefault(t, []).append((i, d))
    tids = sorted(types)
    # sizes: directory = 16 + 8 * entries
    root_size = 16 + 8 * len(tids)
    off = root_size
    name_dirs = {}
    for t in tids:
        name_dirs[t] = off
        off += 16 + 8 * len(types[t])
    lang_dirs = {}
    for t in tids:
        for i, _ in types[t]:
            lang_dirs[(t, i)] = off
            off += 16 + 8
    data_entries = {}
    for t in tids:
        for i, _ in types[t]:
            data_entries[(t, i)] = off
            off += 16
    blobs = {}
    for t in tids:
        for i, d in types[t]:
            off = (off + 7) & ~7
            blobs[(t, i)] = off
            off += len(d)
    buf = bytearray(off)

    def directory(at, entries):
        struct.pack_into("<IIHHHH", buf, at, 0, 0, 0, 0, 0, len(entries))
        for k, (ident, target, is_dir) in enumerate(entries):
            struct.pack_into("<II", buf, at + 16 + 8 * k, ident, target | (0x80000000 if is_dir else 0))

    directory(0, [(t, name_dirs[t], True) for t in tids])
    for t in tids:
        directory(name_dirs[t], [(i, lang_dirs[(t, i)], True) for i, _ in sorted(types[t])])
        for i, _ in types[t]:
            directory(lang_dirs[(t, i)], [(LANG, data_entries[(t, i)], False)])
    relocs = []
    for t in tids:
        for i, d in types[t]:
            at = data_entries[(t, i)]
            # OffsetToData: RVA, relocated by the linker (ADDR32NB on the section)
            struct.pack_into("<IIII", buf, at, blobs[(t, i)], len(d), 0, 0)
            relocs.append(at)
            buf[blobs[(t, i)]:blobs[(t, i)] + len(d)] = d
    return bytes(buf), relocs


def coff(section, relocs):
    IMAGE_FILE_MACHINE_AMD64 = 0x8664
    IMAGE_REL_AMD64_ADDR32NB = 0x0003
    sec_data_at = 20 + 40
    reloc_at = sec_data_at + len(section)
    sym_at = reloc_at + 10 * len(relocs)
    out = struct.pack("<HHIIIHH", IMAGE_FILE_MACHINE_AMD64, 1, 0, sym_at, 1, 0, 0)
    out += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(section), sec_data_at, reloc_at, 0,
                       len(relocs), 0, 0x40000040)  # initialized data, read
    out += section
    for at in relocs:
        out += struct.pack("<IIH", at, 0, IMAGE_REL_AMD64_ADDR32NB)
    out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)  # section symbol, static class
    out += struct.pack("<I", 4)  # empty string table
    return out


if __name__ == "__main__":
    sec, rel = rsrc_section(build(sys.argv[1]))
    data = coff(sec, rel)
    open(sys.argv[2], "wb").write(data)
    print(f"{sys.argv[2]}: {len(data)} bytes, {len(rel)} resources")
