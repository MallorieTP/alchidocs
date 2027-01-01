"""Lecture réservée aux PDF des exemples fictifs, avec PDFium livré dans LibreOffice."""
import ctypes as c
import json
import math
import subprocess as sp
import unicodedata

from documents import png

MM = 25.4/72


def joined(lines):
    # Certaines bordures sont dessinées par cellule, parfois deux fois.
    result = []
    for vertical in (False, True):
        pieces = sorted((x, y, w, h) if vertical else (y, x, h, w)
                        for x, y, w, h in lines if (w < h) == vertical)
        merged = []
        for pos, start, width, length in pieces:
            if (merged and abs(pos-merged[-1][0]) <= .1
                    and start <= merged[-1][3]+.1 and merged[-1][1] <= start+length+.1):
                last = merged[-1]
                last[1] = min(last[1], start)
                last[3] = max(last[3], start+length)
            else:
                merged.append([pos, start, width, start+length])
        for pos, start, width, end in merged:
            length = round(end-start, 2)
            result.append([pos, start, width, length] if vertical else [start, pos, length, width])
    return result


class Reader:
    def __init__(self, office):
        self.dll = c.CDLL(str(office/'pdfiumlo.dll'))
        ptr, integer = c.c_void_p, c.c_int

        def bind(name, result, *args):
            f = getattr(self.dll, 'FPDF'+name)
            f.restype, f.argtypes = result, args
            return f

        bind('_InitLibrary', None)()
        self.destroy = bind('_DestroyLibrary', None)
        self.load = bind('_LoadMemDocument', ptr, ptr, integer, ptr)
        self.close = bind('_CloseDocument', None, ptr)
        self.page = bind('_LoadPage', ptr, ptr, integer)
        self.close_page = bind('_ClosePage', None, ptr)
        self.text = bind('Text_LoadPage', ptr, ptr)
        self.close_text = bind('Text_ClosePage', None, ptr)
        self.length = bind('Text_CountChars', integer, ptr)
        self.char = bind('Text_GetUnicode', c.c_uint, ptr, integer)
        self.box = bind('Text_GetCharBox', integer, ptr, integer, *[c.POINTER(c.c_double)]*4)
        self.count = bind('Page_CountObjects', integer, ptr)
        self.obj = bind('Page_GetObject', ptr, ptr, integer)
        self.kind = bind('PageObj_GetType', integer, ptr)
        self.bounds = bind('PageObj_GetBounds', integer, ptr, *[c.POINTER(c.c_float)]*4)
        self.bitmap = bind('Bitmap_Create', ptr, integer, integer, integer)
        self.free = bind('Bitmap_Destroy', None, ptr)
        self.buffer = bind('Bitmap_GetBuffer', ptr, ptr)
        self.fill = bind('Bitmap_FillRect', None, ptr, integer, integer, integer, integer, c.c_uint)
        self.render = bind('_RenderPageBitmap', None, ptr, ptr, *[integer]*6)

    def words(self, page, height):
        text = self.text(page)
        if not text:
            raise ValueError('Texte illisible.')
        try:
            words = []
            word = ''
            l, r, b, t = [c.c_double() for _ in range(4)]
            for i in range(self.length(text)):
                char = chr(self.char(text, i))
                if char.isspace():
                    if word:
                        words.append((unicodedata.normalize('NFC', word), x, y))
                        word = ''
                    continue
                if not word:
                    if not self.box(text, i, l, r, b, t):
                        raise ValueError('Position illisible.')
                    x, y = l.value*MM, (height-t.value)*MM
                word += char
            if word:
                words.append((unicodedata.normalize('NFC', word), x, y))
            return words
        finally:
            self.close_text(text)

    def objects(self, page, height):
        lines, images = [], []
        l, b, r, t = [c.c_float() for _ in range(4)]
        for i in range(self.count(page)):
            obj = self.obj(page, i)
            kind = self.kind(obj)
            if kind not in (2, 3):
                continue
            if not self.bounds(obj, l, b, r, t):
                raise ValueError('Objet illisible.')
            rect = [round(v*MM, 2) for v in (l.value, height-t.value, r.value-l.value, t.value-b.value)]
            w, h = rect[2:]
            if kind == 3:
                images.append(rect)
            elif min(w, h) <= 1.5 and max(w, h) >= 5:
                lines.append(rect)
        return joined(lines), images

    def raster(self, page, width, height):
        w, h = math.ceil(width*1.5), math.ceil(height*1.5)
        bitmap = self.bitmap(w, h, 0)
        if not bitmap:
            raise ValueError('Image indisponible.')
        try:
            self.fill(bitmap, 0, 0, w, h, 0xffffffff)
            self.render(bitmap, page, 0, 0, w, h, 0, 0)
            data = c.string_at(self.buffer(bitmap), 4*w*h)
            rgb = bytearray(3*w*h)
            rgb[::3], rgb[1::3], rgb[2::3] = data[2::4], data[1::4], data[::4]
            return w, h, rgb
        finally:
            self.free(bitmap)

    def read(self, formats, pdf):
        sizes = json.loads(sp.check_output([formats, pdf], timeout=120))
        data = pdf.read_bytes()
        doc = self.load(data, len(data), None)
        if not doc:
            raise ValueError('PDF illisible.')
        try:
            pages = []
            for i, (w, h) in enumerate(sizes):
                page = self.page(doc, i)
                if not page:
                    raise ValueError('Page illisible.')
                try:
                    words = self.words(page, h)
                    lines, images = self.objects(page, h)
                    info = {'format_mm': [round(w*MM, 2), round(h*MM, 2)],
                            'fin': ' '.join(s for s, x, y in words[-10:]),
                            'traits_mm': lines, 'images_mm': images, 'mots': words}
                    pages.append((info, self.raster(page, w, h)))
                finally:
                    self.close_page(page)
            return pages
        finally:
            self.close(doc)


def sheet(path, left, right):
    w = max(p[0] for p in (left, right) if p)
    h = max(p[1] for p in (left, right) if p)
    stride = 3*(2*w+12)
    pixels = bytearray(b'\xc0')*(stride*h)
    for offset, page in [(0, left), (3*(w+12), right)]:
        if page:
            width, height, rgb = page
            n = 3*width
            for y in range(height):
                start = y*stride+offset
                pixels[start:start+n] = rgb[y*n:y*n+n]
    path.write_bytes(png(2*w+12, h, pixels))
